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

// Dentro de la tesela y a caballo de su borde sale lo mismo.
func TestMuestraCubica(t *testing.T) {
	const w, h = 9, 7
	a := &tesela{w: w, h: h, px: make([]float32, 4*w*h)}
	b := &tesela{w: 2 * w, h: 2 * h, px: make([]float32, 16*w*h)}
	for i := range a.px {
		a.px[i] = float32(i*7919%101) / 100
	}
	for y := range 2 * h {
		for x := range 2 * w {
			copy(b.px[4*(2*w*y+x):][:4], a.px[4*(w*(y%h)+x%w):])
		}
	}
	for i := range 2000 {
		u, v := float64(i*31%900)/100, float64(i*17%700)/100
		var p, q [4]float32
		q = b.muestraCubica(u+w-2, v+h-2)
		p = a.muestraCubica(math.Mod(u+w-2, w), math.Mod(v+h-2, h))
		for k := range p {
			if math.Abs(float64(p[k]-q[k])) > 1e-4 {
				t.Fatalf("%v,%v: %v y %v", u, v, p, q)
			}
		}
	}
}
