package render

import (
	"fmt"
	"math"
	"testing"

	"gopdf/pdf"
)

// Con transparencia, B pinta un solo objeto: bajo el trazo se ve el fondo y no el relleno. Sin ella, nada cambia.
func TestRellenoYTrazo(t *testing.T) {
	// Cuadrado de 40 a 160 con un trazo de 40: el borde izquierdo cubre de 20 a 60, medio fuera y medio dentro.
	const dib = "1 1 1 rg 0 0 100 100 re f /G gs 1 0 0 rg 0 0 1 RG 20 w 30 30 40 40 re %s"
	for _, c := range []struct {
		op, gs              string
		fuera, borde, medio [3]byte // en el trazo por fuera y por dentro del relleno, y en el centro
	}{
		{"B", "/CA .5 /ca .5", [3]byte{128, 128, 255}, [3]byte{128, 128, 255}, [3]byte{255, 128, 128}},
		{"B*", "/CA .5 /ca 1", [3]byte{128, 128, 255}, [3]byte{128, 128, 255}, [3]byte{255, 0, 0}},
		{"b", "/CA 1 /ca 1 /BM /Multiply", [3]byte{0, 0, 255}, [3]byte{0, 0, 255}, [3]byte{255, 0, 0}},
		{"b*", "/CA 1 /ca .5", [3]byte{0, 0, 255}, [3]byte{0, 0, 255}, [3]byte{255, 128, 128}},
	} {
		d := pdfAnotaciones(t, "5 0 R",
			"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
			form("/BBox [0 0 100 100] /Resources << /ExtGState << /G << "+c.gs+" >> >> >>", fmt.Sprintf(dib, c.op)))
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		b := DibujarPagina(d, p, 100, 100, NuevasCaches())
		for _, q := range []struct {
			x int
			v [3]byte
		}{{24, c.fuera}, {36, c.borde}, {50, c.medio}} {
			i := 3 * (50*100 + q.x)
			for k := range 3 {
				if e := int(b[i+k]) - int(q.v[k]); e < -1 || e > 1 {
					t.Errorf("%s %s: en x=%d sale %v y debe ser %v", c.op, c.gs, q.x, b[i:i+3], q.v)
					break
				}
			}
		}
	}
}

// Un trazo translúcido que cubre medio píxel: en esa mitad se ve el fondo por debajo, y en la otra, el relleno entero.
func TestRellenoYTrazoAMedias(t *testing.T) {
	rec := pdf.Dict{"ExtGState": pdf.Dict{"G": pdf.Dict{"CA": 0.5}, "H": pdf.Dict{"CA": 0.5, "ca": 0.5}}}
	for gs, bien := range map[string][3]float64{
		// El borde del trazo cae en x = 12,5. Fondo rojo, relleno verde, trazo azul.
		"G": {0.25, 0.5, 0.25}, "H": {0.5, 0.25, 0.25},
	} {
		l := lienzoCon(40, 20, "1 0 0 rg 0 0 40 20 re f /"+gs+" gs 0 1 0 rg 0 0 1 RG 5 w 10 -20 60 60 re B", rec)
		for i, v := range bien {
			if g := float64(l.P[4*(10*40+12)+i]); math.Abs(g-v) > 0.01 {
				t.Errorf("%s: %v; tenía que ser %v", gs, l.P[4*(10*40+12):][:3], bien)
				break
			}
		}
	}
}
