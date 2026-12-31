package render

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"

	"gopdf/pdf"
)

func grupoTr(extra pdf.Dict) pdf.Dict {
	g := pdf.Dict{"S": pdf.Name("Transparency")}
	for k, v := range extra {
		g[k] = v
	}
	return pdf.Dict{"Group": g}
}

// juntarTr junta varios diccionarios.
func juntarTr(ds ...pdf.Dict) pdf.Dict {
	r := pdf.Dict{}
	for _, d := range ds {
		for k, v := range d {
			r[k] = v
		}
	}
	return r
}

func recursosTr(clase, nombre pdf.Name, v any) pdf.Dict {
	return pdf.Dict{"Resources": pdf.Dict{clase: pdf.Dict{nombre: v}}}
}

// mirarTr comprueba el color premultiplicado y la opacidad de un punto, en coordenadas del PDF sin voltear.
func mirarTr(t *testing.T, que string, l *Lienzo, x, y int, r, g, b, a float32) {
	t.Helper()
	p := l.P[4*(y*100+x):]
	for i, v := range [4]float32{r, g, b, a} {
		if math.Abs(float64(p[i]-v)) > 0.01 {
			t.Errorf("%s, en %d,%d: %.3v y no %v", que, x, y, p[:4], [4]float32{r, g, b, a})
			return
		}
	}
}

// Un /BM en lista vale lo mismo que el primer nombre conocido, también para decidir cómo se pinta la página (11.3.5).
func TestTransparenciasModoEnLista(t *testing.T) {
	d := &pdf.Doc{}
	lista := pdf.Array{pdf.Name("Rarito"), pdf.Name("Multiply")}
	if m := modoFusion(d, lista); m != FMultiply {
		t.Errorf("modo %v", m)
	}
	lista[1] = pdf.Name("Difference")
	if !paginaAislada(d, pdf.Dict{"ExtGState": pdf.Dict{"A": pdf.Dict{"BM": lista}}}) {
		t.Error("no se ve que hay fusión")
	}
}

// En un grupo de exclusión, lo que no toca un objeto se queda como estaba (11.4.6): fuera de un degradado sin extender o de lo
// pintado de un esténcil no se borra nada.
func TestTransparenciasExclusionFueraDeLaForma(t *testing.T) {
	sh := pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"), "Coords": pdf.Array{0, 0, 50, 0},
		"Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{0, 1, 0}, "C1": pdf.Array{0, 1, 0}, "N": 1}}
	im := &pdf.Stream{Raw: []byte{0x40}, Dict: pdf.Dict{"Subtype": pdf.Name("Image"), "Width": 2, "Height": 1, "ImageMask": true, "BitsPerComponent": 1}}
	for _, op := range []string{"/S sh", "0 1 0 rg q 100 0 0 100 0 0 cm /I Do Q"} {
		f := forma30("1 0 0 rg 0 0 100 100 re f /A gs "+op, juntarTr(grupoTr(pdf.Dict{"K": true}), pdf.Dict{"Resources": pdf.Dict{
			"ExtGState": pdf.Dict{"A": pdf.Dict{"ca": 0.5}}, "Shading": pdf.Dict{"S": sh}, "XObject": pdf.Dict{"I": im}}}))
		l := pintar30([]byte("/F Do"), pdf.Dict{"XObject": pdf.Dict{"F": f}})
		mirarTr(t, op, l, 20, 50, 0, .5, 0, .5)
		mirarTr(t, op, l, 80, 50, 1, 0, 0, 1)
	}
}

// Una máscara a medias quita opacidad, no forma: en exclusión lo de debajo se borra entero.
func TestTransparenciasExclusionConMascara(t *testing.T) {
	g := forma30(".5 g 0 0 50 100 re f", juntarTr(grupoTr(pdf.Dict{"CS": pdf.Name("DeviceGray")}), pdf.Dict{"BBox": pdf.Array{0, 0, 50, 100}}))
	f := forma30("1 0 0 rg 0 0 100 100 re f /M gs 0 1 0 rg 0 0 100 100 re f", juntarTr(grupoTr(pdf.Dict{"K": true}),
		recursosTr("ExtGState", "M", pdf.Dict{"SMask": pdf.Dict{"S": pdf.Name("Luminosity"), "G": g}})))
	l := pintar30([]byte("/F Do"), pdf.Dict{"XObject": pdf.Dict{"F": f}})
	mirarTr(t, "a medias", l, 20, 50, 0, .5, 0, .5)
	mirarTr(t, "a cero", l, 80, 50, 0, 0, 0, 0)
}

