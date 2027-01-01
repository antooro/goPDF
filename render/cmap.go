package render

import (
	"slices"
	"sort"
	"strings"

	"gopdf/pdf"
)

// cmap: de los bytes de una cadena a los CID de una fuente Type0 (9.7.5).
type cmap struct {
	espacios []espacioCod
	porLargo *indiceEspacios
	rangos   []rangoCID // ordenados por (n, lo)
	sinLetra []rangoCID // los de notdef: el CID que se pinta con los códigos que no están en rangos (9.7.6.3)
	vertical bool
	predef   string  // con uni, el CMap predefinido del que sale (ver porCID)
	identico bool    // códigos de dos bytes que ya son el CID
	uni      decoUni // CMap predefinido que lleva a caracteres (ver fuenteasia.go); da baseUni + r
	media    int     // ver cidMedia
}

type espacioCod struct {
	n      int
	lo, hi uint32
}

type rangoCID struct {
	n      int
	lo, hi uint32
	cid    int
	fijo   bool // el mismo CID para todos: es de los de notdef
}

func (e *rangoCID) de(v uint32) int {
	if e.fijo {
		return e.cid
	}
	return e.cid + int(v-e.lo)
}

func esVertical(nombre string) bool { return nombre == "V" || strings.HasSuffix(nombre, "-V") }

// partirDe pone en c lo de base donde c no dice nada.
func (c *cmap) partirDe(base *cmap) {
	if base == nil {
		return
	}
	c.espacios = append(append([]espacioCod(nil), base.espacios...), c.espacios...)
	c.rangos = sinSolapes(append(append([]rangoCID(nil), base.rangos...), c.rangos...))
	c.sinLetra = sinSolapes(append(append([]rangoCID(nil), base.sinLetra...), c.sinLetra...))
	c.identico, c.uni, c.predef, c.media = base.identico, base.uni, base.predef, base.media
	c.porLargo = indexarEspacios(c.espacios)
}

// porCID deja un CMap predefinido con sus tablas de Adobe, que dan el CID de cada código sin pasar por el carácter: es lo
// que hace falta con la fuente incrustada.
func (c *cmap) porCID() {
	if c.uni == nil {
		return
	}
	if t := cmapAdobe(c.predef); t != nil {
		c.partirDe(t)
	}
}

// maxPadresCMap: de cuántos CMaps puede partir uno, uno detrás de otro.
const maxPadresCMap = 256

// leerCMap lee /Encoding de una fuente Type0: un nombre predefinido o un CMap incrustado. De los predefinidos
// los que no se conocen se leen como Identity.
func leerCMap(d *pdf.Doc, o any, hijos ...*pdf.Stream) *cmap {
	s, ok := d.Resolver(o).(*pdf.Stream)
	if !ok {
		n := string(d.Nombre(o))
		c := &cmap{vertical: esVertical(n), uni: decodificadorCMap(n), media: cidMedia(n)}
		if c.uni != nil {
			c.predef = n
		} else if t := cmapAdobe(n); t != nil {
			*c = *t
		} else {
			c.identico = true
		}
		return c
	}
	c := &cmap{}
	var base *cmap
	sigue := len(hijos) < maxPadresCMap && !slices.Contains(hijos, s)
	hijos = append(hijos, s)
	if u := s.Dict["UseCMap"]; u != nil && sigue {
		base = leerCMap(d, u, hijos...) // sin su /WMode: si no se dice, es 0
	}
	if v, ok := pdf.Int(d.Resolver(s.Dict["WMode"])); ok {
		c.vertical = v == 1
	}
	b, _ := pdf.DecodificarAcotado(s, d)
	usa := c.leer(b)
	if base == nil && usa != "" && sigue {
		base = leerCMap(d, pdf.Name(usa), hijos...)
	}
	if len(c.espacios) == 0 && base == nil { // no dice cómo de largos son los códigos: como los de sus rangos
		var hay [5]bool
		for _, r := range c.rangos {
			if !hay[r.n] {
				hay[r.n] = true
				c.espacios = append(c.espacios, espacioCod{r.n, 0, uint32(1<<(8*r.n) - 1)})
			}
		}
	}
	c.rangos, c.sinLetra = sinSolapes(c.rangos), sinSolapes(c.sinLetra)
	c.porLargo = indexarEspacios(c.espacios)
	c.partirDe(base)
	return c
}

