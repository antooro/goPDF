package pdf

import (
	"errors"
	"fmt"
	"os"
	"time"
)

type arbol struct {
	raiz  Dict
	total int
}

// Pagina es una página con sus atributos heredados ya resueltos.
type Pagina struct {
	Dict     Dict
	Ref      Ref
	MediaBox [4]float64
	CropBox  [4]float64
	Rotate   int
	Recursos Dict
	UserUnit float64
}

// NumPaginas lee /Count de la raíz del árbol de páginas.
func (d *Doc) NumPaginas() int {
	raiz := d.Dic(d.Catalogo()["Pages"])
	if raiz == nil {
		if raiz = d.recuperarPaginas(); raiz == nil {
			return 0
		}
	}
	n, _ := Int(d.Resolver(raiz["Count"]))
	if n < 0 {
		n = 0
	}
	return n
}

// recuperarPaginas: el catálogo no lleva a ningún árbol de páginas. Se rehace la xref buscando los objetos por el
// fichero; si ni así, el árbol se hace con las páginas sueltas que haya. Devuelve su raíz, o nil.
func (d *Doc) recuperarPaginas() Dict {
	xref, trailer := d.xref, d.Trailer
	d.mu.Lock()
	d.cache, d.stms = map[int]any{}, map[int]*objStm{}
	d.mu.Unlock()
	if d.reconstruir() != nil {
		d.xref, d.Trailer = xref, trailer
	}
	if r := d.Dic(d.Catalogo()["Pages"]); r != nil {
		return r
	}
	kids := Array{}
	for n := range d.xref {
		if d.xref[n].tipo == 0 {
			continue
		}
		if p, ok := d.Obj(n).(Dict); ok && p["Type"] == Name("Page") {
			kids = append(kids, Ref{N: n})
		}
	}
	if len(kids) == 0 {
		if d.Catalogo() == nil {
			return nil
		}
		kids = Array{Dict{"Type": Name("Page")}} // un documento sin páginas legibles: una en blanco
	}
	r := Dict{"Type": Name("Pages"), "Kids": kids, "Count": len(kids)}
	d.Trailer = Dict{"Root": Dict{"Type": Name("Catalog"), "Pages": r}}
	return r
}

func (d *Doc) rect(o any) ([4]float64, bool) {
	a := d.Nums(o)
	if len(a) < 4 {
		return [4]float64{}, false
	}
	r := [4]float64{a[0], a[1], a[2], a[3]}
	if r[0] > r[2] {
		r[0], r[2] = r[2], r[0]
	}
	if r[1] > r[3] {
		r[1], r[3] = r[3], r[1]
	}
	return r, true
}

// Pagina devuelve la página n (desde 1). Desciende por el árbol usando /Count para saltarse ramas enteras,
// sin recursión: hay árboles de un millón de niveles.
// herencia acumula los atributos heredables al bajar por el árbol de páginas.
type herencia struct {
	mb, cb       [4]float64
	hayMB, hayCB bool
	rot          int
	recursos     Dict
}

func (h *herencia) tomar(d *Doc, x Dict) {
	if r, ok := d.rect(x["MediaBox"]); ok {
		h.mb, h.hayMB = r, true
	}
	if r, ok := d.rect(x["CropBox"]); ok {
		h.cb, h.hayCB = r, true
	}
	if v, ok := Int(d.Resolver(x["Rotate"])); ok {
		h.rot = v
	}
	if r := d.Dic(x["Resources"]); r != nil {
		h.recursos = r
	}
}

func (h *herencia) pagina(d *Doc, nodo Dict, ref Ref) *Pagina {
	mb, cb, rot := h.mb, h.cb, h.rot
	if !h.hayMB {
		mb = [4]float64{0, 0, 612, 792}
	}
	if !h.hayCB {
		cb = mb
	} else {
		// CropBox recortado a MediaBox.
		cb[0], cb[1] = max(cb[0], mb[0]), max(cb[1], mb[1])
		cb[2], cb[3] = min(cb[2], mb[2]), min(cb[3], mb[3])
		if cb[2] <= cb[0] || cb[3] <= cb[1] {
			cb = mb
		}
	}
	rot = ((rot % 360) + 360) % 360
	rot = rot / 90 * 90
	uu := 1.0
	if v, ok := d.Num(nodo["UserUnit"]); ok && v > 0 {
		uu = v
	}
	return &Pagina{Dict: nodo, Ref: ref, MediaBox: mb, CropBox: cb, Rotate: rot, Recursos: h.recursos, UserUnit: uu}
}

