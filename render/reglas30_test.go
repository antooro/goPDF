package render

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"testing"

	"gopdf/pdf"
)

func pintar30(contenido []byte, recursos pdf.Dict) *Lienzo {
	l := NuevoLienzo(IRect{0, 0, 100, 100})
	nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, recursos, NuevasCaches(), IRect{0, 0, 100, 100}).Ejecutar(contenido)
	l.vaciarCola()
	return l
}

func alfa30(l *Lienzo, x, y int) float32 { return l.P[4*(y*100+x)+3] }

func forma30(contenido string, extra pdf.Dict) *pdf.Stream {
	d := pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 100, 100}}
	for k, v := range extra {
		d[k] = v
	}
	return &pdf.Stream{Raw: []byte(contenido), Dict: d}
}

// Una máscara de luminosidad CMYK sin /BC tiene el fondo negro, salvo si su grupo solo lleva q y Q: entonces no se aplica.
func TestMascaraCMYKSinFondo(t *testing.T) {
	for _, c := range []struct {
		grupo    string
		izq, der float32
	}{{"0 0 0 0 k 0 0 50 100 re f", 1, 0}, {"q Q\r\n", 1, 1}, {"", 0, 0}} {
		g := forma30(c.grupo, pdf.Dict{"Group": pdf.Dict{"S": pdf.Name("Transparency"), "CS": pdf.Name("DeviceCMYK")}})
		gs := pdf.Dict{"SMask": pdf.Dict{"S": pdf.Name("Luminosity"), "G": g}}
		l := pintar30([]byte("/M gs 1 0 0 rg 0 0 100 100 re f"), pdf.Dict{"ExtGState": pdf.Dict{"M": gs}})
		if a, b := alfa30(l, 20, 50), alfa30(l, 80, 50); a != c.izq || b != c.der {
			t.Errorf("%q: %g y %g, no %g y %g", c.grupo, a, b, c.izq, c.der)
		}
	}
}

// Los datos de una imagen en línea acaban donde dice su Flate, aunque lleven un « EI » dentro sin comprimir.
func TestEnLineaConEIDentro(t *testing.T) {
	datos := make([]byte, 64*64)
	copy(datos[1000:], " EI Q q 1 0 0 rg ")
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, zlib.NoCompression)
	w.Write(datos)
	w.Close()
	c := append([]byte("q 100 0 0 100 0 0 cm BI /W 64 /H 64 /BPC 8 /CS /G /F /Fl ID "), z.Bytes()...)
	l := pintar30(append(c, " EI Q\n"...), pdf.Dict{})
	if a := alfa30(l, 50, 95); a != 1 {
		t.Errorf("la imagen no se ha dibujado: %g", a)
	}
	if n := pdf.FinFlate(append(z.Bytes(), " EI"...), 1<<16); n != z.Len() {
		t.Errorf("acaba en %d y no en %d", n, z.Len())
	}
}

// Formularios trescientos niveles hacia dentro.
func TestFormulariosMuyHondos(t *testing.T) {
	f := forma30("1 0 0 rg 0 0 100 100 re f", nil)
	for range 299 {
		f = forma30("/F Do", pdf.Dict{"Resources": pdf.Dict{"XObject": pdf.Dict{"F": f}}})
	}
	if a := alfa30(pintar30([]byte("/F Do"), pdf.Dict{"XObject": pdf.Dict{"F": f}}), 50, 50); a != 1 {
		t.Errorf("no se ha dibujado: %g", a)
	}
}

// Un mosaico de celdas estrechísimas y de dos píxeles de alto conserva sus rayas.
func TestMosaicoEstrecho(t *testing.T) {
	p := &pdf.Stream{Raw: []byte("1 0 0 rg 0 1 1 1 re f"), Dict: pdf.Dict{"PatternType": 1, "PaintType": 1, "TilingType": 1,
		"BBox": pdf.Array{0, 0, 1, 2}, "XStep": 1, "YStep": 2, "Resources": pdf.Dict{}, "Matrix": pdf.Array{.001, 0, 0, 1, 0, 0}}}
	l := pintar30([]byte("/Pattern cs /P scn 0 0 100 100 re f"), pdf.Dict{"Pattern": pdf.Dict{"P": p}})
	if a, b := alfa30(l, 50, 50), alfa30(l, 50, 51); min(a, b) > 0.01 || max(a, b) < 0.99 {
		t.Errorf("filas seguidas: %g y %g", a, b)
	}
}

// Los CID de Adobe-CNS1, también donde su orden no es el de Big5.
func TestCIDBig5(t *testing.T) {
	for _, c := range []struct {
		big5 string
		cid  int
	}{{"\xa4\xa4", 661}, {"\xad\xb6", 2091}, {"\xc5\xe9", 5911}, {"\xb9\xcf", 4001}} {
		r, _ := decodificadorCMap("ETen-B5-H")([]byte(c.big5))
		if got := cidBig5(r); got != c.cid {
			t.Error(fmt.Sprintf("%x", c.big5), string(r), got, "no", c.cid)
		}
	}
}
