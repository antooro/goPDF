package render

import (
	"math"
	"testing"
)

// senoRapido oscila muchas veces dentro de un píxel; su media es 0,5.
type senoRapido struct{}

func (senoRapido) NumSalidas() int { return 1 }
func (senoRapido) Eval(in, out []float64) {
	out[0] = 0.5 + 0.5*math.Cos(2*math.Pi*in[0]) // con una muestra por píxel, siempre en el mismo punto
}

func TestSombreadoDeFuncionPromedia(t *testing.T) {
	f := &fuenteFuncion{n: 4, inv: Matriz{0.25, 0, 0, 0.25, 0, 0}, dom: [4]float64{0, 100, 0, 8}, f: senoRapido{}, esp: esGray{}}
	out := make([]float32, 4*10*10)
	f.Filas(0, 10, 0, 10, out)
	for i := 0; i < 80; i++ {
		if math.Abs(float64(out[4*i])-0.5) > 1e-6 || out[4*i+3] != 1 {
			t.Fatalf("píxel %d: %v", i, out[4*i:4*i+4])
		}
	}
	if out[4*85+3] != 0 {
		t.Fatal("pinta fuera del dominio")
	}
	if n := muestrasFuncion(1000 * 1000); n != 1 {
		t.Fatalf("una página entera, con %d muestras", n)
	}
}