// armarPagina construye la página a partir de los nodos del camino que traen atributos y la hoja.
func (d *Doc) armarPagina(conAtributos []int, hoja int) *Pagina {
	var h herencia
	for _, n := range conAtributos {
		if x, ok := d.Obj(n).(Dict); ok {
			h.tomar(d, x)
		}
	}
	nodo, _ := d.Obj(hoja).(Dict)
	return h.pagina(d, nodo, Ref{N: hoja})
}

func (d *Doc) Pagina(n int) (*Pagina, error) {
	if n < 1 {
		return nil, errors.New("número de página inválido")
	}
	t0 := time.Now()
	if n > 2000 {
		d.PrecargarObjStms()
	}
	t1 := time.Now()
	p, ok := d.paginaRapida(n)
	if os.Getenv("GOPDF_TIEMPOS") != "" {
		fmt.Fprintln(os.Stderr, "precarga", t1.Sub(t0), "recorrido", time.Since(t1))
	}
	if ok && p.Dict != nil {
		return p, nil
	}
	k := n - 1
	cat := d.Catalogo()
	nodoRef, _ := cat["Pages"].(Ref)
	nodo := d.Dic(cat["Pages"])
	if nodo == nil {
		return nil, errors.New("sin árbol de páginas")
	}
	var h herencia
	visitados := 0
	for {
		visitados++
		if visitados > 50_000_000 {
			return nil, errors.New("árbol de páginas cíclico")
		}
		h.tomar(d, nodo)
		kids := d.Arr(nodo["Kids"])
		if kids == nil {
			// Es una hoja.
			if k == 0 {
				break
			}
			return nil, fmt.Errorf("página %d fuera del árbol", n)
		}
		siguiente := Dict(nil)
		var sigRef Ref
		for _, kid := range kids {
			kd := d.Dic(kid)
			if kd == nil {
				continue
			}
			esHoja := kd["Kids"] == nil
			if t := d.Nombre(kd["Type"]); t == "Page" {
				esHoja = true
			} else if t == "Pages" {
				esHoja = false
			}
			if esHoja {
				if k == 0 {
					siguiente = kd
					sigRef, _ = kid.(Ref)
					break
				}
				k--
				continue
			}
			c, ok := Int(d.Resolver(kd["Count"]))
			if !ok || c < 0 {
				c = 0
			}
			if k < c {
				siguiente = kd
				sigRef, _ = kid.(Ref)
				break
			}
			k -= c
		}
		if siguiente == nil {
			return nil, fmt.Errorf("página %d no encontrada", n)
		}
		if siguiente["Kids"] == nil || d.Nombre(siguiente["Type"]) == "Page" {
			h.tomar(d, siguiente)
			nodo = siguiente
			nodoRef = sigRef
			break
		}
		nodo = siguiente
		nodoRef = sigRef
	}
	return h.pagina(d, nodo, nodoRef), nil
}

// Contenido devuelve los bytes de /Contents ya descomprimidos y unidos (con un blanco entre trozos).
func (d *Doc) Contenido(p *Pagina) ([]byte, error) {
	switch c := d.Resolver(p.Dict["Contents"]).(type) {
	case *Stream:
		return Decodificar(c, d)
	case Array:
		// Se juntan con una sola copia (y ninguna si solo hay uno): con contenidos de cientos de MB, crecer
		// a base de append los copia varias veces.
		var partes [][]byte
		total := 0
		for _, x := range c {
			s := d.Str(x)
			if s == nil {
				continue
			}
			b, err := Decodificar(s, d)
			if err != nil {
				continue
			}
			partes = append(partes, b)
			total += len(b) + 1
		}
		if len(partes) == 1 {
			return partes[0], nil
		}
		out := make([]byte, 0, total)
		for _, b := range partes {
			out = append(out, b...)
			out = append(out, '\n')
		}
		return out, nil
	}
	return nil, nil
}
