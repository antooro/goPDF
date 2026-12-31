package render

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

func TestContornoT3(t *testing.T) {
	bien := func(s string, ops int) {
		t.Helper()
		if tr, par := leerContornoT3([]byte(s)); tr == nil || len(tr.Ops) != ops || par != strings.HasSuffix(s, "*") {
			t.Errorf("%q: sale %v", s, tr)
		}
	}
	bien("500 0 0 0 10 10 d1\n1 2 m 3 4 l 5 6 7 8 9 10 c h f", 4)
	bien("500 0 0 0 10 10 d1 q 2 0 0 2 1 1 cm 1 2 m 3 4 l 5 5 l f Q", 3)
	bien("9 0 0 0 1 1 d1 1 2 m 3 4 l f*", 2)
	if tr, _ := leerContornoT3([]byte("9 0 0 0 1 1 d1 q 2 0 0 3 1 1 cm 1 2 m 3 4 l 5 5 l f Q")); tr.P[0] != 3 || tr.P[1] != 7 {
		t.Errorf("sin aplicar cm: %v", tr.P)
	}
	for _, s := range []string{
		"", "1 0 d0 1 2 m 3 4 l 5 5 l f", // con sus colores
		"9 0 0 0 1 1 d1 1 0 0 rg 1 2 m 3 4 l f",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l f 1 2 m 3 4 l f",
		"9 0 0 0 1 1 d1 3 4 l f*",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l S",
		"9 0 0 0 1 1 d1 1 2 m 3 l f",
		"9 0 0 0 1 1 d1 q 2 0 0 2 0 0 cm Q 1 2 m 3 4 l f",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l f /X Do",
		"9 0 0 0 1 1 d1 BI /W 1 ID x EI",
		"9 0 0 0 1 1 d1 % nota\n 1 2 m 3 4 l f",
	} {
		if tr, _ := leerContornoT3([]byte(s)); tr != nil {
			t.Errorf("%q no es solo un contorno", s)
		}
	}
}

// paginaDe abre un PDF hecho a mano con esos objetos (del 5 en adelante) y pinta su página, de contenido c.
func paginaDe(t *testing.T, pagina, c string, w, h int, objs ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	fmt.Fprintf(&b, "%%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n"+
		"3 0 obj << /Type /Page /Parent 2 0 R /Contents 4 0 R %s >> endobj\n4 0 obj << /Length %d >> stream\n%s\nendstream endobj\n", pagina, len(c), c)
	for i, o := range objs {
		fmt.Fprintf(&b, "%d 0 obj %s endobj\n", 5+i, o)
	}
	b.WriteString("trailer << /Root 1 0 R >>\n")
	d, err := pdf.AbrirDatos(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	return DibujarPagina(d, p, w, h, NuevasCaches())
}

// Una letra que se rellena con la regla par-impar sale igual leída una vez que ejecutando su contenido, y en menos tiempo.
func TestContornoT3ParImpar(t *testing.T) {
	letra := "750 0 0 0 750 750 d1 "
	for i := range 40 {
		letra += fmt.Sprintf("%d %d m %d 0 %d 750 %d 300 c 700 %d l h ", i*15, i*10, 700-i*9, i*17, 90+i*11, i*18)
	}
	letra += "f*"
	pintar := func(letra string) ([]byte, time.Duration) {
		c := "1 0 0 rg BT /F 9 Tf 9 TL 5 390 Td " + strings.Repeat("("+strings.Repeat("a", 55)+") Tj T* ", 40) + "ET"
		mejor := time.Hour
		var im []byte
		for range 4 {
			t0 := time.Now()
			im = paginaDe(t, "/MediaBox [0 0 400 400] /Resources << /Font << /F 5 0 R >> >>", c, 700, 700,
				"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 750 750] /FontMatrix [0.001 0 0 0.001 0 0] /FirstChar 97 /LastChar 97 /Widths [750] "+
					"/Encoding << /Differences [97 /a] >> /CharProcs << /a 6 0 R >> /Resources << >> >>",
				fmt.Sprintf("<< /Length %d >> stream\n%s\nendstream", len(letra), letra))
			mejor = min(mejor, time.Since(t0))
		}
		return im, mejor
	}
	a, ta := pintar(letra)
	b, tb := pintar(letra + " 0 g") // lo que sobra obliga a ejecutarlo
	if !bytes.Equal(a, b) {
		t.Error("no sale igual")
	}
	if ta > tb*9/10 {
		t.Errorf("leída una vez, %v; ejecutada, %v", ta, tb)
	}
	if n := len(a) - bytes.Count(a, []byte{255}); n < 50000 {
		t.Errorf("no se ven las letras: %d", n)
	}
}
