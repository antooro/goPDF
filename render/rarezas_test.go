package render

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"gopdf/pdf"
)

func cerca(t *testing.T, que string, l *Lienzo, x, y int, bien [3]float64) {
	t.Helper()
	p := l.P[4*(y*l.R.W()+x):][:3]
	for i, v := range bien {
		if math.Abs(float64(p[i])-v) > 0.012 {
			t.Errorf("%s: en %d, %d sale %.3f; tenía que ser %.3f", que, x, y, p, bien)
			return
		}
	}
}

func fuenteCuadro() pdf.Dict {
	return pdf.Dict{"F": pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type3"), "FontMatrix": pdf.Array{0.001, 0, 0, 0.001, 0, 0},
		"FontBBox": pdf.Array{0, 0, 1000, 1000}, "FirstChar": 97, "LastChar": 97, "Widths": pdf.Array{1000},
		"Encoding":  pdf.Dict{"Differences": pdf.Array{97, pdf.Name("a")}},
		"CharProcs": pdf.Dict{"a": &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("1000 0 0 0 1000 1000 d1 0 0 1000 1000 re f")}}}}
}

// Una letra translúcida que recorta (modo 4) recorta igual que una opaca.
func TestRecorteConLetraTranslucida(t *testing.T) {
	rec := pdf.Dict{"Font": pdf.Dict{"F": pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type1"), "BaseFont": pdf.Name("Helvetica-Bold")}},
		"ExtGState": pdf.Dict{"M": pdf.Dict{"ca": 0.5}, "O": pdf.Dict{"ca": 1.0}}}
	const con = "q /%s gs 1 1 1 rg BT /F 60 Tf 4 Tr 5 5 Td (I) Tj ET /O gs 1 0 0 rg 0 0 40 60 re f Q"
	a := lienzoCon(40, 60, strings.Replace(con, "%s", "M", 1), rec).P
	b := lienzoCon(40, 60, strings.Replace(con, "%s", "O", 1), rec).P
	rojos := 0
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > 0.01 {
			t.Fatalf("píxel %d: %v con letra translúcida, %v con opaca", i/4, a[i], b[i])
		}
		if i%4 == 1 && a[i] < 0.1 {
			rojos++
		}
	}
	if rojos < 100 || rojos > 40*60/2 {
		t.Fatalf("no ha recortado: %d píxeles rojos", rojos)
	}
}

// Una letra translúcida sobre una opaca del mismo objeto de texto deja ver el fondo, no la opaca.
func TestLetraOpacaYTranslucida(t *testing.T) {
	rec := pdf.Dict{"Font": fuenteCuadro(), "ExtGState": pdf.Dict{"M": pdf.Dict{"ca": 0.5}}}
	l := lienzoCon(40, 20, "1 0 0 rg BT /F 10 Tf 5 5 Td (a) Tj /M gs 0 0 1 rg 5 0 Td (a) Tj ET", rec)
	cerca(t, "la opaca", l, 7, 10, [3]float64{1, 0, 0})
	cerca(t, "donde se pisan", l, 12, 10, [3]float64{0.5, 0.5, 1})
	cerca(t, "la translúcida", l, 17, 10, [3]float64{0.5, 0.5, 1})
}

// B en Multiply: en el píxel que el trazo cubre a medias, cada mitad se multiplica por el fondo y no una por la otra.
func TestRellenoYTrazoFundidos(t *testing.T) {
	rec := pdf.Dict{"ExtGState": pdf.Dict{"G": pdf.Dict{"BM": pdf.Name("Multiply")}}}
	l := lienzoCon(40, 20, "1 1 0.5 rg 0 0 40 20 re f /G gs 0 1 1 rg 1 0 1 RG 5 w 10 -20 60 60 re B", rec)
	cerca(t, "solo trazo", l, 9, 10, [3]float64{1, 0, 0.5})
	cerca(t, "mitad y mitad", l, 12, 10, [3]float64{0.5, 0.5, 0.5})
	cerca(t, "solo relleno", l, 20, 10, [3]float64{0, 1, 0.5})
}

