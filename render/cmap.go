package render

import (
	"sort"
	"strings"

	"gopdf/pdf"
)

// cmap: de los bytes de una cadena a los CID de una fuente Type0 (9.7.5).
type cmap struct {
	espacios []espacioCod
	rangos   []rangoCID // ordenados por (n, lo)
	vertical bool
	identico bool // códigos de dos bytes que ya son el CID
}

type espacioCod struct {
	n      int
	lo, hi uint32
}

type rangoCID struct {
	n      int
	lo, hi uint32
	cid    int
}

// leerCMap lee /Encoding de una fuente Type0: un nombre predefinido o un CMap incrustado. De los predefinidos
// solo se conocen los Identity; los demás se leen como si lo fueran.
func leerCMap(d *pdf.Doc, o any, prof int) *cmap {
	s, ok := d.Resolver(o).(*pdf.Stream)
	if !ok {
		return &cmap{identico: true, vertical: strings.HasSuffix(string(d.Nombre(o)), "-V")}
	}
	c := &cmap{}
	if u := s.Dict["UseCMap"]; u != nil && prof < 8 {
		*c = *leerCMap(d, u, prof+1)
		c.espacios = append([]espacioCod(nil), c.espacios...)
		c.rangos = append([]rangoCID(nil), c.rangos...)
	}
	if v, ok := pdf.Int(d.Resolver(s.Dict["WMode"])); ok {
		c.vertical = v == 1
	}
	b, _ := pdf.Decodificar(s, d)
	c.leer(b)
	// Estable: en rangos repetidos manda el último.
	sort.SliceStable(c.rangos, func(i, j int) bool {
		a, b := &c.rangos[i], &c.rangos[j]
		return a.n < b.n || a.n == b.n && a.lo < b.lo
	})
	return c
}

func numeroHex(s string) uint32 {
	var v uint32
	for i := 0; i < len(s); i++ {
		v = v<<8 | uint32(s[i])
	}
	return v
}

// leer interpreta las secciones codespacerange, cidrange y cidchar, y /WMode.
func (c *cmap) leer(b []byte) {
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
			if len(c.rangos) < maxRangos {
				switch {
				case seccion == "rango" && len(cad) == 2 && len(cad[0]) == len(cad[1]):
					c.rangos = append(c.rangos, rangoCID{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[1]), n})
				case seccion == "char" && len(cad) == 1:
					c.rangos = append(c.rangos, rangoCID{len(cad[0]), numeroHex(cad[0]), numeroHex(cad[0]), n})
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
			case "endcodespacerange", "endcidrange", "endcidchar":
				seccion = ""
			}
			cad = cad[:0]
			nombre = ""
			i = j
		default:
			i++
		}
	}
}

// siguiente lee un código al principio de s: su CID y cuántos bytes ocupa.
func (c *cmap) siguiente(s []byte) (cid, n int) {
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
		return 0, 2
	}
	var v uint32
	corto := 4
	for n = 1; n <= 4 && n <= len(s); n++ {
		v = v<<8 | uint32(s[n-1])
		for _, e := range c.espacios {
			if e.n != n {
				continue
			}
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
				if g, ok := c.buscar(n, v); ok {
					return g, n
				}
				if c.identico && n == 2 {
					return int(v), n
				}
				return 0, n
			}
		}
	}
	for _, e := range c.espacios {
		corto = min(corto, e.n)
	}
	return 0, min(corto, len(s)) // código fuera del espacio: se salta
}

func (c *cmap) buscar(n int, v uint32) (int, bool) {
	r := c.rangos
	k := sort.Search(len(r), func(i int) bool { return r[i].n > n || r[i].n == n && r[i].lo > v })
	if k == 0 {
		return 0, false
	}
	if e := &r[k-1]; e.n == n && v <= e.hi {
		return e.cid + int(v-e.lo), true
	}
	return 0, false
}
