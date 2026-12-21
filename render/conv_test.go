package render

import (
	"math"
	"math/rand"
	"testing"
)

func convViejo(P []float32, out []byte) {
	for i := 0; i < len(out)/3; i++ {
		a := P[4*i+3]
		for k := 0; k < 3; k++ {
			v := P[4*i+k] + (1 - a)
			out[3*i+k] = aByte(v)
		}
	}
}

func datosConv(n int) []float32 {
	r := rand.New(rand.NewSource(1))
	P := make([]float32, 4*n)
	esp := []float32{0, 1, -0.1, 1.5, float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), 0.5 / 255, 1.5 / 255, 254.5 / 255}
	for i := 0; i < n; i++ {
		a := r.Float32()
		if i%3 == 0 {
			a = 1
		}
		for k := 0; k < 3; k++ {
			P[4*i+k] = r.Float32() * a
			if i%97 == 0 {
				P[4*i+k] = esp[r.Intn(len(esp))]
			}
		}
		P[4*i+3] = a
	}
	return P
}

func TestConvIgual(t *testing.T) {
	n := 1 << 20
	P := datosConv(n)
	a, b := make([]byte, 3*n), make([]byte, 3*n)
	convViejo(P, a)
	convertirRGB(P, b)
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("pixel %d: %d vs %d (P %v)", i/3, a[i], b[i], P[4*(i/3):4*(i/3)+4])
		}
	}
}

func BenchmarkConvViejo(b *testing.B) {
	n := 1 << 20
	P := datosConv(n)
	out := make([]byte, 3*n)
	b.SetBytes(int64(n))
	for i := 0; i < b.N; i++ {
		convViejo(P, out)
	}
}

func BenchmarkConvNuevo(b *testing.B) {
	n := 1 << 20
	P := datosConv(n)
	out := make([]byte, 3*n)
	b.SetBytes(int64(n))
	for i := 0; i < b.N; i++ {
		convertirRGB(P, out)
	}
}
