package jpx

// Decodificación de un bloque de código (ISO 15444-1, anexo D): tres pasos por plano de bits.

// Por muestra: qué vecinas son ya significativas, el signo de las cuatro de los lados y su propio estado.
const (
	sNE = 1 << iota
	sSE
	sSW
	sNW
	sN
	sE
	sS
	sW
	negN
	negE
	negS
	negW
	fSig
	fRef      // ya refinada alguna vez
	fVis      // vista en el primer paso de este plano
	vecinas   = 0xFF
	delSurSig = sS | sSE | sSW | negS // lo que no se mira en modo causal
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

var tablaZC = func() (t [4][256]uint8) {
	b := func(f, m int) int {
		if f&m != 0 {
			return 1
		}
		return 0
	}
	for f := 0; f < 256; f++ {
		h, v := b(f, sE)+b(f, sW), b(f, sN)+b(f, sS)
		d := b(f, sNE) + b(f, sSE) + b(f, sSW) + b(f, sNW)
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

// tablaSC, por los bits 4-11 de la muestra: contexto del signo y, en el bit 7, si hay que invertirlo.
var tablaSC = func() (t [256]uint8) {
	for i := range t {
		f := i << 4
		una := func(s, n int) int {
			switch {
			case f&s == 0:
				return 0
			case f&n != 0:
				return -1
			}
			return 1
		}
		h := max(-1, min(1, una(sE, negE)+una(sW, negW)))
		v := max(-1, min(1, una(sN, negN)+una(sS, negS)))
		inv := uint8(0)
		if h < 0 || h == 0 && v < 0 {
			h, v, inv = -h, -v, 0x80
		}
		c := 0
		if h == 1 {
			c = 3 + v
		} else {
			c = v
		}
		t[i] = uint8(ctxSigno+c) | inv
	}
	return
}()

// descodificador guarda lo que se reutiliza de un bloque a otro.
type descodificador struct {
	w, h  int
	paso  int // de fila a fila en f
	v     []int32
	f     []uint16
	cx    [19]uint8
	mq    mq
	cru   crudo
	datos []byte
	zc    *[256]uint8
	causa bool
}

func (t *descodificador) contextos() {
	t.cx = [19]uint8{}
	t.cx[0] = 4 << 1
	t.cx[ctxRacha] = 3 << 1
	t.cx[ctxUni] = 46 << 1
}

// bloque decodifica b y deja en t.v los valores por dos (con el medio de reconstrucción en el bit bajo).
func (t *descodificador) bloque(b *bloque, banda, planos, estilo int) {
	w, h := int(b.x1-b.x0), int(b.y1-b.y0)
	t.w, t.h, t.paso = w, h, w+2
	t.v = limpio(t.v, w*h)
	t.f = limpio(t.f, (w+2)*(h+2))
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
			t.mq.iniciar(t.datos)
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
						t.mq.bit(&t.cx[ctxUni])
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

// marcar avisa a las vecinas de la muestra i de que ya es significativa (neg: 1 si es negativa).
func (t *descodificador) marcar(i int, neg uint32) {
	f, p, n := t.f, t.paso, uint16(neg)
	f[i-p-1] |= sSE
	f[i-p] |= sS | n*negS
	f[i-p+1] |= sSW
	f[i-1] |= sE | n*negE
	f[i] |= fSig
	f[i+1] |= sW | n*negW
	f[i+p-1] |= sNE
	f[i+p] |= sN | n*negN
	f[i+p+1] |= sNW
}

func (t *descodificador) signo(f uint16) uint32 {
	c := tablaSC[f>>4&0xFF]
	return t.mq.bit(&t.cx[c&0x7F]) ^ uint32(c>>7)
}

func conSigno(v int32, neg uint32) int32 { return (v ^ -int32(neg)) + int32(neg) }

func (t *descodificador) significar(bp uint) {
	nuevo := int32(3) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		y1 := min(y0+4, t.h)
		for x := 0; x < t.w; x++ {
			for y := y0; y < y1; y++ {
				i := (y+1)*t.paso + x + 1
				f := t.f[i]
				if t.causa && y == y0+3 {
					f &^= delSurSig
				}
				if f&vecinas == 0 || f&fSig != 0 {
					continue
				}
				if t.mq.bit(&t.cx[t.zc[f&vecinas]]) != 0 {
					s := t.signo(f)
					t.v[y*t.w+x] = conSigno(nuevo, s)
					t.marcar(i, s)
				}
				t.f[i] |= fVis
			}
		}
	}
}

func (t *descodificador) significarCrudo(bp uint) {
	nuevo := int32(3) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		y1 := min(y0+4, t.h)
		for x := 0; x < t.w; x++ {
			for y := y0; y < y1; y++ {
				i := (y+1)*t.paso + x + 1
				f := t.f[i]
				if t.causa && y == y0+3 {
					f &^= delSurSig
				}
				if f&vecinas == 0 || f&fSig != 0 {
					continue
				}
				if t.cru.bit() != 0 {
					s := t.cru.bit()
					t.v[y*t.w+x] = conSigno(nuevo, s)
					t.marcar(i, s)
				}
				t.f[i] |= fVis
			}
		}
	}
}

// ajustar añade el bit d del plano a un valor que ya tenía el medio de reconstrucción puesto en él.
func ajustar(v int32, d uint32, medio int32) int32 {
	if (d != 0) == (v > 0) {
		return v + medio
	}
	return v - medio
}

func (t *descodificador) refinar(bp uint) {
	medio := int32(1) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		y1 := min(y0+4, t.h)
		for x := 0; x < t.w; x++ {
			for y := y0; y < y1; y++ {
				i := (y+1)*t.paso + x + 1
				f := t.f[i]
				if f&(fSig|fVis) != fSig {
					continue
				}
				if t.causa && y == y0+3 {
					f &^= delSurSig
				}
				c := ctxRef
				if f&fRef != 0 {
					c = ctxRef + 2
				} else if f&vecinas != 0 {
					c = ctxRef + 1
				}
				v := &t.v[y*t.w+x]
				*v = ajustar(*v, t.mq.bit(&t.cx[c]), medio)
				t.f[i] |= fRef
			}
		}
	}
}

func (t *descodificador) refinarCrudo(bp uint) {
	medio := int32(1) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		y1 := min(y0+4, t.h)
		for x := 0; x < t.w; x++ {
			for y := y0; y < y1; y++ {
				i := (y+1)*t.paso + x + 1
				if t.f[i]&(fSig|fVis) != fSig {
					continue
				}
				v := &t.v[y*t.w+x]
				*v = ajustar(*v, t.cru.bit(), medio)
				t.f[i] |= fRef
			}
		}
	}
}

