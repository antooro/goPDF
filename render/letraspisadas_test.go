package render

import (
	"math"
	"math/rand"
	"slices"
	"testing"

	"gopdf/pdf"
)

// Dos letras a medias que se pisan: con TK (lo normal) se ve una sola capa; con TK falso, dos.
func TestLetrasQueSePisan(t *testing.T) {
	cuadro := &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("1000 0 0 0 1000 1000 d1 0 0 1000 1000 re f")}
	rec := pdf.Dict{
		"Font": pdf.Dict{"F": pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type3"), "FontMatrix": pdf.Array{0.001, 0, 0, 0.001, 0, 0},
			"FontBBox": pdf.Array{0, 0, 1000, 1000}, "FirstChar": 97, "LastChar": 97, "Widths": pdf.Array{1000},
			"Encoding": pdf.Dict{"Differences": pdf.Array{97, pdf.Name("a")}}, "CharProcs": pdf.Dict{"a": cuadro}}},
		"ExtGState": pdf.Dict{"M": pdf.Dict{"ca": 0.5}, "N": pdf.Dict{"TK": false}, "S": pdf.Dict{"TK": true}},
	}
	mira := func(con string, x int) float32 {
		return lienzoCon(40, 20, con, rec).P[4*(10*40+x)]
	}
	const texto = " BT /F 10 Tf 5 5 Td -5 Tc (aa) Tj ET"
	for _, c := range []struct {
		con  string
		solo float32 // donde hay una
		dos  float32 // donde se pisan
	}{
		{"0 g /M gs" + texto, 0.5, 0.5},
		{"0 g /M gs /N gs" + texto, 0.5, 0.25},
		{"0 g /M gs /N gs /S gs" + texto, 0.5, 0.5},
		{"0 g" + texto, 0, 0},
		// En bloques distintos no son un solo objeto.
		{"0 g /M gs BT /F 10 Tf 5 5 Td (a) Tj ET BT /F 10 Tf 10 5 Td (a) Tj ET", 0.5, 0.25},
		// De dos colores: manda la última.
		{"0 g /M gs BT /F 10 Tf 5 5 Td (a) Tj 1 g 5 0 Td (a) Tj ET", 0.5, 1},
	} {
		if v := mira(c.con, 7); math.Abs(float64(v-c.solo)) > 0.01 {
			t.Errorf("%s: una letra, %.3f; tenía que ser %.3f", c.con, v, c.solo)
		}
		if v := mira(c.con, 12); math.Abs(float64(v-c.dos)) > 0.01 {
			t.Errorf("%s: donde se pisan, %.3f; tenía que ser %.3f", c.con, v, c.dos)
		}
	}
}

// Las cuentas de Type 2: cada una deja un número, que aquí es a dónde va el punto.
func TestCuentasType2(t *testing.T) {
	n := func(v int) byte { return byte(v + 139) }
	for _, c := range []struct {
		nombre string
		b      []byte
		x      float64
	}{
		{"and", []byte{n(3), n(2), 12, 3}, 1},
		{"or", []byte{n(0), n(0), 12, 4}, 0},
		{"not", []byte{n(0), 12, 5}, 1},
		{"eq", []byte{n(7), n(7), 12, 15}, 1},
		{"ifelse", []byte{n(10), n(20), n(3), n(3), 12, 22}, 10},
		{"ifelse no", []byte{n(10), n(20), n(4), n(3), 12, 22}, 20},
		{"put get", []byte{n(42), n(9), 12, 20, n(9), 12, 21}, 42},
		{"index", []byte{n(30), n(5), n(1), 12, 29, 12, 18, 12, 18}, 30},
		{"roll", []byte{n(1), n(2), n(33), n(3), n(1), 12, 30, 12, 18, 12, 18}, 33},
	} {
		tz := &trazador{p: &programaFuente{matriz: Identidad}, mat: Identidad, tr: &Trazado{}, anchoVisto: true}
		tz.pila = tz.base[:]
		tz.ejecutar2(append(c.b, 22), 0)
		if tz.x != c.x || tz.n != 0 {
			t.Errorf("%s: %v (quedan %d); tenía que ser %v", c.nombre, tz.x, tz.n, c.x)
		}
	}
}

