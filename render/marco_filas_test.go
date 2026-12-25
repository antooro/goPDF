package render

import (
	"math/rand"
	"testing"
)

// lleno con los tramos por fila dice lo mismo que mirar todos los píxeles.
func TestLlenoFilas(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	for range 300 {
		w, h := 1+r.Intn(30), 1+r.Intn(20)
		c := &Cobertura{R: IRect{3, 5, 3 + w, 5 + h}, A: make([]float32, w*h)}
		for i := range c.A {
			if c.A[i] = 1; r.Intn(12) == 0 {
				c.A[i] = r.Float32()
			}
		}
		rc := &Recorte{R: c.R, Cov: c}
		for range 200 {
			x, y := r.Intn(w+6), 2+r.Intn(h+6)
			q := IRect{x, y, x + 1 + r.Intn(6), y + 1 + r.Intn(4)}
			quiero := true
			d := q.Interseca(c.R)
			for y := d.Y0; y < d.Y1; y++ {
				for x := d.X0; x < d.X1; x++ {
					quiero = quiero && c.A[(y-5)*w+x-3] >= 1
				}
			}
			if rc.lleno(q) != quiero {
				t.Fatalf("%v en %v: %v", q, c.R, !quiero)
			}
		}
	}
}