// sinSolapes ordena los rangos por (n, lo) y corta los que se pisan: en cada código manda el último que se definió.
func sinSolapes(r []rangoCID) []rangoCID {
	type orden struct {
		rangoCID
		k int // puesto en que se definió
	}
	v := make([]orden, 0, len(r))
	for k, e := range r {
		if e.lo <= e.hi {
			v = append(v, orden{e, k})
		}
	}
	sort.Slice(v, func(i, j int) bool {
		a, b := &v[i], &v[j]
		if a.n != b.n {
			return a.n < b.n
		}
		return a.lo < b.lo || a.lo == b.lo && a.k < b.k
	})
	sal := make([]rangoCID, 0, len(v))
	// Barrido de menor a mayor. vivos es un montículo con los rangos empezados, el definido más tarde arriba; los que ya
	// han acabado se quitan al llegar arriba.
	var vivos []orden
	meter := func(e orden) {
		vivos = append(vivos, e)
		for i := len(vivos) - 1; i > 0 && vivos[(i-1)/2].k < vivos[i].k; i = (i - 1) / 2 {
			vivos[i], vivos[(i-1)/2] = vivos[(i-1)/2], vivos[i]
		}
	}
	quitar := func() {
		u := len(vivos) - 1
		vivos[0] = vivos[u]
		vivos = vivos[:u]
		for i := 0; ; {
			m := i
			for h := 2*i + 1; h <= 2*i+2 && h < u; h++ {
				if vivos[h].k > vivos[m].k {
					m = h
				}
			}
			if m == i {
				return
			}
			vivos[i], vivos[m] = vivos[m], vivos[i]
			i = m
		}
	}
	for i := 0; i < len(v); {
		n, pos := v[i].n, uint64(v[i].lo)
		vivos = vivos[:0]
		for {
			for ; i < len(v) && v[i].n == n && uint64(v[i].lo) <= pos; i++ {
				meter(v[i])
			}
			for len(vivos) > 0 && uint64(vivos[0].hi) < pos {
				quitar()
			}
			hayMas := i < len(v) && v[i].n == n
			if len(vivos) == 0 {
				if !hayMas {
					break
				}
				pos = uint64(v[i].lo)
				continue
			}
			e := vivos[0]
			fin := uint64(e.hi)
			if hayMas {
				fin = min(fin, uint64(v[i].lo)-1)
			}
			cid := e.de(uint32(pos))
			if u := len(sal) - 1; u >= 0 && sal[u].n == n && uint64(sal[u].hi)+1 == pos && sal[u].fijo == e.fijo && sal[u].de(uint32(pos)) == cid {
				sal[u].hi = uint32(fin)
			} else {
				sal = append(sal, rangoCID{n, uint32(pos), uint32(fin), cid, e.fijo})
			}
			pos = fin + 1
		}
	}
	return sal
}

func numeroHex(s string) uint32 {
	var v uint32
	for i := 0; i < len(s); i++ {
		v = v<<8 | uint32(s[i])
	}
	return v
}

// leer interpreta las secciones codespacerange, cidrange, cidchar, notdefrange y notdefchar, y /WMode. Da el nombre del
// CMap del que parte (usecmap), si lo dice.
func (c *cmap) leer(b []byte) (usa string) {
	const maxRangos = 1 << 20
	seccion := ""
	var cad []string
	nombre := ""
	for i := pdf.SaltarBlancos(b, 0); i < len(b); i = pdf.SaltarBlancos(b, i) {
		switch ch := b[i]; {
		case ch == '<' && i+1 < len(b) && b[i+1] != '<':
			s, j := pdf.LeerHex(b, i)
			i = j
			if len(s) < 1 || len(s) > 4 {
				cad = cad[:0]
				continue
			}
			cad = append(cad, string(s))
			if seccion == "espacio" && len(cad) == 2 {
				if len(cad[0]) == len(cad[1]) {
					c.espacios = append(c.espacios, espacioCod{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[1])})
				}
				cad = cad[:0]
			}
		case ch == '/':
			n, j := pdf.LeerNombre(b, i)
			nombre, i = string(n), j
		case ch == '(':
			_, i = pdf.LeerLiteral(b, i)
		case ch == '-' || ch >= '0' && ch <= '9':
			v, j, ok := pdf.LeerNumero(b, i)
			if !ok {
				i++
				continue
			}
			i = j
			n, _ := pdf.Int(v)
			if nombre == "WMode" {
				c.vertical = n == 1
				nombre = ""
			}
			if len(c.rangos)+len(c.sinLetra) < maxRangos {
				var e rangoCID
				switch {
				case (seccion == "rango" || seccion == "notdef") && len(cad) == 2 && len(cad[0]) == len(cad[1]):
					e = rangoCID{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[1]), n, seccion == "notdef"}
				case (seccion == "char" || seccion == "notdefchar") && len(cad) == 1:
					e = rangoCID{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[0]), n, seccion == "notdefchar"}
				}
				if e.fijo {
					c.sinLetra = append(c.sinLetra, e)
				} else if e.n > 0 {
					c.rangos = append(c.rangos, e)
				}
			}
			cad = cad[:0]
		case pdf.EsRegular(ch):
			j := i
			for j < len(b) && pdf.EsRegular(b[j]) {
				j++
			}
			switch string(b[i:j]) {
			case "begincodespacerange":
				seccion = "espacio"
			case "begincidrange":
				seccion = "rango"
			case "begincidchar":
				seccion = "char"
			case "beginnotdefrange":
				seccion = "notdef"
			case "beginnotdefchar":
				seccion = "notdefchar"
			case "endcodespacerange", "endcidrange", "endcidchar", "endnotdefrange", "endnotdefchar":
				seccion = ""
			case "usecmap":
				usa = nombre
			}
			cad = cad[:0]
			nombre = ""
			i = j
		default:
			i++
		}
	}
	return usa
}

