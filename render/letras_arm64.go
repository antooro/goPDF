package render

//go:noescape
func componerN(d, cv *float32, n int, s *[4]float32)

//go:noescape
func integrarN(acc, o *float32, n int, parImpar int) (s float32)

// componerVarios compone con NEON los píxeles que puede (de cuatro en cuatro) y dice cuántos.
func componerVarios(d, cv []float32, s Solida, alfa float32) int {
	g := len(cv) / 4
	if g == 0 {
		return 0
	}
	_ = d[16*g-1]
	p := [4]float32{s.R, s.G, s.B, alfa}
	componerN(&d[0], &cv[0], g, &p)
	return 4 * g
}

// integrarVarios integra con NEON las casillas que puede de una fila: cuántas y lo que llevan sumado.
func integrarVarios(acc, o []float32, w int, parImpar bool) (int, float32) {
	g := w / 4
	if g == 0 {
		return 0, 0
	}
	_, _ = acc[4*g-1], o[4*g-1]
	m := 0
	if parImpar {
		m = 1
	}
	return 4 * g, integrarN(&acc[0], &o[0], g, m)
}
