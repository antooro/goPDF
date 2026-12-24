package render

//go:noescape
func convertirRGBN(p *float32, n int, out *byte)

// convertirVarios convierte con NEON los píxeles que puede (de 16 en 16, de los n que hay) y dice cuántos.
func convertirVarios(P []float32, out []byte, n int) int {
	g := n / 16
	if g == 0 {
		return 0
	}
	_, _ = P[64*g-1], out[48*g-1]
	convertirRGBN(&P[0], g, &out[0])
	return 16 * g
}
