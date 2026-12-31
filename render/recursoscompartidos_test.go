package render

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"gopdf/pdf"
)

// dibujarDe abre un PDF hecho a mano y pinta su página.
func dibujarDe(t *testing.T, b []byte) {
	d, err := pdf.AbrirDatos(b)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	DibujarPagina(d, p, 200, 200, NuevasCaches())
}

// Miles de formularios que comparten un /XObject con todos ellos: se mira una vez.
func TestRecursosCompartidos(t *testing.T) {
	const n = 9000
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n" +
		"3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R /Resources << /XObject 5 0 R >> >> endobj\n" +
		"4 0 obj << /Length 6 >> stream\n/X0 Do\nendstream endobj\n5 0 obj <<")
	for i := range n {
		fmt.Fprintf(&b, "/X%d %d 0 R ", i, 6+i)
	}
	b.WriteString(">> endobj\n")
	for i := range n {
		fmt.Fprintf(&b, "%d 0 obj << /Type /XObject /Subtype /Form /BBox [0 0 9 9] /Resources << /XObject 5 0 R >> /Group << /S /Transparency /I true >> /Length 11 >> stream\n0 0 1 1 re f\nendstream endobj\n", 6+i)
	}
	b.WriteString("trailer << /Root 1 0 R >>\n")
	t0 := time.Now()
	dibujarDe(t, b.Bytes())
	if x := time.Since(t0); x > 3*time.Second {
		t.Fatalf("tarda %v", x)
	}
}

// Miles de imágenes de un punto cuyos datos no dicen dónde acaban.
func TestImagenesSinMarcaDeFin(t *testing.T) {
	c := bytes.Repeat([]byte("BI /W 1 /H 1 /BPC 8 /CS /G /F /A85 ID !! EI "), 12000)
	b := fmt.Sprintf("%%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n"+
		"3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >> endobj\n4 0 obj << /Length %d >> stream\n%s\nendstream endobj\ntrailer << /Root 1 0 R >>\n", len(c), c)
	t0 := time.Now()
	dibujarDe(t, []byte(b))
	if x := time.Since(t0); x > 2*time.Second {
		t.Fatalf("tarda %v", x)
	}
}
