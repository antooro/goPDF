package render

import (
	"fmt"
	"strings"
	"testing"

	"gopdf/pdf"
)

func mosaico0101(contenido string, caja, paso float64, recursos pdf.Dict) pdf.Dict {
	s := forma30(contenido, pdf.Dict{"PatternType": 1, "PaintType": 1, "TilingType": 1,
		"BBox": pdf.Array{0., 0., caja, caja}, "XStep": paso, "YStep": paso, "Resources": recursos})
	return pdf.Dict{"Pattern": pdf.Dict{"P": s}}
}

// De una celda mucho mayor que su paso se pintan las copias que ponen algo en ella, por lejos que estén.
func TestMosaicoDeCajaEnorme(t *testing.T) {
	for _, c := range []string{"560 560 4 4 re f", "0 0 2 4 re f 598 596 2 4 re f", "0 0 4 1 re f 300 301 4 1 re f 596 598 4 2 re f"} {
		l := pintar30([]byte("/Pattern cs /P scn 0 0 100 100 re f"), mosaico0101(c, 600, 4, nil))
		if a, b := alfa30(l, 50, 50), alfa30(l, 51, 53); a < 0.99 || b < 0.99 {
			t.Errorf("%q: %g y %g", c, a, b)
		}
	}
}

// Un mosaico de celdas pequeñas con un modo de fusión se funde con el fondo.
func TestMosaicoPequeñoFundido(t *testing.T) {
	gs := pdf.Dict{"ExtGState": pdf.Dict{"M": pdf.Dict{"BM": pdf.Name("Difference")}}}
	l := pintar30([]byte("1 1 1 rg 0 0 100 100 re f /Pattern cs /P scn 0 0 100 100 re f"), mosaico0101("/M gs 1 1 1 rg 0 0 1 1 re f", 1, 1, gs))
	if p := l.P[4*(50*l.R.W()+50):][:4]; p[0] > 0.01 || p[3] < 0.99 {
		t.Errorf("sale %v, y no negro", p)
	}
}

