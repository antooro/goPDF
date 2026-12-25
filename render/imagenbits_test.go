package render

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"testing"
)

// Una imagen de un bit se dibuja igual venga en JBIG2 o sin comprimir, y como la misma imagen a ocho bits, que va por
// otro camino.
func TestImagenBits(t *testing.T) {
	leer := func(n string) []byte {
		b, err := os.ReadFile("../jbig2/testdata/" + n)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pagina, comunes, pbm := leer("texto.jb2e"), leer("texto.jb2g"), leer("texto.pbm")
	var w, h int
	fmt.Sscanf(string(pbm), "P4\n%d %d\n", &w, &h)
	paso := (w + 7) / 8
	crudos := bytes.Clone(pbm[len(pbm)-paso*h:])
	for i := range crudos {
		crudos[i] ^= 0xFF // en el PDF el negro es 0
	}
	ocho := make([]byte, w*h)
	for i := range ocho {
		ocho[i] = -(crudos[i/w*paso+i%w/8] >> (7 - i%w%8) & 1)
	}
	stream := func(dic string, datos []byte) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
	}
	dibujar := func(dic string, datos []byte, lado int, cm string) []byte {
		img := stream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d %s", w, h, dic), datos)
		f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>",
			"0.2 0.7 0.9 rg 0 0 100 100 re f 0.8 0.1 0.3 rg "+cm+" cm /I Do")
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, img,
			stream("", comunes))
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, lado, lado, NuevasCaches())
	}
	jb := "/Filter /JBIG2Decode /DecodeParms << /JBIG2Globals 8 0 R >> /BitsPerComponent 1 "
	defer func(n int) { minFilasBits = n }(minFilasBits)
	minFilasBits = 1 << 30
	for _, cm := range []string{"100 0 0 100 0 0", "93.7 0 0 81.3 2.1 7.9", "-93.7 0 0 -81.3 97 95", "410 0 0 -390 -120 260", "-90 0 0 90 95 5", "60 30 -30 60 35 5"} {
		for _, lado := range []int{30, 170, 190, 400} {
			for _, c := range []struct{ uno, ocho string }{
				{"/ColorSpace /DeviceGray", "/ColorSpace /DeviceGray"},
				{"/ColorSpace /DeviceGray /Decode [1 0]", "/ColorSpace /DeviceGray /Decode [1 0]"},
				{"/ColorSpace [/Indexed /DeviceRGB 1 <10A0F0F02040>]", "/ColorSpace [/Separation /X /DeviceRGB " +
					"<< /FunctionType 2 /Domain [0 1] /N 1 /C0 [0.0627451 0.627451 0.941176] /C1 [0.941176 0.12549 0.25098] >>]"},
				{"/ColorSpace /DeviceGray /Mask [1 1]", "/ColorSpace /DeviceGray /Mask [255 255]"},
				{"/ImageMask true", ""},
				{"/ImageMask true /Decode [1 0]", ""},
			} {
				a := dibujar("/BitsPerComponent 1 "+c.uno, crudos, lado, cm)
				minFilasBits = 1
				if b := dibujar("/BitsPerComponent 1 "+c.uno, crudos, lado, cm); !bytes.Equal(a, b) {
					t.Errorf("%s a %d, %s: por filas no sale como entera", cm, lado, c.uno)
				}
				if a, b := dibujar("/BitsPerComponent 1 "+c.uno, crudos[:paso*h/3], lado, cm), 1<<30; true {
					minFilasBits = b
					if b := dibujar("/BitsPerComponent 1 "+c.uno, crudos[:paso*h/3], lado, cm); !bytes.Equal(a, b) {
						t.Errorf("%s a %d, %s: cortada, por filas no sale como entera", cm, lado, c.uno)
					}
				}
				if b := dibujar(jb+c.uno, pagina, lado, cm); !bytes.Equal(a, b) {
					t.Errorf("%s a %d, %s: JBIG2 no sale como los bits crudos", cm, lado, c.uno)
				}
				if c.ocho == "" {
					continue
				}
				b, peor := dibujar("/BitsPerComponent 8 "+c.ocho, ocho, lado, cm), 0
				for i := range a {
					peor = max(peor, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
				}
				if peor > 1 {
					t.Errorf("%s a %d, %s: hasta %d de diferencia con ocho bits", cm, lado, c.uno, peor)
				}
			}
		}
	}
	// Una máscara es la imagen con clave de color puesta en el color de relleno: basta con ver que pinta lo contrario
	// al darle la vuelta.
	x := dibujar("/BitsPerComponent 1 /ImageMask true", crudos, 200, "100 0 0 100 0 0")
	for i := range crudos {
		crudos[i] ^= 0xFF
	}
	if y := dibujar("/BitsPerComponent 1 /ImageMask true /Decode [1 0]", crudos, 200, "100 0 0 100 0 0"); !bytes.Equal(x, y) {
		t.Error("una máscara invertida con /Decode [1 0] no sale igual")
	}
}

// Una imagen que se infla y reduce en paralelo sale como por el camino normal, también con máscara suave.
func TestReducirParaleloMascara(t *testing.T) {
	defer func(v int) { minReducirParalelo = v }(minReducirParalelo)
	const w, h = 900, 1400
	datos := make([]byte, w*h)
	v := uint32(1)
	for i := range datos {
		v = v*1664525 + 1013904223
		datos[i] = byte(v>>24) & 0x7F
	}
	comprimir := func(b []byte) []byte {
		var o bytes.Buffer
		z := zlib.NewWriter(&o)
		z.Write(b)
		z.Close()
		return o.Bytes()
	}
	stream := func(w, h int, dic string, b []byte) string {
		b = comprimir(b)
		return fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 "+
			"/Filter /FlateDecode %s /Length %d >>\nstream\n%s\nendstream", w, h, dic, len(b), b)
	}
	f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>", "1 0 0 rg 0 0 100 100 re f 100 0 0 100 0 0 cm /I Do")
	d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f,
		stream(w, h, "/SMask 8 0 R", datos), stream(2, 1, "", []byte{0, 255}))
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	a := DibujarPagina(d, p, 200, 200, NuevasCaches())
	minReducirParalelo = 0
	b := DibujarPagina(d, p, 200, 200, NuevasCaches())
	if !bytes.Equal(a, b) {
		t.Error("no salen iguales")
	}
	if i := 3 * (100*200 + 10); a[i] != 255 || a[i+1] != 0 {
		t.Error("la parte transparente no deja ver el fondo:", a[i:i+3])
	}
}
