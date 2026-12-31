package render

import (
	"math"
	"slices"
	"testing"
	"time"
)

// Contados por celdas, los intervalos de un trazado son los de siempre redondeados a un octavo de píxel.
func TestTramosPorCeldas(t *testing.T) {
	const lado = 100
	lim := IRect{0, 0, lado, lado}
	for _, parImpar := range []bool{false, true} {
		var p []float64
		for i := range 40 {
			p = append(p, float64(i*37%101)*1.3-9, float64(i*53%97)*1.2-8)
		}
		ps := []Polilinea{{P: p}}
		a := tramosDeTrazado(ps, lim, parImpar, 0, lado*SUB, nil)
		b := &tramos{sy0: a.sy0, sy1: a.sy1, ini: make([]int32, len(a.ini))}
		b.tramosPorCeldas(ps, lim, parImpar)
		dentro := func(t *tramos, y int, x float64) bool {
			f := t.fila(y)
			for i := 0; i+1 < len(f); i += 2 {
				if x >= f[i] && x < f[i+1] {
					return true
				}
			}
			return false
		}
		cerca := func(f []float64, x float64) bool {
			for _, v := range f {
				if math.Abs(v-x) < 0.08 {
					return true
				}
			}
			return false
		}
		for y := a.sy0; y < a.sy1; y++ {
			for x := 0.03; x < lado; x += 0.11 {
				if dentro(a, y, x) != dentro(b, y, x) && !cerca(a.fila(y), x) && !cerca(b.fila(y), x) {
					t.Fatalf("fila %d, x %g: %v y %v", y, x, a.fila(y), b.fila(y))
				}
			}
		}
	}
}

// Un trazado que pasa cien mil veces por el mismo sitio cubre lo que una vez, y cuesta poco más.
func TestTramosPorCeldasRepetidos(t *testing.T) {
	const lado, veces = 400, 60001
	lim := IRect{0, 0, lado, lado}
	var una, muchas []float64
	for i := range 40 {
		una = append(una, float64(i*37%101)*5-9, float64(i*53%97)*5-8)
	}
	for range veces {
		muchas = append(muchas, una...)
	}
	for _, parImpar := range []bool{false, true} {
		a := tramosDeTrazado([]Polilinea{{P: una}}, lim, parImpar, 0, lado*SUB, nil)
		hacer := func(p []float64) *tramos {
			b := &tramos{sy0: a.sy0, sy1: a.sy1, ini: make([]int32, len(a.ini))}
			b.tramosPorCeldas([]Polilinea{{P: p}}, lim, parImpar)
			return b
		}
		t0 := time.Now()
		b := hacer(muchas)
		if x := time.Since(t0); x > time.Second {
			t.Errorf("tarda %v", x)
		}
		if c := hacer(una); !slices.Equal(b.iv, c.iv) || !slices.Equal(b.ini, c.ini) {
			t.Error("no sale lo mismo")
		}
	}
}