// El /ExtGState de un patrón de sombreado vale para él.
func TestSombreadoConEstado(t *testing.T) {
	f := pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0., 1.}, "C0": pdf.Array{0., 1., 1.}, "C1": pdf.Array{0., 1., 1.}, "N": 1.}
	r := pdf.Dict{"Pattern": pdf.Dict{"P": pdf.Dict{"PatternType": 2, "ExtGState": pdf.Dict{"BM": pdf.Name("Multiply")},
		"Shading": pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"), "Coords": pdf.Array{0., 0., 100., 0.}, "Function": f}}}}
	l := pintar30([]byte("1 1 0 rg 0 0 100 100 re f /Pattern cs /P scn 0 0 100 100 re f"), r)
	if p := l.P[4*(50*l.R.W()+50):][:4]; p[0] > 0.01 || p[1] < 0.99 || p[2] > 0.01 {
		t.Errorf("sale %v, y no verde", p)
	}
}

// Una expresión de visibilidad muy honda; y una que se contiene a sí misma, que se ve.
func TestVisibilidadHonda(t *testing.T) {
	for _, n := range []int{65, 66, 301} {
		var v any = pdf.Dict{"Type": pdf.Name("OCG")} // se ve
		for range n {
			v = pdf.Array{pdf.Name("Not"), v}
		}
		r := pdf.Dict{"Properties": pdf.Dict{"M": pdf.Dict{"Type": pdf.Name("OCMD"), "VE": v}}}
		if a := alfa30(pintar30([]byte("/OC /M BDC 0 0 100 100 re f EMC"), r), 50, 50); (a > 0) != (n%2 == 0) {
			t.Errorf("%d negaciones: %g", n, a)
		}
	}
	ve := pdf.Array{pdf.Name("Not"), nil}
	ve[1] = ve
	r := pdf.Dict{"Properties": pdf.Dict{"M": pdf.Dict{"Type": pdf.Name("OCMD"), "VE": ve}}}
	if a := alfa30(pintar30([]byte("/OC /M BDC 0 0 100 100 re f EMC"), r), 50, 50); a == 0 {
		t.Error("la que no acaba no se ve")
	}
}

// Un CMap que parte de otro, y así muchas veces; y uno que parte de sí mismo.
func TestCMapDeMuchosPadres(t *testing.T) {
	var s *pdf.Stream
	for i := range 40 {
		d := pdf.Dict{}
		if s != nil {
			d["UseCMap"] = s
		}
		s = &pdf.Stream{Dict: d, Raw: fmt.Appendf(nil, "1 begincidrange <%04x> <%04x> %d endcidrange", 100+i, 100+i, 7+i)}
	}
	if cid, _ := leerCMap(&pdf.Doc{}, s).siguiente([]byte{0, 100}); cid != 7 {
		t.Errorf("da %d", cid)
	}
	s.Dict["UseCMap"] = s
	leerCMap(&pdf.Doc{}, s)
}

// Las piezas finas que se anulan con otra del revés no pintan, y las que no, sí.
func TestTirasQueSeAnulan(t *testing.T) {
	var a, b strings.Builder
	for i := range 4000 {
		x := float64(i) * 0.025
		fmt.Fprintf(&a, "%.3f 0 m %.3f 0 l %.3f 100 l %.3f 100 l h %.3f 0 m %.3f 100 l %.3f 100 l %.3f 0 l h ", x, x+.02, x+.02, x, x, x, x+.02, x+.02)
		if i%2 == 0 {
			fmt.Fprintf(&b, "%.3f 0 m %.3f 0 l %.3f 100 l %.3f 100 l h ", x, x+.02, x+.02, x)
		} else {
			fmt.Fprintf(&b, "%.3f 0 m %.3f 100 l %.3f 100 l %.3f 0 l h ", x, x, x+.02, x+.02)
		}
	}
	if v := alfa30(pintar30([]byte(a.String()+"f"), nil), 50, 50); v > 0.02 {
		t.Errorf("anuladas: %g", v)
	}
	if v := alfa30(pintar30([]byte(b.String()+"f"), nil), 50, 50); v < 0.76 || v > 0.84 {
		t.Errorf("sin anularse: %g, y no 0.8", v)
	}
}

// Un trazo que repasa miles de veces sus líneas cubre lo mismo que si lo hiciera una.
func TestTrazoRepasado(t *testing.T) {
	linea := ""
	for i := range 50 {
		linea += fmt.Sprintf("%g 0 m %g 100 l ", 25+float64(i), 25+float64(i))
	}
	una := alfa30(pintar30([]byte(".3 w "+linea+"S"), nil), 50, 50)
	if v := alfa30(pintar30([]byte(".3 w "+strings.Repeat(linea, 500)+"S"), nil), 50, 50); v != una {
		t.Errorf("%g, y no %g", v, una)
	}
}

// Cada subtrazado empieza los guiones de nuevo: si es más corto que uno, sale entero.
func TestGuionesMasCortosQueUno(t *testing.T) {
	c := "100 w [.01 .01] 0 d "
	for i := range 4000 {
		c += fmt.Sprintf("%.4f 50 m %.4f 50 l ", 45+.0025*float64(i), 45+.0025*float64(i)+.003)
	}
	if v := alfa30(pintar30([]byte(c+"S"), nil), 50, 50); v < 0.98 {
		t.Errorf("%g", v)
	}
}

// Los guiones de un /ExtGState no se leen cada vez.
func TestGuionesGuardados(t *testing.T) {
	g := make(pdf.Array, 1<<16)
	for i := range g {
		g[i] = 1.
	}
	c := NuevasCaches()
	a, ok := c.guiones(&pdf.Doc{}, g)
	b, _ := c.guiones(&pdf.Doc{}, g)
	if !ok || len(a) != len(g) || &a[0] != &b[0] {
		t.Error("se han leído dos veces")
	}
	g2 := append(pdf.Array{}, g...)
	g2[9] = -1.
	if _, ok := c.guiones(&pdf.Doc{}, g2); ok {
		t.Error("valen con uno negativo")
	}
}

// Una letra translúcida repetida en el mismo sitio se ve una vez, por muchas que sean.
func TestLetraRepetida(t *testing.T) {
	l := NuevoLienzo(IRect{0, 0, 100, 100})
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, nil, NuevasCaches(), l.R)
	it.txt.dentro, it.gs.AlfaR = true, 0.5
	tr := &Trazado{}
	tr.Rect(0, 0, 1, 1)
	for range 2*maxLetrasGuardadas + 9 {
		if m := (Matriz{20, 0, 0, 20, 40.3, 40}); !it.guardarLetra(tr, m, 0, tr.Caja(m).Pixeles()) {
			t.Fatal("no se guarda")
		}
	}
	if n := len(it.guardadas.l); n != 1 {
		t.Errorf("se guardan %d", n)
	}
	it.pintarGuardadas()
	l.vaciarCola()
	if a, b := alfa30(l, 50, 50), alfa30(l, 40, 50); a != 0.5 || b < 0.34 || b > 0.36 {
		t.Errorf("dentro %g, en el borde %g", a, b)
	}
}

// Las letras diminutas que se salen de su cuerpo ponen toda su tinta.
func TestTintaDeLetraGrande(t *testing.T) {
	f := &Tipo{tipo: 1}
	tab := &tablaTexto{alcance: 1.4}
	tab.v['A'] = [2]float64{1, 2.8} // una caja de 1,4 x 1,4
	f.tabla.Store(tab)
	l := NuevoLienzo(IRect{0, 0, 100, 100})
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, nil, NuevasCaches(), l.R)
	it.gs.Texto.Fuente, it.gs.Texto.Tam, it.gs.Texto.Tz = f, 0.1, 1
	it.txt.tm = Matriz{1, 0, 0, 1, 50.2, 50.2}
	it.mostrar([]byte("AAAA"))
	l.vaciarCola()
	s := float32(0)
	for i := 3; i < len(l.P); i += 4 {
		s += l.P[i]
	}
	if s < 0.0784*0.97 || s > 0.0784*1.03 { // 4 letras de 0,14 x 0,14
		t.Errorf("tinta %g", s)
	}
}
