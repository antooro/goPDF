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
