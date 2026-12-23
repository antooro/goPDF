package render

import (
	"math"
	"testing"
)

func TestEscalas(t *testing.T) {
	for _, c := range []struct {
		w, h     float64
		wpx, hpx int
		kx, ky   float64
	}{
		{842, 595, 1008, 712, 1008.0 / 842, 1008.0 / 842}, // 712,3: sin estirar
		{595, 842, 712, 1008, 1008.0 / 842, 1008.0 / 842},
		{100, 100, 50, 50, 0.5, 0.5},
		{100, 200, 300, 300, 3, 1.5}, // otras proporciones: se estira
	} {
		kx, ky := escalas(c.w, c.h, c.wpx, c.hpx)
		if math.Abs(kx-c.kx) > 1e-12 || math.Abs(ky-c.ky) > 1e-12 {
			t.Errorf("%v: %v %v", c, kx, ky)
		}
	}
}

// Un rectángulo del tamaño de la página la cubre aunque el último píxel sobresalga un poco; uno más corto, no.
func TestFondoHastaElBorde(t *testing.T) {
	for _, c := range []struct {
		alto  float64
		cubre bool
	}{{99.6, true}, {99.3, false}} {
		it := &Interprete{borde: [2]float64{100, 99.6}}
		it.gs.CTM = Identidad
		it.tr.Rect(0, 0, 100, c.alto)
		if got := it.convexoContiene(IRect{0, 0, 100, 100}); got != c.cubre {
			t.Errorf("alto %v: cubre=%v", c.alto, got)
		}
	}
}
