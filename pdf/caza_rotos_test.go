package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// montarRotos escribe un PDF con esos objetos y una tabla en la que cada uno está donde dice donde (nil: donde está).
func montarRotos(objs map[int]string, trailer string, donde func(n, pos int) int) string {
	s, pos, tope := "%PDF-1.7\n", map[int]int{}, 0
	for n := 1; n < 100; n++ {
		if o, ok := objs[n]; ok {
			pos[n], tope = len(s), n
			s += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", n, o)
		}
	}
	x := len(s)
	s += fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", tope+1)
	for n := 1; n <= tope; n++ {
		if p, ok := pos[n]; ok {
			if donde != nil {
				p = donde(n, p)
			}
			s += fmt.Sprintf("%010d 00000 n \n", p)
		} else {
			s += "0000000000 00001 f \n"
		}
	}
	return s + fmt.Sprintf("trailer\n<</Size %d/Root 1 0 R%s>>\nstartxref\n%d\n%%%%EOF\n", tope+1, trailer, x)
}

func hojaRotos(ancho int, mas string) string {
	return fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 %d 50]%s>>", ancho, mas)
}

func basicoRotos() map[int]string {
	return map[int]string{1: "<</Type/Catalog/Pages 2 0 R>>", 2: "<</Type/Pages/Kids[3 0 R]/Count 1>>", 3: hojaRotos(10, "/Contents 4 0 R"),
		4: "<</Length 5>>\nstream\nhola!\nendstream"}
}

func flujoRotos(dic string, datos []byte) string {
	return fmt.Sprintf("<<%s/Length %d>>\nstream\n%s\nendstream", dic, len(datos), datos)
}

// conXrefEnFlujo: un PDF con object stream y xref en flujo; idx es su /Index, y cab, la cabecera del object stream.
func conXrefEnFlujo(idx, cab, dicX string) string {
	s := "%PDF-1.7\n"
	p5 := len(s)
	s += "5 0 obj\n" + flujoRotos(fmt.Sprintf("/Type/ObjStm/N 3/First %d", len(cab)), []byte(cab+"<</Type/Catalog/Pages 2 0 R>> <</Type/Pages/Kids[3 0 R]/Count 1>> "+hojaRotos(10, ""))) + "\nendobj\n"
	x := len(s)
	datos := []byte{0, 0, 0, 0, 2, 0, 5, 0, 2, 0, 5, 1, 2, 0, 5, 2, 0, 0, 0, 0, 1, byte(p5 >> 8), byte(p5), 0, 1, byte(x >> 8), byte(x), 0}
	return s + "6 0 obj\n" + flujoRotos("/Type/XRef/Size 7/W[1 2 1]/Root 1 0 R/Index"+idx+dicX, datos) + fmt.Sprintf("\nendobj\nstartxref\n%d\n%%%%EOF", x)
}

func paginaRotos(t *testing.T, nombre, s string, ancho float64) *Doc {
	t.Helper()
	d, err := AbrirDatos([]byte(s))
	if err != nil {
		t.Errorf("%s: %v", nombre, err)
		return nil
	}
	if d.NumPaginas() < 1 {
		t.Errorf("%s: sin páginas", nombre)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Errorf("%s: %v", nombre, err)
		return nil
	}
	if p.MediaBox[2] != ancho {
		t.Errorf("%s: ancho %v, debe ser %v", nombre, p.MediaBox[2], ancho)
	}
	return d
}

