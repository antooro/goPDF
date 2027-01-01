package render

import (
	"math/rand"
	"testing"
)

// El atajo de los lados verticales deja lo mismo, bit a bit, que sumar el lado fila a fila.
func TestLineaVertical(t *testing.T) {
	const w, h = 20, 40
	r := rand.New(rand.NewSource(1))
	for range 3000 {
		x, y0, y1 := r.Float64()*w, r.Float64()*h*1.2-4, r.Float64()*h*1.2-4
		if r.Intn(4) == 0 {
			x = float64(r.Intn(w + 1))
		}
		if r.Intn(4) == 0 {
			y0, y1 = float64(int(y0)), float64(int(y1))
		}
		var a, b [(w + 2) * h]float32
		ra, rb := make([]int32, 2*h), make([]int32, 2*h)
		linea(a[:], ra, w, 3, h-2, x, y0, x, y1)
		for y := 3; y < h-2; y++ { // de fila en fila no hay atajo
			linea(b[:], rb, w, y, y+1, x, y0, x, y1)
		}
		if a != b {
			t.Fatal("distinto:", x, y0, y1)
		}
		for i := range ra {
			if ra[i] != rb[i] {
				t.Fatal("filas distintas:", x, y0, y1)
			}
		}
	}
}
