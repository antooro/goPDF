package render

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

// Cosas que se contienen a sí mismas varias veces, o que repiten ocho veces la siguiente en cada nivel, y objetos sin
// cerrar por miles: todo tiene que acabar enseguida.
func TestSinFin(t *testing.T) {
	ocho := func(n int) string { return strings.Repeat(fmt.Sprintf("%d 0 R ", n), 8) }
	form := func(res, c string) string {
		return fmt.Sprintf("<< /Type /XObject /Subtype /Form /Group << /S /Transparency /CS /DeviceGray >> /BBox [0 0 500 500] /Resources << %s >> /Length %d >>\nstream\n%s\nendstream", res, len(c), c)
	}
	sombra := func(f string) map[int]string {
		return map[int]string{5: "<< /ShadingType 2 /ColorSpace /DeviceGray /Coords [0 0 500 0] /Function 6 0 R >>", 6: f}
	}
	escalera := map[int]string{30: form("", "0 0 9 9 re f")}
	for i := 5; i < 30; i++ {
		escalera[i] = form(fmt.Sprintf("/XObject << /X %d 0 R >>", i+1), strings.Repeat("/X Do ", 8))
	}
	masc := "/ExtGState << /G << /SMask << /S /Luminosity /G 5 0 R >> >> >>"
	casos := []struct {
		nombre, res, cont string
		objs              map[int]string
		cola              string // va detrás de los objetos, y entonces no hay xref
	}{
		{"función cosida", "/Shading << /S 5 0 R >>", "/S sh", sombra("<< /FunctionType 3 /Domain [0 1] /Bounds [.1 .2 .3 .4 .5 .6 .7] /Encode [0 1] /Functions [" + ocho(6) + "] >>"), ""},
		{"función en lista", "/Shading << /S 5 0 R >>", "/S sh", sombra("[" + ocho(6) + "]"), ""},
		{"capas", "/Properties << /X 5 0 R >>", "/OC /X BDC 0 0 9 9 re f EMC", map[int]string{5: "<< /Type /OCMD /VE 7 0 R >>", 7: "[/And " + ocho(7) + "]"}, ""},
		{"capas en lista", "/Properties << /X 5 0 R >>", "/OC /X BDC 0 0 9 9 re f EMC", map[int]string{5: "<< /Type /OCMD /OCGs [" + ocho(5) + "] >>"}, ""},
		{"formulario", "/XObject << /X 5 0 R >>", "/X Do", map[int]string{5: form("/XObject << /X 5 0 R >>", strings.Repeat("/X Do ", 8))}, ""},
		{"escalera de grupos", "/XObject << /X 5 0 R >>", "/X Do", escalera, ""},
		{"máscara suave", masc, "/G gs 0 0 500 500 re f", map[int]string{5: form(masc, strings.Repeat("/G gs 0 0 9 9 re f ", 8))}, ""},
		{"máscara de sí misma", "/XObject << /X 5 0 R >>", "9 0 0 9 0 0 cm /X Do", map[int]string{5: "<< /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /SMask 5 0 R /Length 1 >>\nstream\na\nendstream"}, ""},
		{"diccionarios anidados", "", strings.Repeat("<<", 1e5), nil, ""},
		{"trailers", "", "", nil, strings.Repeat("trailer(\n", 1e5)},
		{"objetos", "", "", nil, "1 0 obj null endobj\n" + strings.Repeat("9 0 obj(", 1e5)},
	}
	for _, c := range casos {
		objs := map[int]string{1: "<< /Type /Catalog /Pages 2 0 R >>", 2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 500 500] /Resources << " + c.res + " >> /Contents 4 0 R >>",
			4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c.cont), c.cont)}
		var b bytes.Buffer
		b.WriteString("%PDF-1.7\n")
		for n, o := range c.objs {
			objs[n] = o
		}
		for n, o := range objs {
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n, o)
		}
		if b.WriteString(c.cola); c.cola == "" {
			b.WriteString("trailer\n<< /Root 1 0 R >>\n")
		}
		f := filepath.Join(t.TempDir(), "a.pdf")
		if err := os.WriteFile(f, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		hecho := make(chan bool)
		go func() {
			defer close(hecho)
			d, err := pdf.Abrir(f)
			if err != nil {
				return
			}
			if p, err := d.Pagina(1); err == nil {
				DibujarPagina(d, p, 60, 60, NuevasCaches())
			}
		}()
		select {
		case <-hecho:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: no acaba", c.nombre)
		}
	}
}

// Leer las filas de una en una da lo mismo que tenerlas todas, también si faltan.
func TestReducirBitsSeguido(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for range 300 {
		w, h := 1+r.Intn(300), 1+r.Intn(90)
		paso := (w + 7) / 8
		datos := make([]byte, paso*h)
		r.Read(datos)
		for y := range h {
			if v := r.Intn(4); v < 2 {
				for i := range paso {
					datos[y*paso+i] = byte(-v)
				}
			}
		}
		datos = datos[:len(datos)-r.Intn(2)*r.Intn(len(datos))]
		val := [2]muestraBit{{.1, .2, .3, 1}, {.9, .8, .7, float64(r.Intn(2))}}
		nueva := func() *imagenDec {
			m := &imagenDec{}
			if r.Intn(2) == 0 {
				m.cx, m.cy = cortesBloques(w, 1+w/20), cortesBloques(h, 1+h/20)
			} else {
				m.cx, _ = cortesExactos(w, 1+w/7, 0, float64(1+w/7)/float64(w))
				m.cy, _ = cortesExactos(h, 1+h/7, 0, float64(1+h/7)/float64(h))
			}
			m.px = make([]float32, 4*m.cx.n()*m.cy.n())
			return m
		}
		a := nueva()
		b := &imagenDec{cx: a.cx, cy: a.cy, px: make([]float32, len(a.px))}
		reducirBits(a, datos, paso, w, h, val)
		n := reducirBitsSeguido(b, bytes.NewReader(datos), paso, w, h, val)
		if !slices.Equal(a.px, b.px) || n < h && n != len(datos)/paso {
			t.Fatalf("%dx%d: no sale lo mismo (%d filas)", w, h, n)
		}
	}
}