// Un flujo de xref o un object stream con números imposibles no tumba el proceso, y lo que se entiende se lee.
func TestRotosNumerosImposibles(t *testing.T) {
	const cab = "1 0 2 30 3 66 "
	for _, s := range map[string]string{
		"bien":                 conXrefEnFlujo("[0 7]", cab, ""),
		"Index negativo":       conXrefEnFlujo("[-3 10]", cab, ""),
		"Index enorme":         conXrefEnFlujo("[0 7 7 2147483647]", cab, ""),
		"parámetros por ref":   conXrefEnFlujo("[0 7]", cab, "/DecodeParms<</Predictor 9 0 R>>/Filter[]"),
		"predictor por ref":    conXrefEnFlujo("[0 7]", cab, "/DecodeParms<</Predictor 9 0 R>>/Filter/FlateDecode"),
		"posición negativa":    conXrefEnFlujo("[0 7]", "1 -900 2 30 3 66 ", ""),
		"posición que da un -": conXrefEnFlujo("[0 7]", "1 4294967200 2 30 3 66 ", ""),
	} {
		d, err := AbrirDatos([]byte(s))
		if err != nil {
			continue
		}
		d.NumPaginas()
		d.Pagina(1)
	}
	paginaRotos(t, "bien", conXrefEnFlujo("[0 7]", cab, ""), 10)
	for _, n := range []string{"/N 1", "/N -1", "/M 3", "/N 900"} {
		paginaRotos(t, n, strings.Replace(conXrefEnFlujo("[0 7]", cab, ""), "/N 3", n, 1), 10)
	}
	paginaRotos(t, "Index enorme", conXrefEnFlujo("[0 7 7 2147483647]", cab, ""), 10)
}

// Un objeto de número disparatado no reserva una tabla de gigas.
func TestRotosNumeroGigante(t *testing.T) {
	s := "%PDF-1.4\n268435455 0 obj\n<<>>\nendobj\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj 3 0 obj" + hojaRotos(10, "") + "endobj trailer<</Root 1 0 R>>"
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	paginaRotos(t, "gigante", s, 10)
	runtime.ReadMemStats(&b)
	if m := b.TotalAlloc - a.TotalAlloc; m > 1<<29 {
		t.Errorf("reserva %d MB", m>>20)
	}
}

// Si donde dice la tabla hay otro objeto, no vale: se busca el bueno, sean los que sean.
func TestRotosOtroObjeto(t *testing.T) {
	o := basicoRotos()
	o[5] = hojaRotos(99, "")
	var p5 int
	montarRotos(o, "", func(n, p int) int {
		if n == 5 {
			p5 = p
		}
		return p
	})
	paginaRotos(t, "cruzado", montarRotos(o, "", func(n, p int) int {
		if n == 3 {
			return p5
		}
		return p
	}), 10)
	// Más objetos mal puestos que los que antes se buscaban.
	o = basicoRotos()
	for n := 5; n < 99; n++ {
		o[n] = fmt.Sprintf("<</X %d>>", n)
	}
	d := paginaRotos(t, "muchos", montarRotos(o, "", func(n, p int) int { return p + 9 }), 10)
	for n := 5; n < 99 && d != nil; n++ {
		if x, _ := Int(d.Dic(Ref{N: n})["X"]); x != n {
			t.Fatalf("objeto %d: %v", n, x)
		}
	}
}

// Con la cadena de /Prev cortada, los objetos de la parte que falta se buscan por el fichero.
func TestRotosPrevCortado(t *testing.T) {
	s := montarRotos(basicoRotos(), "", nil)
	p := len(s)
	s += "3 0 obj\n" + hojaRotos(20, "/Contents 4 0 R") + "\nendobj\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[3 0 R]/Count 1>>\nendobj\n"
	x := len(s)
	s += "xref\n1 3\n"
	for _, k := range []string{"\n1 0 obj", "\n2 0 obj", "3 0 obj\n"} {
		q := strings.LastIndex(s[p:], k) + p
		if k[0] == '\n' {
			q++
		}
		s += fmt.Sprintf("%010d 00000 n \n", q)
	}
	for _, prev := range []int{40, 1 << 30} {
		d := paginaRotos(t, "prev", s+fmt.Sprintf("trailer\n<</Size 5/Root 1 0 R/Prev %d>>\nstartxref\n%d\n%%%%EOF", prev, x), 20)
		if d != nil && d.Str(Ref{N: 4}) == nil {
			t.Errorf("Prev %d: falta el contenido", prev)
		}
	}
}

