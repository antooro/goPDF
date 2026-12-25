package pdf

import "testing"

func TestAbrirDatos(t *testing.T) {
	d, err := AbrirDatos([]byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Count 1/Kids[3 0 R]>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]>>endobj\ntrailer<</Root 1 0 R>>\n"))
	if err != nil {
		t.Fatal(err)
	}
	if n := d.NumPaginas(); n != 1 {
		t.Errorf("%d páginas", n)
	}
	d.Cerrar()
	for _, malo := range []string{"", "nada"} {
		if _, err := AbrirDatos([]byte(malo)); err == nil {
			t.Errorf("%q no da error", malo)
		}
	}
}
