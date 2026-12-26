package render

import (
	"testing"

	"gopdf/pdf"
)

// Anotaciones sin /AP: las dibuja quien lee.
func TestAnotacionesSinApariencia(t *testing.T) {
	bl, ro, az := [3]byte{255, 255, 255}, [3]byte{255, 0, 0}, [3]byte{0, 0, 255}
	for _, c := range []struct {
		anot string
		x, y int
		q    [3]byte
	}{
		{"/Subtype /Square /C [1 0 0] /IC [0 0 1] /BS << /W 10 >>", 15, 50, ro},
		{"/Subtype /Square /C [1 0 0] /IC [0 0 1] /BS << /W 10 >>", 50, 50, az},
		{"/Subtype /Circle /IC [0 0 1]", 50, 50, az},
		{"/Subtype /Circle /IC [0 0 1]", 12, 12, bl},
		{"/Subtype /Highlight /C [1 1 0] /QuadPoints [10 90 90 90 10 10 90 10]", 50, 50, [3]byte{255, 255, 0}},
		{"/Subtype /StrikeOut /C [1 0 0] /QuadPoints [10 90 90 90 10 10 90 10]", 50, 58, ro},
		{"/Subtype /Line /C [1 0 0] /L [10 50 90 50] /Border [0 0 6]", 50, 50, ro},
		{"/Subtype /Ink /C [1 0 0] /InkList [[10 50 90 50]] /BS << /W 6 >>", 50, 50, ro},
		{"/Subtype /Polygon /IC [0 0 1] /Vertices [10 10 90 10 90 90 10 90]", 50, 50, az},
		{"/Subtype /Square /IC [0 0 1] /AP << >>", 50, 50, bl},
		{"/Subtype /Square /IC [0 0 1] /F 2", 50, 50, bl},
		{"/Subtype /Text", 50, 50, bl},
		{"/Subtype /Link /C [1 0 0] /Border [0 0 6]", 8, 50, ro},
		{"/Subtype /Link /C [1 0 0] /Border [0 0 6]", 50, 50, bl},
		{"/Subtype /Link /C [1 0 0] /Border [0 0 0]", 10, 50, bl},
		{"/Subtype /Link /C [1 0 0]", 10, 50, bl},
		{"/Subtype /Link /C [1 0 0] /BS << /W 6 /S /U >>", 50, 87, ro},
		{"/Subtype /Link /C [1 0 0] /BS << /W 6 /S /U >>", 13, 50, bl},
	} {
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Rect [10 10 90 90] "+c.anot+" >>")
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		b := DibujarPagina(d, p, 100, 100, NuevasCaches())
		i := 3 * (c.y*100 + c.x)
		if [3]byte(b[i:i+3]) != c.q {
			t.Errorf("%s: en (%d, %d) sale %v y debe ser %v", c.anot, c.x, c.y, b[i:i+3], c.q)
		}
	}
}

// Una anotación se mezcla con la página ya puesta sobre el papel, también si la página usa otros modos de fusión.
func TestFusionDeAnotacion(t *testing.T) {
	d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
		form("/BBox [0 0 100 100] /Resources << /ExtGState << /D << /BM /Difference >> >> >>", "/D gs 1 1 0 rg 0 0 100 100 re f"))
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, aislada := range []bool{false, true} {
		if aislada {
			p.Recursos = pdf.Dict{"ExtGState": pdf.Dict{"X": pdf.Dict{"BM": pdf.Name("Screen")}}}
			p.Dict["Group"] = pdf.Dict{"S": pdf.Name("Transparency")}
		}
		b := DibujarPagina(d, p, 100, 100, NuevasCaches())
		if q := [3]byte(b[3*5050 : 3*5050+3]); q != [3]byte{0, 0, 255} {
			t.Errorf("aislada %v: sale %v y debe ser azul", aislada, q)
		}
	}
}

// La página es un grupo aislado, lo diga con /Group o no: donde aún no hay nada, el color sale tal cual con cualquier
// modo de fusión.
func TestFusionSobreNada(t *testing.T) {
	for _, grupo := range []bool{false, true} {
		d := pdfAnotaciones(t, "")
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		p.Recursos = pdf.Dict{"ExtGState": pdf.Dict{"D": pdf.Dict{"BM": pdf.Name("Difference")}}}
		p.Dict["Contents"] = &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("/D gs 1 0 0 rg 0 0 50 100 re f 0 0 25 100 re f")}
		quiero := map[int][3]byte{12: {0, 0, 0}, 40: {255, 0, 0}, 75: {255, 255, 255}}
		if grupo {
			p.Dict["Group"] = pdf.Dict{"S": pdf.Name("Transparency")}
		}
		b := DibujarPagina(d, p, 100, 100, NuevasCaches())
		for x, q := range quiero {
			if v := [3]byte(b[3*(5000+x) : 3*(5000+x)+3]); v != q {
				t.Errorf("grupo %v, en x=%d sale %v y debe ser %v", grupo, x, v, q)
			}
		}
	}
}
