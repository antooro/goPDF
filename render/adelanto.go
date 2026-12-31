package render

import (
	"math"
	"os"
	"runtime"

	"gopdf/pdf"
)

// Una página con varias fotos las decodifica según las pinta, una detrás de otra, y mientras los demás núcleos esperan.
// Aquí se lee el contenido por encima, solo lo justo para saber qué imágenes pinta y a qué tamaño, y se empiezan a
// decodificar todas a la vez. Las fuentes, igual: según aparecen se empiezan a leer. Quien pinta la página encuentra cada una hecha o a medias (ver unaVez); si algo se escapa,
// la decodifica él, como siempre.

const (
	maxImagenAdelantada  = 64 << 20  // muestras de una imagen: las mayores ya se reparten entre los núcleos ellas solas
	maxImagenesAdelanto  = 256       // imágenes de una página
	maxMuestrasAdelanto  = 256 << 20 // y muestras de todas juntas
	maxFuentesAdelanto   = 32        // fuentes de una página
	maxFormsAdelanto     = 256       // formularios que se miran
	maxContenidoAdelanto = 8 << 20   // octetos de contenido que se miran
	profAdelanto         = 4         // formularios unos dentro de otros
)

var sinAdelanto = os.Getenv("GOPDF_SINADELANTO") != ""

// imagenAdelantada: una imagen, cómo hay que reducirla y los recursos del contenido que la pinta.
type imagenAdelantada struct {
	s        *pdf.Stream
	g        rejilla
	recursos pdf.Dict
	parte    *parteTinta
}

// adelantarImagenes empieza a decodificar en otros hilos las imágenes que pinta el contenido de una página. ctm lo lleva
// a píxeles, pagina son los del lienzo y t, las tintas en las que se mezcla (nil, en RGB).
func (c *Caches) adelantarImagenes(d *pdf.Doc, contenido func() []byte, recursos pdf.Dict, ctm Matriz, pagina IRect, t *tinta) {
	n := runtime.NumCPU()
	if sinAdelanto || n < 2 {
		return
	}
	imagenes := hayImagenes(d, recursos, profAdelanto, map[*pdf.Stream]bool{})
	if !imagenes && !c.faltanFuentes(d, recursos, profAdelanto, map[*pdf.Stream]bool{}) {
		return
	}
	d.EnSegundoPlano(func() {
		a := &adelanto{d: d, c: c, pagina: pagina, tinta: t, vistas: map[imgClave]bool{}, fuentes: map[any]bool{}}
		a.mirar(contenido(), recursos, ctm, 0)
		if len(a.l) == 0 {
			return
		}
		cola := make(chan imagenAdelantada, len(a.l))
		for _, x := range a.l {
			cola <- x
		}
		close(cola)
		for range min(n, len(a.l)) {
			d.EnSegundoPlano(func() {
				for x := range cola {
					it := &Interprete{doc: d, c: c, recursos: x.recursos, parte: x.parte}
					it.decodificarImagen(x.s, x.g)
				}
			})
		}
	})
}

// hayImagenes dice si unos recursos, o los de sus formularios y patrones, tienen alguna imagen.
func hayImagenes(d *pdf.Doc, recursos pdf.Dict, prof int, vistos map[*pdf.Stream]bool) bool {
	xs := d.Dic(recursos["XObject"])
	for _, o := range xs {
		if s := d.Str(o); s != nil && d.Nombre(s.Dict["Subtype"]) == "Image" {
			return true
		}
	}
	if prof == 0 {
		return false
	}
	for _, m := range []pdf.Dict{xs, d.Dic(recursos["Pattern"])} {
		for _, o := range m {
			if s := d.Str(o); s != nil && !vistos[s] && len(vistos) < maxFormsAdelanto {
				vistos[s] = true
				if hayImagenes(d, d.Dic(s.Dict["Resources"]), prof-1, vistos) {
					return true
				}
			}
		}
	}
	return false
}

// adelanto busca las imágenes de una página.
type adelanto struct {
	d        *pdf.Doc
	c        *Caches
	pagina   IRect
	tinta    *tinta // en las que se mezcla lo que se está mirando
	vistas   map[imgClave]bool
	fuentes  map[any]bool // las que ya se han visto
	l        []imagenAdelantada
	muestras int
	octetos  int
	forms    int
}