// Al rehacer la tabla vale el objeto que va más tarde en el fichero, suelto o comprimido, pero no los de un PDF metido en un
// stream ni uno cortado por el final del fichero.
func TestRotosReconstruir(t *testing.T) {
	const cab = "%PDF-1.7\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n"
	hoja := func(w int) string { return "3 0 obj\n" + hojaRotos(w, "") + "\nendobj\n" }
	dentro := func(n, w int) string {
		return fmt.Sprintf("%d 0 obj\n", n) + flujoRotos("/Type/ObjStm/N 1/First 4", []byte("3 0 "+hojaRotos(w, ""))) + "\nendobj\n"
	}
	const fin = "trailer<</Root 1 0 R>>"
	for _, c := range []struct{ n, s string }{
		{"comprimido el último", cab + hoja(20) + dentro(8, 10) + fin},
		{"suelto el último", cab + dentro(8, 20) + hoja(10) + fin},
		{"dos comprimidos", cab + dentro(9, 20) + dentro(8, 10) + fin},
		{"un PDF adjunto", cab + hoja(10) + "7 0 obj\n" + flujoRotos("/Type/EmbeddedFile", []byte(cab+hoja(20))) + "\nendobj\n" + fin},
		{"cortado", cab + hoja(10) + fin + "\n3 0 obj\n<</Type/Page/Parent 2 0 R/MediaBox[0 0 20 50]/Cont"},
		{"sin endobj", "%PDF-1.7\n1 0 obj<</Type/Catalog/Pages 2 0 R>>\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>\n3 0 obj" + hojaRotos(10, "") + "\n" + fin},
	} {
		paginaRotos(t, c.n, c.s, 10)
	}
}

// En un fichero híbrido, el objeto que la tabla da por libre y está en el flujo de /XRefStm, existe (7.5.8.4).
func TestRotosHibrido(t *testing.T) {
	s := "%PDF-1.5\n"
	pos := map[int]int{}
	for n, o := range []string{"", "<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1>>", hojaRotos(10, "/Contents 4 0 R"), "(aquí)"} {
		if n > 0 {
			pos[n] = len(s)
			s += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", n, o)
		}
	}
	xs := len(s)
	s += "9 0 obj\n" + flujoRotos("/Type/XRef/Size 10/W[1 2 1]/Index[4 1]", []byte{1, byte(pos[4] >> 8), byte(pos[4]), 0}) + "\nendobj\n"
	x := len(s)
	s += fmt.Sprintf("xref\n0 5\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n0000000000 65535 f \ntrailer\n<</Size 10/Root 1 0 R/XRefStm %d>>\nstartxref\n%d\n%%%%EOF", pos[1], pos[2], pos[3], xs, x)
	if d := paginaRotos(t, "híbrido", s, 10); d != nil && d.Obj(4) != String("aquí") {
		t.Errorf("objeto 4: %v", d.Obj(4))
	}
}

