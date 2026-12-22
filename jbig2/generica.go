package jbig2

import (
	"gopdf/mq"
	"gopdf/pdf"
	"math/bits"
)

// at es un píxel adaptable: su posición respecto al que se decodifica.
type at struct{ x, y int }

// plantilla describe una de las cuatro formas de contexto (6.2.5.3). El contexto lleva, del bit bajo al alto, los
// píxeles ya decodificados de la fila, los de la anterior y los de la de antes, cada grupo de derecha a izquierda; así,
// para pasar al píxel siguiente basta desplazarlo y meter uno por grupo.
type plantilla struct {
	bits       int
	n1, p1     uint // píxeles que se ven a la derecha en la fila anterior (contando el de encima) y bit del último
	n2, p2     uint // lo mismo, dos filas más arriba
	queda      uint32
	tipica     uint32 // contexto del bit de fila repetida
	ats        []at
	bitAT      []uint
	usaSegunda bool
}

var plantillas = [4]plantilla{
	{16, 4, 4, 3, 11, 0xF7EE, 0x9B25, []at{{3, -1}, {-3, -1}, {2, -2}, {-2, -2}}, []uint{4, 10, 11, 15}, true},
	{13, 4, 3, 3, 9, 0x1DF6, 0x0795, []at{{3, -1}}, []uint{3}, true},
	{10, 3, 2, 2, 7, 0x37A, 0x00E5, []at{{2, -1}}, []uint{2}, true},
	{10, 3, 4, 2, 0, 0x3EE, 0x0195, []at{{2, -1}}, []uint{4}, false},
}

// generica decodifica una región genérica (6.2). saltar, si no es nil, marca los píxeles que no van codificados.
func (t *arit) generica(w, h, tipo int, tpgd bool, ats []at, cx []uint8, saltar *mapa) *mapa {
	pl := &plantillas[tipo]
	m := nuevoMapa(w, h)
	if w == 0 {
		return m
	}
	// Los adaptables que no están en su sitio de siempre se leen aparte.
	type suelto struct {
		at
		bit uint
	}
	var sueltos []suelto
	quita := uint32(0)
	for i, a := range ats {
		if a != pl.ats[i] {
			sueltos = append(sueltos, suelto{a, pl.bitAT[i]})
			quita |= 1 << pl.bitAT[i]
		}
	}
	cx = cx[:1<<16]
	repetida := uint32(0)
	a, c := t.a, t.c
	n1, p1, n2, p2, queda := pl.n1, pl.p1, pl.n2, pl.p2, pl.queda
	for y := range h {
		if t.mq.Agotado() {
			break // fichero cortado o roto: se queda lo que haya
		}
		o := m.fila(y)
		if tpgd {
			var d uint32
			d, a, c = t.mq.Bit(&cx[pl.tipica], a, c)
			if repetida ^= d; repetida != 0 {
				if y > 0 {
					copy(o, m.fila(y-1))
				}
				continue
			}
		}
		f1, f2 := m.filaO(y-1), m.filaO(y-2)
		if !pl.usaSegunda {
			f2 = nil
		}
		ctx := uint32(trozo(f1, 0)>>(64-n1))<<p1 | uint32(trozo(f2, 0)>>(64-n2))<<p2
		if quita != 0 || saltar != nil {
			for x := range w {
				k := ctx &^ quita
				for _, s := range sueltos {
					k |= m.punto(x+s.x, y+s.y) << s.bit
				}
				var d uint32
				if saltar == nil || saltar.punto(x, y) == 0 {
					d, a, c = t.mq.Bit(&cx[k&0xFFFF], a, c)
				}
				o[x>>6] |= uint64(d) << (63 - uint(x)&63)
				ctx = ctx<<1&queda | d
				if x+int(n1) < w && f1 != nil {
					ctx |= m.punto(x+int(n1), y-1) << p1
				}
				if x+int(n2) < w && f2 != nil {
					ctx |= m.punto(x+int(n2), y-2) << p2
				}
			}
			continue
		}
		for k := range o {
			s1, s2 := trozo(f1, 64*k+int(n1)), trozo(f2, 64*k+int(n2))
			n := min(64, w-64*k)
			v := uint64(0)
			for i := 0; i < n; i++ {
				q := &cx[ctx&0xFFFF]
				e := &mq.Tabla[*q&127]
				d := uint32(*q & 1)
				if ctx|d == 0 && e.Qe < 0x300 {
					// En medio del blanco: los píxeles que seguirán viendo todo blanco y que no llegan a cambiar el
					// estado del decodificador se dan de una vez.
					if r := min(bits.LeadingZeros64(s1|s2), n-i); r >= 8 {
						r = min(r, int((a-0x8000)/e.Qe), int(uint32(c>>48)/e.Qe))
						a -= uint32(r) * e.Qe
						c -= uint64(r) * e.Q48
						v <<= uint(r) & 127
						s1 <<= uint(r) & 127
						s2 <<= uint(r) & 127
						if i += r; i == n {
							break
						}
					}
				}
				a -= e.Qe
				if c < e.Q48 {
					d, a, c = t.mq.Menos(e, q, a, c)
				} else if c -= e.Q48; a&0x8000 == 0 {
					d, a, c = t.mq.Mas(e, q, a, c)
				}
				v = v<<1 | uint64(d)
				ctx = ctx<<1&queda | d | uint32(s1>>63)<<(p1&31) | uint32(s2>>63)<<(p2&31)
				s1 <<= 1
				s2 <<= 1
			}
			o[k] = v << (64 - uint(n))
		}
	}
	t.a, t.c = a, c
	return m
}

