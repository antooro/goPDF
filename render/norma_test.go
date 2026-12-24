package render

import (
	"fmt"
	"strings"
	"testing"
)

// Detalles de la norma, cada uno en una página de 100x100: el dibujo d (un formulario con recursos res) y el color que
// debe salir en algunos puntos (x, y desde arriba).
func TestNorma(t *testing.T) {
	type punto struct {
		x, y int
		c    [3]byte
	}
	const (
		rampa   = "<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>"
		blanco  = "1 1 1 rg 0 0 100 100 re f "
		cuadros = " /Type /XObject /Subtype /Image /Width 2 /Height 1 /BitsPerComponent 8 "
	)
	flujo := func(dic, datos string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
	}
	bl, ne, ro := [3]byte{255, 255, 255}, [3]byte{0, 0, 0}, [3]byte{255, 0, 0}
	for _, c := range []struct {
		nombre, res, d string
		objs           []string
		ps             []punto
	}{
		{"separación /None no pinta", "/ColorSpace << /N [/Separation /None /DeviceGray " + rampa + "] >>",
			blanco + "1 0 0 rg 0 0 50 100 re f /N cs 1 scn 0 0 100 100 re f /N CS 20 w 0 50 m 100 50 l S", nil,
			[]punto{{25, 20, ro}, {25, 50, ro}, {75, 50, bl}}},
		{"DeviceN con todo /None no pinta", "/ColorSpace << /N [/DeviceN [/None] /DeviceGray " + rampa + "] >>",
			blanco + "/N cs 1 scn 0 0 100 100 re f", nil, []punto{{50, 50, bl}}},
		{"/DefaultGray", "/ColorSpace << /DefaultGray [/Separation /X /DeviceGray " + rampa + "] >>",
			blanco + "1 g 0 0 50 100 re f /DeviceGray cs 0 sc 50 0 50 100 re f", nil, []punto{{25, 50, ne}, {75, 50, bl}}},
		{"guion de longitud cero al empezar", "", blanco + "1 0 0 RG 20 w 2 J [0 40] 0 d 20 50 m 90 50 l S", nil,
			[]punto{{15, 50, ro}, {25, 50, ro}, {40, 50, bl}, {60, 50, ro}}},
		{"imagen ampliada, nítida", "/XObject << /I 7 0 R >>", blanco + "q 100 0 0 100 0 0 cm /I Do Q",
			[]string{flujo("/ColorSpace /DeviceGray"+cuadros, "\x00\xff")}, []punto{{10, 50, ne}, {48, 50, ne}, {51, 50, bl}, {90, 50, bl}}},
		{"imagen ampliada con /Interpolate", "/XObject << /I 7 0 R >>", blanco + "q 100 0 0 100 0 0 cm /I Do Q",
			[]string{flujo("/ColorSpace /DeviceGray /Interpolate true"+cuadros, "\x00\xff")}, []punto{{10, 50, ne}, {50, 50, [3]byte{130, 130, 130}}, {90, 50, bl}}},
		{"imagen en línea reducida: se promedia", "", blanco + "q 4 0 0 100 50 0 cm BI /W 16 /H 1 /BPC 8 /CS /G ID " +
			strings.Repeat("\x00\xff", 8) + " EI Q", nil, []punto{{51, 50, [3]byte{128, 128, 128}}, {53, 50, [3]byte{128, 128, 128}}}},
		{"los bordes de una imagen van a píxeles enteros", "/XObject << /I 7 0 R >>", blanco + "q 50.5 0 0 50.5 20.3 20.3 cm /I Do Q",
			[]string{flujo("/ColorSpace /DeviceGray"+cuadros, "\x00\x00")}, []punto{{20, 50, ne}, {70, 50, ne}, {19, 50, bl}, {71, 50, bl}}},
		{"imagen en línea con «EI» entre sus datos", "", blanco + "q 100 0 0 100 0 0 cm BI /W 8 /H 1 /BPC 8 /CS /G ID \x00 EI Q \xff EI Q 1 0 0 rg 0 0 100 20 re f",
			nil, []punto{{5, 50, ne}, {95, 50, bl}, {50, 90, ro}}},
		{"/Matte", "/XObject << /I 7 0 R >>", blanco + "q 100 0 0 100 0 0 cm /I Do Q",
			[]string{flujo("/ColorSpace /DeviceRGB /SMask 8 0 R"+cuadros, "\x80\x00\x00\xff\x00\x00"),
				flujo("/ColorSpace /DeviceGray /Matte [0 0 0]"+cuadros, "\x80\xff")}, []punto{{25, 50, [3]byte{255, 127, 127}}, {75, 50, ro}}},
		{"imagen reducida: lo transparente no tiñe", "/XObject << /I 7 0 R >>", blanco + "q 1 0 0 100 50 0 cm /I Do Q",
			[]string{flujo("/ColorSpace /DeviceRGB /SMask 8 0 R"+cuadros, "\xff\x00\x00\x00\x00\x00"),
				flujo("/ColorSpace /DeviceGray"+cuadros, "\xff\x00")}, []punto{{50, 50, [3]byte{255, 127, 127}}}},
	} {
		d := pdfAnotaciones(t, "5 0 R", append([]string{
			"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
			form("/BBox [0 0 100 100] /Resources << "+c.res+" >>", c.d)}, c.objs...)...)
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		b := DibujarPagina(d, p, 100, 100, NuevasCaches())
		for _, q := range c.ps {
			i := 3 * (q.y*100 + q.x)
			for k := range 3 {
				if e := int(b[i+k]) - int(q.c[k]); e < -2 || e > 2 {
					t.Errorf("%s: en (%d, %d) sale %v y debe ser %v", c.nombre, q.x, q.y, b[i:i+3], q.c)
					break
				}
			}
		}
	}
}
