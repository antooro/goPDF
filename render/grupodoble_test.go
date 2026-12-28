package render

import (
	"fmt"
	"strings"
	"testing"
)

// Tres niveles de grupos con rayas finas fundidas por Difference: con grupoDoble, la página se parece más a la misma
// dibujada mucho más grande y reducida. Con dos niveles no se toca.
func TestGrupoDoble(t *testing.T) {
	rayas := func(giro float64) string {
		var b strings.Builder
		for k := range 60 {
			fmt.Fprintf(&b, "%.2f %.2f m %.2f %.2f l ", float64(k)*2-10, -5.0, float64(k)*2-10+giro, 105.0)
		}
		return "0.6 w 1 0.8 0.3 RG " + b.String() + "S "
	}
	const grupo = "/BBox [0 0 100 100] /Group << /S /Transparency /I true /CS /DeviceRGB >> /Resources << /ExtGState << /D << /BM /Difference >> >> %s >>"
	pagina := func(niveles int) func(int) []byte {
		objs := []string{"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
			form("/BBox [0 0 100 100] /Resources << /XObject << /G 7 0 R >> >>", "0.2 0.5 0.7 rg 0 0 100 100 re f /G Do")}
		for k := range niveles {
			xo, dib := "", "/D gs "+rayas(float64(7+5*k))
			if k < niveles-1 {
				xo = fmt.Sprintf("/XObject << /G %d 0 R >>", 8+k)
				dib = "/G Do " + dib + "q .9 .1 -.1 .9 5 0 cm /G Do Q"
			}
			objs = append(objs, form(fmt.Sprintf(grupo, xo), dib))
		}
		d := pdfAnotaciones(t, "5 0 R", objs...)
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return func(lado int) []byte { return DibujarPagina(d, p, lado, lado, NuevasCaches()) }
	}
	defer func(v bool) { sinDoble = v }(sinDoble)
	const lado, k = 480, 6 // más de 400: los menores van por grupoCacheado
	for _, niveles := range []int{2, 3} {
		dibuja := pagina(niveles)
		sinDoble = true
		grande, normal := dibuja(lado*k), dibuja(lado)
		sinDoble = false
		doble := dibuja(lado)
		error := func(b []byte) float64 {
			e := 0.0
			for y := range lado {
				for x := range lado {
					for c := range 3 {
						s := 0
						for j := range k {
							for i := range k {
								s += int(grande[3*((y*k+j)*lado*k+x*k+i)+c])
							}
						}
						e += max(float64(s)/(k*k)-float64(b[3*(y*lado+x)+c]), float64(b[3*(y*lado+x)+c])-float64(s)/(k*k))
					}
				}
			}
			return e / (3 * lado * lado)
		}
		a, b := error(normal), error(doble)
		t.Logf("%d niveles: %.3f -> %.3f", niveles, a, b)
		if niveles < nivelesDoble && string(normal) != string(doble) {
			t.Error("con pocos niveles no debería cambiar")
		}
		if niveles >= nivelesDoble && b > 0.75*a {
			t.Errorf("al doble debería parecerse más a la grande: %.3f y antes %.3f", b, a)
		}
	}
}
