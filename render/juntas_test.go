package render

import "testing"

// Dos rellenos lisos que comparten un lado inclinado: en la junta no asoma el fondo. Los que no lo comparten, o llevan algo
// pintado entre medias, se quedan como siempre.
func TestJuntas(t *testing.T) {
	defer func(v bool) { sinJuntas = v }(sinJuntas)
	dibuja := func(c string, sin bool) []byte {
		sinJuntas = sin
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
			form("/BBox [0 0 100 100]", c))
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, 100, 100, NuevasCaches())
	}
	// Rojo y azul sobre blanco: en la junta el verde es todo del fondo.
	verde := func(b []byte) (peor byte) {
		for y := 10; y < 90; y++ {
			for x := 10; x < 90; x++ {
				peor = max(peor, b[3*(y*100+x)+1])
			}
		}
		return peor
	}
	const (
		a  = "1 0 0 rg 0 0 m 40.3 0 l 58.8 100 l 0 100 l f "
		b  = "0 0 1 rg 40.3 0 m 100 0 l 100 100 l 58.8 100 l f "
		br = "0 0 1 rg 40.3 0 m 58.8 100 l 100 100 l 100 0 l f "
		re = "q .98 .17 -.17 .98 0 -10 cm 1 0 0 rg -50 -50 250 90.3 re f 0 0 1 rg -50 40.3 250 90 re f Q "
	)
	for i, c := range []string{a + b, a + br, b + a, re} {
		if v := verde(dibuja(c, false)); v > 2 {
			t.Errorf("caso %d: asoma el fondo, %d", i, v)
		}
		if v := verde(dibuja(c, true)); v < 40 {
			t.Errorf("caso %d: la prueba no prueba nada, %d", i, v)
		}
	}
	for i, c := range []string{
		a + "0 1 0 rg 30 30 40 40 re f " + b, // algo entre medias
		a + a,                                // la misma figura dos veces
		a + "0 0 1 rg 45.3 0 m 100 0 l 100 100 l 63.8 100 l f ", // separadas
		a + "/G gs q 0 0 50 50 re W n " + b + "Q",               // otro recorte
	} {
		if string(dibuja(c, false)) != string(dibuja(c, true)) {
			t.Errorf("caso suelto %d: no debería cambiar", i)
		}
	}
}
