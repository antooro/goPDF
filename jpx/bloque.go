package jpx

import "gopdf/mq"

// Decodificación de un bloque de código (ISO 15444-1, anexo D): tres pasos por plano de bits.

// El estado se guarda por columnas de cuatro filas («franjas», el orden en que se recorre el bloque), una palabra cada
// una. Los 18 bits de abajo dicen qué muestras son ya significativas en la columna y las que la rodean, seis filas de
// tres (izquierda, centro, derecha) empezando por la de encima; desplazando 3·fila, los nueve primeros son siempre la
// muestra y sus vecinas. Así una columna sin nada que hacer se salta de una vez.
const (
	muestra   = 1 << 4  // la propia muestra, tras desplazar
	vecinas   = 0x1EF   // las ocho de alrededor
	fNeg      = 1 << 19 // es negativa
	fRef      = 1 << 20 // ya refinada alguna vez
	fVis      = 1 << 21 // vista en el primer paso de este plano
	negArriba = 1 << 18 // signo de la muestra de encima de la columna
	negDebajo = 1 << 31 // y de la de debajo

	columna = muestra | muestra<<3 | muestra<<6 | muestra<<9
	vistas4 = fVis | fVis<<3 | fVis<<6 | fVis<<9
)

const (
	ctxSigno = 9
	ctxRef   = 14
	ctxRacha = 17
	ctxUni   = 18
)

// Estilos de bloque (tabla A.19).
const (
	estPerezoso = 1 << iota
	estReinicia
	estTermina
	estCausal
	estPredecible
	estSimbolos
)

const (
	bandaLL = iota
	bandaHL
	bandaLH
	bandaHH
)

var tablaZC = func() (t [4][512]uint8) {
	for f := 0; f < 512; f++ {
		h, v := f>>3&1+f>>5&1, f>>1&1+f>>7&1
		d := f&1 + f>>2&1 + f>>6&1 + f>>8&1
		lados := func(h, v int) uint8 {
			switch {
			case h == 2:
				return 8
			case h == 1 && v >= 1:
				return 7
			case h == 1 && d >= 1:
				return 6
			case h == 1:
				return 5
			case v == 2:
				return 4
			case v == 1:
				return 3
			}
			return uint8(min(d, 2))
		}
		t[bandaLL][f], t[bandaLH][f], t[bandaHL][f] = lados(h, v), lados(h, v), lados(v, h)
		hv := h + v
		switch {
		case d >= 3:
			t[bandaHH][f] = 8
		case d == 2:
			t[bandaHH][f] = uint8(6 + min(hv, 1))
		case d == 1:
			t[bandaHH][f] = uint8(3 + min(hv, 2))
		default:
			t[bandaHH][f] = uint8(min(hv, 2))
		}
	}
	return
}()

// tablaSC: contexto del signo y, en el bit 7, si hay que invertirlo. El índice lleva qué vecinas de los lados son
// significativas (arriba, izquierda, derecha, abajo) y, en los cuatro bits de encima, si son negativas.
var tablaSC = func() (t [256]uint8) {
	for f := range t {
		una := func(k int) int {
			return (f >> k & 1) * (1 - 2*(f>>(k+4)&1))
		}
		v, h := max(-1, min(1, una(0)+una(3))), max(-1, min(1, una(1)+una(2)))
		inv := uint8(0)
		if h < 0 || h == 0 && v < 0 {
			h, v, inv = -h, -v, 0x80
		}
		t[f] = uint8(ctxSigno+3*h+v) | inv
	}
	return
}()

// descodificador guarda lo que se reutiliza de un bloque a otro.
type descodificador struct {
	w, h  int
	paso  int // de franja a franja en f
	v     []int32
	f     []uint32
	cx    [32]uint8
	mq    mq.Lector
	a     uint32 // del mq, entre paso y paso
	c     uint64
	cru   crudo
	datos []byte
	zc    *[512]uint8
	causa bool
}

func (t *descodificador) contextos() {
	t.cx = [32]uint8{}
	t.cx[0] = 4 << 1
	t.cx[ctxRacha] = 3 << 1
	t.cx[ctxUni] = 46 << 1
}

