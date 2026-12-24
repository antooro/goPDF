package render

import (
	"math"
	"testing"
)

// Con el mismo dibujo a una escala en la que los guiones se cortan uno a uno, la tinta media tiene que ser la
// que da la fórmula de los guiones finísimos.
func TestTintaConRemates(t *testing.T) {
	for _, g := range [][]float64{{40, 40}, {0, 60}, {30, 90, 10, 50}, {50}, {20, 200}, {40, 0}} {
		for _, ancho := range []float64{30, 60, 120} {
			for _, remate := range []int{0, 1, 2} {
				// Entera cabe un número par de vueltas de la lista; se mide lejos de los extremos.
				total := 0.0
				for _, x := range g {
					total += x
				}
				if len(g)%2 == 1 {
					total *= 2
				}
				const w, h = 4000, 140
				var tr Trazado
				tr.Mover(-400, h/2)
				tr.Linea(w+400, h/2)
				l := NuevasLineas()
				Trazar(&tr, Identidad, Estilo{Ancho: ancho, Cap: remate, Guiones: g, Inglete: 10}, l)
				cov := Rasterizar(l, IRect{0, 0, w, h}, false)
				suma, n := 0.0, int(math.Floor(3800/total)*total)
				if cov != nil {
					for i, v := range cov.A[:cov.R.W()*cov.R.H()] {
						if cov.R.X0+i%cov.R.W() < n {
							suma += float64(v)
						}
					}
				}
				real := suma / (float64(n) * ancho)
				dado := Trazar(&tr, Matriz{1e-4, 0, 0, 1e-4, 0, 0}, Estilo{Ancho: ancho, Cap: remate, Guiones: g, Inglete: 10}, l)
				if math.Abs(real-dado) > 0.02 {
					t.Errorf("guiones %v ancho %g remate %d: %.3f, y dibujados %.3f", g, ancho, remate, dado, real)
				}
			}
		}
	}
}