func malla(tipo, comp, bpf int, esp any, datos []byte) pdf.Dict {
	dec := pdf.Array{0, 255, 0, 255}
	for range comp {
		dec = append(dec, 0, 1)
	}
	return pdf.Dict{"Shading": pdf.Dict{"S": &pdf.Stream{Dict: pdf.Dict{"ShadingType": tipo, "ColorSpace": esp, "BitsPerCoordinate": 8,
		"BitsPerComponent": 8, "BitsPerFlag": bpf, "Decode": dec}, Raw: datos}}}
}

// De la bandera de cada vértice solo cuentan los dos bits bajos.
func TestBanderasDeMalla(t *testing.T) {
	v := func(f, x, y byte) []byte { return []byte{f, x, y, 255, 0, 0} }
	datos := bytes.Join([][]byte{v(0xfc, 0, 0), v(4, 20, 0), v(8, 0, 20), v(0xfd, 20, 20)}, nil)
	l := lienzoCon(20, 20, "/S sh", malla(4, 3, 8, pdf.Name("DeviceRGB"), datos))
	cerca(t, "primer triángulo", l, 3, 16, [3]float64{1, 0, 0})
	cerca(t, "el que sigue", l, 16, 3, [3]float64{1, 0, 0})
}

// Una malla de veinte tintas: el color sale de la última.
func TestMallaDeMuchasTintas(t *testing.T) {
	nombres := pdf.Array{}
	for i := range 20 {
		nombres = append(nombres, pdf.Name(string(rune('A'+i))))
	}
	dom := pdf.Array{}
	for range 20 {
		dom = append(dom, 0, 1)
	}
	f := &pdf.Stream{Dict: pdf.Dict{"FunctionType": 4, "Domain": dom, "Range": pdf.Array{0, 1, 0, 1, 0, 1}},
		Raw: []byte("{ 20 1 roll " + strings.Repeat("pop ", 19) + "0 exch 1 exch }")}
	esp := pdf.Array{pdf.Name("DeviceN"), nombres, pdf.Name("DeviceRGB"), f}
	v := func(cab ...byte) []byte {
		return append(append(cab, make([]byte, 19)...), 51)
	}
	datos := bytes.Join([][]byte{v(0, 0, 0), v(0, 40, 0), v(0, 0, 40)}, nil)
	l := lienzoCon(20, 20, "/S sh", malla(4, 20, 8, esp, datos))
	cerca(t, "tipo 4", l, 5, 14, [3]float64{0, 1, 0.2})
	l = lienzoCon(20, 20, "/S sh", func() pdf.Dict {
		r := malla(5, 20, 8, esp, bytes.Join([][]byte{v(0, 0), v(20, 0), v(0, 20), v(20, 20)}, nil))
		r["Shading"].(pdf.Dict)["S"].(*pdf.Stream).Dict["VerticesPerRow"] = 2
		return r
	}())
	cerca(t, "tipo 5", l, 5, 14, [3]float64{0, 1, 0.2})
}

