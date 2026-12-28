package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
	"testing"
)

// puntoDe dibuja el contenido c a 100x100 con esos recursos y objetos (del 7 en adelante) y da el color en (x, y).
func puntoDe(t *testing.T, x, y int, recursos, c string, objs ...string) [3]int {
	t.Helper()
	d := pdfAnotaciones(t, "5 0 R", append([]string{"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
		form("/BBox [0 0 100 100] /Resources << "+recursos+" >>", c)}, objs...)...)
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	b := DibujarPagina(d, p, 100, 100, NuevasCaches())
	i := 3 * ((99-y)*100 + x)
	return [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}
}

func pareceA(a, b [3]int) bool {
	for k := range a {
		if a[k]-b[k] > 2 || b[k]-a[k] > 2 {
			return false
		}
	}
	return true
}

func TestReglasSueltas(t *testing.T) {
	flujo := func(dic, datos string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
	}
	const grupo = "/BBox [0 0 100 100] /Group << /S /Transparency /I %v /K %v >> /Resources << %s >>"
	const medio = "/ExtGState << /M << /ca .5 >> /Z << /ca 0 >> /U << /ca 1 >> /X << /BM /Multiply >> >>"
	// La función de 13 tintas: 2 muestras por eje; vale 255 donde la primera y la última tinta están a tope.
	var muestras strings.Builder
	for i := range 1 << 13 {
		v := byte(0)
		if i&1 != 0 && i>>12 != 0 {
			v = 255
		}
		muestras.WriteByte(v)
	}
	trece := ""
	for k := range 13 {
		trece += fmt.Sprintf("/T%d ", k)
	}
	// Un triángulo de malla: cada vértice, 2+16+16+3·8 = 58 bits, rellenos hasta 64.
	malla := func() string {
		var b []byte
		for _, v := range [3][2]uint64{{0, 0}, {65535, 0}, {0, 65535}} {
			n := v[0]<<46 | v[1]<<30 | 0x00ff00<<6
			for k := 7; k >= 0; k-- {
				b = append(b, byte(n>>(8*k)))
			}
		}
		return string(b)
	}()
	var foto bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := range 256 {
		im.Set(i%16, i/16, color.YCbCr{Y: 200, Cb: 40, Cr: 90})
	}
	if err := jpeg.Encode(&foto, im, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		nombre, recursos, cont string
		x, y                   int
		quiero                 [3]int
		objs                   []string
	}{
		{"nombre abreviado", "/ColorSpace << /RGB [/Separation /Tinta /DeviceRGB << /FunctionType 2 /Domain [0 1] /C0 [1 1 1] /C1 [0 0 1] /N 1 >>] >>",
			"/RGB cs 1 scn 0 0 100 100 re f", 50, 50, [3]int{0, 0, 255}, nil},
		{"abreviado sin definir", "", "/RGB cs 1 0 0 scn 0 0 100 100 re f", 50, 50, [3]int{255, 0, 0}, nil},
		{"degradado sin eje", "/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [50 50 50 50] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 0 0] /C1 [0 0 1] /N 1 >> >> >>",
			"0 1 0 rg 0 0 100 100 re f /S sh", 20, 50, [3]int{0, 255, 0}, nil},
		{"función de trece", "/ColorSpace << /N [/DeviceN [" + trece + "] /DeviceGray 7 0 R] >>",
			"/N cs 1 0 0 0 0 0 0 0 0 0 0 0 .5 scn 0 0 100 100 re f", 50, 50, [3]int{128, 128, 128},
			[]string{flujo("/FunctionType 0 /BitsPerSample 8 /Domain ["+strings.Repeat("0 1 ", 13)+"] /Range [0 1] /Size ["+strings.Repeat("2 ", 13)+"]", muestras.String())}},
		{"malla con relleno", "/Shading << /S 7 0 R >>", "/S sh", 25, 25, [3]int{0, 255, 0},
			[]string{flujo("/ShadingType 4 /ColorSpace /DeviceRGB /BitsPerCoordinate 16 /BitsPerComponent 8 /BitsPerFlag 2 /Decode [0 100 0 100 0 1 0 1 0 1]", malla)}},
		{"JPEG que ya es RGB", "/XObject << /I 7 0 R >>", "100 0 0 100 0 0 cm /I Do", 50, 50, [3]int{200, 40, 90},
			[]string{flujo("/Subtype /Image /Width 16 /Height 16 /BitsPerComponent 8 /ColorSpace /DeviceRGB /Filter /DCTDecode /DecodeParms << /ColorTransform 0 >>", foto.String())}},
		{"exclusión: lo transparente borra", "/XObject << /G 7 0 R >>", "0 1 0 rg 0 0 100 100 re f /G Do", 50, 50, [3]int{0, 255, 0},
			[]string{form(fmt.Sprintf(grupo, false, true, medio), "1 0 0 rg 0 0 100 100 re f /Z gs 20 20 60 60 re f")}},
		{"exclusión: grupo a medias", "/XObject << /G 7 0 R >>", "0 1 0 rg 0 0 100 100 re f /G Do", 50, 50, [3]int{0, 128, 128},
			[]string{form(fmt.Sprintf(grupo, false, true, medio+" /XObject << /H 8 0 R >>"), "1 0 0 rg 0 0 100 100 re f /M gs /H Do"),
				form(fmt.Sprintf(grupo, false, false, medio), "/U gs 0 0 1 rg 20 20 60 60 re f")}},
		{"exclusión: grupo que multiplica", "/XObject << /G 7 0 R >>", "0 1 0 rg 0 0 100 100 re f /G Do", 50, 50, [3]int{0, 128, 0},
			[]string{form(fmt.Sprintf(grupo, false, true, "/XObject << /H 8 0 R >>"), "1 0 0 rg 0 0 100 100 re f /H Do"),
				form(fmt.Sprintf(grupo, false, false, medio), "/X gs 1 .5 1 rg 20 20 60 60 re f")}},
		// Cada nivel multiplica por el papel (.8): .8³ · .5.
		{"grupos que se multiplican", "/XObject << /G 7 0 R >> " + medio, ".8 g 0 0 100 100 re f /X gs /G Do", 50, 50, [3]int{65, 65, 65},
			[]string{form(fmt.Sprintf(grupo, false, false, medio+" /XObject << /H 8 0 R >>"), "/X gs /H Do"),
				form(fmt.Sprintf(grupo, false, false, medio+" /XObject << /F 9 0 R >>"), "/X gs /F Do"),
				form("/BBox [0 0 100 100]", ".5 g 0 0 100 100 re f")}},
		// Una celda de 5 cuya /BBox abarca 20 y que solo pinta en la última.
		{"mosaico que pinta lejos", "/Pattern << /P 7 0 R >>", "/Pattern cs /P scn 0 0 100 100 re f", 52, 52, [3]int{255, 0, 0},
			[]string{flujo("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 100 100] /XStep 5 /YStep 5 /Resources << >>", "1 0 0 rg 95 95 5 5 re f")}},
	} {
		if v := puntoDe(t, c.x, c.y, c.recursos, c.cont, c.objs...); !pareceA(v, c.quiero) {
			t.Errorf("%s: sale %v y debería ser %v", c.nombre, v, c.quiero)
		}
	}
}

