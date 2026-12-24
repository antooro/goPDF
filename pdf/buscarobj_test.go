package pdf

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Un objeto que no está donde dice la xref se busca por el fichero; vale el último.
func TestBuscarObj(t *testing.T) {
	c := "%PDF-1.4\n"
	pos := map[int]int{}
	for i, o := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 10 50] >>", "(13 0 obj)", "<< /X 3 0 R >>"} {
		pos[i+1] = len(c)
		c += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	c += "3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 20 50] >>\nendobj\n"
	pos[3] = 99999999
	x := len(c)
	c += "xref\n0 6\n0000000000 65535 f \n"
	for i := 1; i <= 5; i++ {
		c += fmt.Sprintf("%010d 00000 n \n", pos[i])
	}
	c += fmt.Sprintf("trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF", x)
	f := filepath.Join(t.TempDir(), "a.pdf")
	if err := os.WriteFile(f, []byte(c), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Abrir(f)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	if p.MediaBox[2] != 20 {
		t.Errorf("ancho %v y debe ser 20", p.MediaBox[2])
	}
}
