package render

import (
	"encoding/base64"
	"testing"

	"gopdf/pdf"
)

// formaResto es un formulario de 100 x 100 con esos recursos.
func formaResto(dic, recursos, contenido string) string {
	return objFlujo("/Type /XObject /Subtype /Form /BBox [0 0 100 100] "+dic+" /Resources << "+recursos+" >>", contenido)
}

// Un grupo aislado se mezcla en el espacio de su /CS (11.6.6): en CMYK, tinta a tinta, y en gris, con las luminosidades.
func TestTintaGrupos(t *testing.T) {
	const todo = " 0 0 100 100 re f "
	const degr = "<< /ShadingType 2 /ColorSpace /DeviceCMYK /Coords [0 0 100 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /C0 [0 0 0 .5] /C1 [0 0 0 .5] /N 1 >> >>"
	const rec = "/ExtGState << /H << /ca .5 >> /M << /BM /Multiply >> >> /Shading << /S " + degr + " >> /XObject << /I 8 0 R >>"
	im := objImagen("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceCMYK", []byte{0, 0, 0, 128})
	for _, c := range []struct{ n, cs, a, b string }{ // en CMYK, a dentro del grupo tiene que verse como b
		{"opacidad", "CMYK", "1 0 0 0 k" + todo + "/H gs 0 0 0 1 k" + todo, ".5 0 0 .5 k" + todo},
		{"multiplicar", "CMYK", ".5 0 0 .2 k" + todo + "/M gs 0 .4 0 .5 k" + todo, ".5 .4 0 .6 k" + todo},
		{"degradado", "CMYK", "1 0 0 0 k" + todo + "/H gs /S sh", ".5 0 0 .25 k" + todo},
		{"imagen", "CMYK", "1 0 0 0 k" + todo + "/H gs q 100 0 0 100 0 0 cm /I Do Q", ".5 0 0 .25 k" + todo},
		{"nada que mezclar", "CMYK", ".2 .5 1 rg" + todo, ".2 .5 1 rg" + todo},
		{"gris", "Gray", ".2 .5 1 rg" + todo + "/M gs 1 .2 .3 rg" + todo, ".272 g" + todo},
		{"nada que mezclar en gris", "Gray", ".2 .5 1 rg" + todo, ".2 .5 1 rg" + todo},
	} {
		if c.n[0] == 'n' { // sin nada en los recursos que pueda mezclar
			a := pintaImagenes(t, "/I7 Do", formaResto("/Group << /S /Transparency /I true /CS /Device"+c.cs+" >>", "", c.a))(50, 50)
			if b := pintaImagenes(t, c.b)(50, 50); a != b {
				t.Errorf("%s: %v y no %v", c.n, a, b)
			}
			continue
		}
		b := pintaImagenes(t, c.b)(50, 50)
		if a := pintaImagenes(t, "/I7 Do", formaResto("/Group << /S /Transparency /I true /CS /Device"+c.cs+" >>", rec, c.a), im)(50, 50); !casiIgual(a, b, 2) {
			t.Errorf("%s: %v y no %v", c.n, a, b)
		}
	}
	// El grupo de la página, que siempre es aislado.
	d := pdfAnotaciones(t, "", "null")
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	p.Dict["Group"] = pdf.Dict{"S": pdf.Name("Transparency"), "CS": pdf.Name("DeviceCMYK")}
	p.Dict["Contents"] = &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("1 0 0 0 k 0 0 100 100 re f /H gs 0 0 0 1 k 0 0 100 50 re f")}
	p.Recursos = pdf.Dict{"ExtGState": pdf.Dict{"H": pdf.Dict{"ca": .5}}}
	px := DibujarPagina(d, p, 100, 100, NuevasCaches())
	es := pintaImagenes(t, ".5 0 0 .5 k 0 0 100 100 re f")(50, 50)
	if v := [3]int{int(px[3*7550]), int(px[3*7550+1]), int(px[3*7550+2])}; !casiIgual(v, es, 2) {
		t.Errorf("página: %v y no %v", v, es)
	}
}

