package render

import (
	"math"
	"testing"
)

// Una celda girada, a rayas, se lee como la media exacta de cada píxel: interpolar la tesela no la emborrona.
func TestTeselaGiradaSinEmborronar(t *testing.T) {
	const lado, f = 10.0, 2 // píxeles de la celda y texeles por píxel
	n := int(lado * f)
	tes := &tesela{w: n, h: n, px: make([]float32, 4*n*n)}
	for i := range n * n {
		var v float32
		if i%n < n/2 {
			v = 1
		}
		copy(tes.px[4*i:], []float32{v, v, v, 1})
	}
	sen, cos := math.Sincos(0.5)
	inv := Matriz{cos, sen, -sen, cos, 0.3, 0.7}
	fu := &fuenteTesela{t: tes, inv: inv, xs: lado, ys: lado, n: muestrasTesela(f)}
	fu.filtrada = fu.filtrar()
	out := make([]float32, 4*40)
	suma := 0.0
	for y := range 40 {
		fu.Fila(y, 0, 40, out)
		for x := range 40 {
			const m = 64
			dentro := 0
			for k := range m * m {
				u, _ := inv.Aplicar(float64(x)+(float64(k%m)+0.5)/m, float64(y)+(float64(k/m)+0.5)/m)
				if u /= lado; u-math.Floor(u) < 0.5 {
					dentro++
				}
			}
			suma += math.Abs(float64(out[4*x]) - float64(dentro)/(m*m))
		}
	}
	if e := suma / 1600 * 255; e > 1.8 {
		t.Errorf("error medio %.3f niveles", e)
	}
}
