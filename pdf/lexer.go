package pdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
)

// Clases de carácter de la especificación (7.2.2).
var (
	esBlanco  [256]bool
	esDelim   [256]bool
	esRegular [256]bool
)

func init() {
	for _, c := range []byte{0, 9, 10, 12, 13, 32} {
		esBlanco[c] = true
	}
	for _, c := range []byte("()<>[]{}/%") {
		esDelim[c] = true
	}
	for c := range esRegular {
		esRegular[c] = !esBlanco[c] && !esDelim[c]
	}
}

// EsBlanco y EsDelim se exportan para el lector de contenidos.
func EsBlanco(c byte) bool  { return esBlanco[c] }
func EsDelim(c byte) bool   { return esDelim[c] }
func EsRegular(c byte) bool { return esRegular[c] }

// SaltarBlancos avanza sobre blancos y comentarios.
func SaltarBlancos(b []byte, i int) int {
	for i < len(b) {
		c := b[i]
		if esBlanco[c] {
			if i++; i&15 == 0 && i+8 <= len(b) { // puede haber millones seguidos
				if w := uint64(c) * 0x0101010101010101; binary.LittleEndian.Uint64(b[i:]) == w {
					for i += 8; i+8 <= len(b) && binary.LittleEndian.Uint64(b[i:]) == w; i += 8 {
					}
				}
			}
		} else if c == '%' {
			for i < len(b) && b[i] != '\n' && b[i] != '\r' {
				i++
			}
		} else {
			break
		}
	}
	return i
}

// LeerNumero lee un número PDF en b[i:]. Devuelve el valor (int o float64) y la posición siguiente.
func LeerNumero(b []byte, i int) (any, int, bool) {
	j := i
	neg := false
	if j < len(b) && (b[j] == '+' || b[j] == '-') {
		neg = b[j] == '-'
		j++
	}
	ent := int64(0)
	dig := 0
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		if dig < 18 {
			ent = ent*10 + int64(b[j]-'0')
		}
		dig++
		j++
	}
	if j < len(b) && b[j] == '.' {
		j++
		fdig := 0
		for j < len(b) && b[j] >= '0' && b[j] <= '9' {
			j++
			fdig++
		}
		if dig+fdig == 0 {
			return nil, i, false
		}
		// Los reales se convierten con strconv para no perder precisión (hay matrices con 17 cifras significativas).
		s := b[i:j]
		if s[0] == '+' {
			s = s[1:]
		}
		if n := len(s); n > 0 && s[n-1] == '.' {
			s = s[:n-1]
		}
		if len(s) == 0 || (len(s) == 1 && s[0] == '-') {
			return 0.0, j, true
		}
		f, err := strconv.ParseFloat(string(s), 64)
		if err != nil {
			f = 0
		}
		return f, j, true
	}
	if dig == 0 {
		return nil, i, false
	}
	if dig >= 18 {
		f, err := strconv.ParseFloat(string(b[i:j]), 64)
		if err != nil {
			f = 0
		}
		return f, j, true
	}
	if neg {
		ent = -ent
	}
	return int(ent), j, true
}

