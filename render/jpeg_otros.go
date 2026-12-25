//go:build !arm64

package render

func idctBloque(coef *[64]int16, q *[64]int32, dst []byte, paso int) {
	idctGo(coef, q, dst, paso)
}

func yccARGB(dst, y, cb, cr []byte) { yccUnoAUno(dst, y, cb, cr) }

func doblar(dst, src []byte) {
	for i := range dst {
		dst[i] = src[i/2]
	}
}

func sumarPeso(acc []uint32, b []byte, p uint32) {
	acc = acc[:len(b)]
	for i, v := range b {
		acc[i] += uint32(v) * p
	}
}
