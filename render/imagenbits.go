package render

import (
	"encoding/binary"
	"io"
	"math/bits"
)

// Imágenes de un bit por muestra (escaneos en CCITT o JBIG2, máscaras): cada píxel de salida solo necesita saber
// cuántos unos hay en su rectángulo, y eso se cuenta por palabras.

// maxOctetosBits: hasta aquí se leen enteras en memoria, para poder repartir las filas entre hilos.
const maxOctetosBits = 1 << 28

// muestraBit es lo que pinta un valor: su color y su opacidad.
type muestraBit struct{ r, g, b, a float64 }

// corteBit es un corte vertical: los unos a su izquierda son los de las palabras anteriores a k, los de los bits altos
// de k (los que quedan al desplazarla des) y la parte del bit en que cae.
type corteBit struct {
	k   int32
	des uint8
	f   uint16 // en 1/unCorte
}

// reducirBits llena img con las filas de datos (de paso octetos, w x h muestras). val da qué pintan el 0 y el 1.
func reducirBits(img *imagenDec, datos []byte, paso, w, h int, val [2]muestraBit) {
	cx, cy := img.cx, img.cy
	ow, oh := cx.n(), cy.n()
	h = min(h, len(datos)/paso) // de lo que falte no se pinta nada
	cortes := make([]corteBit, ow+1)
	for i, e := range cx.e {
		x := int(e / unCorte)
		cortes[i] = corteBit{int32(x >> 6), uint8(63 - x&63), uint16(e % unCorte)}
	}
	paralelo(0, oh, w*h/16, func(ya, yb int) {
		np := w/64 + 1
		pal := make([]uint64, np)     // la fila, con una palabra de sobra para el corte del final
		antes := make([]uint32, np+1) // unos en las palabras anteriores
		acc := make([]uint64, ow)
		for oy := ya; oy < yb; oy++ {
			clear(acc)
			ini, fin := cy.e[oy], cy.e[oy+1]
			filas, llenas := uint64(0), uint64(0)
			for y := int(ini / unCorte); y < h && int64(y)*unCorte < fin; y++ {
				p := uint64(min(int64(y+1)*unCorte, fin) - max(int64(y)*unCorte, ini))
				filas += p
				total := leerPalabras(pal, antes, datos[y*paso:(y+1)*paso], w)
				switch total {
				case 0:
				case w:
					llenas += p
				default:
					a := uint64(0)
					for i := range cortes {
						c := &cortes[i]
						v := pal[c.k]
						n := uint64(antes[c.k]) + uint64(bits.OnesCount64(v>>1>>(c.des&63)))
						b := n*unCorte + v>>(c.des&63)&1*uint64(c.f)
						if i > 0 {
							acc[i-1] += (b - a) * p
						}
						a = b
					}
				}
			}
			if filas == 0 {
				continue
			}
			o := img.px[4*oy*ow : 4*(oy+1)*ow]
			for x := range acc {
				t := uint64(cx.peso(x)) * filas
				if t == 0 {
					continue
				}
				n := acc[x] + uint64(cx.peso(x))*llenas
				var m muestraBit
				switch n {
				case 0:
					m = val[0]
				case t:
					m = val[1]
				default:
					q1 := float64(n) / float64(t)
					a0, a1 := (1-q1)*val[0].a, q1*val[1].a
					if m.a = a0 + a1; m.a > 0 {
						m.r = (a0*val[0].r + a1*val[1].r) / m.a
						m.g = (a0*val[0].g + a1*val[1].g) / m.a
						m.b = (a0*val[0].b + a1*val[1].b) / m.a
					}
				}
				if m.a > 0 {
					o[4*x], o[4*x+1], o[4*x+2], o[4*x+3] = float32(m.r), float32(m.g), float32(m.b), float32(m.a)
				}
			}
		}
	})
}

// leerPalabras pasa a palabras los w bits de f, con ceros detrás, y cuenta los unos.
func leerPalabras(pal []uint64, antes []uint32, f []byte, w int) int {
	n := uint32(0)
	for k := range pal {
		var v uint64
		if 8*k+8 <= len(f) {
			v = binary.BigEndian.Uint64(f[8*k:])
		} else {
			for i := 8 * k; i < 8*k+8; i++ {
				v <<= 8
				if i < len(f) {
					v |= uint64(f[i])
				}
			}
		}
		if k == w>>6 {
			v &= ^(^uint64(0) >> (uint(w) & 63))
		}
		pal[k], antes[k] = v, n
		n += uint32(bits.OnesCount64(v))
	}
	antes[len(pal)] = n
	return int(n)
}

// leerBits lee de r hasta n octetos, o lo que haya.
func leerBits(r io.Reader, n int) []byte {
	b, _ := io.ReadAll(io.LimitReader(r, int64(n)))
	return b
}
