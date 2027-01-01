package render

import (
	"math"
	"testing"
)

// Una curva con puntos de control lejísimos rellena lo que debe: a la derecha de la recta que la cierra y, más arriba, de x = 50.
func TestCurvaGigante(t *testing.T) {
	for _, c := range []string{"10 10 m 100000000000000.0 20 20 100000000000000000000.0 50 80 c f"} {
		l := lienzoCon(100, 100, "0 g "+c, nil)
		for y := 1; y < 99; y++ {
			for x := 1; x < 99; x++ {
				py := 100 - (float64(y) + 0.5)
				borde := 50.0
				if py < 80 {
					borde = 10 + (py-10)*40/70
				}
				if math.Abs(float64(x)+0.5-borde) < 1.5 || math.Abs(py-10) < 1.5 {
					continue
				}
				quiero := py > 10 && float64(x) > borde
				if hay := l.P[4*(y*100+x)] < 0.5; hay != quiero {
					t.Fatalf("%s: píxel %d, %d: %v", c, x, y, hay)
				}
			}
		}
	}
}
