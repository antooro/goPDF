package render

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
)

// Lector de fuentes Type 1 (Adobe Type 1 Font Format): el programa de FontFile, en claro hasta "eexec" y
// cifrado después (en binario o en hexadecimal), con las Subrs y los CharStrings cifrados otra vez.

var errT1 = errors.New("type1: programa no válido")

// descifrarT1 deshace el cifrado de eexec (r = 55665) o de los charstrings (r = 4330).
func descifrarT1(b []byte, r uint16) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = c ^ byte(r>>8)
		r = (uint16(c)+r)*52845 + 22719
	}
	return out
}

func esHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func valorHex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// segmentosPFB junta los segmentos de un PFB (0x80 tipo longitud datos...).
func segmentosPFB(b []byte) []byte {
	var out []byte
	for i := 0; i+6 <= len(b) && b[i] == 0x80; {
		if b[i+1] == 3 {
			break
		}
		n := int(b[i+2]) | int(b[i+3])<<8 | int(b[i+4])<<16 | int(b[i+5])<<24
		i += 6
		if n < 0 || i+n > len(b) {
			n = len(b) - i
		}
		out = append(out, b[i:i+n]...)
		i += n
	}
	return out
}

// lexT1 recorre fichas PostScript sencillas (sin interpretar nada).
type lexT1 struct {
	b []byte
	i int
}

func blancoT1(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func delimT1(c byte) bool {
	return c == '/' || c == '[' || c == ']' || c == '{' || c == '}' || c == '(' || c == ')' || c == '<' || c == '>' || c == '%'
}

// ficha devuelve la siguiente ficha ("" al final). Los nombres llevan su '/'.
func (l *lexT1) ficha() string {
	for l.i < len(l.b) {
		c := l.b[l.i]
		if blancoT1(c) {
			l.i++
			continue
		}
		if c == '%' {
			for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
				l.i++
			}
			continue
		}
		break
	}
	if l.i >= len(l.b) {
		return ""
	}
	ini := l.i
	c := l.b[l.i]
	if c == '/' {
		l.i++
	} else if delimT1(c) {
		l.i++
		return string(l.b[ini:l.i])
	}
	for l.i < len(l.b) && !blancoT1(l.b[l.i]) && !delimT1(l.b[l.i]) {
		l.i++
	}
	return string(l.b[ini:l.i])
}

// binario lee n bytes tras el RD y su espacio.
func (l *lexT1) binario(n int) []byte {
	l.i++ // un solo espacio tras RD
	if n < 0 || l.i+n > len(l.b) {
		l.i = len(l.b)
		return nil
	}
	d := l.b[l.i : l.i+n]
	l.i += n
	return d
}

// enteroPS lee un entero de PostScript, que puede ir en otra base (8#101).
func enteroPS(s string) (int, error) {
	if b, r, ok := strings.Cut(s, "#"); ok {
		if base, err := strconv.Atoi(b); err == nil && base >= 2 && base <= 36 {
			v, err := strconv.ParseInt(r, base, 32)
			return int(v), err
		}
	}
	return strconv.Atoi(s)
}

// descifrarEexec descifra lo que va tras eexec, en binario o en hexadecimal.
func descifrarEexec(cif []byte) []byte {
	for len(cif) > 0 && blancoT1(cif[0]) {
		cif = cif[1:]
	}
	if len(cif) >= 4 && esHex(cif[0]) && esHex(cif[1]) && esHex(cif[2]) && esHex(cif[3]) {
		h := make([]byte, 0, len(cif)/2)
		alto, hay := byte(0), false
		for _, c := range cif {
			if !esHex(c) {
				if blancoT1(c) {
					continue
				}
				break
			}
			if hay {
				h = append(h, alto<<4|valorHex(c))
			} else {
				alto = valorHex(c)
			}
			hay = !hay
		}
		cif = h
	}
	if len(cif) < 4 {
		return nil
	}
	return descifrarT1(cif, 55665)[4:]
}