// El árbol de páginas, con los /Count mal, con nombres escritos con #, con ciclos o a medias.
func TestRotosArbol(t *testing.T) {
	dos := func(raiz, uno, otro string) map[int]string {
		return map[int]string{1: "<</Type/Catalog/Pages 2 0 R>>", 2: "<</Type/Pages/Kids[10 0 R 11 0 R]" + raiz + ">>", 10: "<</Type/Pages/Kids[12 0 R]" + uno + ">>",
			11: "<</Type/Pages/Kids[13 0 R]" + otro + ">>", 12: hojaRotos(10, ""), 13: hojaRotos(20, "")}
	}
	con := func(n int, o string) map[int]string { m := basicoRotos(); m[n] = o; return m }
	for _, c := range []struct {
		n    string
		o    map[int]string
		pags int
	}{
		{"bien", dos("/Count 2", "/Count 1", "/Count 1"), 2},
		{"raíz de menos", dos("/Count 1", "/Count 1", "/Count 1"), 2},
		{"sin cuentas", dos("", "", ""), 2},
		{"primera a cero", dos("/Count 2", "/Count 0", "/Count 1"), 2},
		{"primera de más", dos("/Count 2", "/Count 5", "/Count 1"), 2},
		{"nombres con #", con(2, "<</Type/P#61ges/K#69ds[3 0 R]/C#6funt 1>>"), 1},
		{"hoja con #", con(3, "<</Type/P#61ge/Media#42ox[0 0 10 50]>>"), 1},
		{"dos Kids", con(2, "<</Type/Pages/Kids[4 0 R]/Kids[3 0 R]/Count 1>>"), 1},
		{"raíz que dice ser página", con(2, "<</Type/Page/Kids[3 0 R]/Count 1>>"), 1},
		{"Kids sin lista", con(2, "<</Type/Pages/Kids 3 0 R/Count 1>>"), 1},
		{"se contiene", con(2, "<</Type/Pages/Kids[2 0 R 3 0 R]/Count 5>>"), 1},
		{"hoja que dice ser nodo", con(3, "<</Type/Pages/MediaBox[0 0 10 50]/Contents 4 0 R>>"), 1},
	} {
		t0 := time.Now()
		if d := paginaRotos(t, c.n, montarRotos(c.o, "", nil), 10); d != nil && d.NumPaginas() != c.pags {
			t.Errorf("%s: %d páginas, deben ser %d", c.n, d.NumPaginas(), c.pags)
		}
		if s := time.Since(t0); s > 2*time.Second {
			t.Errorf("%s: %v", c.n, s)
		}
	}
	// La tabla da por libre la página, pero está.
	s := montarRotos(basicoRotos(), "", nil)
	i := strings.Index(s, "3 0 obj")
	paginaRotos(t, "página libre", strings.Replace(s, fmt.Sprintf("%010d 00000 n", i), "0000000000 00001 f", 1), 10)
}

// Lo que no se hereda del camino se busca en los /Parent, y un /Rotate que no es múltiplo de 90 pierde lo que le sobra.
func TestRotosHerencia(t *testing.T) {
	o := basicoRotos()
	o[3] = "<</Type/Page/Parent 7 0 R/Rotate -45>>"
	o[7] = "<</Type/Pages/MediaBox[0 0 30 50]/Resources<</X 1>>>>"
	if d := paginaRotos(t, "Parent", montarRotos(o, "", nil), 30); d != nil {
		if p, _ := d.Pagina(1); p.Recursos["X"] == nil || p.Rotate != 0 {
			t.Errorf("recursos %v, giro %d", p.Recursos, p.Rotate)
		}
	}
}

// Dónde empiezan y acaban los datos de un stream al que le falta algo.
func TestRotosStream(t *testing.T) {
	for n, s := range map[string]string{
		"blanco tras stream":     "<</Length 5>>\nstream \nhola!\nendstream",
		"blancos y CRLF":         "<<>>\nstream\t \r\nhola!\nendstream",
		"sin endstream":          "<</Length 5>>\nstream\nhola!",
		"sin endstream ni largo": "<<>>\nstream\nhola!",
		"largo de más":           "<</Length 9999>>\nstream\nhola!",
	} {
		o := basicoRotos()
		o[4], o[5] = s, "<</Length 3>>\nstream\nmal\nendstream"
		if d := paginaRotos(t, n, montarRotos(o, "", nil), 10); d != nil {
			if p, _ := d.Pagina(1); p != nil {
				if b, _ := d.Contenido(p); string(b) != "hola!" {
					t.Errorf("%s: %q", n, b)
				}
			}
		}
	}
}

