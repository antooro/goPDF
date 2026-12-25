package render

import (
	"math"
	"math/rand"
	"testing"
)

// Con la rejilla sobre los píxeles, la tesela filtrada da lo mismo que las muestras de cada píxel, y las dos la media exacta
// de sus texeles. Girada, se parecen.
func TestTeselaFiltrada(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	const lado, n = 10, 8 // píxeles por celda y texeles por píxel
	px := make([]float32, 4*lado*n*lado*n)
	for i := 0; i < len(px); i += 4 {
		px[i], px[i+1], px[i+2], px[i+3] = r.Float32(), r.Float32(), r.Float32(), 1
	}
	for _, ang := range []float64{0, 0.4} {
		s, c := math.Sincos(ang)
		te := &tesela{w: lado * n, h: lado * n, px: px}
		f := &fuenteTesela{t: te, inv: Matriz{c, s, -s, c, 0, 0}, xs: lado, ys: lado, n: n}
		var a, b [4 * 30]float32
		dif := 0.0
		for y := range 30 {
			f.filtrada = nil
			f.Fila(y, -5, 25, a[:])
			f.filtrada = f.filtrar()
			f.Fila(y, -5, 25, b[:])
			for i := range a {
				d := math.Abs(float64(a[i] - b[i]))
				dif += d / float64(30*len(a))
				if ang == 0 && d > 1e-4 {
					t.Fatalf("fila %d, valor %d: %v y filtrada %v", y, i, a[i], b[i])
				}
			}
			if ang != 0 {
				continue
			}
			var m float32
			for j := range n * n {
				m += px[4*(((y%lado)*n+j/n)*lado*n+5*n+j%n)] / (n * n)
			}
			if math.Abs(float64(m-a[0])) > 1e-4 {
				t.Fatalf("fila %d: %v, y la media del píxel es %v", y, a[0], m)
			}
		}
		if dif > 0.01 {
			t.Errorf("girada %v: se apartan %v de media", ang, dif)
		}
	}
}