func (t *descodificador) limpiar(bp uint) {
	nuevo := int32(3) << bp
	for y0 := 0; y0 < t.h; y0 += 4 {
		y1 := min(y0+4, t.h)
		for x := 0; x < t.w; x++ {
			y := y0
			pendiente := false // la muestra y ya se sabe significativa: falta el signo
			if y1-y0 == 4 {
				i := (y0+1)*t.paso + x + 1
				f3 := t.f[i+3*t.paso]
				if t.causa {
					f3 &^= delSurSig
				}
				if (t.f[i]|t.f[i+t.paso]|t.f[i+2*t.paso]|f3)&(vecinas|fSig|fVis) == 0 {
					if t.mq.bit(&t.cx[ctxRacha]) == 0 {
						continue
					}
					r := t.mq.bit(&t.cx[ctxUni]) << 1
					r |= t.mq.bit(&t.cx[ctxUni])
					y += int(r)
					pendiente = true
				}
			}
			for ; y < y1; y++ {
				i := (y+1)*t.paso + x + 1
				f := t.f[i]
				if t.causa && y == y0+3 {
					f &^= delSurSig
				}
				if pendiente || f&(fSig|fVis) == 0 {
					if pendiente || t.mq.bit(&t.cx[t.zc[f&vecinas]]) != 0 {
						s := t.signo(f)
						t.v[y*t.w+x] = conSigno(nuevo, s)
						t.marcar(i, s)
					}
					pendiente = false
				}
				t.f[i] &^= fVis
			}
		}
	}
}
