package render

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// Agujas tangentes a una circunferencia: por dentro del filo no hay nada y por fuera se amontonan en un mismo sentido, no
// al azar. La cobertura tiene que parecerse a la unión exacta también ahí.
func TestFinoEnvolvente(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	var ps []Polilinea
	for range 60000 {
		a := r.Float64() * 2 * math.Pi
		c, s := math.Cos(a), math.Sin(a)
		x, y := 100+50*c, 100+50*s
		ps = append(ps, Polilinea{P: []float64{x - 60*s, y + 60*c, x + 60*s, y - 60*c, x + 60*s + 0.01*c, y - 60*c + 0.01*s}, Cerrada: true})
	}
	if !geometriaFina(ps) || solapeFino(ps) >= maxSinSolape {
		t.Fatal("no se ve fino y con solapes")
	}
	lim := IRect{0, 0, 200, 200}
	l := NuevasLineas()
	LineasRelleno(ps, l)
	cov := RasterizarModo(l, lim, modoDensidad)
	error := func() (e float64) {
		n := 0
		for y := 90; y < 110; y += 4 {
			u := unionFila(ps, y, 200, 32)
			for x := 40; x < 160; x++ {
				v := 0.0
				if i := x - cov.R.X0; i >= 0 && i < cov.R.W() {
					v = float64(cov.A[(y-cov.R.Y0)*cov.R.W()+i])
				}
				e += math.Abs(v - u[x])
				n++
			}
		}
		return e / float64(n)
	}
	antes := error()
	corregirSolapes(ps, cov)
	e := error()
	t.Logf("error medio %.4f; con la densidad sola, %.4f", e, antes)
	if e > 0.01 || e > antes/2 {
		t.Errorf("error medio %.4f (con la densidad sola, %.4f)", e, antes)
	}
}

func TestOrdenarCortes(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, n := range []int{0, 1, 511, 512, 5000} {
		c := make([]corteLinea, n)
		for i := range c {
			c[i] = corteLinea(r.Uint32())
		}
		q := slices.Clone(c)
		slices.Sort(q)
		if !slices.Equal(ordenarCortes(c, make([]corteLinea, n)), q) {
			t.Errorf("%d cortes mal ordenados", n)
		}
	}
}

// Muchísimas agujas al azar: basta medir unas pocas líneas, y la cobertura se sigue pareciendo a la unión exacta.
func TestFinoDensos(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	var ps []Polilinea
	for range 40000 {
		a := r.Float64() * 2 * math.Pi
		c, s := math.Cos(a), math.Sin(a)
		x, y := r.Float64()*120, r.Float64()*120
		q := []float64{x - 60*c, y - 60*s, x + 60*c, y + 60*s, x + 60*c - 0.001*s, y + 60*s + 0.001*c}
		// Y otra casi encima, para que la unión no sea la de piezas independientes.
		ps = append(ps, Polilinea{P: q, Cerrada: true}, Polilinea{P: slices.Clone(q), Cerrada: true})
	}
	lim := IRect{0, 0, 120, 120}
	l := NuevasLineas()
	LineasRelleno(ps, l)
	cov := RasterizarModo(l, lim, modoDensidad)
	if !muchosCortes(ps, cov.R) {
		t.Fatal("no son muchos cortes")
	}
	error := func() (e float64) {
		n := 0
		for y := 21; y < 100; y += 13 {
			u := unionFila(ps, y, 120, 32)
			for x := 20; x < 100; x++ {
				e += math.Abs(float64(cov.A[(y-cov.R.Y0)*cov.R.W()+x-cov.R.X0]) - u[x])
				n++
			}
		}
		return e / float64(n)
	}
	antes := error()
	if !corregirDensos(ps, cov) {
		t.Fatal("no se fía de los vecinos")
	}
	if e := error(); e > 0.01 || e > antes/5 {
		t.Errorf("error medio %.4f (con la densidad sola, %.4f)", e, antes)
	} else {
		t.Logf("error medio %.4f; con la densidad sola, %.4f", e, antes)
	}
}
