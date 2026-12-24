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

// reductorBits suma filas de w bits en las columnas de salida de img.
type reductorBits struct {
	img    *imagenDec
	w      int
	val    [2]muestraBit
	cortes []corteBit
	pal    []uint64 // la fila, con una palabra de sobra para el corte del final
	antes  []uint32 // unos en las palabras anteriores
	acc    []uint64
	// Peso de las filas sumadas, y de las que son todo unos (que no pasan por acc).
	filas, llenas uint64
}

func nuevosCortesBits(cx *cortesEje) []corteBit {
	cortes := make([]corteBit, cx.n()+1)
	for i, e := range cx.e {
		x := int(e / unCorte)
		cortes[i] = corteBit{int32(x >> 6), uint8(63 - x&63), uint16(e % unCorte)}
	}
	return cortes
}

func nuevoReductorBits(img *imagenDec, w int, val [2]muestraBit, cortes []corteBit) *reductorBits {
	np := w/64 + 1
	return &reductorBits{img: img, w: w, val: val, cortes: cortes, pal: make([]uint64, np), antes: make([]uint32, np+1), acc: make([]uint64, img.cx.n())}
}

// sumar añade la fila f con peso p.
func (r *reductorBits) sumar(f []byte, p uint64) {
	r.filas += p
	pal, antes := r.pal, r.antes
	switch leerPalabras(pal, antes, f, r.w) {
	case 0:
	case r.w:
		r.llenas += p
	default:
		a := uint64(0)
		for i := range r.cortes {
			c := &r.cortes[i]
			v := pal[c.k]
			n := uint64(antes[c.k]) + uint64(bits.OnesCount64(v>>1>>(c.des&63)))
			b := n*unCorte + v>>(c.des&63)&1*uint64(c.f)
			if i > 0 {
				r.acc[i-1] += (b - a) * p
			}
			a = b
		}
	}
}

// volcar deja lo sumado en la fila de salida oy y empieza otra.
func (r *reductorBits) volcar(oy int) {
	if r.filas == 0 {
		return
	}
	cx, val, ow := r.img.cx, &r.val, len(r.acc)
	o := r.img.px[4*oy*ow : 4*(oy+1)*ow]
	for x := range r.acc {
		t := uint64(cx.peso(x)) * r.filas
		if t == 0 {
			continue
		}
		n := r.acc[x] + uint64(cx.peso(x))*r.llenas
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
	clear(r.acc)
	r.filas, r.llenas = 0, 0
}

// reducirBits llena img con las filas de datos (de paso octetos, w x h muestras). val da qué pintan el 0 y el 1.
func reducirBits(img *imagenDec, datos []byte, paso, w, h int, val [2]muestraBit) {
	cy := img.cy
	h = min(h, len(datos)/paso) // de lo que falte no se pinta nada
	cortes := nuevosCortesBits(img.cx)
	paralelo(0, cy.n(), w*h/16, func(ya, yb int) {
		r := nuevoReductorBits(img, w, val, cortes)
		for oy := ya; oy < yb; oy++ {
			ini, fin := cy.e[oy], cy.e[oy+1]
			for y := int(ini / unCorte); y < h && int64(y)*unCorte < fin; y++ {
				r.sumar(datos[y*paso:(y+1)*paso], uint64(min(int64(y+1)*unCorte, fin)-max(int64(y)*unCorte, ini)))
			}
			r.volcar(oy)
		}
	})
}

// reducirBitsSeguido es reducirBits leyendo las filas de una en una, para las que no caben en memoria. Devuelve
// cuántas ha podido leer.
func reducirBitsSeguido(img *imagenDec, datos io.Reader, paso, w, h int, val [2]muestraBit) int {
	cy := img.cy
	r := nuevoReductorBits(img, w, val, nuevosCortesBits(img.cx))
	fila := make([]byte, paso)
	leidas := 0 // la que hay en fila es leidas-1
	for oy := range cy.n() {
		ini, fin := cy.e[oy], cy.e[oy+1]
		for y := int(ini / unCorte); y < h && int64(y)*unCorte < fin; y++ {
			for ; leidas <= y; leidas++ {
				if _, err := io.ReadFull(datos, fila); err != nil {
					r.volcar(oy)
					return leidas
				}
			}
			r.sumar(fila, uint64(min(int64(y+1)*unCorte, fin)-max(int64(y)*unCorte, ini)))
		}
		r.volcar(oy)
	}
	return h // las que no hacían falta no se han leído, pero no faltan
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
