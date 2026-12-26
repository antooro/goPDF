package render

import (
	"math"
	"math/rand"
	"testing"
)

// La convolución vectorial da lo mismo que la de Go con cualquier ancho, y no escribe de más.
func TestConvolucionar(t *testing.T) {
	g := rand.New(rand.NewSource(1))
	const aw, ah, base = 60, 9, 4 * (4*60 + 5)
	src := make([]float32, 4*aw*ah)
	for i := range src {
		src[i] = g.Float32()
	}
	var tomas []toma
	for j := -4; j <= 4; j++ {
		for i := -5; i <= 5; i += 2 {
			tomas = append(tomas, toma{16 * (j*aw + i), (g.Float32() - 0.45) / 50})
		}
	}
	for n := range 46 {
		a, b := make([]float32, 4*n+4), make([]float32, 4*n+4)
		for i := range a {
			a[i], b[i] = 7, 7
		}
		convolucionar(a[:4*n], src, base, tomas)
		convolucionarGo(b[:4*n], src, base, tomas)
		for i := range a {
			if math.Abs(float64(a[i]-b[i])) > 1e-5 {
				t.Fatalf("n=%d i=%d: %v y %v", n, i, a[i], b[i])
			}
		}
	}
}

func BenchmarkConvolucionar(b *testing.B) {
	o, src := make([]float32, 4*800), make([]float32, 4*900*9)
	tomas := make([]toma, 32)
	for i := range tomas {
		tomas[i] = toma{16 * ((i/4-4)*900 + i%4), 1.0 / 32}
	}
	b.SetBytes(800)
	for b.Loop() {
		convolucionar(o, src, 4*(900*4+8), tomas)
	}
}
