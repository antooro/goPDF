//go:build !arm64

package render

// bilineal: ver bilineal_arm64.go.
func bilineal(o, src []float32, sw int, u0, v0, du, dv float64, xa int, peso float32) {
	bilinealGo(o, src, sw, u0, v0, du, dv, xa, peso)
}
