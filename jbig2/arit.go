package jbig2

import "gopdf/mq"

// arit es el decodificador aritmético en marcha, con sus registros.
type arit struct {
	mq mq.Lector
	a  uint32
	c  uint64
}

func nuevoArit(d []byte) *arit {
	t := &arit{}
	t.a, t.c = t.mq.Iniciar(append(append(make([]byte, 0, len(d)+2), d...), 0xFF, 0xFF))
	return t
}

func (t *arit) bit(cx *uint8) (d uint32) {
	d, t.a, t.c = t.mq.Bit(cx, t.a, t.c)
	return d
}

// ctxEntero son los contextos de una de las clases de enteros (anexo A).
type ctxEntero [512]uint8

// entero decodifica un número; ok es falso si es el valor «fuera de banda».
func (t *arit) entero(cx *ctxEntero) (v int, ok bool) {
	prev := uint32(1)
	bit := func() uint32 {
		d := t.bit(&cx[prev&511])
		if prev < 256 {
			prev = prev<<1 | d
		} else {
			prev = (prev<<1|d)&511 | 256
		}
		return d
	}
	s := bit()
	n, base := 2, 0
	for _, e := range [5][2]int{{4, 4}, {6, 20}, {8, 84}, {12, 340}, {32, 4436}} {
		if bit() == 0 {
			break
		}
		n, base = e[0], e[1]
	}
	for range n {
		v = v<<1 | int(bit())
	}
	v += base
	if s == 0 {
		return v, true
	}
	return -v, v != 0
}

// identidad decodifica un número de símbolo de n bits.
func (t *arit) identidad(cx []uint8, n int) int {
	prev := 1
	for range n {
		prev = prev<<1 | int(t.bit(&cx[prev]))
	}
	return prev - 1<<uint(n)
}