// mirar recorre un contenido siguiendo solo la transformación (q, Q y cm) hasta cada Do.
func (a *adelanto) mirar(b []byte, recursos pdf.Dict, ctm Matriz, prof int) {
	if a.octetos += len(b); a.octetos > maxContenidoAdelanto {
		return
	}
	xs := a.d.Dic(recursos["XObject"])
	ps := a.d.Dic(recursos["Pattern"])
	fs := a.d.Dic(recursos["Font"])
	base := ctm
	var patron pdf.Name // el del relleno, si aún no se ha mirado
	var pila []Matriz
	var fichas [8]int // dónde empiezan los últimos operandos
	n := 0
	for i := 0; i < len(b); {
		switch c := b[i]; {
		case pdf.EsBlanco(c):
			i++
		case c == '%':
			for i < len(b) && b[i] != '\n' && b[i] != '\r' {
				i++
			}
		case c == '(':
			i = finLiteral(b, i)
		case c == '/':
			fichas[n&7] = i
			n++
			for i++; i < len(b) && pdf.EsRegular(b[i]); i++ {
			}
		case !pdf.EsRegular(c):
			i++
		default:
			j := i + 1
			for j < len(b) && pdf.EsRegular(b[j]) {
				j++
			}
			if c <= '9' { // un número
				fichas[n&7] = i
				n++
				i = j
				continue
			}
			op := b[i:j]
			i = j
			switch string(op) {
			case "q":
				if len(pila) < 4096 {
					pila = append(pila, ctm)
				}
			case "Q":
				if k := len(pila) - 1; k >= 0 {
					ctm, pila = pila[k], pila[:k]
				}
			case "cm":
				if n >= 6 {
					var m Matriz
					for k := range m {
						m[k], _ = leerNumeroRapido(b, fichas[(n-6+k)&7])
					}
					ctm = m.Mul(ctm)
				}
			case "Tf":
				if n >= 2 && b[fichas[(n-2)&7]] == '/' {
					nm, _ := pdf.LeerNombre(b, fichas[(n-2)&7])
					a.fuente(fs[nm])
				}
			case "Do":
				if n >= 1 && b[fichas[(n-1)&7]] == '/' {
					nm, _ := pdf.LeerNombre(b, fichas[(n-1)&7])
					a.objeto(a.d.Str(xs[nm]), recursos, ctm, prof)
				}
			case "scn":
				patron = ""
				if n >= 1 && len(ps) > 0 && b[fichas[(n-1)&7]] == '/' {
					patron, _ = pdf.LeerNombre(b, fichas[(n-1)&7])
				}
			case "g", "rg", "k", "cs", "sc":
				patron = ""
			case "f", "F", "f*", "B", "B*", "b", "b*":
				if patron != "" {
					a.patron(ps[patron], base, prof)
					patron = ""
				}
			case "BI":
				return // sus datos pueden parecer cualquier cosa
			}
			n = 0
			if len(a.l) >= maxImagenesAdelanto {
				return
			}
		}
	}
}

// fuente empieza a leer una fuente en otro hilo.
func (a *adelanto) fuente(o any) {
	k, cachear := claveObj(o)
	if !cachear || a.fuentes[k] || len(a.fuentes) >= maxFuentesAdelanto {
		return
	}
	a.fuentes[k] = true
	a.d.EnSegundoPlano(func() { a.c.fuente(a.d, o) })
}

// faltanFuentes dice si en unos recursos, o en los de sus formularios, hay alguna fuente sin leer.
func (c *Caches) faltanFuentes(d *pdf.Doc, recursos pdf.Dict, prof int, vistos map[*pdf.Stream]bool) bool {
	fs := d.Dic(recursos["Font"])
	c.mu.Lock()
	for _, o := range fs {
		if k, cachear := claveObj(o); cachear && c.fuentes[k] == nil {
			c.mu.Unlock()
			return true
		}
	}
	c.mu.Unlock()
	if prof == 0 {
		return false
	}
	for _, o := range d.Dic(recursos["XObject"]) {
		if s := d.Str(o); s != nil && !vistos[s] && len(vistos) < maxFormsAdelanto {
			vistos[s] = true
			if c.faltanFuentes(d, d.Dic(s.Dict["Resources"]), prof-1, vistos) {
				return true
			}
		}
	}
	return false
}

