package jbig2

import "math"

// lector lee bits seguidos, el de más peso primero.
type lector struct {
	d []byte
	p int // en bits
}

func (l *lector) bit() uint32 {
	k := l.p >> 3
	if k >= len(l.d) {
		panic(errFin)
	}
	v := l.d[k] >> (7 - uint(l.p)&7) & 1
	l.p++
	return uint32(v)
}

func (l *lector) bits(n int) (v uint32) {
	for range n {
		v = v<<1 | l.bit()
	}
	return v
}

func (l *lector) alinear() { l.p = (l.p + 7) &^ 7 }

// tomar da los n octetos siguientes, ya alineado.
func (l *lector) tomar(n int) []byte {
	l.alinear()
	k := l.p >> 3
	if n < 0 || n > len(l.d)-k {
		panic(errFin)
	}
	l.p += 8 * n
	return l.d[k : k+n]
}

func (l *lector) resto() []byte {
	l.alinear()
	return l.d[min(l.p>>3, len(l.d)):]
}

func (l *lector) u8() int  { return int(l.tomar(1)[0]) }
func (l *lector) s8() int  { return int(int8(l.tomar(1)[0])) }
func (l *lector) u16() int { b := l.tomar(2); return int(b[0])<<8 | int(b[1]) }
func (l *lector) u32() int {
	b := l.tomar(4)
	return int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
}
func (l *lector) s32() int { return int(int32(l.u32())) }

// linea de una tabla de Huffman (anexo B): el prefijo de largo bits y rango bits más sumados a base.
type linea struct {
	largo, rango, base int
	clase              uint8
}

const (
	normal uint8 = iota
	inferior
	fuera
)

type tabla struct {
	ls      []linea // las que tienen código, ordenadas por él
	primero [33]uint32
	ini     [34]int
	mayor   int
}

func nuevaTabla(ls []linea) *tabla {
	t := &tabla{}
	var n [33]int
	for _, l := range ls {
		if l.largo < 0 || l.largo > 32 || l.rango > 32 {
			panic(errMal)
		}
		if l.largo > 0 {
			n[l.largo]++
			t.mayor = max(t.mayor, l.largo)
		}
	}
	cod := uint32(0)
	for k := 1; k <= 32; k++ {
		cod = (cod + uint32(n[k-1])) << 1
		t.primero[k] = cod
		t.ini[k+1] = t.ini[k] + n[k]
	}
	t.ls = make([]linea, t.ini[33])
	sig := t.ini
	for _, l := range ls {
		if l.largo > 0 {
			t.ls[sig[l.largo]] = l
			sig[l.largo]++
		}
	}
	return t
}

func (t *tabla) leer(l *lector) (v int, ok bool) {
	cod := uint32(0)
	for k := 1; k <= t.mayor; k++ {
		cod = cod<<1 | l.bit()
		if i := cod - t.primero[k]; cod >= t.primero[k] && int(i) < t.ini[k+1]-t.ini[k] {
			e := &t.ls[t.ini[k]+int(i)]
			switch e.clase {
			case fuera:
				return 0, false
			case inferior:
				return e.base - int(l.bits(e.rango)), true
			}
			return e.base + int(l.bits(e.rango)), true
		}
	}
	panic(errMal)
}

// valor lee un número de una tabla que no debe dar «fuera de banda».
func (t *tabla) valor(l *lector) int {
	v, ok := t.leer(l)
	if !ok {
		panic(errMal)
	}
	return v
}

