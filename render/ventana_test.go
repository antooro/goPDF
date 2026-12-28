package render

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"testing"
)

// Leer solo la parte de una imagen que se ve da el mismo dibujo que tenerla entera.
func TestVentana(t *testing.T) {
	defer func(a, b int) { minVentana, minVentanaBits = a, b }(minVentana, minVentanaBits)
	g := rand.New(rand.NewSource(5))
	const w, h = 1203, 907
	ruido := func(n int) []byte {
		b := make([]byte, n)
		g.Read(b)
		// Manchas de varias muestras: con ruido puro no se vería un desplazamiento en las reducidas.
		for i := range b {
			if i%7 != 0 {
				b[i] = b[i-1]
			}
		}
		return b
	}
	flate := func(b []byte) string {
		var o bytes.Buffer
		z := zlib.NewWriter(&o)
		z.Write(b)
		z.Close()
		return o.String()
	}
	img := func(mas string, bpc int, datos string) string {
		return fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent %d %s /Length %d >>\nstream\n%s\nendstream",
			w, h, bpc, mas, len(datos), datos)
	}
	foto := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			foto.SetGray(x, y, color.Gray{Y: uint8(x*x/900 + y*3)})
		}
	}
	var jpg bytes.Buffer
	jpeg.Encode(&jpg, foto, nil)
	fax := ruido(60000)
	mascara := img("/ColorSpace /DeviceGray /Filter /FlateDecode", 8, flate(ruido(w*h)))
	casos := []struct{ nombre, img string }{
		{"rgb", img("/ColorSpace /DeviceRGB /Filter /FlateDecode", 8, flate(ruido(3*w*h)))},
		{"gris de 4 bits", img("/ColorSpace /DeviceGray /Filter /FlateDecode", 4, flate(ruido((w+1)/2*h)))},
		{"cmyk", img("/ColorSpace /DeviceCMYK /Filter /FlateDecode", 8, flate(ruido(4*w*h)))},
		{"16 bits", img("/ColorSpace /DeviceGray /Filter /FlateDecode", 16, flate(ruido(2*w*h)))},
		{"un bit", img("/ColorSpace /DeviceGray /Filter /FlateDecode", 1, flate(ruido((w+7)/8*h)))},
		{"cortada", img("/ColorSpace /DeviceRGB /Filter /FlateDecode", 8, flate(ruido(3*w*h/2)))},
		{"fax", img(fmt.Sprintf("/ColorSpace /DeviceGray /Filter /CCITTFaxDecode /DecodeParms << /K 0 /Columns %d >>", w), 1, string(fax))},
		{"jpeg", img("/ColorSpace /DeviceGray /Filter /DCTDecode", 8, jpg.String())},
		{"plantilla", img("/ImageMask true /Filter /FlateDecode", 1, flate(ruido((w+7)/8*h)))},
		{"con máscara", img("/ColorSpace /DeviceRGB /SMask 8 0 R /Filter /FlateDecode", 8, flate(ruido(3*w*h)))},
	}
	matrices := []string{"2500 0 0 2100 -900 -700", "-2500 0 0 2100 1900 -700", "0 1900 -2300 0 1500 -800", "900 300 -250 1000 -400 -500",
		"290 0 0 330 -60 -90", "20000 0 0 21000 -9000 -7000", "2500 0 0 2100 20 30"}
	for _, c := range casos {
		for _, m := range matrices {
			usada := false
			dibujar := func(min int) []byte {
				minVentana, minVentanaBits = min, min
				f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>", "0.2 0.7 0.9 rg 0 0 100 100 re f "+m+" cm /I Do")
				d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, c.img, mascara)
				p, err := d.Pagina(1)
				if err != nil {
					t.Fatal(err)
				}
				ca := NuevasCaches()
				b := DibujarPagina(d, p, 300, 300, ca)
				for k := range ca.imagenes {
					usada = usada || !k.g.ven.entera()
				}
				return b
			}
			a, b := dibujar(1<<40), dibujar(1)
			peor := 0
			for i := range a {
				peor = max(peor, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
			}
			if !usada {
				t.Errorf("%s, %s: no ha usado la ventana", c.nombre, m)
			}
			if peor > 1 {
				t.Errorf("%s, %s: difiere en %d", c.nombre, m, peor)
			}
		}
	}
}
