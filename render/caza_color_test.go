package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"gopdf/pdf"
)

// objFlujo: el texto de un stream con ese diccionario.
func objFlujo(dic, datos string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
}

// perfilTablas hace un perfil ICC con las tablas dadas, por parejas de nombre y contenido.
func perfilTablas(cabecera string, tablas ...string) string {
	be := binary.BigEndian
	n := len(tablas) / 2
	b := make([]byte, 132+12*n)
	copy(b[16:], cabecera)
	copy(b[36:], "acsp")
	be.PutUint32(b[128:], uint32(n))
	for i := range n {
		e := b[132+12*i:]
		copy(e, tablas[2*i])
		be.PutUint32(e[4:], uint32(len(b)))
		be.PutUint32(e[8:], uint32(len(tablas[2*i+1])))
		b = append(b, tablas[2*i+1]...)
	}
	return string(b)
}

// tablaLab es una mft1 de ne entradas y dos nodos por lado; cada nodo, el L*a*b* de octetos que da f.
func tablaLab(ne int, f func(k int) [3]byte) string {
	m := make([]byte, 48)
	copy(m, "mft1")
	m[8], m[9], m[10] = byte(ne), 3, 2
	rampas := func(n int) {
		for i := range 256 * n {
			m = append(m, byte(i))
		}
	}
	rampas(ne)
	for k := range 1 << ne {
		v := f(k)
		m = append(m, v[:]...)
	}
	rampas(3)
	return string(m)
}

const todo = " 0 0 100 100 re f"

