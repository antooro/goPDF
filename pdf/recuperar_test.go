package pdf

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Con el índice roto, los objetos se buscan también dentro de los object streams, y vale la versión que va más tarde.
func TestRecuperarComprimidos(t *testing.T) {
	flujo := func(dic, datos string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
	}
	objstm := func(num int, obj string) string {
		cab := fmt.Sprintf("%d 0 ", num)
		return flujo(fmt.Sprintf("/Type /ObjStm /N 1 /First %d", len(cab)), cab+obj)
	}
	pagina := func(ancho int) string {
		return fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d 50] >>", ancho)
	}
	const arbol = "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"
	xref := "6 0 obj\n" + flujo("/Type /XRef /Size 9 /W [1 2 1] /Root 1 0 R", "") + "\nendobj\n"
	base := "%PDF-1.5\n7 0 obj\n" + objstm(1, "<< /Type /Catalog /Pages 2 0 R >>") + "\nendobj\n5 0 obj\n" + objstm(2, arbol) + "\nendobj\n"
	for nombre, c := range map[string]struct {
		cuerpo string
		ancho  float64
	}{
		"solo comprimidos":        {base + "8 0 obj\n" + objstm(3, pagina(10)) + "\nendobj\n" + xref, 10},
		"sin índice ni trailer":   {base + "8 0 obj\n" + objstm(3, pagina(10)) + "\nendobj\n", 10},
		"actualizado, suelto":     {base + "8 0 obj\n" + objstm(3, pagina(10)) + "\nendobj\n" + xref + "3 0 obj\n" + pagina(20) + "\nendobj\n", 20},
		"actualizado, comprimido": {base + "3 0 obj\n" + pagina(20) + "\nendobj\n" + xref + "8 0 obj\n" + objstm(3, pagina(30)) + "\nendobj\n", 30},
	} {
		f := filepath.Join(t.TempDir(), "a.pdf")
		if err := os.WriteFile(f, []byte(c.cuerpo+"startxref\n999999\n%%EOF"), 0o600); err != nil {
			t.Fatal(err)
		}
		d, err := Abrir(f)
		if err != nil {
			t.Errorf("%s: %v", nombre, err)
			continue
		}
		if p, err := d.Pagina(1); err != nil {
			t.Errorf("%s: %v", nombre, err)
		} else if a := d.Nums(d.Dic(Ref{N: 3})["MediaBox"]); p == nil || len(a) != 4 || a[2] != c.ancho {
			t.Errorf("%s: MediaBox %v, debe tener ancho %v", nombre, a, c.ancho)
		}
		d.Cerrar()
	}
}
