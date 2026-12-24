package render

import (
	"math/rand"
	"testing"
)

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

// Las coberturas de 2 x 2 sacadas restando son las de recortar el polígono con cada píxel.
func TestAreasEnCeldas(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	var a, b, c, d [512]float64
	for range 200000 {
		w, h := 1+r.Intn(2), 1+r.Intn(2)
		q := IRect{5, 9, 5 + w, 9 + h}
		p := make([]float64, 2*(3+r.Intn(14)))
		for i := 0; i < len(p); i += 2 {
			p[i], p[i+1] = 5+r.Float64()*float64(w), 9+r.Float64()*float64(h)
			if r.Intn(8) == 0 {
				p[i] = float64(5 + r.Intn(w+1)) // justo en un borde
			}
		}
		var cel [4]float32
		areasEnCeldas(p, q, &cel, a[:], b[:])
		for y := range h {
			for x := range w {
				v, _ := areaEnCelda(p, q, 5+x, 9+y, c[:], d[:])
				if dif := min(v, 1) - cel[y*w+x]; dif > 1e-6 || dif < -1e-6 {
					t.Fatalf("%dx%d en %d,%d: %v en vez de %v (%v)", w, h, x, y, cel[y*w+x], v, p)
				}
			}
		}
	}
}
