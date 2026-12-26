package render

import (
	"bytes"
	"testing"

	"gopdf/pdf"
)

// Contenidos con descuidos que hay que dibujar como si estuvieran bien.
func TestDescuidosContenido(t *testing.T) {
	const ccitt = "q 200 0 0 200 100 100 cm BI /IM true /W 28 /H 36 /BPC 1 /D [0 1] /F /CCF /DP << /K -1 /Columns 28 >> ID " +
		">\xa1d\xd4Y\xb7\xff\xff\xff\xff3| \xf8O\xa3\xdf\xa0\x83}/o\xaf\xff\xff\xff\xff\xff\xff\xff\xff\xfai\xc1\x06\x100\x01\x00\x10"
	dibujar := func(c string) []byte {
		d, err := pdf.Abrir(pdfInterPar(t, []byte(c)))
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, 400, 400, NuevasCaches())
	}
	vacia := dibujar("")
	for _, c := range []struct{ nombre, mal, bien string }{
		{"texto sin BT", "/F1 90 Tf 100 700 Td [(A)-50(B)] TJ", "BT /F1 90 Tf 100 700 Td [(A)-50(B)] TJ ET"},
		{"texto sin BT en un formulario ya movido", "q 1 0 0 1 50 0 cm /F1 90 Tf 100 700 Td (AB) Tj Q", "q 1 0 0 1 50 0 cm BT /F1 90 Tf 100 700 Td (AB) Tj ET Q"},
		{"Tc dentro de la lista", "BT /F1 90 Tf 50 500 Td [(uno) 0.0 Tc\n-250.0 (dos) 0 Tw 30 (tres) ] TJ ET", "BT /F1 90 Tf 50 500 Td [(uno) -250.0 (dos) 30 (tres)] TJ ET"},
		{"EI pegado a los datos", ccitt + "EI\nQ 1 0 0 rg 0 0 50 50 re f", ccitt + "\nEI\nQ 1 0 0 rg 0 0 50 50 re f"},
	} {
		a, b := dibujar(c.mal), dibujar(c.bien)
		if bytes.Equal(b, vacia) {
			t.Errorf("%s: la de comparar sale en blanco", c.nombre)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s: no sale igual que sin el descuido", c.nombre)
		}
	}
}

// Una lista sin cerrar no se traga el resto del contenido.
func TestListaSinCerrar(t *testing.T) {
	o, j := pdf.ObjetoDirecto([]byte("[(a) 1 Tc 2 (b) Tj ET"), 0)
	if a, _ := o.(pdf.Array); o != nil && len(a) != 3 || j > len("[(a) 1 Tc 2 (b) Tj") {
		t.Errorf("%v, sigue en %d", o, j)
	}
}

// En WinAnsiEncoding, los códigos sin usar por encima de 040 son viñetas.
func TestVinetasWinAnsi(t *testing.T) {
	d := &pdf.Doc{}
	n, dichos := codificacionDe(d, pdf.Dict{"Subtype": pdf.Name("TrueType"), "Encoding": pdf.Name("WinAnsiEncoding")})
	for _, c := range []int{127, 129, 141, 143, 144, 149, 157} {
		if n[c] != "bullet" || !dichos[c] {
			t.Errorf("%d: %q", c, n[c])
		}
	}
	if n[9] != "" || n['A'] != "A" {
		t.Errorf("9: %q, A: %q", n[9], n['A'])
	}
}