// bloque decodifica b y deja en t.v los valores por dos (con el medio de reconstrucción en el bit bajo).
func (t *descodificador) bloque(b *bloque, banda, planos, estilo int) {
	w, h := int(b.x1-b.x0), int(b.y1-b.y0)
	t.w, t.h, t.paso = w, h, w+2
	t.v = limpio(t.v, w*h)
	t.f = limpio(t.f, (w+2)*((h+3)/4+2))
	t.zc = &tablaZC[banda]
	t.causa = estilo&estCausal != 0
	t.contextos()
	bp := planos - int(b.ceros) - 1
	tipo := 2
	pasada := 0
	off, trozo := 0, 0
	for k := range b.segs {
		s := &b.segs[k]
		// Los datos del segmento pueden venir en trozos de varias capas.
		t.datos = t.datos[:0]
		for n := s.n; n > 0 && trozo < len(b.trozos); {
			q := b.trozos[trozo][off:]
			m := min(n, len(q))
			t.datos = append(t.datos, q[:m]...)
			n -= m
			off += m
			if off == len(b.trozos[trozo]) {
				trozo, off = trozo+1, 0
			}
		}
		sinCodificar := estilo&estPerezoso != 0 && pasada >= 10 && tipo < 2
		if sinCodificar {
			t.cru.iniciar(t.datos)
		} else {
			t.datos = append(t.datos, 0xFF, 0xFF)
			t.a, t.c = t.mq.Iniciar(t.datos)
		}
		for range s.pasos {
			if bp < 0 {
				return
			}
			switch {
			case tipo == 0 && sinCodificar:
				t.significarCrudo(uint(bp))
			case tipo == 0:
				t.significar(uint(bp))
			case tipo == 1 && sinCodificar:
				t.refinarCrudo(uint(bp))
			case tipo == 1:
				t.refinar(uint(bp))
			default:
				t.limpiar(uint(bp))
				if estilo&estSimbolos != 0 {
					for range 4 {
						_, t.a, t.c = t.mq.Bit(&t.cx[ctxUni], t.a, t.c)
					}
				}
			}
			if estilo&estReinicia != 0 {
				t.contextos()
			}
			pasada++
			if tipo++; tipo == 3 {
				tipo = 0
				bp--
			}
		}
	}
}

func limpio[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	s = s[:n]
	clear(s)
	return s
}

// marcar apunta que la muestra k de la columna i ya es significativa (neg: 1 si es negativa).
func (t *descodificador) marcar(i int, k uint, neg uint32) {
	f, p := t.f, t.paso
	c := f[i-1 : i+2 : i+2]
	c[0] |= 1 << 5 << (3 * k)
	c[1] |= (muestra | neg*fNeg) << (3 * k)
	c[2] |= 1 << 3 << (3 * k)
	if k == 0 && !t.causa { // en modo causal, la franja de arriba no se entera
		c = f[i-p-1 : i-p+2 : i-p+2]
		c[0] |= 1 << 17
		c[1] |= 1<<16 | neg*negDebajo
		c[2] |= 1 << 15
	}
	if k == 3 {
		c = f[i+p-1 : i+p+2 : i+p+2]
		c[0] |= 1 << 2
		c[1] |= 1<<1 | neg*negArriba
		c[2] |= 1
	}
}

// signos da el índice en tablaSC de la muestra k de la columna i.
func (t *descodificador) signos(i int, k uint) uint32 {
	c := t.f[i-1 : i+2 : i+2]
	f := c[1]
	g := f >> (3 * k)
	arriba := f >> 18 & 1
	if k > 0 {
		arriba = f >> (19 + 3*(k-1)) & 1
	}
	return g>>1&1 | g>>2&2 | g>>3&4 | g>>4&8 | arriba<<4 | c[0]>>(19+3*k)&1<<5 | c[2]>>(19+3*k)&1<<6 | f>>(22+3*k)&1<<7
}

func conSigno(v int32, neg uint32) int32 { return (v ^ -int32(neg)) + int32(neg) }

// nueva decodifica el signo de la muestra k de la columna i, que acaba de hacerse significativa.
func (t *descodificador) nueva(i int, k uint, v *int32, valor int32, a uint32, c uint64) (uint32, uint64) {
	q := tablaSC[t.signos(i, k)&0xFF]
	var s uint32
	s, a, c = t.mq.Bit(&t.cx[q&31], a, c)
	s ^= uint32(q >> 7)
	*v = conSigno(valor, s)
	t.marcar(i, k, s)
	return a, c
}

func (t *descodificador) significar(bp uint) {
	nuevo := int32(3) << bp
	a, c := t.a, t.c
	w, cx, zc := t.w, &t.cx, t.zc
	for y0 := 0; y0 < t.h; y0 += 4 {
		n := uint(min(4, t.h-y0))
		i0 := (y0/4+1)*t.paso + 1
		fs := t.f[i0 : i0+w]
		for x := range fs {
			if fs[x] == 0 {
				continue
			}
			for k := uint(0); k < n; k++ {
				f := fs[x] >> (3 * k & 31)
				if f&vecinas == 0 || f&muestra != 0 {
					continue
				}
				q := &cx[zc[f&511]&31]
				e := &mq.Tabla[*q&127]
				d := uint32(*q & 1)
				a -= e.Qe
				if c < e.Q48 {
					d, a, c = t.mq.Menos(e, q, a, c)
				} else if c -= e.Q48; a&0x8000 == 0 {
					d, a, c = t.mq.Mas(e, q, a, c)
				}
				if d != 0 {
					a, c = t.nueva(i0+x, k, &t.v[(y0+int(k))*w+x], nuevo, a, c)
				}
				fs[x] |= fVis << (3 * k & 31)
			}
		}
	}
	t.a, t.c = a, c
}

