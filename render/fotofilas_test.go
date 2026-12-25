package render

import (
	"math"
	"testing"
)

// TestFotoPorFilas: una foto que se lee fila a fila se dibuja igual que entera en memoria, y escrita directamente en el
// lienzo, igual que compuesta.
func TestFotoPorFilas(t *testing.T) {
	const w, h, lw, lh = 23, 17, 90, 70
	for _, n := range []int{1, 3} {
		datos := make([]byte, n*w*h)
		for i := range datos {
			datos[i] = byte(i*i*7 + i*31)
		}
		f := &filasImagen{n: n, nueva: func() func(int, []byte) {
			return func(y int, dst []byte) { copy(dst, datos[y*n*w:]) }
		}}
		entera := &imagenDec{w: w, h: h, opaca: true, px: make([]float32, 4*w*h)}
		f.copiar(entera, w, h)
		filas := &imagenDec{w: w, h: h, opaca: true, bits: &filasBits{oct: f, w: w, h: h}}
		for _, k := range []float64{1, 4} { // suave y con las muestras a la vista
			for _, m := range []Matriz{{lw, 0, 0, lh, 0, 0}, {-lw - 8, 0, 0, -lh - 5, lw + 3, lh + 2}, {90, 60, -60, 90, 30, -30}} {
				inv, _ := m.Inversa()
				pinta := func(im *imagenDec, alfa float32, cov *Cobertura) []float32 {
					l := &Lienzo{R: IRect{0, 0, lw, lh}, P: make([]float32, 4*lw*lh)}
					l.Llenar(1, 1, 1)
					l.Componer(cov, l.R, Pintura{Fuente: &fuenteImagen{img: im, inv: inv, kx: k, ky: k}, Alfa: alfa})
					return l.P
				}
				llena := &Cobertura{R: IRect{0, 0, lw, lh}, A: make([]float32, lw*lh)}
				for i := range llena.A {
					llena.A[i] = 1
				}
				a := pinta(entera, 1, llena)
				for q, b := range [][]float32{pinta(entera, 1, nil), pinta(filas, 1, nil), pinta(filas, 1, llena)} {
					for i := range a {
						if math.Abs(float64(a[i]-b[i])) > 1e-5 {
							t.Fatalf("n=%d k=%v m=%v caso %d: %v y %v en %d", n, k, m, q, a[i], b[i], i)
						}
					}
				}
			}
		}
	}
}

func TestCubre(t *testing.T) {
	r := IRect{2, 3, 10, 12}
	for _, c := range []struct {
		m  Matriz
		si bool
	}{
		{Matriz{8, 0, 0, 9, 2, 3}, true}, {Matriz{-8, 0, 0, -9, 10, 12}, true}, {Matriz{0, 9, 8, 0, 2, 3}, true},
		{Matriz{7.9, 0, 0, 9, 2, 3}, false}, {Matriz{8, 0, 0, 9, 2.1, 3}, false}, {Matriz{40, 5, 5, 40, -10, -10}, false},
	} {
		if cubre(c.m, r) != c.si {
			t.Error(c.m, "debía dar", c.si)
		}
	}
}
