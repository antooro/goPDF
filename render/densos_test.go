package render

import (
	"math"
	"math/rand"
	"testing"
)

// Los píxeles que se miden uno a uno se parecen a la unión exacta, estén salteados o seguidos.
func TestAfinarDensos(t *testing.T) {
	r := rand.New(rand.NewSource(6))
	var ps []Polilinea
	for range 6000 {
		a := r.Float64() * 2 * math.Pi
		c, s := math.Cos(a), math.Sin(a)
		x, y := 60+30*c, 60+30*s
		ps = append(ps, Polilinea{P: []float64{x - 50*s, y + 50*c, x + 50*s, y - 50*c, x + 50*s + 0.02*c, y - 50*c + 0.02*s}, Cerrada: true})
	}
	l := NuevasLineas()
	LineasRelleno(ps, l)
	cov := RasterizarModo(l, IRect{0, 0, 120, 120}, modoDensidad)
	w, h := cov.R.W(), cov.R.H()
	for _, parte := range []int{1, 2, 20} {
		marcado, sale := make([]bool, w*h), make([]float32, w*h)
		for i := range marcado {
			marcado[i] = r.Intn(parte) == 0
			sale[i] = -1
		}
		afinarDensos(ps, cov, marcado, sale)
		e, n := 0.0, 0
		for y := range h {
			u := unionFila(ps, y+cov.R.Y0, 120, 32)
			for x := range w {
				i := y*w + x
				if !marcado[i] {
					if sale[i] != -1 {
						t.Fatal("cambia uno sin marcar")
					}
					continue
				}
				e += math.Abs(float64(sale[i]) - u[x+cov.R.X0])
				n++
			}
		}
		if e /= float64(n); e > 0.012 {
			t.Errorf("uno de cada %d: error medio %.4f", parte, e)
		} else {
			t.Logf("uno de cada %d: error medio %.4f", parte, e)
		}
	}
}