// El relleno de B va debajo de su trazo, y nada sale del recorte, aunque el recorte esté hecho de varios trozos y aún sin
// aplicar cuando se pinta. Cada caso: los recortes, uno detrás de otro, y el rectángulo, en celdas de 5 píxeles.
func TestTransparenciasRellenoBajoTrazo(t *testing.T) {
	for n, c := range []struct {
		recortes [][][4]int
		r        [4]int
	}{
		{[][][4]int{{{15, 1, 12, 10}, {12, 4, 9, 4}}}, [4]int{11, -2, 17, 13}},
		{[][][4]int{{{3, 10, 18, 9}, {11, 1, 10, 16}}, {{12, 15, 14, 14}}}, [4]int{12, 13, 18, 14}},
		{[][][4]int{{{1, 9, 16, 18}}, {{-1, 0, 12, 2}, {13, 9, 7, 13}}}, [4]int{13, 8, 8, 15}},
		{[][][4]int{{{3, 16, 11, 8}}, {{8, 9, 9, 7}, {5, 15, 11, 18}}}, [4]int{3, 8, 11, 16}},
	} {
		p := "5 0 0 5 0 0 cm 0 0 1 RG 1 0 0 rg 2 w 1 7 8 3 re f\n"
		for _, rs := range c.recortes {
			for _, r := range rs {
				p += fmt.Sprintln(r[0], r[1], r[2], r[3], "re")
			}
			p += "W n\n"
		}
		p += fmt.Sprintln(c.r[0], c.r[1], c.r[2], c.r[3], "re B")
		l := pintar30([]byte(p), pdf.Dict{})
		en := func(r [4]int, x, y, mas int) bool {
			return x >= r[0]-mas && x < r[0]+r[2]+mas && y >= r[1]-mas && y < r[1]+r[3]+mas
		}
		for y := range 20 {
			for x := range 20 {
				visto := true
				for _, rs := range c.recortes {
					alguno := false
					for _, r := range rs {
						alguno = alguno || en(r, x, y, 0)
					}
					visto = visto && alguno
				}
				var q [4]float32
				if en([4]int{1, 7, 8, 3}, x, y, 0) {
					q = [4]float32{1, 0, 0, 1}
				}
				if visto && en(c.r, x, y, -1) {
					q = [4]float32{1, 0, 0, 1}
				} else if visto && en(c.r, x, y, 1) {
					q = [4]float32{0, 0, 1, 1}
				}
				mirarTr(t, fmt.Sprint("caso ", n), l, 5*x+2, 5*y+2, q[0], q[1], q[2], q[3])
			}
		}
	}
}

// Subexponer (ColorBurn) con fondo blanco deja blanco, aunque el blanco se quede corto por el redondeo.
func TestTransparenciasColorBurnBlanco(t *testing.T) {
	b := math.Nextafter32(1, 0)
	l := NuevoLienzo(IRect{0, 0, 4, 1})
	for i := 0; i < 16; i += 4 {
		l.P[i], l.P[i+1], l.P[i+2], l.P[i+3] = b, b, b, 1
	}
	s := NuevoLienzo(l.R)
	for i := 0; i < 16; i += 4 {
		s.P[i+3] = 1
	}
	l.ComponerLienzo(s, 1, FColorBurn, nil, l.R)
	if l.P[0] < 0.99 {
		t.Errorf("queda %v", l.P[:4])
	}
}

// Sobreexponer (ColorDodge) un fondo negro lo deja negro, aunque le quede algo del redondeo.
func TestTransparenciasColorDodgeNegro(t *testing.T) {
	if c := fundir([3]float32{1e-8, 0, 0.5}, [3]float32{1, 1, 1}, FColorDodge); c[0] > 0.01 || c[1] != 0 || c[2] != 1 {
		t.Errorf("queda %v", c)
	}
	// Lo mismo con el matiz de un gris.
	if c := fundir([3]float32{1, 1, 0.4}, [3]float32{0.7, 0.7000001, 0.7}, FHue); max(c[0], c[1], c[2])-min(c[0], c[1], c[2]) > 0.01 {
		t.Errorf("matiz de un gris: queda %v", c)
	}
}