// Un acento montado con seac: se coloca desde el margen de la letra, y lo que lleva dentro (setcurrentpoint) se mueve con él.
func TestAcentoMontado(t *testing.T) {
	n := func(v int) byte { return byte(v + 139) }
	p := &programaFuente{tipo1: true, matriz: Identidad, nombres: map[string]int{"a": 0, "acute": 1}, cs: [][]byte{
		{n(10), n(100), 13, 14},
		// margen 20; va a (25, 0), se coloca otra vez ahí y raya hasta (35, 0).
		{n(20), n(100), 13, n(5), 22, n(25), n(0), 12, 33, n(10), 6, 9, 14},
		// margen 10, acento con margen 20 a 50 del de la letra: su origen cae en 10+50-20 = 40.
		{n(10), n(100), 13, n(20), n(50), n(7), n(97), 247, 194 - 108, 12, 6},
	}}
	tr := &Trazado{}
	p.dibujar(2, 0, 0, tr, 0)
	if len(tr.P) < 4 || tr.P[0] != 65 || tr.P[1] != 7 || tr.P[2] != 75 || tr.P[3] != 7 {
		t.Errorf("el acento queda en %v; tenía que ir de (65,7) a (75,7)", tr.P)
	}
}

// Por bloques sale lo mismo que de una vez.
func TestPisadasPorBloques(t *testing.T) {
	azar := rand.New(rand.NewSource(5))
	l := NuevoLienzo(IRect{0, 0, 60, 50})
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, nil, NuevasCaches(), IRect{0, 0, 60, 50})
	var gs []Estado
	var letras []letraGuardada
	for i := range 40 {
		if i%3 != 1 {
			g := it.gs
			g.Relleno.r, g.AlfaR, g.AlfaT = azar.Float32(), 0.3+azar.Float32()/2, 0.6
			gs = append(gs, g)
		}
		tr := &Trazado{}
		tr.Rect(azar.Float64()*40, azar.Float64()*30, 3+azar.Float64()*20, 3+azar.Float64()*20)
		letras = append(letras, letraGuardada{tr, Identidad, i % 3, IRect{0, 0, 60, 50}, len(gs) - 1})
	}
	var tandas []tanda
	for i := range letras {
		if i == 0 || letras[i].gs != letras[i-1].gs {
			tandas = append(tandas, tanda{i, i, IRect{0, 0, 60, 50}})
		}
		tandas[len(tandas)-1].fin = i + 1
	}
	pintar := func(cortes []int) []float32 {
		it.dest = NuevoLienzo(IRect{0, 0, 60, 50})
		libre := &Cobertura{R: IRect{0, 0, 60, 50}, A: make([]float32, 60*50)}
		for i := range libre.A {
			libre.A[i] = 1
		}
		it.pintarBloques(gs, letras, tandas, cortes, &loDeDetras{libre: libre, puesto: &Cobertura{R: libre.R, A: make([]float32, 60*50)}})
		return it.dest.P
	}
	de1 := pintar([]int{0, len(tandas)})
	for _, cortes := range [][]int{{0, 9, len(tandas)}, {0, 1, 2, 7, 15, 20, len(tandas)}} {
		for i, v := range pintar(cortes) {
			if math.Abs(float64(v-de1[i])) > 1e-5 {
				t.Fatalf("cortes %v: en %d sale %v, y de una vez %v", cortes, i, v, de1[i])
			}
		}
	}
	if slices.Max(de1) == slices.Min(de1) {
		t.Fatal("no se ha pintado nada")
	}
}
