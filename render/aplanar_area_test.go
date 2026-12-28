package render

import (
	"math"
	"testing"
)

// Un círculo de cuatro curvas, ya en rectas, encierra la misma área que las curvas, y no menos.
func TestAplanarConservaArea(t *testing.T) {
	const k = 0.5522847498
	for _, r := range []float64{5, 50, 500} {
		c := func(tol float64) float64 {
			p := []float64{r, 0}
			p = aplanarCubica(p, r, 0, r, k*r, k*r, r, 0, r, tol)
			p = aplanarCubica(p, 0, r, -k*r, r, -r, k*r, -r, 0, tol)
			p = aplanarCubica(p, -r, 0, -r, -k*r, -k*r, -r, 0, -r, tol)
			p = aplanarCubica(p, 0, -r, k*r, -r, r, -k*r, r, 0, tol)
			a := 0.0
			for i := 0; i+3 < len(p); i += 2 {
				a += p[i]*p[i+3] - p[i+2]*p[i+1]
			}
			return a / 2
		}
		// Lo que falta de área, repartido por el contorno, en píxeles.
		if d := math.Abs(c(1e-6)-c(tolAplanado)) / (2 * math.Pi * r); d > tolAplanado/6 {
			t.Errorf("radio %v: el contorno se va %v píxeles", r, d)
		}
	}
}
