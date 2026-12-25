package render

import (
	"fmt"
	"testing"
	"time"
)

// Imágenes con números imposibles: se dibuje lo que se dibuje, enseguida.
func TestImagenNumerosImposibles(t *testing.T) {
	for _, dic := range []string{
		"/Width 8 /Height 8 /BitsPerComponent 999999999999", "/Width 8 /Height 8 /BitsPerComponent 17",
		"/Width 999999999999 /Height 8 /BitsPerComponent 8", "/Width 8 /Height 999999999999 /BitsPerComponent 8",
		"/Width -8 /Height 8 /BitsPerComponent 8", "/Width 8 /Height 8 /BitsPerComponent -1",
	} {
		img := fmt.Sprintf("<< /Type /XObject /Subtype /Image %s /ColorSpace /DeviceRGB /Length 5 >>\nstream\nhola!\nendstream", dic)
		f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>", "100 0 0 100 0 0 cm /I Do")
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, img)
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		t0 := time.Now()
		DibujarPagina(d, p, 100, 100, NuevasCaches())
		if s := time.Since(t0); s > 5*time.Second {
			t.Errorf("%s: %v", dic, s)
		}
	}
}
