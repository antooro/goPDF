package render

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gopdf/pdf"
)

// pdfAnotaciones: página de 100x100 blanca con las anotaciones dadas (objeto 5 en adelante, tal cual).
func pdfAnotaciones(t *testing.T, annots string, objetos ...string) *pdf.Doc {
	t.Helper()
	var b bytes.Buffer
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), s)
	}
	b.WriteString("%PDF-1.7\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R /Annots [" + annots + "] >>")
	obj("<< /Length 0 >>\nstream\n\nendstream")
	for _, o := range objetos {
		obj(o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	ruta := filepath.Join(t.TempDir(), "a.pdf")
	if err := os.WriteFile(ruta, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := pdf.Abrir(ruta)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Cerrar)
	return d
}

func form(dic, datos string) string {
	return fmt.Sprintf("<< /Type /XObject /Subtype /Form %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
}

func TestAnotaciones(t *testing.T) {
	const rojo, verde, blanco = "[255 0 0]", "[0 255 0]", "[255 255 255]"
	// Mitad izquierda de la caja roja, derecha verde.
	mitades := form("/BBox [0 0 10 10]", "1 0 0 rg 0 0 5 10 re f 0 1 0 rg 5 0 5 10 re f")
	// La misma, girada 90 grados a la izquierda por su /Matrix: abajo roja, arriba verde.
	girada := form("/BBox [0 0 10 10] /Matrix [0 1 -1 0 0 0]", "1 0 0 rg 0 0 5 10 re f 0 1 0 rg 5 0 5 10 re f")
	lisa := form("/BBox [0 0 1 1]", "1 0 0 rg 0 0 1 1 re f")
	for _, c := range []struct {
		nombre, anot, ap string
		puntos           map[[2]int]string // x, y desde arriba
	}{
		{"escala", "/Rect [20 20 80 80] /AP << /N 6 0 R >>", mitades,
			map[[2]int]string{{30, 50}: rojo, {70, 50}: verde, {10, 50}: blanco, {50, 10}: blanco, {90, 50}: blanco}},
		{"giro", "/Rect [20 20 80 80] /AP << /N 6 0 R >>", girada,
			map[[2]int]string{{50, 70}: rojo, {50, 30}: verde, {10, 50}: blanco}},
		{"oculta", "/F 2 /Rect [0 0 100 100] /AP << /N 6 0 R >>", lisa, map[[2]int]string{{50, 50}: blanco}},
		{"solo impresa", "/F 36 /Rect [0 0 100 100] /AP << /N 6 0 R >>", lisa, map[[2]int]string{{50, 50}: blanco}},
		{"estado", "/AS /Yes /Rect [0 0 100 100] /AP << /N << /Yes 6 0 R >> >>", lisa, map[[2]int]string{{50, 50}: rojo}},
		{"estado apagado", "/AS /Off /Rect [0 0 100 100] /AP << /N << /Yes 6 0 R >> >>", lisa, map[[2]int]string{{50, 50}: blanco}},
		{"sin apariencia", "/Rect [0 0 100 100]", lisa, map[[2]int]string{{50, 50}: blanco}},
		{"caja vacía", "/Rect [0 0 100 100] /AP << /N 6 0 R >>", form("/BBox [0 0 0 0]", "0 0 9 9 re f"), map[[2]int]string{{50, 50}: blanco}},
	} {
		t.Run(c.nombre, func(t *testing.T) {
			d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp "+c.anot+" >>", c.ap)
			p, err := d.Pagina(1)
			if err != nil {
				t.Fatal(err)
			}
			for _, lado := range []int{100, 2400} { // la grande, por bandas
				img := DibujarPagina(d, p, lado, lado, NuevasCaches())
				k := lado / 100
				for q, quiero := range c.puntos {
					i := 3 * ((q[1]*k)*lado + q[0]*k)
					if hay := fmt.Sprint(img[i : i+3]); hay != quiero {
						t.Errorf("a %d px, (%d, %d): %s, quiero %s", lado, q[0], q[1], hay, quiero)
					}
				}
			}
		})
	}
}
