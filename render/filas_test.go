package render

import (
	"math"
	"math/rand"
	"testing"
)

// TestFilas: las filas con NEON dan lo mismo, bit a bit, que píxel a píxel, y no tocan lo de al lado.
func TestFilas(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	azar := func(n int) []float32 {
		v := make([]float32, n)
		for i := range v {
			switch r.Intn(5) {
			case 0:
			case 1:
				v[i] = 1
			default:
				v[i] = r.Float32()
			}
		}
		return v
	}
	igual := func(que string, n int, a, b []float32) {
		for i := range a {
			if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
				t.Fatalf("%s, %d píxeles, sitio %d: %v, no %v", que, n, i, a[i], b[i])
			}
		}
	}
	copia := func(v []float32) []float32 { return append([]float32(nil), v...) }
	for vez := range 2000 {
		n := r.Intn(70)
		d, s, cv, alfa := azar(4*n+8), azar(4*n), azar(n), r.Float32()
		if vez%3 == 0 {
			alfa = 1
		}
		if vez%2 == 0 {
			cv = nil
		}
		a, b := copia(d), copia(d)
		componerFilaNormal(a, s, cv, alfa)
		for x := range n { // de uno en uno no hay NEON
			var c []float32
			if cv != nil {
				c = cv[x:]
			}
			componerFilaNormal(b[4*x:], s[4*x:4*x+4], c, alfa)
		}
		igual("componerFilaNormal", n, a, b)
		a, b = copia(d), copia(d)
		hacia(a, s, alfa)
		for x := range n {
			hacia(b[4*x:], s[4*x:4*x+4], alfa)
		}
		igual("hacia", n, a, b)
		for x := range n { // premultiplicados, y alguno que se pasa de 1
			for c := range 3 {
				s[4*x+c] *= s[4*x+3]
			}
			if r.Intn(9) == 0 {
				s[4*x+3] *= 1.01
			}
		}
		a, b = copia(d), copia(d)
		componerPremul(a, s)
		for x := range n {
			componerPremul(b[4*x:], s[4*x:4*x+4])
		}
		igual("componerPremul", n, a, b)
		a, b = copia(d), copia(d)
		v := [4]float32(azar(4))
		sumarIgual(a[:4*n], &v)
		for x := range n {
			sumarIgual(b[4*x:4*x+4], &v)
		}
		igual("sumarIgual", n, a, b)
	}
}