// normas son las tablas B.1 a B.15.
var normas = func() (t [16]*tabla) {
	const inf = math.MinInt
	const sup = math.MaxInt
	// Con rango inf y sup, las líneas de abajo y de arriba; con largo negativo, la de fuera de banda.
	for i, f := range [15][][3]int{
		{{1, 4, 0}, {2, 8, 16}, {3, 16, 272}, {3, sup, 65808}},
		{{1, 0, 0}, {2, 0, 1}, {3, 0, 2}, {4, 3, 3}, {5, 6, 11}, {6, sup, 75}, {-6, 0, 0}},
		{{8, 8, -256}, {1, 0, 0}, {2, 0, 1}, {3, 0, 2}, {4, 3, 3}, {5, 6, 11}, {8, inf, -257}, {7, sup, 75}, {-6, 0, 0}},
		{{1, 0, 1}, {2, 0, 2}, {3, 0, 3}, {4, 3, 4}, {5, 6, 12}, {5, sup, 76}},
		{{7, 8, -255}, {1, 0, 1}, {2, 0, 2}, {3, 0, 3}, {4, 3, 4}, {5, 6, 12}, {7, inf, -256}, {6, sup, 76}},
		{{5, 10, -2048}, {4, 9, -1024}, {4, 8, -512}, {4, 7, -256}, {5, 6, -128}, {5, 5, -64}, {4, 5, -32}, {2, 7, 0},
			{3, 7, 128}, {3, 8, 256}, {4, 9, 512}, {4, 10, 1024}, {6, inf, -2049}, {6, sup, 2048}},
		{{4, 9, -1024}, {3, 8, -512}, {4, 7, -256}, {5, 6, -128}, {5, 5, -64}, {4, 5, -32}, {4, 5, 0}, {5, 5, 32},
			{5, 6, 64}, {4, 7, 128}, {3, 8, 256}, {3, 9, 512}, {3, 10, 1024}, {5, inf, -1025}, {5, sup, 2048}},
		{{8, 3, -15}, {9, 1, -7}, {8, 1, -5}, {9, 0, -3}, {7, 0, -2}, {4, 0, -1}, {2, 1, 0}, {5, 0, 2}, {6, 0, 3},
			{3, 4, 4}, {6, 1, 20}, {4, 4, 22}, {4, 5, 38}, {5, 6, 70}, {5, 7, 134}, {6, 7, 262}, {7, 8, 390}, {6, 10, 646},
			{9, inf, -16}, {9, sup, 1670}, {-2, 0, 0}},
		{{8, 4, -31}, {9, 2, -15}, {8, 2, -11}, {9, 1, -7}, {7, 1, -5}, {4, 1, -3}, {3, 1, -1}, {3, 1, 1}, {5, 1, 3},
			{6, 1, 5}, {3, 5, 7}, {6, 2, 39}, {4, 5, 43}, {4, 6, 75}, {5, 7, 139}, {5, 8, 267}, {6, 8, 523}, {7, 9, 779},
			{6, 11, 1291}, {9, inf, -32}, {9, sup, 3339}, {-2, 0, 0}},
		{{7, 4, -21}, {8, 0, -5}, {7, 0, -4}, {5, 0, -3}, {2, 2, -2}, {5, 0, 2}, {6, 0, 3}, {7, 0, 4}, {8, 0, 5},
			{2, 6, 6}, {5, 5, 70}, {6, 5, 102}, {6, 6, 134}, {6, 7, 198}, {6, 8, 326}, {6, 9, 582}, {6, 10, 1094},
			{7, 11, 2118}, {8, inf, -22}, {8, sup, 4166}, {-2, 0, 0}},
		{{1, 0, 1}, {2, 1, 2}, {4, 0, 4}, {4, 1, 5}, {5, 1, 7}, {5, 2, 9}, {6, 2, 13}, {7, 2, 17}, {7, 3, 21},
			{7, 4, 29}, {7, 5, 45}, {7, 6, 77}, {7, sup, 141}},
		{{1, 0, 1}, {2, 0, 2}, {3, 1, 3}, {5, 0, 5}, {5, 1, 6}, {6, 1, 8}, {7, 0, 10}, {7, 1, 11}, {7, 2, 13},
			{7, 3, 17}, {7, 4, 25}, {8, 5, 41}, {8, sup, 73}},
		{{1, 0, 1}, {3, 0, 2}, {4, 0, 3}, {5, 0, 4}, {4, 1, 5}, {3, 3, 7}, {6, 1, 15}, {6, 2, 17}, {6, 3, 21},
			{6, 4, 29}, {6, 5, 45}, {7, 6, 77}, {7, sup, 141}},
		{{3, 0, -2}, {3, 0, -1}, {1, 0, 0}, {3, 0, 1}, {3, 0, 2}},
		{{7, 4, -24}, {6, 2, -8}, {5, 1, -4}, {4, 0, -2}, {3, 0, -1}, {1, 0, 0}, {3, 0, 1}, {4, 0, 2}, {5, 1, 3},
			{6, 2, 5}, {7, 4, 9}, {7, inf, -25}, {7, sup, 25}},
	} {
		var ls []linea
		for _, e := range f {
			l := linea{largo: e[0], rango: e[1], base: e[2]}
			switch {
			case e[0] < 0:
				l = linea{largo: -e[0], clase: fuera}
			case e[1] == inf:
				l.rango, l.clase = 32, inferior
			case e[1] == sup:
				l.rango = 32
			}
			ls = append(ls, l)
		}
		t[i+1] = nuevaTabla(ls)
	}
	return
}()

// leerTabla lee una tabla propia (segmento 53, B.2).
func leerTabla(l *lector) *tabla {
	f := l.u8()
	bajo, alto := l.s32(), l.s32()
	np, nr := f>>1&7+1, f>>4&7+1
	var ls []linea
	v := bajo
	for v < alto {
		if len(ls) > 1<<16 {
			panic(errMal)
		}
		e := linea{largo: int(l.bits(np)), rango: int(l.bits(nr)), base: v}
		if e.rango > 32 {
			panic(errMal)
		}
		ls = append(ls, e)
		v += 1 << uint(e.rango)
	}
	ls = append(ls, linea{largo: int(l.bits(np)), rango: 32, base: bajo - 1, clase: inferior})
	ls = append(ls, linea{largo: int(l.bits(np)), rango: 32, base: v})
	if f&1 != 0 {
		ls = append(ls, linea{largo: int(l.bits(np)), clase: fuera})
	}
	return nuevaTabla(ls)
}
