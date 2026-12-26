package pdf

import (
	"bytes"
	"fmt"
	"testing"
)

// «/Prev 1234 0 R»: la tabla de antes también se lee.
func TestPrevComoReferencia(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.2\n")
	pos := []int{0}
	for i, o := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 77 88] >>"} {
		pos = append(pos, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	antes := b.Len()
	fmt.Fprintf(&b, "xref\n3 1\n%010d 00000 n \ntrailer\n<< /Size 4 >>\n", pos[3])
	fin := b.Len()
	fmt.Fprintf(&b, "xref\n0 3\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n", pos[1], pos[2])
	fmt.Fprintf(&b, "trailer\n<< /Size 4 /Root 1 0 R /Prev %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", antes, fin)
	d, err := AbrirDatos(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil || p.MediaBox[2] != 77 {
		t.Fatalf("página %v, error %v", p, err)
	}
}