// La caja de un sombreado girado recorta girada.
func TestCajaDeSombreadoGirada(t *testing.T) {
	rec := pdf.Dict{"Shading": pdf.Dict{"S": pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"), "Coords": pdf.Array{0, 0, 1, 0},
		"BBox": pdf.Array{0, 0, 20, 20}, "Extend": pdf.Array{true, true},
		"Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{1, 0, 0}, "C1": pdf.Array{1, 0, 0}, "N": 1}}}}
	l := lienzoCon(40, 40, "0.70710678 0.70710678 -0.70710678 0.70710678 20 5 cm /S sh", rec)
	cerca(t, "dentro", l, 20, 20, [3]float64{1, 0, 0})
	cerca(t, "esquina de fuera", l, 8, 33, [3]float64{1, 1, 1})
	cerca(t, "la otra", l, 32, 8, [3]float64{1, 1, 1})
}

// /DefaultRGB también vale para el espacio alternativo de una separación y el base de un indexado.
func TestSustitutoEnAlternativo(t *testing.T) {
	por := pdf.Array{pdf.Name("CalRGB"), pdf.Dict{"WhitePoint": pdf.Array{0.9505, 1, 1.089}, "Gamma": pdf.Array{3, 3, 3},
		"Matrix": pdf.Array{0.4124, 0.2126, 0.0193, 0.3576, 0.7152, 0.1192, 0.1805, 0.0722, 0.9505}}}
	tinta := pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{1, 1, 1}, "C1": pdf.Array{0.5, 0.5, 0.5}, "N": 1}
	cs := pdf.Dict{"DefaultRGB": por, "Cal": por,
		"Sep": pdf.Array{pdf.Name("Separation"), pdf.Name("X"), pdf.Name("DeviceRGB"), tinta},
		"Ind": pdf.Array{pdf.Name("Indexed"), pdf.Name("DeviceRGB"), 0, pdf.String([]byte{128, 128, 128})}}
	rec := pdf.Dict{"ColorSpace": cs}
	bien := lienzoCon(4, 4, "/Cal cs .5 .5 .5 sc 0 0 4 4 re f", rec).P[0]
	if bien > 0.48 {
		t.Fatalf("el espacio de la prueba no se distingue: %v", bien)
	}
	b := float64(bien)
	cerca(t, "directo", lienzoCon(4, 4, ".5 .5 .5 rg 0 0 4 4 re f", rec), 1, 1, [3]float64{b, b, b})
	cerca(t, "separación", lienzoCon(4, 4, "/Sep cs 1 sc 0 0 4 4 re f", rec), 1, 1, [3]float64{b, b, b})
	cerca(t, "indexado", lienzoCon(4, 4, "/Ind cs 0 sc 0 0 4 4 re f", rec), 1, 1, [3]float64{b, b, b})
	delete(cs, "DefaultRGB")
	cerca(t, "sin sustituto", lienzoCon(4, 4, "/Sep cs 1 sc 0 0 4 4 re f", rec), 1, 1, [3]float64{0.5, 0.5, 0.5})
}

// Una línea de ancho 0 mide un píxel también dentro de un grupo que se repite, solo o dentro de otro.
func TestPeloEnGrupoRepetido(t *testing.T) {
	grupo := pdf.Dict{"S": pdf.Name("Transparency"), "I": true}
	linea := &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 20, 20}, "Group": grupo}, Raw: []byte("0 w 0 10.5 m 20 10.5 l S")}
	fuera := &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 20, 20}, "Group": grupo,
		"Resources": pdf.Dict{"XObject": pdf.Dict{"L": linea}}}, Raw: []byte("/L Do")}
	rec := pdf.Dict{"XObject": pdf.Dict{"L": linea, "G": fuera}, "ExtGState": pdf.Dict{"N": pdf.Dict{"ca": 0.999}}}
	for _, n := range []string{"L", "G"} {
		l := lienzoCon(60, 20, "/N gs /"+n+" Do q 1 0 0 1 20 0 cm /"+n+" Do Q q 1 0 0 1 40 0 cm /"+n+" Do Q", rec)
		for _, x := range []int{10, 30, 50} {
			tinta := 0.0
			for y := range 20 {
				tinta += 1 - float64(l.P[4*(y*60+x)])
			}
			if math.Abs(tinta-1) > 0.1 {
				t.Errorf("%s: la línea mide %.2f píxeles en x = %d", n, tinta, x)
			}
		}
	}
}

