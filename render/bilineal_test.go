package render

import (
	"math"
	"math/rand"
	"testing"
)

func TestBilineal(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 2000 {
		sw, sh, n := 2+r.Intn(40), 2+r.Intn(40), 1+r.Intn(50)
		src := make([]float32, 4*sw*sh)
		for i := range src {
			src[i] = r.Float32()
		}
		du, dv := (r.Float64()-0.5)*4, (r.Float64()-0.5)*4
		if r.Intn(3) == 0 {
			dv = 0
		}
		u0, v0 := r.Float64()*float64(sw-1), r.Float64()*float64(sh-1)
		xa, xb := tramoDentro(u0, du, 0, float64(sw-1), -n, n)
		xa, xb = tramoDentro(v0, dv, 0, float64(sh-1), xa, xb)
		for x := -n; x < n; x++ {
			u, v := u0+float64(x)*du, v0+float64(x)*dv
			if d := u >= 0 && v >= 0 && u < float64(sw-1) && v < float64(sh-1); d != (x >= xa && x < xb) {
				t.Fatalf("tramoDentro: %d de [%d, %d)", x, xa, xb)
			}
		}
		a, b := make([]float32, 4*(xb-xa)), make([]float32, 4*(xb-xa))
		bilineal(a, src, sw, u0, v0, du, dv, xa, 0.25)
		bilinealGo(b, src, sw, u0, v0, du, dv, xa, 0.25)
		for i := range a {
			if math.Abs(float64(a[i]-b[i])) > 1e-6 {
				t.Fatalf("%d de %d: %v y %v", i, len(a), a[i], b[i])
			}
		}
	}
}
