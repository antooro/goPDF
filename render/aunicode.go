package render

import (
	"unicode/utf16"

	"gopdf/pdf"
)

// leerAUnicode lee /ToUnicode de una fuente Type0 (9.10.3) y devuelve el primer carácter de cada CID, o nil si no lo
// hay. Solo hace falta para las que no van incrustadas: es lo único que dice qué letra es cada código.
func leerAUnicode(d *pdf.Doc, o any, cm *cmap) map[int]rune {
	s, ok := d.Resolver(o).(*pdf.Stream)
	if !ok {
		return nil
	}
	b, _ := pdf.DecodificarAcotado(s, d)
	t := map[int]rune{}
	poner := func(cod string, v uint32, r rune) {
		c := make([]byte, len(cod))
		for i := len(c) - 1; i >= 0; i-- {
			c[i] = byte(v)
			v >>= 8
		}
		if cid, _ := cm.siguiente(c); r != 0 {
			t[cid] = r
		}
	}
	const maxAUnicode = 1 << 17
	quedan := maxAUnicode // códigos por rangos, entre todos: aunque caigan en el mismo CID
	// entero: el código v, de los bytes de cod, es uno solo para cm (si no, el rango no dice nada de esta fuente).
	entero := func(cod string, v uint32) bool {
		c := make([]byte, len(cod))
		for i := len(c) - 1; i >= 0; i-- {
			c[i] = byte(v)
			v >>= 8
		}
		_, n := cm.siguiente(c)
		return n == len(c)
	}
	seccion, enLista := "", false
	var cad []string
	k := uint32(0) // por dónde va la lista de un bfrange
	for i := pdf.SaltarBlancos(b, 0); i < len(b) && len(t) < maxAUnicode; i = pdf.SaltarBlancos(b, i) {
		switch ch := b[i]; {
		case ch == '<' && i+1 < len(b) && b[i+1] != '<':
			h, j := pdf.LeerHex(b, i)
			i = j
			cad = append(cad, string(h))
			switch {
			case seccion == "char" && len(cad) == 2:
				if n := len(cad[0]); n >= 1 && n <= 4 {
					poner(cad[0], numeroHex(cad[0]), primeraRuna(cad[1]))
				}
				cad = cad[:0]
			case seccion == "rango" && len(cad) == 3:
				lo, hi, r := numeroHex(cad[0]), numeroHex(cad[1]), primeraRuna(cad[2])
				vale := len(cad[0]) >= 1 && len(cad[0]) <= 4 && len(cad[0]) == len(cad[1])
				switch {
				case !vale:
				case enLista:
					if v := lo + k; v >= lo && v <= hi {
						poner(cad[0], v, r)
					}
					k++
				case r != 0 && entero(cad[0], lo):
					for v := lo; v >= lo && v <= hi && quedan > 0; v++ {
						quedan--
						poner(cad[0], v, r+rune(v-lo))
					}
				}
				if enLista {
					cad = cad[:2]
				} else {
					cad = cad[:0]
				}
			}
		case ch == '[':
			enLista, k = true, 0
			i++
		case ch == ']':
			enLista, cad = false, cad[:0]
			i++
		case pdf.EsRegular(ch):
			j := i
			for j < len(b) && pdf.EsRegular(b[j]) {
				j++
			}
			switch string(b[i:j]) {
			case "beginbfchar":
				seccion = "char"
			case "beginbfrange":
				seccion = "rango"
			case "endbfchar", "endbfrange":
				seccion = ""
			}
			cad, enLista = cad[:0], false
			i = j
		default:
			i++
		}
	}
	return t
}

// primeraRuna: el primer carácter de una cadena UTF-16BE (o de un solo byte).
func primeraRuna(s string) rune {
	switch {
	case len(s) == 1:
		return rune(s[0])
	case len(s) >= 4:
		if r := utf16.DecodeRune(rune(numeroHex(s[:2])), rune(numeroHex(s[2:4]))); r != 0xFFFD {
			return r
		}
	case len(s) < 2:
		return 0
	}
	return rune(numeroHex(s[:2]))
}