func TestCazaColor(t *testing.T) {
	const (
		icc  = "/ColorSpace << /C [/ICCBased 7 0 R] >>"
		lab  = "/ColorSpace << /C [/Lab << /WhitePoint [0.9642 1 0.8249] /Range [-20 20 -20 20] >>] >>"
		rojo = "<< /FunctionType 2 /Domain [0 1] /C0 [1 1 1] /C1 [1 0 0] /N 1 >>"
		eje  = "/Shading << /S << /ShadingType 2 /ColorSpace /DeviceRGB /Coords [0 0 100 0] /Function %s >> >>"
	)
	perfil := func(n int, mas, datos string) string { return objFlujo(fmt.Sprintf("/N %d %s", n, mas), datos) }
	plano := func(l, a, b byte) string { return tablaLab(3, func(int) [3]byte { return [3]byte{l, a, b} }) }
	grises := tablaLab(1, func(k int) [3]byte { return [3]byte{byte(255 * k), 128, 128} })
	tintas := tablaLab(4, func(k int) [3]byte {
		if k == 0 {
			return [3]byte{255, 128, 128}
		}
		return [3]byte{0, 128, 128}
	})
	intentos := perfilTablas("RGB Lab ", "A2B0", plano(255, 128, 128), "A2B1", tablaLab(3, func(k int) [3]byte { return [3]byte{byte(k * 36), 128, 128} }))
	// Un papel gris: la mitad de la luz del blanco D50.
	papel := func() string {
		x := []byte("XYZ \x00\x00\x00\x00")
		for _, v := range []float64{0.9642, 1, 0.8249} {
			x = binary.BigEndian.AppendUint32(x, uint32(v/2*65536))
		}
		return string(x)
	}()
	// Una mAB sin tabla ni matriz: tres curvas que dejan el valor igual.
	soloB := func() string {
		m := make([]byte, 32)
		copy(m, "mAB ")
		m[8], m[9], m[15] = 3, 3, 32
		for range 3 {
			m = append(m, "curv\x00\x00\x00\x00\x00\x00\x00\x00"...)
		}
		return perfilTablas("RGB Lab ", "A2B1", string(m))
	}()

	for _, c := range []struct {
		nombre, recursos, cont string
		x, y                   int
		quiero                 [3]int
		objs                   []string
	}{
		{"Lab fuera de su /Range", lab, "/C cs 50 90 0 scn" + todo, 50, 50, [3]int{151, 107, 119}, nil},
		{"índice que se redondea", "/ColorSpace << /C [/Indexed /DeviceRGB 2 <FF000000FF000000FF>] >>", "/C cs 1.7 scn" + todo, 50, 50, [3]int{0, 0, 255}, nil},
		{"cs que no existe", "", "1 0 0 rg /NoHay cs" + todo, 50, 50, [3]int{255, 0, 0}, nil},
		{"cs que no existe tras otro color", "", "0 1 0 rg 1 0 0 rg /NoHay cs 0 0 50 100 re f 50 0 50 100 re f", 50, 50, [3]int{255, 0, 0}, nil},
		{"Separation sin función", "/ColorSpace << /C [/Separation /X /DeviceRGB null] >>", "0 1 0 rg /C cs" + todo, 50, 50, [3]int{0, 255, 0}, nil},
		{"ICC sin /N", "/ColorSpace << /C [/ICCBased 7 0 R] >>", "0 1 0 rg /C cs" + todo, 50, 50, [3]int{0, 255, 0}, []string{objFlujo("", "x")}},
		{"mosaico sin color propio", "/Pattern << /P 7 0 R >> /ColorSpace << /C [/Pattern /DeviceRGB] >>", "/C cs 0 0 1 /P scn" + todo, 50, 50, [3]int{0, 0, 255},
			[]string{objFlujo("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 10 10] /XStep 10 /YStep 10 /Resources << >>", "1 0 0 rg 0 0 10 10 re f")}},
		{"mosaico al que le falta el color", "/Pattern << /P 7 0 R >> /ColorSpace << /C [/Pattern /DeviceRGB] >>", "/C cs 1 /P scn" + todo, 50, 50, [3]int{255, 255, 255},
			[]string{objFlujo("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 10 10] /XStep 10 /YStep 10 /Resources << >>", "0 0 10 10 re f")}},
		{"mosaico que trae el suyo en un espacio con base", "/Pattern << /P 7 0 R >> /ColorSpace << /C [/Pattern /DeviceRGB] >>", "/C cs /P scn" + todo, 50, 50, [3]int{255, 0, 0},
			[]string{objFlujo("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 10 10] /XStep 10 /YStep 10 /Resources << >>", "1 0 0 rg 0 0 10 10 re f")}},
		{"DefaultRGB en un espacio entre corchetes", "/ColorSpace << /C [/DeviceRGB] /DefaultRGB [/CalRGB << /WhitePoint [0.9505 1 1.089] /Gamma [1 1 1] /Matrix [.4124 .2126 .0193 .3576 .7152 .1192 .1805 .0722 .9505] >>] >>",
			"/C cs .5 .5 .5 scn" + todo, 50, 50, [3]int{188, 188, 188}, nil},

		{"ICC de tintas: empieza sin ninguna", icc, "/C cs" + todo, 50, 50, [3]int{255, 255, 255}, []string{perfil(4, "", perfilTablas("CMYKLab ", "A2B1", tintas))}},
		{"ICC gris con tabla", icc, "/C cs .5 scn" + todo, 50, 50, [3]int{119, 119, 119}, []string{perfil(1, "", perfilTablas("GRAYLab ", "A2B0", grises))}},
		{"ICC de valores Lab", icc, "/C cs 50 0 0 scn" + todo, 50, 50, [3]int{119, 119, 119}, []string{perfil(3, "/Range [0 100 -128 127 -128 127]", perfilTablas("Lab Lab ", "A2B0", plano(0, 0, 0)))}},
		{"ICC con solo curvas", icc, "/C cs .5 .5019 .5019 scn" + todo, 50, 50, [3]int{119, 119, 119}, []string{perfil(3, "", soloB)}},
		{"intento perceptual", icc, "/Perceptual ri /C cs 0 0 0 scn" + todo, 50, 50, [3]int{255, 255, 255}, []string{perfil(3, "", intentos)}},
		{"intento de siempre", icc, "/Perceptual ri /RelativeColorimetric ri /C cs 0 0 0 scn" + todo, 50, 50, [3]int{0, 0, 0}, []string{perfil(3, "", intentos)}},
		{"intento de /ExtGState", icc + " /ExtGState << /G << /RI /Perceptual >> >>", "/G gs /C cs 0 0 0 scn" + todo, 50, 50, [3]int{255, 255, 255}, []string{perfil(3, "", intentos)}},
		{"intento dicho tras el color", icc, "/C cs 0 0 0 scn /Perceptual ri" + todo, 50, 50, [3]int{255, 255, 255}, []string{perfil(3, "", intentos)}},
		{"intento y color inicial", icc, "/Perceptual ri /C cs" + todo, 50, 50, [3]int{255, 255, 255}, []string{perfil(3, "", intentos)}},
		{"intento de una imagen", "/XObject << /I 8 0 R >>", "100 0 0 100 0 0 cm /I Do", 50, 50, [3]int{255, 255, 255},
			[]string{perfil(3, "", intentos), objFlujo("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /Intent /Perceptual /ColorSpace [/ICCBased 7 0 R]", "\x00\x00\x00")}},

		{"intento absoluto: se ve el papel", icc, "/AbsoluteColorimetric ri /C cs 0 0 0 0 scn" + todo, 50, 50, [3]int{188, 188, 188},
			[]string{perfil(4, "", perfilTablas("CMYKLab ", "A2B1", tintas, "wtpt", papel))}},
		{"curva que no empieza en cero", icc, "/C cs 0 scn 0 0 50 100 re f 1 scn 50 0 50 100 re f", 25, 50, [3]int{0, 0, 0},
			[]string{perfil(1, "", perfilTablas("GRAYXYZ ", "kTRC", "curv\x00\x00\x00\x00\x00\x00\x00\x02\x10\x00\xff\xff"))}},

		{"lista de una función", fmt.Sprintf(eje, "["+rojo+"]"), "/S sh", 99, 50, [3]int{255, 0, 0}, nil},
		{"función de menos salidas", fmt.Sprintf(eje, "<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>"), "0 1 0 rg" + todo + " /S sh", 99, 50, [3]int{0, 255, 0}, nil},
		{"función 3 con /Bounds de menos", fmt.Sprintf(eje, "<< /FunctionType 3 /Domain [0 1] /Functions ["+rojo+rojo+"] /Bounds [] /Encode [0 1 0 1] >>"), "0 1 0 rg" + todo + " /S sh", 99, 50, [3]int{0, 255, 0}, nil},
		{"muestras de 3 bits", fmt.Sprintf(eje, "7 0 R"), "0 1 0 rg" + todo + " /S sh", 50, 50, [3]int{0, 255, 0},
			[]string{objFlujo("/FunctionType 0 /Domain [0 1] /Range [0 1 0 1 0 1] /Size [2] /BitsPerSample 3", "\x00\x00\x00")}},
		{"bitshift de 32 bits", fmt.Sprintf(eje, "7 0 R"), "/S sh", 50, 50, [3]int{255, 0, 0},
			[]string{objFlujo("/FunctionType 4 /Domain [0 1] /Range [0 1 0 1 0 1]", "{ pop -1 -31 bitshift 1 eq { 1 0 0 } { 0 0 1 } ifelse }")}},
	} {
		if v := puntoDe(t, c.x, c.y, c.recursos, c.cont, c.objs...); !pareceA(v, c.quiero) {
			t.Errorf("%s: sale %v y debe ser %v", c.nombre, v, c.quiero)
		}
	}
}

