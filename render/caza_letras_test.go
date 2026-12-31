package render

import (
	"archive/zip"
	"io"
	"os"
	"strings"
	"testing"

	"gopdf/pdf"
)

// Los PDF de testdata/caza_letras.zip llevan fuentes hechas a propósito, con un dibujo distinto y sencillo en cada glifo. Se
// reconoce cuál ha salido en cada sitio.

// formasCaza: los dibujos, en milésimas; los de A a H, ´, ', 1, a (minúscula) y el de .notdef (?).
var formasCaza = map[rune][][]float64{
	'?': {{50, 0, 550, 0, 550, 700, 50, 700}, {120, 70, 120, 630, 480, 630, 480, 70}},
	'A': {{0, 0, 600, 0, 300, 700}},
	'B': {{50, 0, 550, 0, 550, 500, 50, 500}},
	'C': {{300, 0, 600, 350, 300, 700, 0, 350}},
	'D': {{50, 0, 600, 0, 600, 150, 200, 150, 200, 700, 50, 700}},
	'E': {{50, 0, 550, 0, 550, 120, 50, 120}, {50, 290, 550, 290, 550, 410, 50, 410}, {50, 580, 550, 580, 550, 700, 50, 700}},
	'F': {{50, 0, 170, 0, 170, 700, 50, 700}, {240, 0, 360, 0, 360, 700, 240, 700}, {430, 0, 550, 0, 550, 700, 430, 700}},
	'G': {{0, 700, 600, 700, 300, 0}},
	'H': {{230, 0, 370, 0, 370, 700, 230, 700}, {0, 280, 230, 280, 230, 420, 0, 420}, {370, 280, 600, 280, 600, 420, 370, 420}},
	'´': {{200, 750, 300, 750, 420, 900, 330, 900}},
	'a': {{100, 0, 500, 0, 500, 300, 100, 300}},
	' ': {},
}

// La casilla de una letra de cuerpo 40 a 2 píxeles por punto.
const anchoCasilla, altoCasilla = 48, 76

// patronCaza es la tinta de una de las formas en su casilla.
func patronCaza(r rune) []float64 {
	l := NuevasLineas()
	tr := &Trazado{}
	for _, c := range formasCaza[r] {
		tr.Mover(c[0], c[1])
		for i := 2; i < len(c); i += 2 {
			tr.Linea(c[i], c[i+1])
		}
		tr.Cerrar()
	}
	LineasRelleno(tr.Aplanar(Matriz{0.08, 0, 0, -0.08, 0, 72}, tolAplanado), l)
	res := make([]float64, anchoCasilla*altoCasilla)
	r0 := IRect{0, 0, anchoCasilla, altoCasilla}
	lz := NuevoLienzo(r0)
	for i := range lz.P {
		lz.P[i] = 1
	}
	it := nuevoInterprete(&pdf.Doc{}, lz, Identidad, nil, nil, NuevasCaches(), r0)
	if cov := Rasterizar(l, r0, false); cov != nil {
		it.pintar(cov, &it.gs.Relleno, 1)
	}
	lz.vaciarCola()
	for i := range res {
		res[i] = 1 - float64(lz.P[4*i])
	}
	return res
}

func dibujarCaza(t *testing.T, datos []byte) []byte {
	t.Helper()
	d, err := pdf.AbrirDatos(datos)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	return DibujarPagina(d, p, 400, 400, NuevasCaches())
}

// leerCaza dibuja la primera página, de 200 x 200 puntos, y dice qué glifo hay en cada una de las n casillas de la línea que
// empieza en (10, 140). '#' es ninguno de los conocidos.
func leerCaza(t *testing.T, datos []byte, n int) string {
	t.Helper()
	img := dibujarCaza(t, datos)
	var sal strings.Builder
	patrones := map[rune][]float64{}
	for r := range formasCaza {
		patrones[r] = patronCaza(r)
	}
	for k := range n {
		mejor, menos := '#', 0.05
		for r, p := range patrones {
			s := 0.0
			for y := range altoCasilla {
				for x := range anchoCasilla {
					px, py := 20+48*k+x, 400-280-72+y
					v := 0.0
					if px < 400 {
						v = 1 - float64(img[len(img)/(400*400)*(py*400+px)])/255
					}
					q := p[y*anchoCasilla+x]
					s += max(v-q, q-v)
				}
			}
			if s /= anchoCasilla * altoCasilla; s < menos {
				mejor, menos = r, s
			}
		}
		sal.WriteRune(mejor)
	}
	return sal.String()
}

