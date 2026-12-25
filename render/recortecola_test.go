package render

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gopdf/pdf"
)

// docContenido: una página de 200x200 con el contenido c.
func docContenido(t *testing.T, c string) (*pdf.Doc, *pdf.Pagina) {
	d := pdfAnotaciones(t, "")
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	p.Dict["Contents"] = &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("0.5 0 0 0.5 0 0 cm " + c)}
	return d, p
}

// Un rango que no son códigos de la fuente, y extremos que desbordan: ni se recorren ni estropean lo demás.
func TestRangosInmensos(t *testing.T) {
	w := pdf.Array{math.MinInt64 / 2, math.MaxInt64 / 2, 500}
	m := map[int]float64{}
	leerAnchosCID(&pdf.Doc{}, w, m)
	if len(m) != maxCID+1 || m[0] != 500 || m[maxCID] != 500 {
		t.Errorf("%d anchos", len(m))
	}
}

func TestCeldasCerca(t *testing.T) {
	for _, c := range [][5]float64{
		{-4e9, 1, -2e9, -2e9 - 4, -2e9 + 4},
		{-100, 1, 0, -7, 1},
		{-100, 1, 500, -7, 1},
		{-2, 1, 0, -2, 1},
	} {
		if a, b := celdasCerca(c[0], c[1], c[2]); a != c[3] || b != c[4] {
			t.Errorf("celdasCerca(%v, %v, %v) = %v, %v", c[0], c[1], c[2], a, b)
		}
	}
}

// Trazos contiguos de guiones más finos que un píxel (todos con media tinta): bajo un recorte con agujeros, igual que
// sin él donde no recorta, y sin costuras entre uno y otro.
func TestTintaBajoRecorte(t *testing.T) {
	var b strings.Builder
	b.WriteString("0 0 1 RG 4 w [0.001 0.001] 0 d\n")
	for y := 2.0; y < 200; y += 4 {
		fmt.Fprintf(&b, "-10 %.4f m 210 %.4f l S\n", y, y)
	}
	pinta := func(antes string) []byte {
		d, p := docContenido(t, antes+b.String())
		return DibujarPagina(d, p, 311, 311, NuevasCaches())
	}
	libre := pinta("")
	con := pinta("0 0 200 200 re 60 60 m 90 60 100 90 80 120 c 50 110 40 80 60 60 c h W* n\n")
	blancos := 0
	for i := 0; i < len(libre); i += 3 {
		x, y := i/3%311, i/3/311
		if x > 2 && x < 308 && y > 2 && y < 308 && (libre[i] < 126 || libre[i] > 129) {
			t.Fatalf("costura en %d, %d: %v", x, y, libre[i:i+3])
		}
		if con[i] == 255 {
			blancos++
		} else if x < 50 && con[i] != libre[i] {
			t.Fatalf("en %d, %d: %v con recorte, %v sin él", x, y, con[i:i+3], libre[i:i+3])
		}
	}
	if blancos < 1000 {
		t.Fatalf("el agujero no se ve (%d píxeles)", blancos)
	}
}

func TestFusionPrimeraConocida(t *testing.T) {
	for _, c := range []struct {
		bm  pdf.Array
		dst byte
	}{
		{pdf.Array{pdf.Name("Inventado"), pdf.Name("Multiply")}, 0},
		{pdf.Array{pdf.Name("Compatible"), pdf.Name("Multiply")}, 255},
	} {
		d, p := docContenido(t, "1 0 0 rg 0 0 200 200 re f /G gs 0 1 0 rg 0 0 200 200 re f")
		p.Recursos = pdf.Dict{"ExtGState": pdf.Dict{"G": pdf.Dict{"BM": c.bm}}}
		if o := DibujarPagina(d, p, 20, 20, NuevasCaches()); o[601] != c.dst {
			t.Errorf("%v: %v", c.bm, o[600:603])
		}
	}
}