// La última fila de un predictor puede quedarse corta, y los demás filtros también pueden acabar antes de tiempo.
func TestRotosFiltros(t *testing.T) {
	z := func(b string) []byte {
		var o bytes.Buffer
		w := zlib.NewWriter(&o)
		w.Write([]byte(b))
		w.Close()
		return o.Bytes()
	}
	fl := func(b, parms, clave string) *Stream {
		o, _ := ObjetoDirecto([]byte("<<"+parms+">>"), 0)
		return &Stream{Raw: z(b), Dict: Dict{"Filter": Name("FlateDecode"), Name(clave): o}}
	}
	for _, c := range []struct {
		n, quiere string
		s         *Stream
	}{
		{"PNG", "abcdef", fl("\x00abcd\x00ef", "/Predictor 15/Columns 4", "DecodeParms")},
		{"PNG, una fila", "abc", fl("\x00abc", "/Predictor 15/Columns 100", "DecodeParms")},
		{"TIFF", "abcd", fl("a\x01\x01d", "/Predictor 2/Columns 3", "DecodeParms")},
		{"DP", "abcd", fl("\x00abcd", "/Predictor 15/Columns 4", "DP")},
		{"RunLength", "abc", &Stream{Raw: []byte("\x09abc"), Dict: Dict{"Filter": Name("RL")}}},
		{"ASCII85 con <~", "hola", &Stream{Raw: []byte("<~BOkcS~>"), Dict: Dict{"Filter": Name("A85")}}},
	} {
		b, err := Decodificar(c.s, &Doc{})
		if c.n == "ASCII85 con <~" {
			// lo mismo que sin la marca
			q, _ := Decodificar(&Stream{Raw: c.s.Raw[2:], Dict: c.s.Dict}, &Doc{})
			c.quiere = string(q)
		}
		if err != nil || string(b) != c.quiere || len(b) == 0 {
			t.Errorf("%s: %q, debe ser %q (%v)", c.n, b, c.quiere, err)
		}
	}
}

// El largo de la clave que da /Encrypt puede estar en octetos, faltar o ser mentira: el /U dice cuál es el bueno.
func TestRotosLargoClave(t *testing.T) {
	O, id := bytes.Repeat([]byte{7}, 32), []byte("0123456789abcdef")
	k := md5.Sum(append(append(append(append([]byte{}, rellenoClave...), O...), 0xD4, 0xFF, 0xFF, 0xFF), id...))
	for range 50 {
		k = md5.Sum(k[:])
	}
	u := md5.Sum(append(append([]byte{}, rellenoClave...), id...))
	U := u[:]
	for i := range 20 {
		c := make([]byte, 16)
		for j := range c {
			c[j] = k[j] ^ byte(i)
		}
		U = rc4De(c, U)
	}
	h := hex.EncodeToString
	for _, l := range []string{"/Length 128", "/Length 16", "/Length 40", "", "/Length 128/V 9"} {
		c := &cifrado{clave: k[:]}
		o := basicoRotos()
		o[5] = "(" + "x" + ")"
		o[4] = flujoRotos("", c.bytes([]byte("hola!"), 4, 0, cifRC4))
		s := montarRotos(o, fmt.Sprintf("/ID[<%s><%s>]/Encrypt<</Filter/Standard/V 2/R 3%s/P -44/O<%s>/U<%s>>>", h(id), h(id), l, h(O), h(append(U[:16:16], make([]byte, 16)...))), nil)
		if d := paginaRotos(t, "clave"+l, s, 10); d != nil {
			p, _ := d.Pagina(1)
			if b, _ := d.Contenido(p); string(b) != "hola!" {
				t.Errorf("%q: %q", l, b)
			}
		}
	}
}

// Un /Length tan grande que al sumarlo se da la vuelta no tumba el lector.
func TestRotosLargoDesbordado(t *testing.T) {
	for _, l := range []string{"9223372036854775807", "9223372036854775000", "-9223372036854775808", "99999999999999999999999"} {
		o := basicoRotos()
		o[4] = "<</Length " + l + ">>\nstream\nhola!\nendstream"
		if d := paginaRotos(t, l, montarRotos(o, "", nil), 10); d != nil {
			p, _ := d.Pagina(1)
			if b, _ := d.Contenido(p); string(b) != "hola!" {
				t.Errorf("%s: %q", l, b)
			}
		}
	}
}
