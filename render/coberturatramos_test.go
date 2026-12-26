package render

import (
	"math/rand"
	"testing"
)

// La cobertura por filas repetidas y rellenos de golpe es la de sumar cada subfila píxel a píxel.
func TestCoberturaTramosIgual(t *testing.T) {
	g := rand.New(rand.NewSource(7))
	for caso := range 400 {
		r := IRect{g.Intn(9) - 4, g.Intn(9) - 4, 0, 0}
		r.X1, r.Y1 = r.X0+1+g.Intn(150), r.Y0+1+g.Intn(40)
		tr := &tramos{sy0: r.Y0*SUB - g.Intn(6), ini: []int32{0}}
		tr.sy1 = r.Y1*SUB - g.Intn(6)
		var f []float64
		for sy := tr.sy0; sy < tr.sy1; sy++ {
			if f == nil || g.Intn(7) == 0 { // casi siempre, la misma que la anterior
				f = []float64{}
				for x := float64(r.X0) - 5 + g.Float64()*20; x < float64(r.X1)+5 && len(f) < 2*(1+caso%4); {
					b := x + g.Float64()*float64(r.W())
					f = append(f, x, b)
					x = b + 0.01 + g.Float64()*9
				}
			}
			tr.iv = append(tr.iv, f...)
			tr.ini = append(tr.ini, int32(len(tr.iv)))
		}
		if tr.sy1 < tr.sy0 {
			tr.sy1 = tr.sy0
		}
		c := tr.cobertura(r)
		w := r.W()
		for y := r.Y0; y < r.Y1; y++ {
			q := make([]float32, w)
			for sy := y * SUB; sy < (y+1)*SUB; sy++ {
				f := tr.fila(sy)
				for i := 0; i+1 < len(f); i += 2 {
					for x := range q {
						a, b := max(f[i], float64(r.X0+x)), min(f[i+1], float64(r.X0+x+1))
						if b > a {
							q[x] += float32((b - a) / SUB)
						}
					}
				}
			}
			for x, v := range q {
				if d := v - c.A[(y-r.Y0)*w+x]; d > 1e-6 || d < -1e-6 {
					t.Fatalf("caso %d, (%d, %d): %v, y tenía que ser %v", caso, x, y, c.A[(y-r.Y0)*w+x], v)
				}
			}
			ll := c.llenas[y-r.Y0]
			for x := ll[0]; x < ll[1]; x++ {
				if c.A[(y-r.Y0)*w+int(x)] < 1 {
					t.Fatalf("caso %d: fila %d, dice llena y no lo está en %d", caso, y, x)
				}
			}
		}
	}
}