// En las mallas de tipo 5 cada vértice empieza en un octeto, también cuando se leen por partes.
func TestCazaColorReticula(t *testing.T) {
	for _, lado := range []int{2, 300} {
		var datos []byte
		for y := range lado {
			for x := range lado {
				// Dos coordenadas de 8 bits, tres componentes de 4 y otros 4 de relleno.
				datos = append(datos, byte(255*x/(lado-1)), byte(255*y/(lado-1)), 0x0f, 0x0a)
			}
		}
		s := &pdf.Stream{Dict: pdf.Dict{"ShadingType": 5, "ColorSpace": pdf.Name("DeviceRGB"), "BitsPerCoordinate": 8, "BitsPerComponent": 4,
			"VerticesPerRow": lado, "Decode": pdf.Array{0, 40, 0, 40, 0, 1, 0, 1, 0, 1}}, Raw: datos}
		l := lienzoCon(40, 40, "/S sh", pdf.Dict{"Shading": pdf.Dict{"S": s}})
		for _, p := range [][2]int{{5, 5}, {20, 30}, {35, 12}} {
			cerca(t, fmt.Sprint("retícula de ", lado), l, p[0], p[1], [3]float64{0, 1, 0})
		}
	}
}

// Medidas que no admite la norma: no se pinta la malla, y desde luego no se cae la página.
func TestCazaColorBitsAbsurdos(t *testing.T) {
	datos := []byte(strings.Repeat("\x00\x05\x90\xff", 60))
	for _, n := range []int{-1, 0, 3, 40, math.MaxInt64, math.MaxInt64 - 7} {
		for tipo := 4; tipo <= 7; tipo++ {
			for _, clave := range []pdf.Name{"BitsPerCoordinate", "BitsPerComponent", "BitsPerFlag"} {
				if tipo == 5 && clave == "BitsPerFlag" {
					continue
				}
				r := malla(tipo, 3, 8, pdf.Name("DeviceRGB"), datos)
				d := r["Shading"].(pdf.Dict)["S"].(*pdf.Stream).Dict
				d["VerticesPerRow"] = 2
				d[clave] = n
				l := lienzoCon(20, 20, "0 1 0 rg 0 0 20 20 re f /S sh", r)
				cerca(t, fmt.Sprint(clave, " ", n, ", tipo ", tipo), l, 10, 10, [3]float64{0, 1, 0})
			}
		}
	}
}

