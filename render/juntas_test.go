package render

import (
	"fmt"
	"testing"
)

// Un patrón de celdas pegadas y giradas, cada una pintada entera de un color, no deja ver entre ellas lo de detrás.
func TestJuntasPatron(t *testing.T) {
	st := func(dic, c string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(c), c)
	}
	for _, giro := range []string{".8 .1 -.1 .8 3.3 4.4", ".5 .5 -.5 .5 0 0", ".73 0 .2 .81 1.1 .7"} {
		// Fondo y, encima, otro relleno que acaba en el mismo borde.
		pat := st("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 40 30] /XStep 40 /YStep 30 /Resources << >> /Matrix ["+giro+"]",
			"1 1 0 rg 0 0 40 30 re f 0 0 0.5 rg 0 0 40 30 re f")
		f := form("/BBox [0 0 100 100] /Resources << /Pattern << /P 7 0 R >> >>",
			"1 0 0 rg 0 0 100 100 re f /Pattern cs /P scn 0 0 100 100 re f")
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, pat)
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		const lado = 700
		b := DibujarPagina(d, p, lado, lado, NuevasCaches())
		n := len(b) / (lado * lado)
		for y := 5; y < lado-5; y++ {
			for x := 5; x < lado-5; x++ {
				if o := b[n*(y*lado+x):]; o[0] > 3 || o[1] > 3 {
					t.Fatalf("giro %s: en %d,%d se ve lo de detrás: %v", giro, x, y, o[:3])
				}
			}
		}
	}
}