// mmr decodifica un mapa en T.6 y dice cuántos octetos ocupa.
func mmr(d []byte, w, h int) (*mapa, int) {
	m := nuevoMapa(w, h)
	if w == 0 || h == 0 {
		return m, 0
	}
	n := pdf.MMR(d, w, h, m.ponerOctetos)
	return m, n
}

// refinar decodifica un mapa a partir de otro parecido, ref, desplazado (dx, dy) (6.3).
func (t *arit) refinar(w, h, tipo int, ref *mapa, dx, dy int, tpgr bool, ats []at, cx []uint8) *mapa {
	m := nuevoMapa(w, h)
	if w == 0 {
		return m
	}
	// El contexto, como en las genéricas: el píxel anterior, tres de la fila de encima y las ventanas de la referencia,
	// de abajo arriba.
	queda, tipica := uint32(0x1B6C), uint32(0x100)
	if tipo == 1 {
		queda, tipica = 0x1AC, 0x080
	}
	quita := uint32(0)
	if tipo == 0 {
		if ats[0] != (at{-1, -1}) {
			quita |= 1 << 3
		}
		if ats[1] != (at{-1, -1}) {
			quita |= 1 << 12
		}
	}
	repetida := uint32(0)
	cx = cx[:1<<13]
	for y := range h {
		if t.mq.Agotado() {
			break
		}
		if tpgr {
			repetida ^= t.bit(&cx[tipica])
		}
		o, f := m.fila(y), m.filaO(y-1)
		r0, r1, r2 := ref.filaO(y-dy-1), ref.filaO(y-dy), ref.filaO(y-dy+1)
		ctx := uint32(trozo(f, 0)>>62) << 1
		if tipo == 0 {
			ctx |= uint32(trozo(r2, -1-dx)>>61)<<4 | uint32(trozo(r1, -1-dx)>>61)<<7 | uint32(trozo(r0, -1-dx)>>61)<<10
		} else {
			ctx |= uint32(trozo(r2, -dx)>>62)<<4 | uint32(trozo(r1, -1-dx)>>61)<<6 | uint32(trozo(r0, -dx)>>63)<<9
		}
		for k := range o {
			b := 64 * k
			s := trozo(f, b+2)
			s2, s1, s0 := trozo(r2, b-dx+2), trozo(r1, b-dx+2), trozo(r0, b-dx+2)
			if tipo == 1 {
				s0 = trozo(r0, b-dx+1)
			}
			for x := b; x < min(b+64, w); x++ {
				var d uint32
				igual := false
				if repetida != 0 {
					// Si la referencia es lisa alrededor, el píxel es como ella y no va codificado.
					u := trozo(r0, x-dx-1)>>61 | trozo(r1, x-dx-1)>>61<<3 | trozo(r2, x-dx-1)>>61<<6
					igual, d = u == 0 || u == 511, uint32(u&1)
				}
				if !igual {
					q := ctx
					if quita != 0 {
						q &^= quita
						if quita&(1<<3) != 0 {
							q |= m.punto(x+ats[0].x, y+ats[0].y) << 3
						}
						if quita&(1<<12) != 0 {
							q |= ref.punto(x-dx+ats[1].x, y-dy+ats[1].y) << 12
						}
					}
					d = t.bit(&cx[q&0x1FFF])
				}
				o[k] |= uint64(d) << (63 - uint(x)&63)
				ctx = ctx<<1&queda | d | uint32(s>>63)<<1 | uint32(s2>>63)<<4
				if tipo == 0 {
					ctx |= uint32(s1>>63)<<7 | uint32(s0>>63)<<10
				} else {
					ctx |= uint32(s1>>63)<<6 | uint32(s0>>63)<<9
				}
				s, s0, s1, s2 = s<<1, s0<<1, s1<<1, s2<<1
			}
		}
	}
	return m
}
