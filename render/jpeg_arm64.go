package render

// Partes del lector de JPEG con NEON (jpeg_arm64.s).

//go:noescape
func idctN(coef *int16, q *int32, dst *byte, paso int)

//go:noescape
func yccN(dst, y, cb, cr *byte, n int)

//go:noescape
func doblarN(dst, src *byte, n int)

//go:noescape
func sumarPesoN(acc *uint32, b *byte, n int, p int)

func idctBloque(coef *[64]int16, q *[64]int32, dst []byte, paso int) {
	_ = dst[7*paso+7]
	idctN(&coef[0], &q[0], &dst[0], paso)
}

// yccARGB pasa una fila de YCbCr a RGB. dst puede tener de más.
func yccARGB(dst, y, cb, cr []byte) {
	n := len(y) / 16
	if n > 0 {
		_, _, _ = dst[48*n-1], cb[16*n-1], cr[16*n-1]
		yccN(&dst[0], &y[0], &cb[0], &cr[0], n)
	}
	yccUnoAUno(dst[48*n:], y[16*n:], cb[16*n:], cr[16*n:])
}

// doblar repite dos veces cada octeto de src en dst, que mide como mucho el doble.
func doblar(dst, src []byte) {
	n := min(len(src)/16, len(dst)/32)
	if n > 0 {
		doblarN(&dst[0], &src[0], n)
	}
	for i := 32 * n; i < len(dst); i++ {
		dst[i] = src[i/2]
	}
}

// sumarPeso suma en acc los octetos de b por p (menos de 65536).
func sumarPeso(acc []uint32, b []byte, p uint32) {
	acc = acc[:len(b)]
	n := len(b) / 16
	if n > 0 {
		sumarPesoN(&acc[0], &b[0], n, int(p))
	}
	for i := 16 * n; i < len(b); i++ {
		acc[i] += uint32(b[i]) * p
	}
}