// Dos copias seguidas de un grupo que hereda cosas distintas no son la misma.
func TestTransparenciasCopiasConEstadoHeredado(t *testing.T) {
	sep := func(c1 pdf.Array) pdf.Array {
		return pdf.Array{pdf.Name("Separation"), pdf.Name("X"), pdf.Name("DeviceRGB"),
			pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{0, 0, 0}, "C1": c1, "N": 1}}
	}
	t3 := pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type3"), "FontBBox": pdf.Array{0, 0, 1, 1}, "FontMatrix": pdf.Array{1, 0, 0, 1, 0, 0},
		"FirstChar": 97, "LastChar": 97, "Widths": pdf.Array{1}, "Encoding": pdf.Dict{"Differences": pdf.Array{97, pdf.Name("a")}},
		"CharProcs": pdf.Dict{"a": &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("1 0 0 0 1 1 d1 0 0 1 1 re f")}}, "Resources": pdf.Dict{}}
	res := pdf.Dict{"ColorSpace": pdf.Dict{"A": sep(pdf.Array{1, 0, 0}), "B": sep(pdf.Array{0, 0, 1})}, "Font": pdf.Dict{"T": t3}}
	for _, c := range [][3]string{
		{"0 Tc", "3 Tc", "BT /T 6 Tf 2 5 Td (aa) Tj ET"},
		{"100 Tz", "50 Tz", "BT /T 6 Tf 2 5 Td (aa) Tj ET"},
		{"0 Ts", "4 Ts", "BT /T 6 Tf 2 5 Td (aa) Tj ET"},
		{"0 TL", "7 TL", "BT /T 6 Tf 2 9 Td (a) Tj T* (a) Tj ET"},
		{"/A cs 0 scn", "/B cs 0 scn", "1 scn 5 5 20 9 re f"},
	} {
		pagina := func(e1, e2 string) []float32 {
			f := forma30(c[2], juntarTr(grupoTr(pdf.Dict{"I": true}), pdf.Dict{"BBox": pdf.Array{0, 0, 40, 20}, "Resources": res}))
			p := ""
			for i, e := range []string{e1, e2} {
				if e != "" {
					p += fmt.Sprintf("q %s 1 0 0 1 0 %d cm /H gs /X Do Q\n", e, 20*i)
				}
			}
			return pintar30([]byte(p), juntarTr(res, pdf.Dict{"XObject": pdf.Dict{"X": f}, "ExtGState": pdf.Dict{"H": pdf.Dict{"ca": 0.5}}})).P
		}
		a, b, juntos := pagina(c[0], ""), pagina("", c[1]), pagina(c[0], c[1])
		for i := range juntos {
			if math.Abs(float64(juntos[i]-a[i]-b[i])) > 1e-3 {
				t.Errorf("%s y %s: %g y no %g", c[0], c[1], juntos[i], a[i]+b[i])
				break
			}
		}
	}
}