// siguiente lee un código al principio de s: su CID y cuántos bytes ocupa.
func (c *cmap) siguiente(s []byte) (cid, n int) {
	if c.uni != nil {
		for n := 1; n <= min(len(s), 4) && len(c.rangos) > 0; n++ { // lo que cambie un CMap propio que parte de este
			if g, ok := c.buscar(n, numeroHex(string(s[:n]))); ok {
				return g, n
			}
		}
		r, n := c.uni(s)
		return baseUni + int(r), max(n, 1)
	}
	if len(c.espacios) == 0 {
		if len(s) < 2 {
			return 0, len(s)
		}
		v := uint32(s[0])<<8 | uint32(s[1])
		if g, ok := c.buscar(2, v); ok {
			return g, 2
		}
		if c.identico {
			return int(v), 2
		}
		return c.notdef(2, v), 2
	}
	var v uint32
	for n = 1; n <= 4 && n <= len(s); n++ {
		v = v<<8 | uint32(s[n-1])
		if c.porLargo.tiene(n, v) {
			if g, ok := c.buscar(n, v); ok {
				return g, n
			}
			if c.identico && n == 2 {
				return int(v), n
			}
			return c.notdef(n, v), n
		}
	}
	return 0, min(c.porLargo.corto, len(s)) // código fuera del espacio: se salta
}

// indiceEspacios dice qué códigos hay sin mirar todos los rangos: puede haber cientos de miles.
type indiceEspacios struct {
	sueltos [5]map[uint32]struct{} // por octetos del código: los rangos de uno solo
	rangos  [5][]espacioCod        // y los demás, sin repetir
	corto   int                    // octetos del código más corto
}

func indexarEspacios(l []espacioCod) *indiceEspacios {
	ix := &indiceEspacios{corto: 4}
	vistos := make(map[espacioCod]bool, len(l))
	for _, e := range l {
		ix.corto = min(ix.corto, e.n)
		if vistos[e] {
			continue
		}
		vistos[e] = true
		if e.lo != e.hi {
			ix.rangos[e.n] = append(ix.rangos[e.n], e)
			continue
		}
		if ix.sueltos[e.n] == nil {
			ix.sueltos[e.n] = map[uint32]struct{}{}
		}
		ix.sueltos[e.n][e.lo] = struct{}{}
	}
	return ix
}

func (ix *indiceEspacios) tiene(n int, v uint32) bool {
	for _, e := range ix.rangos[n] {
		// Cada byte, dentro del rango de su posición.
		dentro := true
		for k := 0; k < n; k++ {
			sh := uint(8 * k)
			x := v >> sh & 0xFF
			if x < e.lo>>sh&0xFF || x > e.hi>>sh&0xFF {
				dentro = false
				break
			}
		}
		if dentro {
			return true
		}
	}
	if ix.sueltos[n] == nil {
		return false
	}
	_, ok := ix.sueltos[n][v]
	return ok
}

func (c *cmap) buscar(n int, v uint32) (int, bool) { return buscarRango(c.rangos, n, v) }

// notdef da el CID de un código sin letra: el que digan los rangos de notdef, o 0.
func (c *cmap) notdef(n int, v uint32) int {
	cid, _ := buscarRango(c.sinLetra, n, v)
	return cid
}

func buscarRango(r []rangoCID, n int, v uint32) (int, bool) {
	k := sort.Search(len(r), func(i int) bool { return r[i].n > n || r[i].n == n && r[i].lo > v })
	if k == 0 {
		return 0, false
	}
	if e := &r[k-1]; e.n == n && v <= e.hi {
		return e.de(v), true
	}
	return 0, false
}
