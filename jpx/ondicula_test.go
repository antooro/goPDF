package jpx

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// Los núcleos vectoriales dan lo mismo que los de Go, con cualquier longitud y sin salirse.
func TestNucleos(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for n := 0; n < 70; n++ {
		ent := func() []int32 {
			s := make([]int32, n+3)
			for i := range s {
				s[i] = int32(r.Uint32()) >> uint(r.Intn(20))
			}
			return s
		}
		flo := func() []float32 {
			s := make([]float32, n+3)
			for i := range s {
				s[i] = float32(r.NormFloat64() * math.Pow(10, float64(r.Intn(6))))
			}
			return s
		}
		p, q, a := ent(), ent(), ent()
		b := slices.Clone(a)
		bajas53(a[1:n+1], p[1:], q[2:])
		bajas53Go(b[1:n+1], p[1:], q[2:])
		altas53(a[1:n+1], q[1:], p[2:])
		altas53Go(b[1:n+1], q[1:], p[2:])
		if !slices.Equal(a, b) {
			t.Fatalf("5/3 con %d muestras: %v, quiero %v", n, a, b)
		}
		fp, fq, fa := flo(), flo(), flo()
		fb := slices.Clone(fa)
		elevar97(fa[1:n+1], fp[1:], fq[2:], -1.586)
		elevar97Go(fb[1:n+1], fp[1:], fq[2:], -1.586)
		escalar97(fa[1:n+1], k97)
		escalar97Go(fb[1:n+1], k97)
		if !slices.Equal(fa, fb) {
			t.Fatalf("9/7 con %d muestras: %v, quiero %v", n, fa, fb)
		}
	}
}
