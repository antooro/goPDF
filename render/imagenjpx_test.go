package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"testing"
)

func leerPrueba(t *testing.T, nombre string) []byte {
	t.Helper()
	b, err := os.ReadFile("../jpx/testdata/" + nombre)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func caja(tipo string, datos ...byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(8+len(datos)))
	return append(append(b, tipo...), datos...)
}

// jp2 envuelve un flujo de código con las cajas de cabecera dadas.
func jp2(flujo []byte, cabeceras ...[]byte) []byte {
	b := caja("jP  ", 0x0D, 0x0A, 0x87, 0x0A)
	b = append(b, caja("jp2h", bytes.Join(cabeceras, nil)...)...)
	return append(b, caja("jp2c", flujo...)...)
}

// Una imagen JPXDecode sin pérdidas se dibuja como la misma imagen sin comprimir, entera o reducida.
func TestImagenJPX(t *testing.T) {
	foto := leerPrueba(t, "foto.ppm")
	const w, h = 83, 61
	crudos := foto[len(foto)-3*w*h:]
	dibujar := func(dic string, datos []byte, lado int) []byte {
		img := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d %s /Length %d >>\nstream\n%s\nendstream",
			w, h, dic, len(datos), datos)
		f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>", "100 0 0 100 0 0 cm /I Do")
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, img)
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, lado, lado, NuevasCaches())
	}
	for _, lado := range []int{20, 40, 83, 200} {
		a := dibujar("/ColorSpace /DeviceRGB /BitsPerComponent 8", crudos, lado)
		for _, f := range []string{"lrcp.j2k", "caja.jp2", "rpcl.j2k"} {
			for _, cs := range []string{"", "/ColorSpace /DeviceRGB"} {
				b := dibujar("/Filter /JPXDecode "+cs, leerPrueba(t, f), lado)
				suma := 0
				for i := range a {
					d := int(a[i]) - int(b[i])
					suma += max(d, -d)
				}
				tope := 0.0
				if lado < 30 { // a menos resolución: la baja de la ondícula no es exactamente la media
					tope = 5
				}
				if m := float64(suma) / float64(len(a)); m > tope {
					t.Errorf("%s %q a %d: diferencia media %.2f", f, cs, lado, m)
				}
			}
		}
	}
}

func TestCanalesJPX(t *testing.T) {
	g := rejilla{rx: 1, ry: 1}
	gris, rgb := leerPrueba(t, "gris.j2k"), leerPrueba(t, "lrcp.j2k")
	base := leerJPX(gris, nil, g, 0)
	if base == nil || base.n != 1 || base.w != 83 || base.h != 61 {
		t.Fatalf("gris: %+v", base)
	}
	// Paleta de 256 colores: rojo = valor, verde = 255 - valor, azul = 7.
	pal := []byte{1, 0, 3, 7, 7, 7}
	for i := 0; i < 256; i++ {
		pal = append(pal, byte(i), byte(255-i), 7)
	}
	con := jp2(gris, caja("pclr", pal...), caja("cmap", 0, 0, 1, 0, 0, 0, 1, 1, 0, 0, 1, 2))
	p := leerJPX(con, nil, g, 0)
	if p == nil || p.n != 3 {
		t.Fatalf("paleta: %+v", p)
	}
	for i, v := range base.px {
		if p.px[3*i] != v || p.px[3*i+1] != 255-v || p.px[3*i+2] != 7 {
			t.Fatalf("paleta: muestra %d = %v con índice %d", i, p.px[3*i:3*i+3], v)
		}
	}
	// Si el PDF da un espacio indexado, la paleta de dentro no cuenta.
	if q := leerJPX(con, &esIndexado{}, g, 0); q == nil || q.n != 1 || !bytes.Equal(q.px, base.px) {
		t.Error("con un espacio indexado se esperaban los índices tal cual")
	}
	// El tercer canal es la opacidad y el primero el gris.
	cdef := caja("cdef", 0, 2, 0, 0, 0, 0, 0, 1, 0, 2, 0, 1, 0, 0)
	color := leerJPX(rgb, nil, g, 0)
	a := leerJPX(jp2(rgb, cdef), esGray{}, g, 1)
	if a == nil || a.n != 1 || a.alfa == nil {
		t.Fatalf("opacidad: %+v", a)
	}
	for i := range a.px {
		if a.px[i] != color.px[3*i] || a.alfa[i] != color.px[3*i+2] {
			t.Fatalf("opacidad: muestra %d", i)
		}
	}
	if s := leerJPX(jp2(rgb, cdef), esGray{}, g, 0); s == nil || s.alfa != nil {
		t.Error("sin /SMaskInData la opacidad no se usa")
	}
	for _, roto := range [][]byte{nil, gris[:40], []byte("nada"), jp2(nil)} {
		if leerJPX(roto, nil, g, 0) != nil {
			t.Error("un fichero roto debería dar nil")
		}
	}
}

// El /Decode de una imagen JPEG 2000 no cuenta.
func TestDecodeJPX(t *testing.T) {
	datos := leerPrueba(t, "caja.jp2")
	dibujar := func(dec string) []byte {
		img := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 83 /Height 61 /ColorSpace /DeviceRGB %s /Filter /JPXDecode /Length %d >>\nstream\n%s\nendstream",
			dec, len(datos), datos)
		f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>", "100 0 0 100 0 0 cm /I Do")
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, img)
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, 83, 83, NuevasCaches())
	}
	if !bytes.Equal(dibujar(""), dibujar("/Decode [1 0 1 0 1 0]")) {
		t.Error("le da la vuelta")
	}
}