// Un color que no se puede imprimir va al más parecido, no a otro tono.
func TestTintaFueraDeGama(t *testing.T) {
	for _, c := range [][3]float32{{0, 0, 1}, {0, 1, 0}, {.2, .5, 1}, {.5, .5, .5}, {.1, .5, .2}, {1, .8, .7}} {
		v := tintaCMYK.invertir(c[0], c[1], c[2])
		r, g, b := esCMYK{}.RGB([]float64{float64(v[0]), float64(v[1]), float64(v[2]), float64(v[3])})
		q := [3]float32{r, g, b}
		for i := range q {
			for j := range q {
				if c[i] > c[j]+.05 && q[i] < q[j] {
					t.Errorf("%v sale %v", c, q)
				}
			}
		}
	}
}

// /TR y /TR2 cambian los colores de lo que se pinta opaco (10.5 y 11.7.5.2).
func TestTransferencias(t *testing.T) {
	const f = "<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>"
	const g = "<< /FunctionType 2 /Domain [0 1] /C0 [0] /C1 [1] /N 2 >>"
	im := objImagen("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB", []byte{255, 51, 0})
	pinta := "1 .2 0 rg 0 50 50 50 re f 1 .2 0 RG 20 w 50 75 m 100 75 l S q 50 0 0 50 0 0 cm /I Do Q 50 0 50 50 re W n /S sh"
	const sh = "/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 100 0] /Extend [true true] /Function << /FunctionType 2 /Domain [0 1] /C0 [1 .2 0] /C1 [1 .2 0] /N 1 >> >> >>"
	normal, inv := [3]int{255, 51, 0}, [3]int{0, 204, 255}
	for _, c := range []struct {
		gs, antes string
		es        [3]int
	}{
		{"/TR " + f, "", inv},
		{"/TR2 " + f, "", inv},
		{"/TR " + f + " /TR2 " + g, "", [3]int{255, 10, 0}}, // manda /TR2
		{"/TR [" + f + " " + g + " /Identity " + f + "]", "", [3]int{0, 10, 0}},
		{"/TR /Identity", "/B gs ", normal},
		{"/TR2 /Default", "/B gs ", normal},
		{"/LW 1", "/B gs ", inv},
		{"/BM /Multiply /TR " + f, "", normal},
		{"/ca .5 /CA .5 /TR " + f, "", [3]int{255, 153, 128}},
	} {
		ver := pintaImagenes(t, "/I7 Do", formaResto("", "/ExtGState << /A << "+c.gs+" >> /B << /TR "+f+" >> >> /XObject << /I 8 0 R >> "+sh, c.antes+"/A gs "+pinta), im)
		for _, p := range [][2]int{{25, 25}, {75, 25}, {25, 75}, {75, 75}} {
			if v := ver(p[0], p[1]); !casiIgual(v, c.es, 2) {
				t.Errorf("%s %s, en %v: %v y no %v", c.antes, c.gs, p, v, c.es)
			}
		}
	}
	// Dentro de un grupo que no se pinta opaco, tampoco.
	d := formaResto("/Group << /S /Transparency >>", "/ExtGState << /A << /TR "+f+" >> >>", "/A gs 1 .2 0 rg 0 0 100 100 re f")
	for _, c := range []struct {
		gs string
		es [3]int
	}{{"/ca 1", inv}, {"/ca .5", [3]int{255, 153, 128}}} {
		if v := pintaImagenes(t, "/I7 Do", formaResto("", "/ExtGState << /H << "+c.gs+" >> >> /XObject << /X 8 0 R >>", "/H gs /X Do"), d)(50, 50); !casiIgual(v, c.es, 2) {
			t.Errorf("en un grupo con %s: %v y no %v", c.gs, v, c.es)
		}
	}
}