// Lo que un formulario o un patrón nombran y no traen en sus /Resources está en los de quien los usa.
func TestTransparenciasRecursosDeQuienLlama(t *testing.T) {
	verde := pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"), "Coords": pdf.Array{0, 0, 50, 0}, "Extend": pdf.Array{true, true},
		"Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{0, 1, 0}, "C1": pdf.Array{0, 1, 0}, "N": 1}}
	pagina := func() pdf.Dict {
		return pdf.Dict{"ExtGState": pdf.Dict{"E": pdf.Dict{"ca": 0.5}}, "Shading": pdf.Dict{"S": verde},
			"Pattern":    pdf.Dict{"P": pdf.Dict{"PatternType": 2, "Shading": verde}},
			"ColorSpace": pdf.Dict{"C": pdf.Array{pdf.Name("Indexed"), pdf.Name("DeviceRGB"), 1, pdf.String("\x00\x00\x00\x00\x00\xff")}},
			"XObject":    pdf.Dict{"X": forma30("1 0 0 rg 0 0 20 100 re f", nil)}}
	}
	c := "q /X Do Q q /E gs 1 0 0 rg 20 0 20 100 re f Q q 40 0 20 100 re W n /S sh Q q /Pattern cs /P scn 60 0 20 100 re f Q q /C cs 1 sc 80 0 20 100 re f Q"
	otros := recursosTr("ExtGState", "Otro", pdf.Dict{})
	for _, nom := range []string{"formulario", "dentro de otro", "patrón"} {
		r, uso := pagina(), "/F Do"
		f := forma30(c, otros)
		switch nom {
		case "dentro de otro":
			f = forma30("/G Do", recursosTr("XObject", "G", f))
		case "patrón":
			f.Dict = juntarTr(f.Dict, pdf.Dict{"PatternType": 1, "PaintType": 1, "TilingType": 1, "XStep": 100, "YStep": 100})
			r["Pattern"].(pdf.Dict)["T"], uso = f, "/Pattern cs /T scn 0 0 100 100 re f"
		}
		r["XObject"].(pdf.Dict)["F"] = f
		l := pintar30([]byte(uso), r)
		mirarTr(t, nom+": XObject", l, 10, 50, 1, 0, 0, 1)
		mirarTr(t, nom+": ExtGState", l, 30, 50, .5, 0, 0, .5)
		mirarTr(t, nom+": Shading", l, 50, 50, 0, 1, 0, 1)
		mirarTr(t, nom+": Pattern", l, 70, 50, 0, 1, 0, 1)
		mirarTr(t, nom+": ColorSpace", l, 90, 50, 0, 0, 1, 1)
	}
	// Los propios mandan, y cada uno que lo usa pone los suyos.
	g := forma30("/E gs 0 0 40 40 re f", juntarTr(otros, grupoTr(nil), pdf.Dict{"BBox": pdf.Array{0, 0, 40, 40}}))
	a := func(ca float64) *pdf.Stream {
		return forma30("/G Do", pdf.Dict{"Resources": pdf.Dict{"XObject": pdf.Dict{"G": g}, "ExtGState": pdf.Dict{"E": pdf.Dict{"ca": ca}}}})
	}
	l := pintar30([]byte("/H gs /A Do 1 0 0 1 0 50 cm /B Do"), pdf.Dict{"XObject": pdf.Dict{"A": a(.25), "B": a(.75)}, "ExtGState": pdf.Dict{"H": pdf.Dict{"ca": 1, "BM": pdf.Name("Screen")}}})
	mirarTr(t, "el primero", l, 20, 20, 0, 0, 0, .25)
	mirarTr(t, "el segundo", l, 20, 70, 0, 0, 0, .75)
}

// Una celda de patrón sin color solo da la forma: sus operadores de color no cuentan (8.7.3.3). Una con color, aunque rellene
// una letra que solo da la forma, sí los usa.
func TestTransparenciasPatronSinColor(t *testing.T) {
	for tipo, r := range map[int]float32{1: 1, 2: 0} {
		p := &pdf.Stream{Raw: []byte("1 0 0 rg 0 0 10 10 re f"), Dict: pdf.Dict{"PatternType": 1, "PaintType": tipo, "TilingType": 1,
			"BBox": pdf.Array{0, 0, 10, 10}, "XStep": 10, "YStep": 10, "Resources": pdf.Dict{}}}
		usa := map[int]string{1: "/Pattern cs /P scn", 2: "/C cs 0 0 1 /P scn"}[tipo]
		l := pintar30([]byte(usa+" 0 0 100 100 re f"), pdf.Dict{"Pattern": pdf.Dict{"P": p},
			"ColorSpace": pdf.Dict{"C": pdf.Array{pdf.Name("Pattern"), pdf.Name("DeviceRGB")}}})
		mirarTr(t, fmt.Sprint("PaintType ", tipo), l, 50, 50, r, 0, 1-r, 1)
	}
	// También en un contenido enorme, que va por otro camino.
	viejo := umbralLexPar
	umbralLexPar = 10
	defer func() { umbralLexPar = viejo }()
	l := NuevoLienzo(IRect{0, 0, 100, 100})
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, pdf.Dict{}, NuevasCaches(), l.R)
	it.colorFijo = true
	it.Ejecutar([]byte("1 0 0 rg 0 0 100 100 re f"))
	l.vaciarCola()
	mirarTr(t, "por trozos", l, 50, 50, 0, 0, 0, 1)
}