// Una tabla de colores con /hival negativo no tiene ninguno: no se cae.
func TestCazaColorIndexadoSinTope(t *testing.T) {
	l := lienzoCon(10, 10, "/C cs 0 scn 0 0 10 10 re f", pdf.Dict{"ColorSpace": pdf.Dict{"C": pdf.Array{pdf.Name("Indexed"), pdf.Name("DeviceRGB"), -1, pdf.String("\xff\x00\x00")}}})
	if l == nil {
		t.Fatal("no dibuja")
	}
}

// CalRGB: las primarias de sRGB dichas con el blanco D50, adaptadas al de la pantalla, vuelven a ser las de sRGB.
func TestCazaColorBlancoCalRGB(t *testing.T) {
	e := LeerEspacio(&pdf.Doc{}, pdf.Array{pdf.Name("CalRGB"), pdf.Dict{"WhitePoint": pdf.Array{0.9642, 1.0, 0.8249},
		"Matrix": pdf.Array{0.4360747, 0.2225045, 0.0139322, 0.3850649, 0.7168786, 0.0971045, 0.1430804, 0.0606169, 0.7141733}}}, nil)
	for _, c := range [][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}, {1, 1, 1}, {0.2, 0.5, 0.1}} {
		r, g, b := e.RGB(c[:])
		for i, v := range []float32{r, g, b} {
			if absF(v-gammaSRGB(c[i])) > 0.01 {
				t.Errorf("%v sale %v %v %v", c, r, g, b)
				break
			}
		}
	}
}

