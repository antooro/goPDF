package render

import "testing"

// Un polígono entero en un píxel, por encolarPixel, da lo mismo (salvo el redondeo) que guardado como polígono.
func TestPixelComoPoligono(t *testing.T) {
	r := IRect{0, 0, 8, 8}
	col := Solida{0.2, 0.5, 0.9}
	for _, p := range [][]float64{
		{3.1, 3.2, 3.9, 3.2, 3.9, 3.7, 3.1, 3.7},
		{3, 3, 4, 3, 4, 4, 3, 4},
		{3.5, 3.1, 3.9, 3.9, 3.1, 3.8},
	} {
		for _, alfa := range []float32{1, 0.4} {
			a, b := NuevoLienzo(r), NuevoLienzo(r)
			it := Interprete{dest: a}
			if !it.pintarDiminuto(p, &Color{r: col.R, g: col.G, b: col.B}, alfa) {
				t.Fatal("no se pinta")
			}
			b.encolarPoligono(IRect{3, 3, 4, 4}, p, col, alfa)
			a.vaciarCola()
			b.vaciarCola()
			for i := range a.P {
				if d := a.P[i] - b.P[i]; d > 1e-6 || d < -1e-6 {
					t.Fatalf("%v alfa %v: %v en vez de %v", p, alfa, a.P[i], b.P[i])
				}
			}
		}
	}
}