// objeto apunta la imagen s, o mira el contenido del formulario s.
func (a *adelanto) objeto(s *pdf.Stream, recursos pdf.Dict, ctm Matriz, prof int) {
	if s == nil || !ctm.Finita() || ctm.Det() == 0 || s.Dict["OC"] != nil {
		return
	}
	d := a.d
	switch d.Nombre(s.Dict["Subtype"]) {
	case "Image":
		exacta := ctm
		ctm = ajustarPixeles(ctm)
		pix := Rect{0, 0, 1, 1}.Transformar(ctm).Pixeles()
		if pix.Interseca(a.pagina).Vacio() {
			return
		}
		g, ok := rejillaImagen(d, s, exacta, ctm, pix, pix.Interseca(a.pagina))
		k := claveImagen(a.d, s, g, recursos)
		if !ok || a.vistas[k] {
			return
		}
		a.vistas[k] = true
		w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
		h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
		if w > maxImagenAdelantada/h || a.muestras+w*h > maxMuestrasAdelanto {
			return
		}
		a.muestras += w * h
		if a.tinta != nil && (&Interprete{doc: d, c: a.c, parte: a.tinta.partes[0]}).imagenEnTinta(s.Dict, recursos) {
			for _, p := range a.tinta.partes {
				a.l = append(a.l, imagenAdelantada{s, g, recursos, p})
			}
			return
		}
		a.l = append(a.l, imagenAdelantada{s, g, recursos, nil})
	case "Form":
		if a.forms++; prof >= profAdelanto || a.forms > maxFormsAdelanto {
			return
		}
		if v := d.Nums(s.Dict["Matrix"]); len(v) == 6 {
			ctm = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}.Mul(ctm)
		}
		if v := d.Nums(s.Dict["BBox"]); len(v) >= 4 {
			r := Rect{min(v[0], v[2]), min(v[1], v[3]), max(v[0], v[2]), max(v[1], v[3])}
			if r.Transformar(ctm).Pixeles().Interseca(a.pagina).Vacio() {
				return
			}
		}
		if r := d.Dic(s.Dict["Resources"]); r != nil {
			recursos = r
		}
		if gr := d.Dic(s.Dict["Group"]); gr["CS"] != nil && d.Resolver(gr["I"]) == true && d.Nombre(gr["S"]) == "Transparency" {
			fuera := a.tinta
			it := &Interprete{doc: d, c: a.c, recursos: recursos}
			if fuera != nil {
				it.parte = fuera.partes[0]
			}
			a.tinta = it.espacioMezcla(gr, recursos)
			defer func() { a.tinta = fuera }()
		}
		if hayImagenes(d, recursos, profAdelanto-prof, map[*pdf.Stream]bool{}) || a.c.faltanFuentes(d, recursos, 0, nil) {
			a.mirar(a.c.contenido(d, s), recursos, ctm, prof+1)
		}
	}
}

// patron mira el contenido de un patrón de celdas, a la escala a la que se va a dibujar (ver fuentePatron).
func (a *adelanto) patron(o any, base Matriz, prof int) {
	d := a.d
	s := d.Str(o)
	if s == nil || prof >= profAdelanto {
		return
	}
	if t, _ := pdf.Int(d.Resolver(s.Dict["PatternType"])); t != 1 {
		return
	}
	recursos := d.Dic(s.Dict["Resources"])
	caja := d.Nums(s.Dict["BBox"])
	xs, _ := d.Num(s.Dict["XStep"])
	ys, _ := d.Num(s.Dict["YStep"])
	if len(caja) < 4 || xs == 0 || ys == 0 || !hayImagenes(d, recursos, profAdelanto-prof, map[*pdf.Stream]bool{}) {
		return
	}
	if a.forms++; a.forms > maxFormsAdelanto {
		return
	}
	D := base
	if v := d.Nums(s.Dict["Matrix"]); len(v) == 6 {
		D = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}.Mul(base)
	}
	inv, ok := D.Inversa()
	if !ok || !D.Finita() {
		return
	}
	xs, ys = math.Abs(xs), math.Abs(ys)
	sx, sy := math.Hypot(D[0], D[1])*xs, math.Hypot(D[2], D[3])*ys
	cb := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	if !celdaDirecta(D, sx, sy) && !celdaEnorme(sx, sy) {
		if sx < 1 || sy < 1 {
			return
		}
		w, h, T := medidaTesela(D, cb.X0, cb.Y0, xs, ys, sx, sy)
		pagina := a.pagina
		a.pagina = IRect{0, 0, w, h}
		a.mirar(a.c.contenido(d, s), recursos, T, prof+1)
		a.pagina = pagina
		return
	}
	// Celda a celda: las que caen en la página, si son pocas.
	vis := Rect{float64(a.pagina.X0), float64(a.pagina.Y0), float64(a.pagina.X1), float64(a.pagina.Y1)}.Transformar(inv)
	i0, i1 := math.Floor((vis.X0-cb.X1)/xs)+1, math.Ceil((vis.X1-cb.X0)/xs)-1
	j0, j1 := math.Floor((vis.Y0-cb.Y1)/ys)+1, math.Ceil((vis.Y1-cb.Y0)/ys)-1
	if !((i1-i0+1)*(j1-j0+1) <= 4) {
		i0, i1, j0, j1 = 0, 0, 0, 0
	}
	for i := i0; i <= i1; i++ {
		for j := j0; j <= j1; j++ {
			a.mirar(a.c.contenido(d, s), recursos, Matriz{1, 0, 0, 1, i * xs, j * ys}.Mul(D), prof+1)
		}
	}
}

// finLiteral da dónde acaba la cadena entre paréntesis que empieza en b[i].
func finLiteral(b []byte, i int) int {
	for prof := 0; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '(':
			prof++
		case ')':
			if prof--; prof == 0 {
				return i + 1
			}
		}
	}
	return len(b)
}