// Sin /BBox un formulario no se dibuja, y el /BC de una máscara no cuenta si su grupo no dice en qué espacio está.
func TestTransparenciasSinBBoxNiCS(t *testing.T) {
	f := forma30("0 0 100 100 re f", nil)
	delete(f.Dict, "BBox")
	mirarTr(t, "sin BBox", pintar30([]byte("/F Do"), pdf.Dict{"XObject": pdf.Dict{"F": f}}), 50, 50, 0, 0, 0, 0)
	g := forma30("1 g 0 0 50 100 re f", juntarTr(grupoTr(nil), pdf.Dict{"BBox": pdf.Array{0, 0, 50, 100}}))
	l := pintar30([]byte("/M gs 0 0 100 100 re f"), pdf.Dict{"ExtGState": pdf.Dict{"M": pdf.Dict{"SMask": pdf.Dict{"S": pdf.Name("Luminosity"), "G": g, "BC": pdf.Array{1}}}}})
	mirarTr(t, "dentro", l, 20, 50, 0, 0, 0, 1)
	mirarTr(t, "fuera", l, 80, 50, 0, 0, 0, 0)
	// Con espacio pero sin todos los componentes, los que faltan son cero.
	g = forma30("1 g 0 0 50 100 re f", juntarTr(grupoTr(pdf.Dict{"CS": pdf.Name("DeviceRGB")}), pdf.Dict{"BBox": pdf.Array{0, 0, 50, 100}}))
	l = pintar30([]byte("/M gs 0 0 100 100 re f"), pdf.Dict{"ExtGState": pdf.Dict{"M": pdf.Dict{"SMask": pdf.Dict{"S": pdf.Name("Luminosity"), "G": g, "BC": pdf.Array{0, 1}}}}})
	if a := alfa30(l, 80, 50); a < 0.5 || a > 0.7 {
		t.Errorf("con un /BC verde: %g", a)
	}
}

// Los modos de fusión se ven también entre miles de formularios y en los recursos de una fuente Type 3.
func TestTransparenciasDondeHayFusion(t *testing.T) {
	con := pdf.Dict{"ExtGState": pdf.Dict{"A": pdf.Dict{"BM": pdf.Name("Multiply")}}}
	x := pdf.Dict{}
	for i := range 3000 {
		x[pdf.Name(fmt.Sprint(i))] = forma30("", pdf.Dict{"Resources": pdf.Dict{}})
	}
	x["ultimo"] = forma30("", pdf.Dict{"Resources": con})
	t3 := pdf.Dict{"Subtype": pdf.Name("Type3"), "Resources": con, "CharProcs": pdf.Dict{"a": &pdf.Stream{Dict: pdf.Dict{}}}}
	for que, r := range map[string]pdf.Dict{"muchos": {"XObject": x}, "Type 3": {"Font": pdf.Dict{"T": t3}}} {
		if !usaFusion(&pdf.Doc{}, r, map[*pdf.Stream]bool{}) {
			t.Error(que, "no se ve")
		}
	}
	if usaFusion(&pdf.Doc{}, pdf.Dict{"Font": pdf.Dict{"T": pdf.Dict{"Subtype": pdf.Name("Type3"), "Resources": pdf.Dict{}}}}, map[*pdf.Stream]bool{}) {
		t.Error("se ve donde no la hay")
	}
}

// Un recorte que se estrecha al aplicarlo, cuando ya se ha preguntado por su caja: la imagen no se sale de él.
func TestTransparenciasRecorteQueSeEstrecha(t *testing.T) {
	gris := &pdf.Stream{Raw: []byte{255}, Dict: pdf.Dict{"Subtype": pdf.Name("Image"), "Width": 1, "Height": 1, "ColorSpace": pdf.Name("DeviceGray"), "BitsPerComponent": 8}}
	im := &pdf.Stream{Raw: []byte{255, 0, 0}, Dict: pdf.Dict{"Subtype": pdf.Name("Image"), "Width": 1, "Height": 1, "ColorSpace": pdf.Name("DeviceRGB"), "BitsPerComponent": 8, "SMask": gris}}
	l := pintar30([]byte("5 0 0 5 0 0 cm 5 13 1 16 re 9 13 18 2 re W n 14 18 4 2 re 12 4 5 8 re W n q 6 0 0 6 11 10 cm /I Do Q"), pdf.Dict{"XObject": pdf.Dict{"I": im}})
	for y := range 100 {
		for x := range 100 {
			if alfa30(l, x, y) != 0 { // los dos recortes no se tocan
				t.Fatalf("se pinta en %d,%d", x, y)
			}
		}
	}
}

