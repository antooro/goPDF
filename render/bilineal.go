package render

import "math"

// bilinealGo es bilineal sin instrucciones vectoriales.
func bilinealGo(o, src []float32, sw int, u0, v0, du, dv float64, xa int, peso float32) {
	for x := xa; len(o) >= 4; x++ {
		u, v := u0+float64(x)*du, v0+float64(x)*dv
		i, j := int(u), int(v)
		fx, fy := float32(u-float64(i)), float32(v-float64(j))
		k := 4 * (j*sw + i)
		p, q := src[k:k+8:k+8], src[k+4*sw:k+4*sw+8:k+4*sw+8]
		w00, w01 := (1-fx)*(1-fy)*peso, fx*(1-fy)*peso
		w10, w11 := (1-fx)*fy*peso, fx*fy*peso
		for c := range 4 {
			o[c] += p[c]*w00 + p[4+c]*w01 + q[c]*w10 + q[4+c]*w11
		}
		o = o[4:]
	}
}

// tramoDentro da los x de [xa, xb) con lo <= u0 + x·du < hi.
func tramoDentro(u0, du, lo, hi float64, xa, xb int) (int, int) {
	dentro := func(x int) bool { u := u0 + float64(x)*du; return u >= lo && u < hi }
	if du != 0 {
		a, b := (lo-u0)/du, (hi-u0)/du
		if a > b {
			a, b = b, a
		}
		// Con un píxel de más por cada lado: el redondeo lo decide dentro.
		xa = int(min(max(math.Floor(a)-1, float64(xa)), float64(xb)))
		xb = int(max(min(math.Ceil(b)+2, float64(xb)), float64(xa)))
	}
	for xa < xb && !dentro(xa) {
		xa++
	}
	for xa < xb && !dentro(xb-1) {
		xb--
	}
	return xa, xb
}