// Un grupo de exclusión opaco pintado directamente da lo mismo que aparte.
func TestExclusionOpacaDirecta(t *testing.T) {
	con := "0 0 1 rg 3.3 2.2 m 17.1 4.6 l 12.7 18.4 l h f 1 0 0 rg 5.5 5.5 9.2 7.7 re f 0 1 0 RG 1.5 w 2 2 m 18 17 l S"
	hacer := func(gs pdf.Dict) *Lienzo {
		f := &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 20, 20}, "Group": pdf.Dict{"S": pdf.Name("Transparency"), "K": true},
			"Resources": pdf.Dict{"ExtGState": gs}}, Raw: []byte(con)}
		return lienzoCon(20, 20, "1 1 0 rg 0 0 11 20 re f /X Do", pdf.Dict{"XObject": pdf.Dict{"X": f}})
	}
	a, b := hacer(nil), hacer(pdf.Dict{"Z": pdf.Dict{"ca": 0.5}}) // con uno translúcido, aunque no se use, va aparte
	for i := range a.P {
		if math.Abs(float64(a.P[i]-b.P[i])) > 0.01 {
			t.Fatalf("píxel %d, %d: %v directo, %v aparte", i/4%20, i/80, a.P[i], b.P[i])
		}
	}
}

// Una racha de comentarios más larga que un trozo no se lee entera en cada uno.
func TestRachaDeComentarios(t *testing.T) {
	b := []byte("1 0 0 rg\n" + strings.Repeat("% nada\n", 5000) + "0 0 4 4 re f\n")
	var f fichas
	leerFichas(b, 9, 200, &f)
	if f.fin > 210 {
		t.Errorf("ha leído hasta %d", f.fin)
	}
	for _, c := range []struct {
		s   string
		fin int
	}{{"%a\nb", 2}, {"%a\rb\n", 2}, {"%", 1}, {"%" + strings.Repeat("x", 300) + "\r\n", 301}, {"%" + strings.Repeat("x", 63) + "\n", 64}, {"%" + strings.Repeat("x", 62) + "\n", 63}} {
		if n := finComentario([]byte(c.s), 0); n != c.fin {
			t.Errorf("%.8q...: acaba en %d y no en %d", c.s, n, c.fin)
		}
	}
}

func TestConPelo(t *testing.T) {
	for s, bien := range map[string]bool{"": false, "w": false, "0 w": true, "q 0.0 w 1 1 m": true, "10 w": false, ".5 w 0  w S": true, "/a0 w": false, "1 w 0 0 m": false, "-0 w": true} {
		if conPelo([]byte(s)) != bien {
			t.Errorf("%q: %v", s, !bien)
		}
	}
}

// Piezas de medio píxel de grosor que se pisan: lo pisado cuenta una vez. Se compara con una cuenta a puntos.
func TestPiezasMedianasQueSePisan(t *testing.T) {
	var b strings.Builder
	type raya struct{ x, y, c, s float64 }
	var rs []raya
	for i := range 220 {
		for j := range 75 {
			x, y := 10+float64(j)*3.7+float64(i%7)*0.31, 10+float64(i)*1.13
			for _, g := range []float64{0.76, 0.81} {
				r := raya{x, y, math.Cos(g), math.Sin(g)}
				rs = append(rs, r)
				u, v, p, q := r.c*2, r.s*2, -r.s*0.25, r.c*0.25
				fmt.Fprintf(&b, "%.4f %.4f m %.4f %.4f l %.4f %.4f l %.4f %.4f l h ", x-u-p, y-v-q, x+u-p, y+v-q, x+u+p, y+v+q, x-u+p, y-v+q)
			}
		}
	}
	l := lienzoCon(300, 270, "0 g "+b.String()+"f", nil)
	sale, bien := 0.0, 0.0
	const n = 8
	for y := 120; y < 140; y++ {
		for x := 130; x < 160; x++ {
			sale += 1 - float64(l.P[4*((269-y)*300+x)])
			for k := range n * n {
				px, py := float64(x)+(float64(k%n)+0.5)/n, float64(y)+(float64(k/n)+0.5)/n
				for _, r := range rs {
					dx, dy := px-r.x, py-r.y
					if math.Abs(dx*r.c+dy*r.s) <= 2 && math.Abs(dy*r.c-dx*r.s) <= 0.25 {
						bien += 1.0 / (n * n)
						break
					}
				}
			}
		}
	}
	if sale, bien = sale/600, bien/600; math.Abs(sale-bien) > 0.01 {
		t.Errorf("cubren %.3f y tenía que ser %.3f", sale, bien)
	}
}