func leerType1(b []byte) (*programaFuente, error) {
	if len(b) > 0 && b[0] == 0x80 {
		b = segmentosPFB(b)
	}
	claro, dec := b, b // sin eexec: todo a la vista
	if k := bytes.Index(b, []byte("eexec")); k >= 0 {
		claro, dec = b[:k], descifrarEexec(b[k+5:])
	}
	p := &programaFuente{tipo1: true, lenIV: 4, nombres: map[string]int{}, matriz: Matriz{0.001, 0, 0, 0.001, 0, 0}}

	// Parte en claro: FontMatrix y Encoding.
	l := &lexT1{b: claro}
	for f := l.ficha(); f != ""; f = l.ficha() {
		switch f {
		case "/FontMatrix":
			var v []float64
			for g := l.ficha(); g != "" && g != "]" && g != "}" && len(v) < 6; g = l.ficha() {
				if x, err := strconv.ParseFloat(g, 64); err == nil {
					v = append(v, x)
				}
			}
			if len(v) == 6 {
				p.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
			}
		case "/WeightVector":
			if l.ficha() == "[" {
				for len(p.pesos) < 16 {
					x, err := strconv.ParseFloat(l.ficha(), 64)
					if err != nil {
						break
					}
					p.pesos = append(p.pesos, x)
				}
			}
		case "/Encoding":
			g := l.ficha()
			if g == "StandardEncoding" {
				for c := 0; c < 256; c++ {
					p.codif[c] = nombreEstandar(c)
				}
				continue
			}
			if g == "[" { // con los nombres a la vista
				for c := 0; c < 256; c++ {
					if g = l.ficha(); len(g) < 2 || g[0] != '/' {
						break
					}
					p.codif[c] = g[1:]
				}
				continue
			}
			// dup código /nombre put ... hasta def
			for g != "" && g != "def" {
				if g == "dup" {
					cs := l.ficha()
					n := l.ficha()
					if c, err := enteroPS(cs); err == nil && c >= 0 && c < 256 && len(n) > 1 && n[0] == '/' {
						p.codif[c] = n[1:]
					}
				}
				g = l.ficha()
			}
		}
	}

	// Parte cifrada: lenIV, Subrs y CharStrings.
	l = &lexT1{b: dec}
	var cs [][]byte
	descifrarCS := func(d []byte) []byte {
		if p.lenIV < 0 {
			return d
		}
		if len(d) < p.lenIV {
			return nil
		}
		return descifrarT1(d, 4330)[p.lenIV:]
	}
	for f := l.ficha(); f != ""; f = l.ficha() {
		switch f {
		case "/lenIV":
			if v, err := strconv.Atoi(l.ficha()); err == nil && v >= -1 && v < 256 {
				p.lenIV = v
			}
		case "/Subrs":
			n, err := strconv.Atoi(l.ficha())
			if err != nil || n < 0 {
				continue
			}
			// Hay fuentes con dos juegos (según la resolución): vale el primero.
			repetida := p.subrs != nil
			if !repetida {
				p.subrs = make([][]byte, min(n, 1<<16))
			}
			// dup i n RD <bytes> NP ...
			for {
				ant := l.i
				g := l.ficha()
				if g == "array" || g == "NP" || g == "|" || g == "noaccess" || g == "put" || g == "readonly" {
					continue
				}
				if g != "dup" {
					l.i = ant
					break
				}
				i, e1 := strconv.Atoi(l.ficha())
				m, e2 := strconv.Atoi(l.ficha())
				l.ficha() // RD o -|
				d := l.binario(m)
				if !repetida && e1 == nil && e2 == nil && i >= 0 && i < len(p.subrs) {
					p.subrs[i] = descifrarCS(d)
				}
			}
		case "/CharStrings":
			// n dict dup begin /nombre n RD <bytes> ND ... end
			for {
				g := l.ficha()
				if g == "" || g == "end" {
					break
				}
				if len(g) < 2 || g[0] != '/' {
					continue
				}
				m, err := strconv.Atoi(l.ficha())
				if err != nil {
					continue
				}
				l.ficha() // RD o -|
				d := l.binario(m)
				if _, ya := p.nombres[g[1:]]; !ya && len(cs) < 1<<16 {
					p.nombres[g[1:]] = len(cs)
					cs = append(cs, descifrarCS(d))
				}
			}
		}
	}
	if len(cs) == 0 {
		return nil, errT1
	}
	// .notdef en el glifo 0, como en CFF.
	if g, ok := p.nombres[".notdef"]; ok && g != 0 {
		otro := cs[0]
		for n, v := range p.nombres {
			if v == 0 {
				p.nombres[n] = g
			}
		}
		cs[0], cs[g] = cs[g], otro
		p.nombres[".notdef"] = 0
	} else if !ok {
		for n, v := range p.nombres {
			p.nombres[n] = v + 1
		}
		cs = append([][]byte{nil}, cs...)
		p.nombres[".notdef"] = 0
	}
	p.cs = cs
	return p, nil
}
