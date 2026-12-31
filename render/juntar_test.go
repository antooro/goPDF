package render

import (
	"math"
	"math/rand"
	"testing"
)

// Las dos partes de una página en tintas se juntan igual de cuatro en cuatro que píxel a píxel.
func TestJuntarTintas(t *testing.T) {
	if !hayJuntarN {
		t.Skip("no hay código nativo")
	}
	azar := rand.New(rand.NewSource(3))
	const n = 5000
	a, b := make([]float32, 4*n), make([]float32, 4*n)
	for i := 0; i < 4*n; i += 4 {
		if i > 0 && azar.Intn(3) == 0 { // repetidos
			copy(a[i:i+4], a[i-4:])
			copy(b[i:i+4], b[i-4:])
			continue
		}
		o := []float32{0, 1, azar.Float32()}[azar.Intn(3)]
		k := azar.Float32() * o * 1.02
		for c := range 3 {
			a[i+c], b[i+c] = azar.Float32()*o*1.02, k
		}
		a[i+3], b[i+3] = o, o
	}
	x := append([]float32(nil), a...)
	tintaCMYK.juntarPixeles(a, b)
	tintaCMYK.juntarUnoAUno(x, b)
	for i := range a {
		if d := math.Abs(float64(a[i] - x[i])); !(d < 2e-5) {
			t.Fatalf("en %d, %v y no %v", i, a[i], x[i])
		}
	}
}

// Un degradado radial por filas da lo mismo que punto a punto.
func TestFilaRadial(t *testing.T) {
	azar := rand.New(rand.NewSource(4))
	lut := new(tablaDegradado)
	for i := range lut {
		lut[i] = azar.Float32()
	}
	rapidas := 0
	for range 400 {
		g := &fuenteGradiente{inv: Matriz{0.7, 0.1, -0.2, 0.9, 3, -5}, tipo: 3, lut: lut, t1: 1, ext: [2]bool{azar.Intn(2) == 0, azar.Intn(2) == 0}}
		for k := range 6 {
			g.c[k] = float64(azar.Intn(60))
		}
		fila := make([]float32, 4*80)
		if !g.filaRadial(20.5, 0, 80, len(lut)/3-1, fila) {
			continue
		}
		rapidas++
		for x := range 80 {
			u, v := g.inv.Aplicar(float64(x)+0.5, 20.5)
			s, ok := g.parametro(u, v)
			if ok != (fila[4*x+3] == 1) {
				t.Fatalf("%v en %d: %v", g.c, x, ok)
			}
			if k := int(s*float64(len(lut)/3-1) + 0.5); ok && [3]float32(fila[4*x:]) != [3]float32(lut[3*k:]) {
				t.Fatalf("%v en %d: otro color", g.c, x)
			}
		}
	}
	if rapidas < 50 {
		t.Fatal("casi ninguna va por el camino corto:", rapidas)
	}
}