func leerZipCaza(t *testing.T) map[string][]byte {
	t.Helper()
	b, err := os.Open("testdata/caza_letras.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	fi, _ := b.Stat()
	z, err := zip.NewReader(b, fi.Size())
	if err != nil {
		t.Fatal(err)
	}
	ficheros := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if ficheros[strings.TrimSuffix(f.Name, ".pdf")], err = io.ReadAll(r); err != nil {
			t.Fatal(err)
		}
	}
	return ficheros
}

func TestCazaLetras(t *testing.T) {
	ficheros := leerZipCaza(t)
	for _, c := range casosCazaLetras {
		if ficheros[c.nombre] == nil {
			t.Errorf("%s: no está", c.nombre)
			continue
		}
		if hay := leerCaza(t, ficheros[c.nombre], len([]rune(c.letras))); hay != c.letras {
			t.Errorf("%s (%s): sale %q y es %q", c.nombre, c.que, hay, c.letras)
		}
	}
}

var casosCazaLetras = []struct{ nombre, letras, que string }{
	{"cf_enc0", "???EDCB", "los códigos sin letra de una CFF dibujan .notdef"},
	{"t1_enc_propia", "HGF??´", "y los de una Type 1"},
	{"t1_enc_array", "HGFE???", "Encoding con los nombres a la vista"},
	{"t1_enc_radix", "HGF????", "números de Encoding en otra base"},
	{"cz_mm", "AB", "OtherSubrs de las multiple master"},
	{"otf_cid_salteado", "ABCDE", "CID de una OpenType por el charset de su CFF"},
	{"otf_fds", "A##D#", "OpenType con una matriz por FD"},
	{"otf_matriz2", "##", "FontMatrix de una OpenType"},
	{"otf_aritm", "ABC", "operadores aritméticos en una OpenType"},
	{"otf_seac", "BBC", "acento montado en una OpenType"},
	{"otf_simple_difrara", "H´G", "OpenType simple: por los nombres de la CFF"},
	{"otf_simple_encpropia", "???EDCB", "OpenType simple: con la codificación de la CFF"},
	{"otf_simple_tt_difrara", "H´G", "OpenType con CFF en una TrueType: nombres que no están en la cmap"},
	{"cid_map_corto", "HGBCDE", "CIDToGIDMap más corta que los CID"},
	{"cm03_31_win_32", "ABCDEFG", "con la (0, 3) y la (3, 1), la (3, 1)"},
	{"cm310_31_win_32", "HGFEDCB", "con la (3, 10) y la (3, 1), la (3, 1)"},
	{"cm30_10_win_32", "HGFEDCB", "no simbólica con (3, 0) y (1, 0): la (1, 0)"},
	{"cz_f2_4", "ABCDEFG", "cmap de formato 2"},
	{"cz_f8_32", "ABCDEFG", "cmap de formato 8"},
	{"cz_f10_32", "ABCDEFG", "cmap de formato 10"},
	{"cz_f13_32", "ABCDEFG", "cmap de formato 13"},
	{"cz_guion", "ABAB", "WinAnsi: 0xAD es el guion y 0xA0 el espacio"},
	{"cz_experta", "AB???", "MacExpertEncoding"},
	{"cz_subgrupo", "ABCDE", "CFF con el charset ExpertSubset"},
	{"cz_estricta", "?ABC", "lo que /Encoding deja sin nombre no sale de la fuente"},
	{"cm_sinespacio1", "ABC", "CMap sin codespacerange: los largos, de sus rangos"},
	{"t1c_sin_eexec", "ABCDEFG", "Type 1 con la parte privada a la vista"},
	{"muchas", "ABC", "Type 1 con varias rectas en un rlineto"},
	{"sobra_hsbw", "ABC", "hsbw con números de más"},
	{"an_t1_sin", "A?B?C", "sin /Widths, .notdef avanza lo que mide"},
	{"an_tt_sin_4", "A?B?C", "y en una TrueType"},
	{"w_t1_last_corto", "A##B", "los /Widths de más allá de /LastChar no cuentan"},
	{"hr_fuente_vacio", "AB", "fuente que no está en los recursos del formulario y sí en los de la página"},
	{"falta_tt_win", "A?B?C", "caracteres que la TrueType no tiene, el espacio también: .notdef"},
	{"en_t1_dif_real", "ABCDE", "número con decimales en /Differences"},
	{"comp_puntos_esc", "#BC", "pieza escalada que se coloca casando puntos"},
	{"upem16384", "ABCDEFG", "16384 unidades por em"},
}

