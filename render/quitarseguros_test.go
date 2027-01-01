package render

import (
	"math"
	"math/rand"
	"testing"
)

// Montones de rectángulos pisados, del derecho y del revés: corregirVerticales da lo mismo que la cuenta general.
func TestCorregirVerticalesIgualQueGeneral(t *testing.T) {
	const w, h = 90, 70
	r := rand.New(rand.NewSource(3))
	for vuelta := range 60 {
		l := NuevasLineas()
		for range 20 + r.Intn(400) {
			x, y := r.Float64()*w*1.2-9, r.Float64()*h*1.2-9
			a, b := r.Float64()*40, r.Float64()*80
			p := [8]float64{x, y, x + a, y, x + a, y + b, x, y + b}
			if r.Intn(5) < vuelta%3 {
				p = [8]float64{x, y, x, y + b, x + a, y + b, x + a, y}
			}
			for k := range 4 {
				j := (k + 1) % 4
				l.Add(p[2*k], p[2*k+1], p[2*j], p[2*j+1])
			}
		}
		par := vuelta%7 == 0
		modo := modoNoNulo
		if par {
			modo = modoParImpar
		}
		una, otra := RasterizarModo(l, IRect{0, 0, w, h}, modo), RasterizarModo(l, IRect{0, 0, w, h}, modo)
		m := memoriaRegla{}
		m.corregirRegla(l.S, una.A, una.R.X0, una.R.Y0, una.R.W(), una.R.H(), par)
		// Con un lado apenas inclinado y fuera de la vista se toma el camino general.
		segs := append(append([]float64(nil), l.S...), -500, -500, -500.5, -501, -500.5, -501, -500, -500)
		if soloVerticales(segs) {
			t.Fatal("no hay con qué comparar")
		}
		m.corregirRegla(segs, otra.A, otra.R.X0, otra.R.Y0, otra.R.W(), otra.R.H(), par)
		for i := range una.A {
			if math.Abs(float64(una.A[i]-otra.A[i])) > 1e-3 {
				t.Fatalf("vuelta %d, píxel %d, %d: %v y %v", vuelta, i%una.R.W(), i/una.R.W(), una.A[i], otra.A[i])
			}
		}
	}
}
