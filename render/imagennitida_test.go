package render

import (
	"math"
	"testing"
)

// Estirar cada fila una vez da lo mismo que calcular cada píxel, también fuera de la imagen y con cualquier signo.
func TestFilaNitida(t *testing.T) {
	const w, h = 7, 5
	im := &imagenDec{w: w, h: h, opaca: true, px: make([]float32, 4*w*h)}
	for i := range im.px {
		im.px[i] = float32(i*7919%256) / 255
		if i%4 == 3 {
			im.px[i] = 1
		}
	}
	for _, m := range []Matriz{{31.3, 0, 0, 20.7, 4.2, 3.6}, {-29.1, 0, 0, -40, 40.5, 47}, {200, 0, 0, 16, -70.3, 2}} {
		inv, _ := m.Inversa()
		nueva := func() *fuenteImagen {
			return &fuenteImagen{img: im, inv: inv, kx: max(1.001, math.Abs(m[0])/w), ky: max(1.001, math.Abs(m[3])/h)}
		}
		f := nueva()
		a, b := make([]float32, 4*50), make([]float32, 4*50)
		rapidas := 0
		for y := range 50 {
			nueva().Fila(y, 0, 50, a) // la primera vez, píxel a píxel
			if f.filaNitida(y, 0, 50, b) {
				rapidas++
				for i := range a {
					if d := math.Abs(float64(a[i] - b[i])); d > 1e-5 {
						t.Fatalf("%v, fila %d, valor %d: %v y %v", m, y, i, a[i], b[i])
					}
				}
			}
		}
		if rapidas < 25 {
			t.Errorf("%v: solo %d filas estiradas", m, rapidas)
		}
	}
}