// fuenteCFF2 es una OpenType variable, hecha para este test: .notdef, A y B, con un palo de 100 o 140 y una panza.
const fuenteCFF2 = "T1RUTwAGAEAAAgAgQ0ZGMiGFpZ4AAAEMAAAAx2NtYXAADACVAAAA2AAAADRoZWFkL9wgbAAAAGwAAAA2aGhlYQUvAg8AAACkAAAAJGhtdHgCigBkAAAA0AAAAAhtYXhwAANQAAAAAMgAAAAGAAEAAAABAABir8epXw889QADA+gAAAAA51xtsgAAAADnXG8eADIAAAHbArwAAAADAAIAAAAAAAAAAQAAAyD/OAAAAlgAMgB9AdsAAQAAAAAAAAAAAAAAAAAAAAEAAFAAAAMAAAJYADIAMgAyAAAAAgAAAAMAAAAUAAMAAQAAABQABAAgAAAABAAEAAEAAABC//8AAABB////wAABAAAAAAIABQAI91AMJNARnBgAAAAAADIAAQAAAAwAAQAAACgAAgACAABAAEAAAAAAAAAAAAAAAAAAAABAAEAAAAAAAAACAAAAAQAAAAMBASVJb70W7/cqx4wQ+VAn+ypPjBAG9/L9UBXv74v4iCfvCFlAbYwQBr0W7/cqx4wQ+VAn+ypPjBAG9/L9UBXv74v4iCfvCFlAbYwQBr0W9yD3KseMEPlQ+yD7Kk+MEAb38v1QFe/vi/iIJ+8IRUBtjBAGAAAAAQEBBYv3WxIA"

// Una fuente con sus contornos en CFF2 se ve, con los anchos y las formas de la fuente sin variar.
func TestCFF2(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString(fuenteCFF2)
	if err != nil {
		t.Fatal(err)
	}
	p, err := leerCFF2(leerTablasTT(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.cs) != 3 || len(p.anchos2) != 3 || p.anchos2[1] != 600 {
		t.Fatalf("%d glifos, anchos %v", len(p.cs), p.anchos2)
	}
	prog := objFlujo("/Subtype /OpenType", string(b))
	desc := "<< /Type /FontDescriptor /FontName /X /Flags 32 /FontBBox [0 0 600 700] /ItalicAngle 0 /Ascent 700 /Descent 0 /CapHeight 700 /StemV 80 /FontFile3 9 0 R >>"
	for _, c := range []struct{ n, fuente, texto string }{
		{"simple", "<< /Type /Font /Subtype /Type1 /BaseFont /X /Encoding /WinAnsiEncoding /FontDescriptor 8 0 R >>", "(AB)"},
		{"compuesta", "<< /Type /Font /Subtype /Type0 /BaseFont /X /Encoding /Identity-H /DescendantFonts [<< /Type /Font /Subtype /CIDFontType0 /BaseFont /X " +
			"/CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /DW 600 /FontDescriptor 8 0 R >>] >>", "<00010002>"},
	} {
		ver := pintaImagenes(t, "/I7 Do", formaResto("", "/Font << /F 10 0 R >>", "BT /F 80 Tf 0 20 Td "+c.texto+" Tj ET"), desc, prog, c.fuente)
		// El palo de la A va de 4 a 12, y el de la B, de 52 a 63,2; las panzas, de 28 a 38 y de 76 a 86.
		for x, negro := range map[int]bool{2: false, 6: true, 10: true, 14: false, 33: true, 45: false, 54: true, 61: true, 65: false, 80: true} {
			if v := ver(x, 50); (v[0] < 128) != negro {
				t.Errorf("%s, en x = %d: %v", c.n, x, v)
			}
		}
	}
	for i := range b { // rota, no se cae
		roto := append([]byte(nil), b...)
		roto[i] ^= 0xFF
		if p, err := leerCFF2(leerTablasTT(roto)); err == nil {
			for g := range p.cs {
				p.contorno(g)
			}
		}
	}
}
