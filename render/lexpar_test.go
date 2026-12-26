package render

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"gopdf/pdf"
)

// contenidoPrueba: decenas de MB de contenido con todo lo que puede confundir a los cortes especulativos
// (cadenas y diccionarios con saltos de línea dentro, comentarios, una línea de varios MB sin saltos) y
// una imagen en línea al final.
func contenidoPrueba() []byte {
	r := rand.New(rand.NewSource(7))
	var b bytes.Buffer
	b.WriteString("1 J 1 j 0.9 0.95 0.9 rg 0 0 1000 1000 re f\n")
	num := func() string { return fmt.Sprintf("%.3f", r.Float64()*1000) }
	for i := 0; b.Len() < 40<<20; i++ {
		switch r.Intn(14) {
		case 0:
			fmt.Fprintf(&b, "%.3f %.3f %.3f rg %s %s %s %s re f\n", r.Float64(), r.Float64(), r.Float64(), num(), num(), "3", "4")
		case 1:
			fmt.Fprintf(&b, "%s %s m %s %s l %s %s %s %s %s %s c h %.2f w 0 0 1 RG S\n", num(), num(), num(), num(), num(), num(), num(), num(), num(), num(), r.Float64()*3)
		case 2:
			b.WriteString("% un comentario con ( y [ y << que no abren nada\n")
		case 3, 10, 12, 13:
			// Si un corte cae dentro y se lee como contenido, pinta la página entera.
			b.WriteString("(una \\) cadena\n0 0 1 rg 0 0 1000 1000 re f\n0 0 1 rg 0 0 1000 1000 re f) pop\n")
		case 4, 11:
			b.WriteString("/Span << /Alt (texto\n1 0 0 rg 0 0 1000 1000 re f)\n /MCID 3 >> BDC EMC\n")
		case 9:
			// Y si un trozo se ejecuta dos veces, este desplazamiento se acumula.
			b.WriteString("1 0 0 1 0.01 0 cm\n")
		case 5:
			fmt.Fprintf(&b, "q 1 0 0 1 %s %s cm %s %s %s %s re 0.2 g f Q\n", num(), num(), num(), num(), "5", "5")
		case 6:
			b.WriteString("[3 2] 0 d\n[] 0 d\n")
		case 7:
			// Varios elementos en una línea, sin saltos.
			for k := 0; k < 4; k++ {
				fmt.Fprintf(&b, "%s %s %s %s re ", num(), num(), "2", "2")
			}
			b.WriteString("f\n")
		default:
			fmt.Fprintf(&b, "%s %s m %s %s l %s %s l h f\n", num(), num(), num(), num(), num(), num())
		}
		if i == 30000 {
			// Una línea de unos 6 MB sin un solo salto.
			for b.Len() < 18<<20 {
				fmt.Fprintf(&b, "%s %s %s %s re f ", num(), num(), "1", "1")
			}
			b.WriteString("\n")
		}
	}
	// Al final: desde el trozo de la imagen en línea se sigue por el camino normal.
	b.WriteString("q 100 0 0 100 400 400 cm BI /W 2 /H 2 /CS /G /BPC 8 ID \x00\xff\n\xff\x00 EI Q\n")
	return b.Bytes()
}

// pdfPrueba escribe un PDF de una página con el contenido c (comprimido) y devuelve su ruta.
func pdfPrueba(t *testing.T, c []byte) string {
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, 6)
	w.Write(c)
	w.Close()
	var b bytes.Buffer
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		b.WriteString(s)
	}
	b.WriteString("%PDF-1.7\n")
	obj("1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n")
	obj("2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n")
	obj("3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 1000 1000] /Contents [4 0 R 5 0 R] >> endobj\n")
	obj("4 0 obj << /Length 8 >> stream\nq 1 0 0\nendstream endobj\n")
	offs = append(offs, b.Len())
	fmt.Fprintf(&b, "5 0 obj << /Length %d /Filter /FlateDecode >> stream\n", z.Len())
	b.Write(z.Bytes())
	b.WriteString("\nendstream endobj\n")
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	ruta := filepath.Join(t.TempDir(), "lexpar.pdf")
	if err := os.WriteFile(ruta, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return ruta
}

// Secuencial, en paralelo con el contenido entero y en flujo mientras se descomprime: mismos píxeles.
func TestLecturaParalela(t *testing.T) {
	c := contenidoPrueba()
	d, err := pdf.Abrir(pdfPrueba(t, c))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Cerrar()
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	if d.ContenidoFlujo(p) == nil {
		t.Fatal("el contenido no va en flujo: no se prueba lo que se quiere")
	}
	viejoUmbral, viejoFlujo := umbralLexPar, sinFlujo
	defer func() { umbralLexPar, sinFlujo = viejoUmbral, viejoFlujo }()
	dibujar := func(umbral int, flujo bool) []byte {
		umbralLexPar, sinFlujo = umbral, !flujo
		return DibujarPagina(d, p, 500, 500, NuevasCaches())
	}
	sec := dibujar(math.MaxInt, false)
	par := dibujar(8<<20, false)
	flu := dibujar(8<<20, true)
	if !bytes.Equal(sec, par) {
		t.Error("en paralelo no da lo mismo que en secuencia")
	}
	if !bytes.Equal(sec, flu) {
		t.Error("en flujo no da lo mismo que en secuencia")
	}
}

