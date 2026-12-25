package render

import "image/color"

// La transformada inversa en Go, para las arquitecturas sin versión vectorial y para comprobar la que hay. Es la misma
// aritmética entera (y da los mismos octetos) que la de image/jpeg.

const (
	fijoCos1  = 1130768441178740757 // cos(π/16) · 2^60
	fijoSen1  = 224923827593068887
	fijoCos3  = 958619196450722178
	fijoSen3  = 640528868967736374
	fijoInv   = 815238614083298888 // 1/√2
	fijoICos6 = 311978311033955632 // cos(6π/16)/√2
	fijoISen6 = 753182269664427492
)

func fijo(x uint64, bits int) int32 { return int32((x + (1 << (59 - bits))) >> (60 - bits)) }

func giro(a, b, c, s int32) (int32, int32) { return c*a - s*b, c*b + s*a }

// idctGo: coef y q van por columnas.
func idctGo(coef *[64]int16, q *[64]int32, dst []byte, paso int) {
	var m [64]int32
	c6, s6 := fijo(fijoICos6, 18), fijo(fijoISen6, 18)
	c3, s3, c1, s1 := fijo(fijoCos3, 12), fijo(fijoSen3, 12), fijo(fijoCos1, 12), fijo(fijoSen1, 12)
	inv8 := fijo(fijoInv, 8)
	for f := range 8 {
		v := func(c int) int32 { return int32(coef[8*c+f]) * q[8*c+f] }
		x0, x7, x2, x5, x1, x6, x3, x4 := v(0), v(1), v(2), v(3), v(4), v(5), v(6), v(7)
		x0, x1 = (x0+x1)<<17, (x0-x1)<<17
		x2, x3 = giro(x2, x3, c6, s6)
		x1, x2 = x1+x2, x1-x2
		x0, x3 = x0+x3, x0-x3
		x7, x4 = (x7+x4)<<7, (x7-x4)<<7
		x6, x5 = x6*inv8, x5*inv8
		x7, x5 = x7+x5, x7-x5
		x4, x6 = x4+x6, x4-x6
		x4, x7 = giro(x4>>2, x7>>2, c3, s3)
		x5, x6 = giro(x5>>2, x6>>2, c1, s1)
		r := m[8*f : 8*f+8]
		r[0], r[7] = x0+x7, x0-x7
		r[1], r[6] = x1+x6, x1-x6
		r[2], r[5] = x2+x5, x2-x5
		r[3], r[4] = x3+x4, x3-x4
	}
	c6, s6 = fijo(fijoICos6, 12), fijo(fijoISen6, 12)
	inv14 := fijo(fijoInv, 14)
	for c := range 8 {
		x0, x7, x2, x5, x1, x6, x3, x4 := m[c], m[8+c], m[16+c], m[24+c], m[32+c], m[40+c], m[48+c], m[56+c]
		x0 += 1 << 19
		x0, x1 = (x0+x1)>>2, (x0-x1)>>2
		x2, x3 = giro(x2>>13, x3>>13, c6, s6)
		x1, x2 = x1+x2, x1-x2
		x0, x3 = x0+x3, x0-x3
		x7, x4 = x7+x4, x7-x4
		x5, x6 = (x5>>13)*inv14, (x6>>13)*inv14
		x7, x5 = x7+x5, x7-x5
		x4, x6 = x4+x6, x4-x6
		x4, x7 = giro(x4>>14, x7>>14, c3, s3)
		x5, x6 = giro(x5>>14, x6>>14, c1, s1)
		for f, v := range [8]int32{x0 + x7, x1 + x6, x2 + x5, x3 + x4, x3 - x4, x2 - x5, x1 - x6, x0 - x7} {
			dst[f*paso+c] = byte(max(0, min(255, v>>18+128)))
		}
	}
}

// idctPlano: un bloque con solo el primer coeficiente, dc, ya multiplicado por su cuantización.
func idctPlano(dc int32, dst []byte, paso int) {
	v := byte(max(0, min(255, ((dc<<17+1<<19)>>2)>>18+128)))
	p := uint64(v) * 0x0101010101010101
	for range 7 {
		*(*[8]byte)(dst) = octetos(p)
		dst = dst[paso:]
	}
	*(*[8]byte)(dst) = octetos(p)
}

func octetos(p uint64) [8]byte {
	return [8]byte{byte(p), byte(p), byte(p), byte(p), byte(p), byte(p), byte(p), byte(p)}
}

func yccUnoAUno(dst, y, cb, cr []byte) {
	for i, l := range y {
		dst[3*i], dst[3*i+1], dst[3*i+2] = color.YCbCrToRGB(l, cb[i], cr[i])
	}
}