func hexval(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// LeerNombre lee un nombre a partir de la barra.
func LeerNombre(b []byte, i int) (Name, int) {
	i++ // '/'
	j := i
	hayAlmohadilla := false
	for j < len(b) && EsRegular(b[j]) {
		if b[j] == '#' {
			hayAlmohadilla = true
		}
		j++
	}
	if !hayAlmohadilla {
		return Name(b[i:j]), j
	}
	out := make([]byte, 0, j-i)
	for k := i; k < j; k++ {
		if b[k] == '#' && k+2 < j {
			h, l := hexval(b[k+1]), hexval(b[k+2])
			if h >= 0 && l >= 0 {
				out = append(out, byte(h<<4|l))
				k += 2
				continue
			}
		}
		out = append(out, b[k])
	}
	return Name(out), j
}

// LeerLiteral lee una cadena entre paréntesis.
func LeerLiteral(b []byte, i int) (String, int) {
	i++ // '('
	nivel := 1
	j := i
	simple := true
	for j < len(b) {
		c := b[j]
		if c == '\\' {
			simple = false
			j += 2
			continue
		}
		if c == '(' {
			nivel++
		} else if c == ')' {
			nivel--
			if nivel == 0 {
				break
			}
		} else if c == '\r' {
			simple = false
		}
		j++
	}
	if j > len(b) {
		j = len(b)
	}
	if simple {
		return String(b[i:j]), j + 1
	}
	out := make([]byte, 0, j-i)
	for k := i; k < j && k < len(b); k++ {
		c := b[k]
		if c == '\r' {
			out = append(out, '\n')
			if k+1 < j && b[k+1] == '\n' {
				k++
			}
			continue
		}
		if c != '\\' {
			out = append(out, c)
			continue
		}
		k++
		if k >= len(b) {
			break
		}
		c = b[k]
		switch c {
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case '\r':
			if k+1 < len(b) && b[k+1] == '\n' {
				k++
			}
		case '\n':
		default:
			if c >= '0' && c <= '7' {
				v := int(c - '0')
				for n := 0; n < 2 && k+1 < len(b) && b[k+1] >= '0' && b[k+1] <= '7'; n++ {
					k++
					v = v*8 + int(b[k]-'0')
				}
				out = append(out, byte(v))
			} else {
				out = append(out, c)
			}
		}
	}
	return String(out), j + 1
}

// LeerHex lee una cadena hexadecimal <...>.
func LeerHex(b []byte, i int) (String, int) {
	i++
	out := []byte{}
	alto := -1
	for i < len(b) && b[i] != '>' {
		v := hexval(b[i])
		i++
		if v < 0 {
			continue
		}
		if alto < 0 {
			alto = v
		} else {
			out = append(out, byte(alto<<4|v))
			alto = -1
		}
	}
	if alto >= 0 {
		out = append(out, byte(alto<<4))
	}
	return String(out), i + 1
}

var errSintaxis = errors.New("pdf: error de sintaxis")

// Analizador de objetos sobre un trozo de bytes. doc se usa para resolver /Length indirectos de streams.
// Un objeto de unos kilobytes comprimidos puede llevar dentro cientos de millones de diccionarios vacíos. Los objetos de más de
// elemsGrande cosas gastan de un cupo común a todo el documento, maxElems; el que lo pasa no se lee.
const (
	elemsGrande = 1 << 20
	maxElems    = 32 << 20
)

type parser struct {
	b   []byte
	i   int
	doc *Doc
	// sinStms: se está leyendo un object stream; un /Length que esté dentro de otro (o de él mismo) se da por
	// desconocido, y el final se busca. Cargarlo podría acabar esperando a este.
	sinStms bool
	suelto  bool // es de un contenido, no del documento
	elems   int  // los objetos leídos (ver maxElems)
	saltado int  // octetos de stream que se han pasado de largo por su /Length, sin mirarlos
}

// palabra devuelve la palabra clave (o el número) que empieza en p.i sin consumirla.
func (p *parser) palabra() []byte {
	j := p.i
	for j < len(p.b) && EsRegular(p.b[j]) {
		j++
	}
	return p.b[p.i:j]
}

// maxProfObjeto: listas y diccionarios directos unos dentro de otros.
const maxProfObjeto = 1 << 13

// objeto lee un objeto directo. Las referencias "n g R" se reconocen mirando hacia delante.
func (p *parser) objeto(prof int) (any, error) {
	if prof > maxProfObjeto {
		p.i++ // siempre se avanza: un diccionario sigue leyendo tras un error, y no acabaría
		return nil, errSintaxis
	}
	if p.elems++; p.elems%elemsGrande == 0 && p.doc != nil && p.doc.grandes.Add(elemsGrande) > maxElems {
		p.i = len(p.b)
		return nil, errSintaxis
	}
	p.i = SaltarBlancos(p.b, p.i)
	if p.i >= len(p.b) {
		return nil, errSintaxis
	}
	c := p.b[p.i]
	switch c {
	case '/':
		n, j := LeerNombre(p.b, p.i)
		p.i = j
		return n, nil
	case '(':
		s, j := LeerLiteral(p.b, p.i)
		p.i = j
		return s, nil
	case '<':
		if p.i+1 < len(p.b) && p.b[p.i+1] == '<' {
			p.i += 2
			return p.dic(prof)
		}
		s, j := LeerHex(p.b, p.i)
		p.i = j
		return s, nil
	case '[':
		p.i++
		arr := Array{}
		for {
			p.i = SaltarBlancos(p.b, p.i)
			if p.i >= len(p.b) {
				return arr, nil
			}
			if p.b[p.i] == ']' {
				p.i++
				return arr, nil
			}
			if p.suelto && p.espaciado() {
				// Un Tc o un Tw dentro de la lista de un TJ: ni él ni su número son de la lista.
				p.i += 2
				if n := len(arr); n > 0 {
					if _, esNum := Num(arr[n-1]); esNum {
						arr = arr[:n-1]
					}
				}
				continue
			}
			o, err := p.objeto(prof + 1)
			if err != nil {
				return arr, err
			}
			arr = append(arr, o)
		}
	case ']', '>', ')', '{', '}':
		p.i++
		return nil, errSintaxis
	}
	if c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9') {
		v, j, ok := LeerNumero(p.b, p.i)
		if !ok {
			p.i++
			return 0, nil // un signo o un punto sueltos: como los demás lectores, cero
		}
		p.i = j
		// ¿Referencia indirecta?
		if n, esInt := v.(int); esInt && n >= 0 {
			k := SaltarBlancos(p.b, j)
			if k < len(p.b) && p.b[k] >= '0' && p.b[k] <= '9' {
				g, k2, ok2 := LeerNumero(p.b, k)
				if gi, ok3 := g.(int); ok2 && ok3 {
					k3 := SaltarBlancos(p.b, k2)
					if k3 < len(p.b) && p.b[k3] == 'R' && (k3+1 >= len(p.b) || !EsRegular(p.b[k3+1])) {
						p.i = k3 + 1
						return Ref{n, gi}, nil
					}
				}
			}
		}
		return v, nil
	}
	w := p.palabra()
	p.i += len(w)
	switch string(w) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}
	if len(w) == 0 {
		p.i++
	}
	return nil, errSintaxis
}

