package render

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Las cuentas en ensamblador dan lo mismo que las de Go, y estas, lo mismo que componer un lienzo.
func TestComponerPuntos(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const n = 64
	color := func() (p [4]float32) {
		a := [6]float32{0, 1, 1, r.Float32(), r.Float32(), 1e-7}[r.IntN(6)]
		for i := range 3 {
			p[i] = a * [4]float32{0, 1, r.Float32(), r.Float32()}[r.IntN(4)]
		}
		p[3] = a
		return p
	}
	for _, modo := range []Fusion{FNormal, FMultiply, FScreen, FDifference, FLuminosity, FHardLight, FHue} {
		for vez := range 50 {
			s, g := NuevoLienzo(IRect{0, 0, n, n}), NuevoLienzo(IRect{0, 0, n, n})
			m := &Cobertura{R: s.R, A: make([]float32, n*n)}
			for i := range n * n {
				a, b := color(), color()
				copy(s.P[4*i:], a[:])
				copy(g.P[4*i:], b[:])
				m.A[i] = [3]float32{0, 1, r.Float32()}[r.IntN(3)]
			}
			if vez%2 == 0 {
				m = nil
			}
			otro := NuevoLienzo(g.R)
			copy(otro.P, g.P)
			enGo := NuevoLienzo(g.R)
			copy(enGo.P, g.P)
			alfa := [2]float32{1, 0.7}[vez/2%2]
			otro.ComponerLienzo(s, alfa, modo, m, g.R)
			g.componerPuntos(s, Identidad, alfa, modo, m, g.R)
			for y := range n {
				mk := make([]float32, n)
				for i := range mk {
					if mk[i] = 1; m != nil {
						mk[i] = m.A[y*n+i]
					}
				}
				f := filaPuntos{d: &enGo.P[4*n*y], s: &s.P[0], mk: &mk[0], n: n, v: int64(y) << 32, du: 1 << 32, sw: n, alfa: alfa}
				f.componerGo(modo)
			}
			for i := range g.P {
				if math.Abs(float64(g.P[i]-otro.P[i])) > 2e-5 || math.Abs(float64(enGo.P[i]-otro.P[i])) > 2e-5 {
					j := i &^ 3
					t.Fatalf("modo %d, canal %d: %v en ensamblador, %v en Go y %v con el lienzo (de %v)", modo, i&3, g.P[j:j+4], enGo.P[j:j+4], otro.P[j:j+4], s.P[j:j+4])
				}
			}
		}
	}
}
