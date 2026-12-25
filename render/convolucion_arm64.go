package render

//go:noescape
func convolucionN(o *float32, n int, src *float32, tomas *toma, nt int)

// convolucionar: ver convolucionarGo.
func convolucionar(o, src []float32, base int, tomas []toma) {
	n := len(o) / 16 // de cuatro en cuatro píxeles
	if n > 0 && len(tomas) > 0 {
		// Van por orden: con la primera y la última dentro, lo están todas.
		_ = src[base+tomas[0].dist/4]
		_ = src[base+tomas[len(tomas)-1].dist/4+16*n-1]
		convolucionN(&o[0], n, &src[base], &tomas[0], len(tomas))
	} else {
		n = 0
	}
	convolucionarGo(o[16*n:], src, base+16*n, tomas)
}
