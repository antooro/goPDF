package render

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// Los rellenos de rectángulos derechos se corrigen igual por el camino corto que por el de todos.
func TestReglaVerticales(t *testing.T) {
	azar := rand.New(rand.NewSource(5))
	const w, h = 90, 40
	for caso := range 300 {
		var segs []float64
		for range 1 + azar.Intn(60) {
			x, y, a, b := azar.Float64()*100-5, azar.Float64()*50-5, azar.Float64()*40, azar.Float64()*20
			if caso%3 == 0 {
				x, y = math.Floor(x*2)/2, math.Floor(y*2)/2
			}
			if azar.Intn(3) == 0 {
				a = -a // al revés
			}
			segs = append(segs, x+a, y, x+a, y+b, x, y+b, x, y)
		}
		cov := make([]float32, w*h)
		for i := range cov {
			cov[i] = azar.Float32()
		}
		otra := slices.Clone(cov)
		var m memoriaRegla
		for _, parImpar := range []bool{false, true} {
			m.corregirRegla(segs, cov, 0, 0, w, h, parImpar)
			// Un lado que casi no se tuerce lleva por el de todos.
			torcido := append(slices.Clone(segs), 1e6, -9, 1e6+1, -8)
			if !soloVerticales(segs) || soloVerticales(torcido) {
				t.Fatal("soloVerticales")
			}
			m.corregirRegla(torcido, otra, 0, 0, w, h, parImpar)
			for i := range cov {
				if d := math.Abs(float64(cov[i] - otra[i])); !(d < 2e-3) {
					t.Fatalf("caso %d, %d: %v y no %v", caso, i, cov[i], otra[i])
				}
			}
			copy(otra, cov)
		}
	}
}