// Un contenido enorme, que se lee por trozos, con un recorte y un grupo repetido que recorta por dentro, da lo
// mismo que leído de una vez.
func TestTransparenciasGruposEnTrozos(t *testing.T) {
	viejoU, viejoMin, viejoMax, viejo := umbralLexPar, trozoMin, trozoMax, sinInterPar
	umbralLexPar, trozoMin, trozoMax = 1<<20, 3000, 3000
	defer func() { umbralLexPar, trozoMin, trozoMax, sinInterPar = viejoU, viejoMin, viejoMax, viejo }()
	f := forma30("0 0 6 12 re 4 0 6 12 re W n /E gs 0 0 12 12 re f", juntarTr(grupoTr(pdf.Dict{"I": true}),
		pdf.Dict{"BBox": pdf.Array{0, 0, 12, 12}}, recursosTr("ExtGState", "E", pdf.Dict{"ca": 0.5})))
	b := []byte("/H gs\n")
	for i := 0; len(b) < 2<<20; i++ {
		if i%8 == 0 {
			b = append(b, "0 0 100 60 re 0 0 60 100 re W n\n"...)
		}
		b = fmt.Appendf(b, "1 0 0 1 %d %d cm\n%d 0 0 rg /F Do\n%s", []int{11, 11, 11, -33}[i%4], []int{0, 0, 11, -11, 0, 0, -11, 11}[i%8], i%2, strings.Repeat("1 w ", 700))
	}
	res := pdf.Dict{"XObject": pdf.Dict{"F": f}, "ExtGState": pdf.Dict{"H": pdf.Dict{"ca": 0.1}}}
	sinInterPar = false
	par := pintar30(b, res)
	sinInterPar = true
	sec := pintar30(b, res)
	for i := range sec.P {
		if math.Abs(float64(par.P[i]-sec.P[i])) > 1e-4 {
			t.Fatalf("en %d,%d: %g y no %g", i/4%100, i/400, par.P[i], sec.P[i])
		}
	}
	if alfa30(sec, 5, 5) < 0.5 {
		t.Error("no se ha pintado nada")
	}
}

// Un trozo empieza con el recorte compartido; un grupo dibujado aparte en él no tiene ese recorte, y puede recortar.
func TestTransparenciasGrupoAparteEnTrozo(t *testing.T) {
	l := NuevoLienzo(IRect{0, 0, 20, 20})
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, pdf.Dict{}, NuevasCaches(), l.R)
	it.gs.recCortado = true
	h := it.subinterprete(l, it.estadoGrupo(Identidad, nil), pdf.Dict{})
	h.Ejecutar([]byte("0 0 5 20 re 10 0 5 20 re W n 0 0 20 20 re f"))
	l.vaciarCola()
	if a, b := l.P[4*(5*20+2)+3], l.P[4*(5*20+7)+3]; a != 1 || b != 0 {
		t.Errorf("%g y %g, no 1 y 0", a, b)
	}
}

// Doscientos grupos uno dentro de otro, a página completa, caben en poca memoria.
func TestTransparenciasGruposMuyHondos(t *testing.T) {
	if testing.Short() {
		t.Skip("contenido grande")
	}
	f := forma30("1 0 0 rg 0 0 50 50 re f", grupoTr(pdf.Dict{"I": true}))
	for range 200 {
		f = forma30("/E gs /F Do", juntarTr(grupoTr(pdf.Dict{"I": true}), pdf.Dict{"Resources": pdf.Dict{
			"XObject": pdf.Dict{"F": f}, "ExtGState": pdf.Dict{"E": pdf.Dict{"ca": 0.99, "BM": pdf.Name("Screen")}}}}))
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	l := NuevoLienzo(IRect{0, 0, 600, 600})
	nuevoInterprete(&pdf.Doc{}, l, Matriz{6, 0, 0, 6, 0, 0}, nil, pdf.Dict{"XObject": pdf.Dict{"F": f}}, NuevasCaches(), l.R).Ejecutar([]byte("/F Do"))
	l.vaciarCola()
	runtime.ReadMemStats(&b)
	if n := (b.HeapSys - min(a.HeapSys, b.HeapSys)) >> 20; n > 1500 {
		t.Errorf("%d MB", n)
	}
	if l.P[4*(100*600+100)+3] < 0.1 {
		t.Error("no se ha dibujado")
	}
}
