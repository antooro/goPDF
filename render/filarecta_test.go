package render

import (
	"math"
	"math/rand"
	"testing"
)

// La fila de una tesela sin girar sale igual con el camino rápido que mezclando los dieciséis texeles de cada píxel.
func TestFilaRecta(t *testing.T) {
	if !hayCubicaN {
		t.Skip("solo hay camino rápido en arm64")
	}
	r := rand.New(rand.NewSource(1))
	for caso := range 60 {
		w, h := 4+r.Intn(90), 4+r.Intn(90)
		te := &tesela{w: w, h: h, px: make([]float32, 4*w*h)}
		for i := 0; i < len(te.px); i += 4 {
			a := r.Float32()
			if r.Intn(4) == 0 {
				a = 0
			}
			te.px[i], te.px[i+1], te.px[i+2], te.px[i+3] = a*r.Float32(), a*r.Float32(), a*r.Float32(), a
		}
		ex, ey := 0.1+r.Float64(), 0.1+r.Float64()
		if caso%2 == 1 {
			ey = -ey
		}
		f := &fuenteTesela{t: te, filtrada: te, n: 2 + caso%3, inv: Matriz{ex, 0, 0, ey, 100 * r.Float64(), -50}, bx0: 3, by0: -7,
			xs: 5 + 20*r.Float64(), ys: 5 + 20*r.Float64()}
		x0, n := r.Intn(40)-20, w+r.Intn(200)
		a, b := make([]float32, 4*n), make([]float32, 4*n)
		for y := range 12 {
			f.colDesde = nil
			f.filaFina(y, x0, x0+n, a)
			f.columnas(x0, x0+n)
			if f.colDesde == nil {
				t.Fatal("no usa el camino rápido")
			}
			f.filaFina(y, x0, x0+n, b)
			for i := range a {
				if alfa := a[i|3]; alfa > 1e-3 && math.Abs(float64(a[i]-b[i]))*float64(alfa) > 3e-6 {
					t.Fatalf("caso %d, fila %d, valor %d: %v y %v (alfa %v)", caso, y, i, a[i], b[i], alfa)
				}
			}
		}
	}
}
