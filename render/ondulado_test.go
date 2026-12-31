package render

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"gopdf/pdf"
)

// La misma marca citada miles de veces se dibuja una; se ve lo mismo.
func TestOnduladoRepetido(t *testing.T) {
	pintar := func(veces int) []uint8 {
		var q bytes.Buffer
		for i := range veces {
			y := 20 + i%8*10
			fmt.Fprintf(&q, "10 %d 90 %d 10 %d 90 %d ", y+9, y+9, y, y)
		}
		b := fmt.Sprintf("%%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n"+
			"3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 100 120] /Annots [4 0 R] >> endobj\n"+
			"4 0 obj << /Type /Annot /Subtype /Squiggly /F 4 /Rect [10 20 90 110] /C [1 0 0] /QuadPoints [%s] >> endobj\ntrailer << /Root 1 0 R >>\n", q.String())
		d, err := pdf.AbrirDatos([]byte(b))
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, 200, 240, NuevasCaches())
	}
	uno := pintar(8)
	if bytes.Count(uno, []byte{255}) == len(uno) {
		t.Fatal("no pinta nada")
	}
	t0 := time.Now()
	if !bytes.Equal(uno, pintar(80000)) {
		t.Fatal("repetida sale distinta")
	}
	if x := time.Since(t0); x > 2*time.Second {
		t.Fatalf("tarda %v", x)
	}
}