func (p *parser) dic(prof int) (any, error) {
	d := Dict{}
	for {
		p.i = SaltarBlancos(p.b, p.i)
		if p.i >= len(p.b) {
			return d, nil
		}
		if p.b[p.i] == '>' {
			p.i++
			if p.i < len(p.b) && p.b[p.i] == '>' {
				p.i++
			}
			break
		}
		if p.b[p.i] != '/' {
			// Basura: se salta un token.
			if _, err := p.objeto(prof + 1); err != nil && p.i >= len(p.b) {
				return d, nil
			}
			continue
		}
		k, j := LeerNombre(p.b, p.i)
		p.i = j
		v, err := p.objeto(prof + 1)
		if err != nil {
			// Valor ausente o roto: se ignora la clave.
			continue
		}
		if v != nil {
			d[k] = v
		}
	}
	// ¿Es un stream?
	k := SaltarBlancos(p.b, p.i)
	if k+6 <= len(p.b) && bytes.Equal(p.b[k:k+6], []byte("stream")) {
		k += 6
		e := k // hay quien deja blancos entre la palabra y su fin de línea
		for e < len(p.b) && (p.b[e] == ' ' || p.b[e] == '\t') {
			e++
		}
		if e < len(p.b) && (p.b[e] == '\r' || p.b[e] == '\n') {
			k = e
		}
		if k < len(p.b) && p.b[k] == '\r' {
			k++
		}
		if k < len(p.b) && p.b[k] == '\n' {
			k++
		}
		n := -1
		if p.doc != nil {
			if l, ok := Int(p.doc.longitud(d["Length"], p.sinStms)); ok {
				n = l
			}
		} else if l, ok := d["Length"].(int); ok {
			n = l
		}
		fin := -1
		if n >= 0 && n <= len(p.b)-k {
			// Comprobamos que detrás venga endstream.
			e := SaltarBlancos(p.b, k+n)
			if e+9 <= len(p.b) && bytes.Equal(p.b[e:e+9], []byte("endstream")) {
				fin = k + n
				p.i = e + 9
				p.saltado += n
			} else if bytes.HasPrefix(p.b[e:], []byte("endobj")) { // sin endstream
				fin = k + n
				p.i = e
				p.saltado += n
			}
		}
		if fin < 0 {
			// Si falta el endstream, no se sigue por los objetos de detrás: vale lo primero que haya. Se busca cada vez
			// más lejos, que con miles de streams sin cerrar mirar siempre hasta el final del fichero no se acaba nunca.
			e, o := -1, -1
			for lejos := 1 << 12; e < 0 && o < 0; lejos *= 4 {
				resto := p.b[k:min(len(p.b), k+lejos)]
				if e = bytes.Index(resto, []byte("endstream")); e >= 0 {
					resto = resto[:e]
				}
				if o = bytes.Index(resto, []byte("endobj")); len(p.b)-k <= lejos {
					break
				}
			}
			if o >= 0 {
				fin = k + o
				p.i = fin
				for fin > k && (p.b[fin-1] == '\n' || p.b[fin-1] == '\r') {
					fin--
				}
			} else if e < 0 {
				fin = len(p.b)
				p.i = len(p.b)
			} else {
				fin = k + e
				p.i = k + e + 9
				for fin > k && (p.b[fin-1] == '\n' || p.b[fin-1] == '\r') {
					fin--
				}
			}
		}
		return &Stream{Dict: d, Raw: p.b[k:fin]}, nil
	}
	return d, nil
}

// ObjetoDirecto lee un objeto directo (array, diccionario, número...) en b[i:], sin resolver referencias.
// Sirve para los operandos compuestos de los contenidos.
func ObjetoDirecto(b []byte, i int) (any, int) {
	p := &parser{b: b, i: i, suelto: true}
	o, err := p.objeto(0)
	if err != nil {
		return nil, p.i
	}
	return o, p.i
}

// espaciado: si en p.i hay un operador Tc o Tw.
func (p *parser) espaciado() bool {
	b, i := p.b, p.i
	return i+1 < len(b) && b[i] == 'T' && (b[i+1] == 'c' || b[i+1] == 'w') && (i+2 == len(b) || !EsRegular(b[i+2]))
}

// leerEntero lee un entero sin signo de coma en b[i:], sin reservar memoria. ok=false si no hay uno o si
// sigue un punto (es un real: que lo lea LeerNumero).
func leerEntero(b []byte, i int) (int, int, bool) {
	j := i
	neg := false
	if j < len(b) && (b[j] == '+' || b[j] == '-') {
		neg = b[j] == '-'
		j++
	}
	v, dig := 0, 0
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		v = v*10 + int(b[j]-'0')
		dig++
		j++
	}
	if dig == 0 || dig >= 18 || (j < len(b) && b[j] == '.') {
		return 0, i, false
	}
	if neg {
		v = -v
	}
	return v, j, true
}
