package render

//go:noescape
func convolucionN(o *float32, n int, src *float32, tomas *toma, nt int)

//go:noescape
func convolucion16N(o *float32, n int, src *float32, tomas *toma, nt int)

// convolucionar: ver convolucionarGo.
func convolucionar(o, src []float32, base int, tomas []toma) {
	n := len(o) / 16 // de cuatro en cuatro píxeles
	if n > 0 && len(tomas) > 0 {
		// Van por orden: con la primera y la última dentro, lo están todas.
		_ = src[base+tomas[0].dist/4]
		_ = src[base+tomas[len(tomas)-1].dist/4+16*n-1]
		m := n / 4
		if m > 0 {
			convolucion16N(&o[0], m, &src[base], &tomas[0], len(tomas))
		}
		if q := n - 4*m; q > 0 {
			convolucionN(&o[64*m], q, &src[base+64*m], &tomas[0], len(tomas))
		}
	} else {
		n = 0
	}
	convolucionarGo(o[16*n:], src, base+16*n, tomas)
}
