package render

import (
	"math"
	"math/rand"
	"testing"
)

// Muchas marcas del mismo color que se pisan tapan lo que su unión, y no más.
func TestMenudasUnion(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	negro, rojo := Color{}, Color{r: 1}
	pinta := func(it *Interprete, x, y, d float64, c *Color) {
		if !it.pintarDiminuto([]float64{x, y, x + d, y, x + d, y + d, x, y + d}, c, 1) {
			t.Fatal("no se pinta")
		}
	}
	for _, borde := range []float64{5.125, 5.5, 5.875} {
		a := NuevoLienzo(IRect{0, 0, 12, 12})
		a.Llenar(1, 1, 1)
		it := Interprete{dest: a}
		for range 40000 {
			d := 0.3
			pinta(&it, 1+r.Float64()*(borde-1-d), 1+r.Float64()*(9-d), d, &negro)
		}
		a.vaciarCola()
		for y := 2; y < 9; y++ {
			f := a.P[4*12*y:]
			if v := 1 - float64(f[4*5]); math.Abs(v-(borde-5)) > 0.07 {
				t.Errorf("borde en %v: tapa %.3f", borde, v)
			}
			if f[4*3] != 0 || f[4*6] != 1 {
				t.Errorf("borde en %v: %v dentro y %v fuera", borde, f[4*3], f[4*6])
			}
		}
	}
	// Otro color encima tapa lo suyo, y el primero otra vez encima vuelve a contar entero.
	a := NuevoLienzo(IRect{0, 0, 4, 4})
	a.Llenar(1, 1, 1)
	it := Interprete{dest: a}
	pinta(&it, 1, 1, 0.5, &negro)
	pinta(&it, 1, 1, 0.5, &rojo)
	pinta(&it, 1, 1, 0.5, &negro)
	a.vaciarCola()
	if v := a.P[4*5+1]; math.Abs(float64(v)-0.75*0.75*0.75) > 1e-3 {
		t.Errorf("tres colores alternados dejan %v", v)
	}
}