// Una imagen con su /SMask no hace caso de la máscara del estado gráfico; sin ella, sí.
func TestMascaraDeImagenManda(t *testing.T) {
	uno := func(cs string, dic pdf.Dict, px ...byte) *pdf.Stream {
		d := pdf.Dict{"Subtype": pdf.Name("Image"), "Width": 1, "Height": 1, "BitsPerComponent": 8, "ColorSpace": pdf.Name(cs)}
		for k, v := range dic {
			d[k] = v
		}
		return &pdf.Stream{Dict: d, Raw: px}
	}
	g := &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{0, 0, 20, 20},
		"Group": pdf.Dict{"S": pdf.Name("Transparency"), "CS": pdf.Name("DeviceGray")}}, Raw: []byte("0 g 0 0 20 20 re f")}
	rec := pdf.Dict{"ExtGState": pdf.Dict{"M": pdf.Dict{"SMask": pdf.Dict{"S": pdf.Name("Luminosity"), "G": g}}},
		"XObject": pdf.Dict{"C": uno("DeviceRGB", pdf.Dict{"SMask": uno("DeviceGray", nil, 255)}, 0, 0, 255), "S": uno("DeviceRGB", nil, 0, 0, 255)}}
	l := lienzoCon(20, 20, "/M gs q 10 0 0 20 0 0 cm /C Do Q q 10 0 0 20 10 0 cm /S Do Q", rec)
	cerca(t, "con la suya", l, 5, 10, [3]float64{0, 0, 1})
	cerca(t, "sin ella", l, 15, 10, [3]float64{1, 1, 1})
}

// La clave de una imagen distingue los espacios que sustituyen a los de dispositivo.
func TestClaveDeImagenConSustitutos(t *testing.T) {
	d := &pdf.Doc{}
	s := &pdf.Stream{Dict: pdf.Dict{"ColorSpace": pdf.Name("DeviceRGB")}}
	con := func() pdf.Dict {
		return pdf.Dict{"ColorSpace": pdf.Dict{"DefaultRGB": pdf.Array{pdf.Name("CalRGB"), pdf.Dict{}}}}
	}
	a, b := con(), con()
	k := func(r pdf.Dict) imgClave { return claveImagen(d, s, rejilla{}, r) }
	if k(a) == k(nil) || k(a) == k(b) || k(a) != k(a) || k(nil) != k(pdf.Dict{"ColorSpace": pdf.Dict{}}) {
		t.Error("claves mal repartidas")
	}
	s.Dict["ColorSpace"] = pdf.Array{pdf.Name("CalRGB"), pdf.Dict{}}
	if k(a) != k(nil) {
		t.Error("una imagen con espacio propio no depende de los recursos")
	}
}

// /Differences con /.notdef quita la letra que ese código tenía en la fuente.
func TestNotdefEnDifferences(t *testing.T) {
	fuente := func(n string) pdf.Dict {
		dat := type1Prueba()
		return pdf.Dict{"Font": pdf.Dict{"F": pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type1"), "BaseFont": pdf.Name("Caja"),
			"FirstChar": 65, "LastChar": 65, "Widths": pdf.Array{1000}, "Encoding": pdf.Dict{"Differences": pdf.Array{65, pdf.Name(n)}},
			"FontDescriptor": pdf.Dict{"Flags": 4, "FontFile": &pdf.Stream{Dict: pdf.Dict{}, Raw: dat}}}}}
	}
	tinta := func(n string) (s float64) {
		for i, v := range lienzoCon(40, 40, "BT /F 30 Tf 5 5 Td (A) Tj ET", fuente(n)).P {
			if i%4 == 0 {
				s += 1 - float64(v)
			}
		}
		return
	}
	if a, b := tinta("box"), tinta(".notdef"); a < 10 || b != 0 {
		t.Errorf("con la letra, %v; con .notdef, %v", a, b)
	}
}
