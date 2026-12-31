package render

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

type puntoRotos struct {
	x, y int // desde arriba a la izquierda
	c    [3]int
}

var (
	blancoR, negroR   = [3]int{255, 255, 255}, [3]int{}
	rojoR, azulR, amR = [3]int{255, 0, 0}, [3]int{0, 0, 255}, [3]int{255, 255, 0}
)

// pdfRotos: una página de 100x100. pagina y catalogo son claves de más; objs van del 5 en adelante.
func pdfRotos(pagina, catalogo, contenido string, objs ...string) []byte {
	var b strings.Builder
	b.WriteString("%PDF-1.7\n")
	for i, o := range append([]string{"<</Type/Catalog/Pages 2 0 R" + catalogo + ">>", "<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 100 100]/Contents 4 0 R" + pagina + ">>",
		fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(contenido), contenido)}, objs...) {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	b.WriteString("trailer\n<</Root 1 0 R>>\n%%EOF\n")
	return []byte(b.String())
}

func dibujarRotos(t *testing.T, nombre string, b []byte) []byte {
	t.Helper()
	d, err := pdf.AbrirDatos(b)
	if err != nil {
		t.Fatal(nombre, err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(nombre, err)
	}
	return DibujarPagina(d, p, 100, 100, NuevasCaches())
}

func mirarRotos(t *testing.T, nombre string, b []byte, ps []puntoRotos) {
	t.Helper()
	s := dibujarRotos(t, nombre, b)
	for _, p := range ps {
		i := 3 * (p.y*100 + p.x)
		if c := [3]int{int(s[i]), int(s[i+1]), int(s[i+2])}; !pareceA(c, p.c) {
			t.Errorf("%s: en (%d, %d) sale %v y debe ser %v", nombre, p.x, p.y, c, p.c)
		}
	}
}

// Contenidos con operadores mal usados: se deja de lado el que está mal, no lo que viene detrás.
func TestRotosContenido(t *testing.T) {
	const cola = " 0 0 1 rg 60 60 30 30 re f" // tras el fallo, un cuadro azul arriba a la derecha
	azul := puntoRotos{75, 25, azulR}
	for _, c := range []struct {
		n, c string
		ps   []puntoRotos
	}{
		{"l sin punto actual", "1 0 0 rg 10 10 l 40 10 l 40 40 l 10 40 l f" + cola, []puntoRotos{azul, {30, 80, blancoR}}},
		{"c sin punto actual", "1 0 0 RG 20 w 10 10 20 20 40 40 c S" + cola, []puntoRotos{azul, {25, 75, blancoR}}},
		{"W n sin trazado", "W n 1 0 0 rg 10 10 30 30 re f" + cola, []puntoRotos{azul, {25, 75, rojoR}}},
		{"guion negativo", "1 0 0 RG 20 w [-5 3] 0 d 0 20 m 100 20 l S" + cola, []puntoRotos{azul, {20, 80, rojoR}, {50, 80, rojoR}, {53, 80, rojoR}}},
		{"imagen en línea sin EI", "q 40 0 0 40 0 0 cm BI /W 1 /H 1 /BPC 8 /CS /RGB ID \xff\x00\x00 Q" + cola, []puntoRotos{azul, {20, 80, rojoR}}},
		{"d1 fuera de un glifo", "9 0 0 0 9 9 d1 1 0 0 rg 10 10 30 30 re f" + cola, []puntoRotos{azul, {25, 75, rojoR}}},
		{"q sin cuenta", strings.Repeat("q ", 400000) + "1 0 0 rg 10 10 30 30 re f " + strings.Repeat("Q ", 400000) + "0 60 30 30 re f" + cola,
			[]puntoRotos{azul, {25, 75, rojoR}, {15, 25, negroR}}},
	} {
		mirarRotos(t, c.n, pdfRotos("", "", c.c), c.ps)
	}
	// Lo que revienta deja de dibujar lo que sigue: aquí, el cuadro azul.
	mirarRotos(t, "Indexed negativo", pdfRotos("/Resources<</ColorSpace<</I[/Indexed/DeviceRGB -1<FF0000>]>>>>", "", "/I cs 0 sc 10 10 30 30 re f"+cola), []puntoRotos{azul})
	dibujarRotos(t, "BI sin acabar", pdfRotos("", "", "1 0 0 rg 0 0 9 9 re f BI /W 1 "))
	mirarRotos(t, "letras en Lab", pdfRotos("/Resources<</ColorSpace<</L[/Lab<</WhitePoint[0.95 1 1.09]>>]>>/ExtGState<</G<</ca 0.5>>>>/Font<</F<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>", "",
		"/G gs /L cs 50 0 0 sc BT /F 20 Tf 0 0 Td (MMM) Tj ET /G gs 0 0 1 rg 60 60 30 30 re f"), []puntoRotos{{75, 25, [3]int{128, 128, 255}}})
	dibujarRotos(t, "BI sin acabar 2", pdfRotos("", "", "BI /W"))
	mirarRotos(t, "malla con bits imposibles", pdfRotos("/Resources<</Shading<</M 5 0 R>>>>", "", "/M sh"+cola,
		"<</ShadingType 4/ColorSpace/DeviceGray/BitsPerCoordinate 9223372036854775807/BitsPerComponent 8/BitsPerFlag 8/Decode[0 100 0 100 0 1]/Length 9>>\nstream\n123456789\nendstream"), []puntoRotos{azul})
	mirarRotos(t, "patrón a años luz", pdfRotos("/Resources<</Pattern<</P 5 0 R>>>>", "", "/Pattern cs /P scn 0 0 50 50 re f"+cola,
		"<</PatternType 1/PaintType 1/TilingType 1/BBox[0 0 75.5 13.6]/XStep 195/YStep 106/Matrix[21.6 116.5 23.9 1 123456789012345678901234567890 1]/Resources<<>>/Length 25>>\nstream\n1 0 0 rg 0 0 60 60 re f  \nendstream"), []puntoRotos{azul})
	// Remates, uniones e ingletes que no existen: se quedan los que había.
	trazo := func(antes, malo string) []byte {
		return dibujarRotos(t, malo, pdfRotos("/Resources<</ExtGState<</G<</LC 7/LJ -1/ML -3>>>>>>", "", "20 w "+antes+malo+" 30 30 m 70 30 l 30 70 l S"))
	}
	for _, c := range [][2]string{{"2 J ", "80 J"}, {"2 J ", "-1 J"}, {"1 J ", "0.9 J"}, {"1 j ", "3 j"}, {"1 j ", "-1 j"}, {"", "-5 M"}, {"2 J 1 j ", "/G gs"}} {
		if !bytes.Equal(trazo(c[0], c[1]), trazo(c[0], "")) {
			t.Errorf("%q cambia lo que había", c[1])
		}
	}
	if b := trazo("", ""); bytes.Count(b, []byte{0}) < 1000 {
		t.Error("el trazo no se ve")
	}
	// Una /Type0 sin /DescendantFonts y con codificación de fuente simple es una simple.
	fuente := func(sub string) []byte {
		return dibujarRotos(t, sub, pdfRotos("/Resources<</Font<</F<</Type/Font/Subtype/"+sub+"/BaseFont/Times-Roman/Encoding/WinAnsiEncoding>>>>>>", "", "BT /F 40 Tf 5 20 Td (Mano) Tj ET"))
	}
	if !bytes.Equal(fuente("Type0"), fuente("Type1")) {
		t.Error("una /Type0 sin descendientes no sale como simple")
	}
	// Un /Tr que no existe no cambia el que había.
	letra := func(tr string) []byte {
		return dibujarRotos(t, tr, pdfRotos("/Resources<</Font<</F<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>", "", "BT /F 80 Tf "+tr+" 10 20 Td (M) Tj ET"))
	}
	if string(letra("0 Tr 9 Tr")) != string(letra("0 Tr")) {
		t.Error("9 Tr cambia cómo se pintan las letras")
	}
}

// Muchas imágenes en línea sin EI: no se busca una y otra vez hasta el final.
func TestRotosMuchasSinEI(t *testing.T) {
	b := pdfRotos("", "", strings.Repeat("BI /W 9 /H 9 /BPC 8 /CS /G ID x ", 60000)+"0 0 1 rg 0 0 100 100 re f")
	t0 := time.Now()
	dibujarRotos(t, "sin EI", b)
	if s := time.Since(t0); s > 5*time.Second {
		t.Errorf("tarda %v", s)
	}
}

// Qué capas se ven (8.11).
func TestRotosCapas(t *testing.T) {
	for _, c := range []struct {
		n, ocp, oc string
		visto      bool
	}{
		{"OFF manda sobre ON", "/D<</BaseState/OFF/ON[5 0 R]/OFF[5 0 R]>>", "5 0 R", false},
		{"ON con BaseState OFF", "/D<</BaseState/OFF/ON[5 0 R]>>", "5 0 R", true},
		{"/AS para ver", "/D<</AS[<</Event/View/Category[/View]/OCGs[5 0 R]>>]>>", "5 0 R", false},
		{"/AS para imprimir", "/D<</AS[<</Event/Print/Category[/View]/OCGs[5 0 R]>>]>>", "5 0 R", true},
		{"/Usage sin /AS", "/D<<>>", "5 0 R", true},
		{"OCMD con nulos", "/D<</OFF[5 0 R]>>", "6 0 R", false},
		{"OCMD con todo nulo", "/D<</OFF[5 0 R]>>", "7 0 R", true},
	} {
		color := blancoR
		if c.visto {
			color = rojoR
		}
		mirarRotos(t, c.n, pdfRotos("/Resources<</Properties<</P "+c.oc+">>>>", "/OCProperties<</OCGs[5 0 R]"+c.ocp+">>",
			"/OC /P BDC 1 0 0 rg 0 0 100 100 re f EMC", "<</Type/OCG/Name(a)/Usage<</View<</ViewState/OFF>>>>>>",
			"<</Type/OCMD/P/AnyOn/OCGs[null 99 0 R 5 0 R]>>", "<</Type/OCMD/P/AnyOn/OCGs[null 99 0 R]>>"), []puntoRotos{{50, 50, color}})
	}
}

// Banderas de las anotaciones: NoRotate e Invisible (12.5.3).
func TestRotosBanderasAnotacion(t *testing.T) {
	const ap = "<</Subtype/Form/BBox[0 0 40 20]/Length 57>>\nstream\n1 0 0 rg 0 0 40 20 re f 0 0 1 rg 0 0 10 20 re f          \nendstream"
	for _, c := range []struct {
		n, pagina, anot string
		ps              []puntoRotos
	}{
		// La esquina de arriba a la izquierda, (30, 60), cae girada en (60, 70), (70, 60) y (40, 30).
		{"derecha, a 90", "/Rotate 90", "/Subtype/Stamp/F 16", []puntoRotos{{63, 40, azulR}, {90, 40, rojoR}, {55, 40, blancoR}}},
		{"gira, a 90", "/Rotate 90", "/Subtype/Stamp", []puntoRotos{{50, 35, azulR}, {50, 60, rojoR}}},
		{"derecha, sin girar", "", "/Subtype/Stamp/F 16", []puntoRotos{{35, 50, azulR}, {60, 50, rojoR}}},
		{"desconocida e invisible", "", "/Subtype/Rara/F 1", []puntoRotos{{60, 50, blancoR}}},
		{"desconocida", "", "/Subtype/Rara", []puntoRotos{{60, 50, rojoR}}},
		{"conocida e invisible", "", "/Subtype/Stamp/F 1", []puntoRotos{{60, 50, rojoR}}},
	} {
		mirarRotos(t, c.n, pdfRotos(c.pagina+"/Annots[5 0 R]", "", "", "<</Type/Annot/Rect[30 40 70 60]/AP<</N 6 0 R>>"+c.anot+">>", ap), c.ps)
	}
}

// Campos de formulario sin apariencia: se escribe su valor. Se mira dónde cae la tinta.
func TestRotosCampos(t *testing.T) {
	campo := func(form, a string, objs ...string) []byte {
		return dibujarRotos(t, a, pdfRotos("/Annots[5 0 R]", "/AcroForm<</Fields[5 0 R]/DA(/Helv 20 Tf 0 g)"+form+">>", "",
			append([]string{"<</Type/Annot/Subtype/Widget/Rect[0 30 100 70]" + a + ">>"}, objs...)...))
	}
	tinta := func(b []byte, x0, x1 int) (n int) {
		for y := range 100 {
			for x := x0; x < x1; x++ {
				if i := 3 * (y*100 + x); int(b[i])+int(b[i+1])+int(b[i+2]) < 600 {
					n++
				}
			}
		}
		return n
	}
	const da = "/DA(/Helv 20 Tf 1 0 0 rg)"
	for _, c := range []struct {
		n, form, a string
		izq, der   bool
		objs       []string
	}{
		{"texto", "", "/FT/Tx/V(MM)", true, false, nil},
		{"texto a la derecha", "", "/FT/Tx/Q 2/V(MM)", false, true, nil},
		{"UTF-16", "", "/FT/Tx/V<FEFF004D004D>" + da, true, false, nil},
		{"heredado", "", "/Parent 6 0 R", true, false, []string{"<</FT/Tx/V(MM)>>"}},
		{"casillas", "", "/FT/Tx/Ff 16777216/MaxLen 2/V(MM)", true, true, nil},
		{"clave", "", "/FT/Tx/Ff 8192/V(MM)", true, false, nil},
		{"sin valor", "", "/FT/Tx", false, false, nil},
		{"oculto", "", "/FT/Tx/F 2/V(MM)", false, false, nil},
		{"varias líneas", "", "/FT/Tx/Ff 4096/V(M\\rM)", true, false, nil},
		{"combo", "", "/FT/Ch/Ff 131072/Opt[[(a)(MM)]]/V(a)", true, false, nil},
		{"lista", "", "/FT/Ch/Opt[(M)(N)]", true, false, nil},
		{"combo con valores repetidos", "", "/FT/Ch/Ff 131072/Opt[[(a)( )][(a)(MM)]]/V(a)/I[1]", true, false, nil},
		{"combo con valores repetidos, sin /I", "", "/FT/Ch/Ff 131072/Opt[[(a)( )][(a)(MM)]]/V(a)", false, false, nil},
		{"lista con valores repetidos", "", "/FT/Ch/Opt[[(b)( )][(a)( )][(a)( )]]/V(b)/I[1]/DA(/Helv 10 Tf 0 g)", true, true, nil},
		{"botón", "", "/FT/Btn/Ff 65536/MK<</CA(MMMM)>>", true, true, nil},
		{"casilla", "", "/FT/Btn/AS/Si/MK<</CA(n)>>/DA(/ZaDb 0 Tf 0 g)", true, true, nil},
		{"casilla vacía", "", "/FT/Btn/AS/Off/MK<</CA(n)>>", false, false, nil},
		{"apariencia sin texto, por rehacer", "/NeedAppearances true", "/FT/Tx/V(MM)/AP<</N 6 0 R>>", true, false,
			[]string{"<</Subtype/Form/BBox[0 0 100 40]/Length 10>>\nstream\n/Tx BMC EMC\nendstream"}},
		{"apariencia sin texto", "", "/FT/Tx/V(MM)/AP<</N 6 0 R>>", false, false,
			[]string{"<</Subtype/Form/BBox[0 0 100 40]/Length 10>>\nstream\n/Tx BMC EMC\nendstream"}},
	} {
		b := campo(c.form, c.a, c.objs...)
		if i, d := tinta(b, 0, 50), tinta(b, 50, 100); (i > 20) != c.izq || (d > 20) != c.der {
			t.Errorf("%s: tinta %d a la izquierda y %d a la derecha", c.n, i, d)
		}
	}
	texto := func(a string) []byte {
		return dibujarRotos(t, a, pdfRotos("/Annots[5 0 R]", "", "", "<</Type/Annot/Subtype/FreeText/Rect[0 0 100 100]/DA(/Helv 30 Tf 0 g)/BS<</W 0>>"+a+">>"))
	}
	if i, d := tinta(texto("/Contents(MM)"), 0, 60), tinta(texto("/Contents(MM)/Q 2"), 60, 100); i < 50 || d < 50 {
		t.Errorf("texto libre: tinta %d a la izquierda y %d a la derecha", i, d)
	}
	mirarRotos(t, "texto libre con fondo y recuadro", pdfRotos("/Annots[5 0 R]", "", "", "<</Type/Annot/Subtype/FreeText/Rect[20 20 80 80]/C[1 1 0]/DA(1 0 0 rg)/BS<</W 10>>>>"),
		[]puntoRotos{{50, 50, amR}, {25, 50, rojoR}, {15, 50, blancoR}})
	mirarRotos(t, "resaltado sin /QuadPoints", pdfRotos("/Annots[5 0 R]", "", "", "<</Type/Annot/Subtype/Highlight/Rect[0 0 100 100]/C[1 0 0]>>"), []puntoRotos{{50, 50, blancoR}})
	mirarRotos(t, "fondo y borde", pdfRotos("/Annots[5 0 R]", "", "", "<</Type/Annot/Subtype/Widget/FT/Tx/Rect[20 20 80 80]/MK<</BG[1 1 0]/BC[1 0 0]>>/BS<</W 10>>>>"),
		[]puntoRotos{{50, 50, amR}, {25, 50, rojoR}, {15, 50, blancoR}})
}

// Campos disparatados: ni cuelgues ni cierres.
func TestRotosCamposRaros(t *testing.T) {
	t0 := time.Now()
	dibujarRotos(t, "miles de campos", pdfRotos("/Annots["+strings.Repeat("5 0 R ", 30000)+"]", "", "",
		"<</Type/Annot/Subtype/Widget/FT/Tx/Ff 4096/V 6 0 R/Rect[0 0 100 100]/DA(/Helv 3 Tf 0 g)>>", "("+strings.Repeat("Hola ", 9000)+")"))
	if s := time.Since(t0); s > 5*time.Second {
		t.Errorf("miles de campos: %v", s)
	}
	for _, a := range []string{"/Parent 5 0 R", "/FT/Tx/V(M)/DA(/F -1e300 Tf)", "/FT/Tx/V(M)/DA(/ Tf / /)", "/FT/Tx/Ff -1/MaxLen 2147483647/V(M)",
		"/FT/Tx/Ff 4096/V(" + strings.Repeat("M ", 300000) + ")", "/FT/Tx/Ff 4096/DA(/F 0.0001 Tf)/V(" + strings.Repeat("M ", 300000) + ")",
		"/FT/Ch/TI -5/I[-1 9999999999]/Opt[[] null 5 0 R (a)]", "/FT/Ch/Ff 131072/V(a)/Opt[[(a) null]]", "/FT/Btn/AS/Si/MK<</CA()/R 45/BC[1 2]/BG[]>>",
		"/FT/Tx/V(M)/Rect[0 0 0 0]", "/FT/Tx/V(M)/Rect[1 2]", "/FT/Tx/V<FEFF>", "/FT/Tx/V<EFBBBF>"} {
		t0 := time.Now()
		dibujarRotos(t, a[:min(len(a), 40)], pdfRotos("/Annots[5 0 R]", "/AcroForm<</Fields[5 0 R]>>", "", "<</Type/Annot/Subtype/Widget/Rect[0 0 100 100]"+a+">>"))
		if s := time.Since(t0); s > 3*time.Second {
			t.Errorf("%.40s: %v", a, s)
		}
	}
}

// Líneas de guiones con anchos y largos disparatados: ni gigas ni una eternidad.
func TestRotosGuiones(t *testing.T) {
	for _, c := range []string{
		"64000 w 1 J [4 2] 0 d 0 0 m 1000000 900000 l S",
		"64000 w 2 J [4 2] 0 d 0 0 m 10000000 9000000 l S",
		"3 w 1 J [4 2] 0 d 0 0 m 1e20 1e20 l S",
	} {
		c = strings.ReplaceAll(c, "1e20", "1"+strings.Repeat("0", 20))
		b := pdfRotos("", "", c)
		var x, y runtime.MemStats
		runtime.ReadMemStats(&x)
		t0 := time.Now()
		dibujarRotos(t, c, b)
		runtime.ReadMemStats(&y)
		if s, m := time.Since(t0), (y.TotalAlloc-x.TotalAlloc)>>20; s > 5*time.Second || m > 1200 {
			t.Errorf("%s: %v y %d MB", c, s, m)
		}
	}
	// Con un /M enorme solo se hacen los guiones que se ven y los de las puntas.
	var tr Trazado
	tr.Mover(-1e7, 50)
	tr.Linea(1e7, 50)
	var l Lineas
	l.Reiniciar()
	Trazar(&tr, Identidad, Estilo{Ancho: 4, Inglete: 1e9, Guiones: []float64{5, 5}}, &l, IRect{0, 0, 100, 100})
	n := len(l.S)
	for _, x := range l.Trozos {
		n += len(x)
	}
	if n > 1<<16 {
		t.Errorf("%d números para diez guiones a la vista", n)
	}
	// Con remates redondos muy anchos y huecos cortos, sale lo mismo que sin guiones.
	recta := func(d string) []byte {
		return dibujarRotos(t, d, pdfRotos("", "", "60 w 1 J "+d+" 0 d -100000 50 m 100000 60 l S"))
	}
	a, b := recta("[2 1]"), recta("[]")
	for i := range a {
		if d := int(a[i]) - int(b[i]); d > 8 || d < -8 {
			t.Fatalf("octeto %d: %d y %d", i, a[i], b[i])
		}
	}
}

// Teselas con una matriz tan sesgada que entre dos muestras pasan millones: ni cuelgues ni memoria.
func TestRotosTeselas(t *testing.T) {
	for _, m := range []string{"1 0 3000000 1 0 0", "1 3000000 0 1 0 0", "2 163 0.0001 2 5 2", "1 0 700 1 0 0"} {
		b := pdfRotos("/Resources<</Pattern<</P 5 0 R>>>>", "", "/Pattern cs /P scn 0 0 100 100 re f",
			"<</PatternType 1/PaintType 1/TilingType 1/BBox[0 0 6 6]/XStep 6/YStep 6/Matrix["+m+"]/Resources<<>>/Length 25>>\nstream\n1 0 0 rg 0 0 60 60 re f  \nendstream")
		var x, y runtime.MemStats
		runtime.ReadMemStats(&x)
		t0 := time.Now()
		mirarRotos(t, m, b, []puntoRotos{{50, 50, rojoR}, {10, 80, rojoR}})
		runtime.ReadMemStats(&y)
		if s, m := time.Since(t0), (y.TotalAlloc-x.TotalAlloc)>>20; s > 3*time.Second || m > 500 {
			t.Errorf("%v y %d MB", s, m)
		}
	}
}

// Un JPEG que dice medir cero de alto no se pinta, y lo demás sí.
func TestRotosJPEGSinAlto(t *testing.T) {
	var j bytes.Buffer
	if err := jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	b := j.Bytes()
	i := bytes.Index(b, []byte{0xff, 0xc0})
	b[i+5], b[i+6] = 0, 0
	mirarRotos(t, "alto cero", pdfRotos("/Resources<</XObject<</I 5 0 R>>>>", "", "q 40 0 0 40 0 0 cm /I Do Q 0 0 1 rg 60 60 30 30 re f",
		fmt.Sprintf("<</Subtype/Image/Width 16/Height 16/BitsPerComponent 8/ColorSpace/DeviceRGB/Filter/DCTDecode/Length %d>>\nstream\n%s\nendstream", len(b), b)), []puntoRotos{{75, 25, azulR}})
}

// El texto libre con letras de fuera de WinAnsi sale entero, sin interrogaciones ni huecos.
func TestRotosOtrasLetras(t *testing.T) {
	texto := func(s string) []byte {
		h := "FEFF"
		for _, r := range s {
			h += fmt.Sprintf("%04X", r)
		}
		return dibujarRotos(t, s, pdfRotos("/Annots[5 0 R]", "", "", "<</Type/Annot/Subtype/FreeText/Rect[5 30 95 70]/BS<</W 0>>/DA(/Helv 30 Tf 0 g)/Contents<"+h+">>>"))
	}
	for _, r := range []string{"\u0142", "\u0105", "\u017c", "\u0416", "\u03a9"} {
		b := texto(r)
		if bytes.Equal(b, texto("?")) || bytes.Equal(b, texto("")) {
			t.Errorf("%s no se dibuja", r)
		}
	}
	if bytes.Equal(texto("\u0142\u0105"), texto("\u0142?")) {
		t.Error("falta la segunda")
	}
}