// Miles de piezas pegadas, cada una al revés que sus vecinas y giradas: es una figura maciza, sin rayas en las juntas.
func TestPiezasPegadas(t *testing.T) {
	const n, paso = 90, 1.7
	pieza := func(b *strings.Builder, reves bool, p ...float64) {
		for k := range len(p) / 2 {
			j := k
			if reves {
				j = len(p)/2 - 1 - k
			}
			fmt.Fprintf(b, "%.3f %.3f %c ", p[2*j], p[2*j+1], "ml"[min(k, 1)])
		}
		b.WriteString("h ")
	}
	for _, triangulos := range []bool{false, true} {
		var b strings.Builder
		b.WriteString("0 g .94 .34 -.34 .94 30 -40 cm ")
		for i := range n {
			for j := range n {
				x, y := float64(i)*paso, float64(j)*paso
				if triangulos {
					pieza(&b, false, x, y, x+paso, y, x+paso, y+paso)
					pieza(&b, true, x, y, x+paso, y+paso, x, y+paso)
				} else {
					pieza(&b, (i+j)%2 == 1, x, y, x+paso, y, x+paso, y+paso, x, y+paso)
				}
			}
		}
		for _, q := range [][2]int{{50, 50}, {51, 50}, {47, 53}, {60, 41}, {55, 62}, {49, 58}} {
			if v := puntoDe(t, q[0], q[1], "", b.String()+"f"); v[0] > 2 {
				t.Errorf("triángulos %v: se ve el fondo en %v: %v", triangulos, q, v)
			}
		}
	}
}

func TestSeparados(t *testing.T) {
	c := func(x, y float64) []float64 { return []float64{x, y, x + 1, y, x + 1, y + 1, x, y + 1} }
	concavo := []float64{0, 0, 4, 0, 4, 4, 2, 1, 0, 4}
	for i, v := range []struct {
		a, b []float64
		sep  bool
	}{
		{c(0, 0), c(1, 0), true}, {c(0, 0), c(.9999, .5), true}, {c(0, 0), c(.9, 0), false}, {c(0, 0), c(0, 0), false},
		{c(0, 0), c(5, 5), true}, {concavo, c(9, 9), false}, {[]float64{0, 0, 4, 0, 4, 4, 0, 4}, c(1, 1), false},
	} {
		if s := separados(v.a, v.b); s != v.sep {
			t.Errorf("caso %d: %v", i, s)
		}
	}
	estrella := make([]float64, 0, 10)
	for k := range 5 {
		s, co := math.Sincos(4 * math.Pi * float64(k) / 5)
		estrella = append(estrella, co, s)
	}
	if giroConvexo(estrella) != 0 {
		t.Error("una estrella de un trazo da dos vueltas y no es convexa")
	}
}