// Colores, espacios que no valen y propósitos mezclados: leer el contenido por partes da lo mismo que en secuencia.
func TestCazaColorPorPartes(t *testing.T) {
	plano := func(l byte) string { return tablaLab(3, func(int) [3]byte { return [3]byte{l, 128, 128} }) }
	perfil := &pdf.Stream{Dict: pdf.Dict{"N": 3}, Raw: []byte(perfilTablas("RGB Lab ", "A2B0", plano(90), "A2B1", plano(160), "A2B2", plano(220)))}
	recursos := pdf.Dict{"ColorSpace": pdf.Dict{"A": pdf.Array{pdf.Name("ICCBased"), perfil}, "Malo": pdf.Array{pdf.Name("Separation"), pdf.Name("X"), pdf.Name("DeviceRGB"), nil},
		"Lab": pdf.Array{pdf.Name("Lab"), pdf.Dict{"WhitePoint": pdf.Array{0.9642, 1.0, 0.8249}}}},
		"ExtGState": pdf.Dict{"G0": pdf.Dict{"RI": pdf.Name("Saturation")}, "G1": pdf.Dict{"RI": pdf.Name("RelativeColorimetric")}}}
	viejoUmbral, viejoFlujo := umbralLexPar, sinFlujo
	defer func() { umbralLexPar, sinFlujo = viejoUmbral, viejoFlujo }()
	sinFlujo = true
	for semilla := range 12 {
		r := rand.New(rand.NewSource(int64(semilla)))
		uno := func(l ...string) string { return l[r.Intn(len(l))] }
		var b strings.Builder
		q := 0
		for range 20000 {
			switch r.Intn(9) {
			case 0:
				fmt.Fprintf(&b, "/%s ri\n", uno("Perceptual", "Saturation", "RelativeColorimetric", "AbsoluteColorimetric", "Otro"))
			case 1:
				fmt.Fprintf(&b, "/%s %s\n", uno("A", "Malo", "NoHay", "Lab", "DeviceRGB", "DeviceGray"), uno("cs", "CS"))
			case 2:
				b.WriteString(strings.Repeat(fmt.Sprintf("%.2f ", r.Float64()), r.Intn(5)) + uno("sc", "scn", "SC", "rg", "RG", "k", "g") + "\n")
			case 3:
				if q < 6 {
					b.WriteString("q\n")
					q++
				}
			case 4:
				if q > 0 {
					b.WriteString("Q\n")
					q--
				}
			case 5:
				fmt.Fprintf(&b, "/G%d gs\n", r.Intn(2))
			default:
				fmt.Fprintf(&b, "%d %d %d %d re %s\n", r.Intn(200), r.Intn(200), 1+r.Intn(20), 1+r.Intn(20), uno("f", "S", "B"))
			}
		}
		d, p := docContenido(t, b.String())
		p.Dict["Resources"] = recursos
		p.Recursos = recursos
		dibujar := func(umbral int) []byte {
			umbralLexPar = umbral
			return DibujarPagina(d, p, 100, 100, NuevasCaches())
		}
		if !bytes.Equal(dibujar(1<<62), dibujar(1)) {
			t.Errorf("semilla %d: por partes no da lo mismo", semilla)
		}
	}
}

// Un radial en unidades diminutas, ampliado por la matriz: el tamaño de las cuentas no dice que sus círculos sean iguales.
func TestCazaColorRadialDiminuto(t *testing.T) {
	sombra := func(k float64) pdf.Dict {
		return pdf.Dict{"Shading": pdf.Dict{"S": pdf.Dict{"ShadingType": 3, "ColorSpace": pdf.Name("DeviceRGB"),
			"Coords": pdf.Array{20 * k, 20 * k, 0.0, 26 * k, 20 * k, 18 * k}, "Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1},
				"C0": pdf.Array{1, 0, 0}, "C1": pdf.Array{0, 0, 1}, "N": 1}}}}
	}
	a := lienzoCon(40, 40, "/S sh", sombra(1))
	b := lienzoCon(40, 40, "100000000 0 0 100000000 0 0 cm /S sh", sombra(1e-8))
	for _, p := range [][2]int{{20, 20}, {30, 20}, {15, 12}, {38, 20}, {25, 30}} {
		v := a.P[4*(p[1]*40+p[0]):]
		cerca(t, "radial diminuto", b, p[0], p[1], [3]float64{float64(v[0]), float64(v[1]), float64(v[2])})
	}
}

// Tablas de muestras que no caben en ningún sitio, también cuando el producto de sus lados se desborda.
func TestCazaColorTablaDesbordada(t *testing.T) {
	for _, lados := range []pdf.Array{{1 << 32, 1 << 32}, {1 << 25, 1}, {math.MaxInt64, 2}} {
		f := &pdf.Stream{Dict: pdf.Dict{"FunctionType": 0, "Domain": pdf.Array{0, 1, 0, 1}, "Range": pdf.Array{0, 1}, "Size": lados, "BitsPerSample": 8}, Raw: []byte("abcd")}
		if LeerFuncion(&pdf.Doc{}, f) != nil {
			t.Errorf("%v: no puede valer", lados)
		}
	}
}