// Las fichas dan a cada operador los mismos operandos que la lectura en secuencia (y dejan los mismos
// pendientes al acabar), con operandos de todos los tipos mezclados, más de 64 y trozos cortados en
// cualquier ficha.
func TestFichasOperandos(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	defer func() { espiaOperador = nil }()
	var vistos []string
	espiaOperador = func(op []byte, ops []operando) {
		vistos = append(vistos, fmt.Sprintf("%s %v", op, ops))
	}
	for caso := 0; caso < 3000; caso++ {
		var b bytes.Buffer
		for k, n := 0, 1+r.Intn(30); k < n; k++ {
			// Una racha de operandos (a veces más de 64) y un operador que no hace nada.
			for e, ne := 0, []int{0, 1, 3, 8, 70, 140}[r.Intn(6)]; e < ne; e++ {
				switch r.Intn(10) {
				case 0:
					fmt.Fprintf(&b, "/N%d ", r.Intn(9))
				case 1:
					fmt.Fprintf(&b, "(c%d) ", r.Intn(9))
				case 2:
					fmt.Fprintf(&b, "<%02x> ", r.Intn(256))
				case 3:
					fmt.Fprintf(&b, "[%d /a (b)] ", r.Intn(9))
				case 4:
					fmt.Fprintf(&b, "<< /K %d >> ", r.Intn(9))
				case 5:
					b.WriteString([]string{"true ", "false ", "null "}[r.Intn(3)])
				default:
					fmt.Fprintf(&b, "%d ", r.Intn(1000)-500)
				}
			}
			if k < n-1 || r.Intn(2) == 0 {
				fmt.Fprintf(&b, "zz%d\n", r.Intn(3))
			}
		}
		// Lo que quede sin operador lo recoge uno final.
		b.WriteString(" zzfin")
		c := b.Bytes()
		vistos = nil
		var ops [64]operando
		(&Interprete{}).ejecutarDesde(c, 0, &ops, 0)
		esperado := append([]string(nil), vistos...)

		// Por fichas, en trozos cortados en cualquier sitio y con los operandos pendientes de uno a otro.
		vistos = nil
		var ops2 [64]operando
		par := &Interprete{}
		m := 0
		for pos := 0; pos < len(c); {
			var f fichas
			leerFichas(c, pos, pos+1+r.Intn(60), &f)
			if f.bi {
				t.Fatalf("%q: no debería salir del camino de fichas", c)
			}
			m = par.ejecutarFichas(&f, c, &ops2, m)
			pos = f.fin
		}
		if fmt.Sprint(esperado) != fmt.Sprint(vistos) || m != 0 {
			t.Fatalf("%q:\n secuencia %v\n fichas    %v (quedan %d)", c, esperado, vistos, m)
		}
	}
}

// leerNumeroRapido con cifras8 da exactamente lo mismo (valor y final) que leyendo cifra a cifra.
func TestLeerNumeroRapido(t *testing.T) {
	// La versión de referencia: la de antes de cifras8.
	ref := func(b []byte, i int) (float64, int) {
		j := i
		neg := false
		if b[j] == '+' || b[j] == '-' {
			neg = b[j] == '-'
			j++
			for j < len(b) && (b[j] == '-' || b[j] == '+') {
				j++
			}
		}
		var ent uint64
		dig := 0
		for j < len(b) && b[j] >= '0' && b[j] <= '9' {
			if dig < 19 {
				ent = ent*10 + uint64(b[j]-'0')
			}
			dig++
			j++
		}
		v := float64(ent)
		if dig > 19 {
			v *= math.Pow10(dig - 19)
		}
		if j < len(b) && b[j] == '.' {
			j++
			var frac uint64
			fd := 0
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				if fd < 18 {
					frac = frac*10 + uint64(b[j]-'0')
					fd++
				}
				j++
			}
			if fd > 0 {
				if dig+fd <= 15 {
					p := uint64(1)
					for k := 0; k < fd; k++ {
						p *= 10
					}
					v = float64(ent*p+frac) / pow10f[fd]
				} else {
					pv, _, ok := pdf.LeerNumero(b, i)
					if ok {
						if f, ok := pdf.Num(pv); ok {
							for j < len(b) && pdf.EsRegular(b[j]) {
								j++
							}
							return f, j
						}
					}
					v += float64(frac) / pow10f[fd]
				}
			}
		}
		for j < len(b) && pdf.EsRegular(b[j]) {
			j++
		}
		if neg {
			v = -v
		}
		return v, j
	}
	r := rand.New(rand.NewSource(17))
	cifras := func(n int) string {
		s := make([]byte, n)
		for k := range s {
			s[k] = byte('0' + r.Intn(10))
		}
		return string(s)
	}
	// Lo que puede ir detrás: blancos, delimitadores, letras, bytes altos, nada.
	detras := []string{"", " ", "\n", "\r", "/", "[", "(", "<", "e", "f", ".5", "-", "+", "\x00", "\x2f", "\x3a", "\x80", "\xb9", "\xba", "\xff", " 1 2 l"}
	for caso := 0; caso < 2000000; caso++ {
		var s string
		switch r.Intn(4) {
		case 0:
			s = []string{"", "-", "+", "--", "-+"}[r.Intn(5)] + cifras(r.Intn(24))
		default:
			s = []string{"", "-", "+"}[r.Intn(3)] + cifras(r.Intn(12)) + "." + cifras(r.Intn(22))
		}
		s += detras[r.Intn(len(detras))]
		if s == "" || (s[0] != '-' && s[0] != '+' && s[0] != '.' && (s[0] < '0' || s[0] > '9')) {
			continue
		}
		b := []byte(s)
		// También con el número al final del búfer (sin 8 bytes por delante) y con relleno detrás.
		for _, c := range [][]byte{b, append(append([]byte{}, b...), "        x"...)} {
			v1, j1 := leerNumeroRapido(c, 0)
			v2, j2 := ref(c, 0)
			if j1 != j2 || math.Float64bits(v1) != math.Float64bits(v2) {
				t.Fatalf("%q: cifras8 da %v hasta %d, cifra a cifra %v hasta %d", c, v1, j1, v2, j2)
			}
		}
	}
}
