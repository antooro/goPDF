package render

import (
	"math"
	"testing"
	"time"
)

// Una pluma mucho mayor que la página, con miles de esquinas: ni un arco de miles de cuerdas
// en cada una.
func TestPlumaEnorme(t *testing.T) {
	tr := &Trazado{}
	tr.Mover(0, 0)
	for i := 1; i <= 20000; i++ {
		s, c := math.Sincos(float64(i) * 0.001)
		tr.Linea(300*c, 300*s)
	}
	t0 := time.Now()
	for _, join := range []int{0, 1} {
		l := NuevasLineas()
		Trazar(tr, Matriz{1e6, 0, 0, 1e6, 0, 0}, Estilo{Ancho: 90000, Join: join, Cap: 1, Inglete: 10}, l, IRect{0, 0, 700, 1000})
		if n := len(l.S) / 4; n > 500000 {
			t.Fatalf("unión %d: %d segmentos", join, n)
		}
		Rasterizar(l, IRect{0, 0, 700, 1000}, false)
	}
	if d := time.Since(t0); d > 4*time.Second {
		t.Fatalf("tarda %v", d)
	}
}

// Con una pluma de millones de páginas, o con una cuyo borde no se ve, las curvas no se parten en miles de tramos; y lo que se
// ve sale igual.
func TestPlumaEnormeCurvas(t *testing.T) {
	tr := &Trazado{}
	tr.Mover(0, 0)
	for i := range 20 {
		x := float64(i)
		tr.Curva(x+0.2, 3, x+0.8, -3, x+1, 0)
	}
	lim := IRect{0, 0, 700, 1000}
	for _, c := range []struct{ esc, ancho float64 }{{1e12, 100}, {20, 8000}} {
		for _, guiones := range [][]float64{nil, {2, 1}} {
			if guiones != nil && c.esc < 1e6 {
				continue
			}
			l := NuevasLineas()
			Trazar(tr, Matriz{c.esc, 0, 0, c.esc, 100, 500}, Estilo{Ancho: c.ancho, Cap: 1, Inglete: 10, Guiones: guiones}, l, lim)
			if n := len(l.S) / 4; n > 30000 {
				t.Errorf("escala %g, guiones %v: %d segmentos", c.esc, guiones, n)
			}
			cov := Rasterizar(l, lim, false)
			if cov == nil || cov.A[500*cov.R.W()+350] < 0.99 {
				t.Errorf("escala %g, guiones %v: no tapa el centro", c.esc, guiones)
			}
		}
	}
}