func (t *descodificador) significarCrudo(bp uint) {
	nuevo := int32(3) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		n := uint(min(4, t.h-y0))
		i0 := (y0/4+1)*t.paso + 1
		for x := 0; x < t.w; x++ {
			for k := uint(0); k < n; k++ {
				f := t.f[i0+x] >> (3 * k)
				if f&vecinas == 0 || f&muestra != 0 {
					continue
				}
				if t.cru.bit() != 0 {
					s := t.cru.bit()
					t.v[(y0+int(k))*t.w+x] = conSigno(nuevo, s)
					t.marcar(i0+x, k, s)
				}
				t.f[i0+x] |= fVis << (3 * k)
			}
		}
	}
}

// ajustar añade el bit d del plano a un valor que ya tenía el medio de reconstrucción puesto en él: suma medio si el
// bit es 1 y lo resta si es 0, en valor absoluto.
func ajustar(v int32, d uint32, medio int32) int32 {
	m := v>>31 ^ (int32(d) - 1) // 0: suma; -1: resta
	return v + (medio ^ m) - m
}

func (t *descodificador) refinar(bp uint) {
	medio := int32(1) << bp
	a, c := t.a, t.c
	w, cx := t.w, &t.cx
	for y0 := 0; y0 < t.h; y0 += 4 {
		n := uint(min(4, t.h-y0))
		i0 := (y0/4+1)*t.paso + 1
		fs := t.f[i0 : i0+w]
		for x, f0 := range fs {
			if f0&columna == 0 {
				continue
			}
			for k := uint(0); k < n; k++ {
				f := f0 >> (3 * k & 31)
				if f&(muestra|fVis) != muestra {
					continue
				}
				q := &cx[ctxRef]
				if f&fRef != 0 {
					q = &cx[ctxRef+2]
				} else if f&vecinas != 0 {
					q = &cx[ctxRef+1]
				}
				e := &mq.Tabla[*q&127]
				d := uint32(*q & 1)
				a -= e.Qe
				if c < e.Q48 {
					d, a, c = t.mq.Menos(e, q, a, c)
				} else if c -= e.Q48; a&0x8000 == 0 {
					d, a, c = t.mq.Mas(e, q, a, c)
				}
				v := &t.v[(y0+int(k))*w+x]
				*v = ajustar(*v, d, medio)
				f0 |= fRef << (3 * k & 31)
			}
			fs[x] = f0
		}
	}
	t.a, t.c = a, c
}

func (t *descodificador) refinarCrudo(bp uint) {
	medio := int32(1) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		n := uint(min(4, t.h-y0))
		i0 := (y0/4+1)*t.paso + 1
		for x := 0; x < t.w; x++ {
			for k := uint(0); k < n; k++ {
				if t.f[i0+x]>>(3*k)&(muestra|fVis) != muestra {
					continue
				}
				v := &t.v[(y0+int(k))*t.w+x]
				*v = ajustar(*v, t.cru.bit(), medio)
				t.f[i0+x] |= fRef << (3 * k)
			}
		}
	}
}

func (t *descodificador) limpiar(bp uint) {
	nuevo := int32(3) << bp
	a, c := t.a, t.c
	w, cx, zc := t.w, &t.cx, t.zc
	for y0 := 0; y0 < t.h; y0 += 4 {
		n := uint(min(4, t.h-y0))
		i0 := (y0/4+1)*t.paso + 1
		fs := t.f[i0 : i0+w]
		for x := range fs {
			k := uint(0)
			if fs[x] == 0 && n == 4 {
				var d, r, s uint32
				if d, a, c = t.mq.Bit(&cx[ctxRacha], a, c); d == 0 {
					continue
				}
				r, a, c = t.mq.Bit(&cx[ctxUni], a, c)
				s, a, c = t.mq.Bit(&cx[ctxUni], a, c)
				k = uint(r<<1 | s)
				a, c = t.nueva(i0+x, k, &t.v[(y0+int(k))*w+x], nuevo, a, c)
				k++
			}
			for ; k < n; k++ {
				f := fs[x] >> (3 * k & 31)
				if f&(muestra|fVis) != 0 {
					continue
				}
				q := &cx[zc[f&511]&31]
				e := &mq.Tabla[*q&127]
				d := uint32(*q & 1)
				a -= e.Qe
				if c < e.Q48 {
					d, a, c = t.mq.Menos(e, q, a, c)
				} else if c -= e.Q48; a&0x8000 == 0 {
					d, a, c = t.mq.Mas(e, q, a, c)
				}
				if d != 0 {
					a, c = t.nueva(i0+x, k, &t.v[(y0+int(k))*w+x], nuevo, a, c)
				}
			}
			fs[x] &^= vistas4
		}
	}
	t.a, t.c = a, c
}
