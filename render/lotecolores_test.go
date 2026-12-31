package render

import (
	"math/rand"
	"testing"

	"gopdf/pdf"
)

// Los colores de una imagen de tintas con fórmula, calculados por lotes, son los mismos que uno a uno.
func TestLoteColores(t *testing.T) {
	f := &pdf.Stream{Dict: pdf.Dict{"FunctionType": 4, "Domain": pdf.Array{0, 1, 0, 1, 0, 1}, "Range": pdf.Array{0, 1, 0, 1, 0, 1}},
		Raw: []byte("{ 3 copy add add 100 mul sin abs 4 1 roll pop }")}
	d := &pdf.Doc{}
	esp := &esSeparacion{n: 3, alt: esRGB{}, f: LeerFuncion(d, f)}
	m := &muestrasImagen{n: 3, bpc: 8, esp: esp, dmin: []float64{0, 0, 0}, dmax: []float64{1, 1, 1}, maxv: 255}
	azar := rand.New(rand.NewSource(1))
	const w = 3000
	fila := make([]byte, 3*w)
	for i := range fila {
		fila[i] = byte(azar.Intn(20)) // muchos repetidos y muchos sitios compartidos
	}
	l := nuevoLoteColores(esp, 3)
	if l == nil {
		t.Fatal("no va por lotes")
	}
	vistos := make([]colorVisto, coloresVistos)
	for x := range w {
		if x%loteMuestras == 0 {
			l.hacer(m, fila, x, min(x+loteMuestras, w), vistos)
		}
		var c [3]float64
		for k := range c {
			c[k] = float64(fila[3*x+k]) / 255
		}
		r, g, b := esp.RGB(c[:])
		if q := l.color[x%loteMuestras]; q != [3]float32{r, g, b} {
			t.Fatalf("muestra %d: %v y no %v", x, q, [3]float32{r, g, b})
		}
	}
}
