package pdf

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// arbol son las páginas, una a una, de un documento cuyos /Count no son de fiar.
type arbol struct {
	una   sync.Once
	hojas []hojaArbol
	// dudoso: los /Count no cuadran con lo que hay (ver cuentasMal).
	mira   sync.Once
	dudoso bool
}

type hojaArbol struct {
	dic   Dict
	ref   Ref
	sobre *herencia // lo que hereda, sin lo suyo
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

// NumPaginas da el /Count de la raíz del árbol de páginas, o las que haya de verdad si no cuadra.
func (d *Doc) NumPaginas() int {
	raiz := d.Dic(d.Catalogo()["Pages"])
	if raiz != nil {
		n, _ := Int(d.Resolver(raiz["Count"]))
		if n > 0 && n <= len(d.xref) && !d.cuentasMal() {
			return n
		}
		if h := len(d.hojas()); h > 0 {
			return h
		}
		if n <= 0 && raiz["Kids"] != nil {
			return 0
		}
	}
	if raiz = d.recuperarPaginas(); raiz == nil {
		return 0
	}
	return len(d.hojas())
}

// maxCuentas: niveles y nodos que se miran para saber si los /Count son de fiar. En un documento sano no debe notarse.
const maxCuentas = 64

// cuentasMal dice si los /Count del principio del árbol no son la suma de los de sus hijos. Mira unos pocos nodos.
func (d *Doc) cuentasMal() bool {
	a := d.paginas
	a.mira.Do(func() {
		raiz, ok := d.Catalogo()["Pages"].(Ref)
		if !ok {
			return
		}
		var info, kid infoNodo
		cola := []int{raiz.N}
		for v := 0; v < len(cola) && v < maxCuentas; v++ {
			if !d.infoNodo(cola[v], &info) || !info.tieneKid || len(info.kids) > maxCuentas {
				continue
			}
			suma := 0
			for _, n := range info.kids {
				if n <= 0 || n >= len(d.xref) || d.xref[n].tipo == 0 || d.xref[n].tipo == 3 {
					continue // no existe
				}
				if !d.infoNodo(n, &kid) {
					suma = info.count // no se sabe; el camino normal dirá
					break
				}
				if !kid.tieneKid {
					suma++
				} else {
					suma += kid.count
					cola = append(cola, n)
				}
			}
			if suma != info.count {
				a.dudoso = true
				return
			}
		}
	})
	return a.dudoso
}

// hojas recorre el árbol entero sin hacer caso de los /Count.
func (d *Doc) hojas() []hojaArbol {
	a := d.paginas
	a.una.Do(func() {
		type nivel struct {
			kids Array
			h    *herencia
		}
		vistos := map[int]bool{} // cada nodo, una vez: hay árboles que se contienen a sí mismos
		var pila []nivel
		entrar := func(o any, h *herencia) {
			r, esRef := o.(Ref)
			n := d.Dic(o)
			if n == nil {
				return
			}
			kids := d.Arr(n["Kids"])
			if x := n["Kids"]; kids == nil && d.Dic(x) != nil {
				kids = Array{x} // uno solo, sin su lista
			}
			if kids == nil {
				if d.Nombre(n["Type"]) != "Pages" || n["Contents"] != nil {
					a.hojas = append(a.hojas, hojaArbol{n, r, h})
				}
				return
			}
			if esRef && vistos[r.N] || len(pila) > maxHondoSinRef && !esRef {
				return
			}
			if esRef {
				vistos[r.N] = true
			}
			h2 := *h
			h2.tomar(d, n)
			pila = append(pila, nivel{kids, &h2})
		}
		entrar(d.Catalogo()["Pages"], &herencia{})
		for len(pila) > 0 {
			t := &pila[len(pila)-1]
			if len(t.kids) == 0 {
				pila = pila[:len(pila)-1]
				continue
			}
			o := t.kids[0]
			t.kids = t.kids[1:]
			entrar(o, t.h)
		}
	})
	return a.hojas
}

// maxHondoSinRef: niveles de nodos escritos unos dentro de otros. El analizador no deja que haya más.
const maxHondoSinRef = 1 << 20

// recuperarPaginas: el catálogo no lleva a ningún árbol de páginas. Se rehace la xref buscando los objetos por el
// fichero; si ni así, el árbol se hace con las páginas sueltas que haya. Devuelve su raíz, o nil.
func (d *Doc) recuperarPaginas() Dict {
	xref, trailer := d.xref, d.Trailer
	d.mu.Lock()
	d.olvidar()
	d.stms = map[int]*objStm{}
	d.mu.Unlock()
	if d.reconstruir() != nil {
		d.xref, d.Trailer = xref, trailer
	}
	d.paginas = new(arbol)
	if r := d.Dic(d.Catalogo()["Pages"]); r != nil && len(d.hojas()) > 0 {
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
	cat := Dict{"Type": Name("Catalog"), "Pages": r}
	for _, k := range []Name{"OCProperties", "AcroForm"} {
		if v := d.Catalogo()[k]; v != nil {
			cat[k] = v
		}
	}
	d.Trailer = Dict{"Root": cat}
	d.paginas = new(arbol)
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

// herencia acumula los atributos heredables al bajar por el árbol de páginas.
type herencia struct {
	mb, cb       [4]float64
	hayMB, hayCB bool
	rot          int
	hayRot       bool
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
		h.rot, h.hayRot = v, true
	}
	if r := d.Dic(x["Resources"]); r != nil {
		h.recursos = r
	}
}

// maxPadres: cuánto se sube por los /Parent (ver deLosPadres).
const maxPadres = 100

// deLosPadres completa lo que no dan ni la página ni los nodos por los que se ha bajado con lo de sus /Parent, que en un
// árbol roto pueden ser otros.
func (h *herencia) deLosPadres(d *Doc, nodo Dict) {
	for k := 0; k < maxPadres && nodo != nil && (!h.hayMB || h.recursos == nil); k++ {
		if nodo = d.Dic(nodo["Parent"]); nodo == nil {
			return
		}
		var p herencia
		p.tomar(d, nodo)
		if !h.hayMB && p.hayMB {
			h.mb, h.hayMB = p.mb, true
		}
		if !h.hayCB && p.hayCB {
			h.cb, h.hayCB = p.cb, true
		}
		if !h.hayRot && p.hayRot {
			h.rot, h.hayRot = p.rot, true
		}
		if h.recursos == nil {
			h.recursos = p.recursos
		}
	}
}

func (h *herencia) pagina(d *Doc, nodo Dict, ref Ref) *Pagina {
	h.deLosPadres(d, nodo)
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
	rot = (rot/90*90%360 + 360) % 360 // si no es múltiplo de 90, lo que le sobra no cuenta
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

// Pagina devuelve la página n (desde 1). Desciende por el árbol usando /Count para saltarse ramas enteras,
// sin recursión: hay árboles de un millón de niveles.
func (d *Doc) Pagina(n int) (*Pagina, error) {
	if n < 1 {
		return nil, errors.New("número de página inválido")
	}
	if d.cuentasMal() {
		return d.paginaDeHojas(n)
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
	nodo := d.Dic(cat["Pages"])
	if nodo == nil {
		return nil, errors.New("sin árbol de páginas")
	}
	var h herencia
	visitados := 0
	for {
		visitados++
		if visitados > len(d.xref) { // cíclico
			return d.paginaDeHojas(n)
		}
		h.tomar(d, nodo)
		kids := d.Arr(nodo["Kids"])
		if kids == nil {
			// Es una hoja.
			return d.paginaDeHojas(n)
		}
		siguiente := Dict(nil)
		var sigRef Ref
		for _, kid := range kids {
			kd := d.Dic(kid)
			if kd == nil {
				continue
			}
			if d.Arr(kd["Kids"]) == nil {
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
			return d.paginaDeHojas(n)
		}
		if d.Arr(siguiente["Kids"]) == nil {
			h.tomar(d, siguiente)
			return h.pagina(d, siguiente, sigRef), nil
		}
		nodo = siguiente
	}
}

// paginaDeHojas es Pagina sin fiarse de los /Count.
func (d *Doc) paginaDeHojas(n int) (*Pagina, error) {
	l := d.hojas()
	if n > len(l) {
		return nil, fmt.Errorf("página %d no encontrada", n)
	}
	x := l[n-1]
	h := *x.sobre
	h.tomar(d, x.dic)
	return h.pagina(d, x.dic, x.ref), nil
}

// maxContenidoJunto: lo que ocupa, como mucho, un contenido hecho de varios trozos.
const maxContenidoJunto = 4 << 30

// sinMargenes quita a un trozo de contenido los blancos de los lados, si son tantos que se notan: entre dos trozos ya va uno.
func sinMargenes(b []byte) []byte {
	i, j := 0, len(b)
	for i < j && esBlanco[b[i]] {
		i++
	}
	for j > i && esBlanco[b[j-1]] {
		j--
	}
	if len(b)-(j-i) < 1<<16 {
		return b
	}
	return append(make([]byte, 0, j-i), b[i:j]...)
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
		hechas := map[*Stream][]byte{} // puede repetir el mismo un millón de veces
		for _, x := range c {
			s := d.Str(x)
			if s == nil {
				continue
			}
			b, ok := hechas[s]
			if !ok {
				if b, err := Decodificar(s, d); err == nil {
					hechas[s] = sinMargenes(b)
				} else {
					hechas[s] = nil
				}
				b = hechas[s]
			}
			if b == nil {
				continue
			}
			if total += len(b) + 1; total > maxContenidoJunto {
				break
			}
			partes = append(partes, b)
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