// Casos en que no basta con reconocer glifos: la tinta media de un trozo de la página, en píxeles.
var casosCazaTinta = []struct {
	nombre, que string
	caja        IRect
	tinta       float64
}{
	{"tx_tr8", "un modo de Tr que no existe no cuenta", IRect{0, 0, 400, 400}, 0.135},
	{"tx_tr7_espacio", "recortar con un espacio lo quita todo", IRect{0, 0, 400, 400}, 0},
	{"men_matriz", "cuerpo menudo con una FontMatrix que lo agranda", IRect{0, 0, 400, 400}, 0.027},
	{"cm_usecmap_v", "un CMap no hereda el /WMode del de /UseCMap", IRect{120, 0, 400, 100}, 0.19},
	{"ni_macexp", "MacExpertEncoding en una estándar, que no tiene esas letras", IRect{0, 0, 400, 400}, 0},
	{"cz_modo7", "recortar con letras transparentes no las pinta", IRect{60, 120, 150, 260}, 0.058},
	{"t3_sin_w", "Type 3 sin /Widths: los de d0 y d1", IRect{60, 140, 170, 210}, 0.323},
	{"cz_sin_nombre", "códigos sin nombre en StandardEncoding", IRect{0, 0, 400, 400}, 0},
}

func TestCazaLetrasTinta(t *testing.T) {
	ficheros := leerZipCaza(t)
	for _, c := range casosCazaTinta {
		if ficheros[c.nombre] == nil {
			t.Errorf("%s: no está", c.nombre)
			continue
		}
		img := dibujarCaza(t, ficheros[c.nombre])
		s, n := 0.0, len(img)/(400*400)
		for y := c.caja.Y0; y < c.caja.Y1; y++ {
			for x := c.caja.X0; x < c.caja.X1; x++ {
				p := img[n*(y*400+x):]
				s += 1 - (float64(p[0])+float64(p[1])+float64(p[2]))/765
			}
		}
		s /= float64((c.caja.X1 - c.caja.X0) * (c.caja.Y1 - c.caja.Y0))
		if s < c.tinta-0.01 || s > c.tinta+0.01 {
			t.Errorf("%s (%s): tinta %.3f y es %.3f", c.nombre, c.que, s, c.tinta)
		}
	}
}

// Datos cortados que reventaban y se llevaban por delante el resto del texto.
func TestCazaLetrasCortados(t *testing.T) {
	c := &cmapsTT{tt: map[string][]byte{"head": make([]byte, 54), "hhea": make([]byte, 36), "hmtx": make([]byte, 4),
		"loca": {0, 0, 0, 2}, "glyf": append([]byte{255, 255}, make([]byte, 30)...)}}
	if g := c.sangria(0, 0); g != 0 {
		t.Errorf("glifo de 4 bytes: sangría %d", g)
	}
	r := IRect{0, 0, 10, 10}
	it := nuevoInterprete(&pdf.Doc{}, NuevoLienzo(r), Identidad, nil, nil, NuevasCaches(), r)
	if b := []byte("BI /W 8 "); it.imagenEnLinea(b, 2) != len(b) {
		t.Error("BI sin acabar")
	}
}
