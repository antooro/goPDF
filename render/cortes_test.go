package render

import (
	"math"
	"math/rand"
	"testing"
)

// Las sumas por cortes son la media por áreas, también con la fila leída a pedazos y con el eje del revés.
func TestCortes(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	for prueba := 0; prueba < 3000; prueba++ {
		w, n := 1+rnd.Intn(300), 1+2*rnd.Intn(2)
		var c *cortesEje
		if prueba%4 == 0 {
			c = cortesBloques(w, 1+rnd.Intn(w+3))
		} else {
			paso := 1.01 + rnd.Float64()*9 // muestras por píxel
			px := int(math.Ceil(float64(w)/paso)) + 1
			a, b := -rnd.Float64()*paso/float64(w), paso/float64(w)
			if prueba%4 == 1 {
				a, b = 1-a, -b
			}
			var inv bool
			if c, inv = cortesExactos(w, px, a, b); inv != (b < 0) {
				t.Fatal("sentido")
			}
		}
		if c.e[0] != 0 || c.e[c.n()] != int64(w)*unCorte {
			t.Fatalf("no cubre el eje: %v", c.e)
		}
		fila := make([]byte, w*n)
		rnd.Read(fila)
		acc := make([]uint64, c.n()*n)
		for i := 0; i < len(fila); {
			j := min(len(fila), i+1+rnd.Intn(len(fila)))
			c.sumarFila(fila[i:j], i, n, acc)
			i = j
		}
		quiero := make([]uint64, len(acc))
		for x := 0; x < w; x++ {
			o, p, q := int(c.de[x]), c.p[x], c.siguiente(x)
			if p+q != unCorte {
				t.Fatalf("w=%d muestra %d repartida %d+%d", w, x, p, q)
			}
			for k := 0; k < n; k++ {
				quiero[o*n+k] += uint64(fila[x*n+k]) * uint64(p)
				if q > 0 {
					quiero[(o+1)*n+k] += uint64(fila[x*n+k]) * uint64(q)
				}
			}
		}
		for i := range acc {
			if acc[i] != quiero[i] {
				t.Fatalf("w=%d n=%d suma %d: %d, quiero %d", w, n, i, acc[i], quiero[i])
			}
		}
	}
}
