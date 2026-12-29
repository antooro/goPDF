package render

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"gopdf/pdf"
)

// Las cuentas en ensamblador dan lo mismo que las de Go, y estas, lo mismo que componer un lienzo.
func TestComponerPuntos(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const n = 64
	color := func() (p [4]float32) {
		a := [6]float32{0, 1, 1, r.Float32(), r.Float32(), 1e-7}[r.IntN(6)]
		for i := range 3 {
			p[i] = a * [4]float32{0, 1, r.Float32(), r.Float32()}[r.IntN(4)]
		}
		p[3] = a
		return p
	}
	for _, modo := range []Fusion{FNormal, FMultiply, FScreen, FDifference, FLuminosity, FHardLight, FHue} {
		for vez := range 50 {
			s, g := NuevoLienzo(IRect{0, 0, n, n}), NuevoLienzo(IRect{0, 0, n, n})
			m := &Cobertura{R: s.R, A: make([]float32, n*n)}
			for i := range n * n {
				a, b := color(), color()
				copy(s.P[4*i:], a[:])
				copy(g.P[4*i:], b[:])
				m.A[i] = [3]float32{0, 1, r.Float32()}[r.IntN(3)]
			}
			if vez%2 == 0 {
				m = nil
			}
			otro := NuevoLienzo(g.R)
			copy(otro.P, g.P)
			enGo := NuevoLienzo(g.R)
			copy(enGo.P, g.P)
			alfa := [2]float32{1, 0.7}[vez/2%2]
			otro.ComponerLienzo(s, alfa, modo, m, g.R)
			g.componerPuntos(s, Identidad, alfa, modo, m, g.R)
			for y := range n {
				mk := make([]float32, n)
				for i := range mk {
					if mk[i] = 1; m != nil {
						mk[i] = m.A[y*n+i]
					}
				}
				f := filaPuntos{d: &enGo.P[4*n*y], s: &s.P[0], mk: &mk[0], n: n, v: int64(y) << 32, du: 1 << 32, sw: n, alfa: alfa}
				f.componerGo(modo)
			}
			for i := range g.P {
				if math.Abs(float64(g.P[i]-otro.P[i])) > 2e-5 || math.Abs(float64(enGo.P[i]-otro.P[i])) > 2e-5 {
					j := i &^ 3
					t.Fatalf("modo %d, canal %d: %v en ensamblador, %v en Go y %v con el lienzo (de %v)", modo, i&3, g.P[j:j+4], enGo.P[j:j+4], otro.P[j:j+4], s.P[j:j+4])
				}
			}
		}
	}
}

// Siete niveles de copias, y dentro medio cuadro blanco y medio negro más finos que un píxel. Fundidos en Difference con lo
// contrario dan blanco en todos los puntos; con las medias, negro.
func TestPuntoAPunto(t *testing.T) {
	grupo := func(dentro int) string {
		rec := fmt.Sprintf("/BBox [0 0 100 100] /Group << /S /Transparency /I true >> /Resources << /ExtGState << /D << /BM /Difference >> >> /XObject << /X %d 0 R >> >>", dentro)
		c := ""
		for _, p := range []string{"0 0", "50 0", "0 50", "50 50"} {
			c += "q .5 0 0 .5 " + p + " cm /X Do Q "
		}
		return form(rec, c)
	}
	rayas := form("/BBox [0 0 100 100] /Group << /S /Transparency /I true >>", "1 g 0 0 100 100 re f 0 g 0 0 50 100 re f")
	par := form("/BBox [0 0 100 100] /Group << /S /Transparency /I true >> /Resources << /ExtGState << /D << /BM /Difference >> >> /XObject << /X 7 0 R >> >>",
		"/X Do /D gs -1 0 0 1 100 0 cm /X Do")
	// 7 las rayas, 8 las dos copias, 9 a 15 los niveles, 16 un formulario sin grupo.
	// Hasta el 6, vacíos.
	nada := form("/BBox [0 0 1 1]", "")
	d := pdfAnotaciones(t, "", nada, nada, rayas, par, grupo(8), grupo(9), grupo(10), grupo(11), grupo(12), grupo(13), grupo(14),
		form("/BBox [0 0 100 100] /Resources << /XObject << /X 15 0 R >> >>", "/X Do"))
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	p.Dict["Contents"] = &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("/X %nada\nDo")}
	p.Recursos = pdf.Dict{"XObject": pdf.Dict{"X": pdf.Ref{N: 16}}}
	b := DibujarPagina(d, p, 100, 100, NuevasCaches())
	i := 3 * (30*100 + 30)
	if c := [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}; !pareceA(c, [3]int{255, 255, 255}) {
		t.Errorf("rayas fundidas con las contrarias: %v, y no blanco", c)
	}
}
