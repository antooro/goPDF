package render

//go:noescape
func bilinealN(o *float32, n int, src *float32, paso int, uv *[6]float64, peso float32)

// bilineal suma en o (cuatro canales por píxel) la imagen src, de sw píxeles por fila, por peso, en las posiciones
// (u0 + x·du, v0 + x·dv) para x desde xa. Todas tienen que caer con sus cuatro vecinos dentro de la imagen.
func bilineal(o, src []float32, sw int, u0, v0, du, dv float64, xa int, peso float32) {
	if len(o) < 4 {
		return
	}
	uv := [6]float64{u0, v0, du, dv, float64(xa), float64(xa)}
	bilinealN(&o[0], len(o)/4, &src[0], 16*sw, &uv, peso)
}
