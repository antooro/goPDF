package render

import (
	"math"
	"math/rand"
	"testing"
)

// Saltarse las filas limpias no cambia nada: en las que lo son, la suma de áreas ya es lo que cubre de verdad.
func TestFilasLimpias(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	const lado, fino = 40, 64
	vistas := 0
	for range 60 {
		// Dos cuadriláteros altos, que se pisan o no.
		var ps []Polilinea
		for range 2 {
			x, a := 2+r.Float64()*25, 2+r.Float64()*9
			p := []float64{x, 1.3, x + a, 2.1, x + a + r.Float64()*4 - 2, 38.2, x + r.Float64()*4 - 2, 37.4}
			if r.Intn(2) == 0 {
				p[2], p[3], p[6], p[7] = p[6], p[7], p[2], p[3]
			}
			ps = append(ps, Polilinea{P: p, Cerrada: true})
		}
		l := NuevasLineas()
		LineasRelleno(ps, l)
		var f filasLimpias
		f.mirar(l.S, 0, 0, lado, lado)
		cov := Rasterizar(l, IRect{0, 0, lado, lado}, false)
		for y := range lado {
			if !f.limpias[y] {
				continue
			}
			for x := range lado {
				n := 0
				for k := range fino * fino {
					px, py := float64(x)+(float64(k%fino)+0.5)/fino, float64(y)+(float64(k/fino)+0.5)/fino
					v := 0
					for i := 0; i < len(l.S); i += 4 {
						ax, ay, bx, by := l.S[i], l.S[i+1], l.S[i+2], l.S[i+3]
						if (ay <= py) != (by <= py) && ax+(py-ay)*(bx-ax)/(by-ay) < px {
							if by > ay {
								v++
							} else {
								v--
							}
						}
					}
					if v != 0 {
						n++
					}
				}
				hay := 0.
				if cov != nil && x >= cov.R.X0 && x < cov.R.X1 && y >= cov.R.Y0 && y < cov.R.Y1 {
					hay = float64(cov.A[(y-cov.R.Y0)*cov.R.W()+x-cov.R.X0])
				}
				if q := float64(n) / (fino * fino); math.Abs(hay-q) > 0.03 {
					t.Fatalf("píxel (%d, %d): %g y es %g", x, y, hay, q)
				}
				if n > 0 {
					vistas++
				}
			}
		}
	}
	if vistas < 1000 {
		t.Errorf("solo %d píxeles en filas limpias", vistas)
	}
}
