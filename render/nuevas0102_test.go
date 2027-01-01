package render

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

// flujo0102 es un objeto con contenido.
func flujo0102(dic, contenido string) string {
	return fmt.Sprintf("<<%s/Length %d>>\nstream\n%s\nendstream", dic, len(contenido), contenido)
}

// dibujo0102 dibuja una página de 100x100 puntos en lado x lado píxeles.
func dibujo0102(t testing.TB, b []byte, lado int) []byte {
	t.Helper()
	d, err := pdf.AbrirDatos(b)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Cerrar()
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	return DibujarPagina(d, p, lado, lado, NuevasCaches())
}

// iguales0102 exige que dos dibujos no se separen más de tol niveles, salvo en unos pocos valores.
func iguales0102(t *testing.T, nombre string, a, b []byte, tol, pocos int) {
	t.Helper()
	n, peor := 0, 0
	for i := range a {
		if d := max(int(a[i])-int(b[i]), int(b[i])-int(a[i])); d > tol {
			n++
			peor = max(peor, d)
		}
	}
	if n > pocos {
		t.Errorf("%s: %d valores distintos, hasta %d niveles", nombre, n, peor)
	}
}

func color0102(r *rand.Rand) string {
	return fmt.Sprintf("%.2f %.2f %.2f", r.Float64(), r.Float64(), r.Float64())
}

// Una función de funciones, tan honda como se quiera, da el color de la última.
func TestFuncionHonda(t *testing.T) {
	for _, n := range []int{5, 20, 47, 130} {
		r := rand.New(rand.NewSource(int64(n)))
		c := [3]int{r.Intn(256), r.Intn(256), r.Intn(256)}
		k := fmt.Sprintf("[%.5f %.5f %.5f]", float64(c[0])/255, float64(c[1])/255, float64(c[2])/255)
		f := "<</FunctionType 2/Domain[0 1]/N 1/C0 " + k + "/C1 " + k + ">>"
		for range n {
			f = "<</FunctionType 3/Domain[0 1]/Bounds[]/Encode[0 1]/Functions[" + f + "]>>"
		}
		mirarRotos(t, fmt.Sprint(n), pdfRotos("/Resources<</Shading<</S<</ShadingType 2/ColorSpace/DeviceRGB/Coords[0 0 100 0]/Function "+f+">>>>>>", "", "/S sh"),
			[]puntoRotos{{10, 10, c}, {50, 50, c}, {90, 80, c}})
	}
}

// Un patrón cuya caja es mucho mayor que el paso: lo que se dibuja lejos del origen de la celda también se repite.
func TestMosaicoDeCajaMuchoMayor(t *testing.T) {
	for _, c := range []struct{ caja, paso float64 }{{3000, 2}, {6000, 3}, {200, 0.5}, {2500, 7}} {
		m := flujo0102(fmt.Sprintf("/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 %g %g]/XStep %g/YStep %g/Resources<<>>", c.caja, c.caja, c.paso, c.paso),
			fmt.Sprintf("1 0 0 rg %g %g %g %g re f", c.caja-3*c.paso, c.caja-5*c.paso, c.paso, c.paso))
		mirarRotos(t, fmt.Sprint(c), pdfRotos("/Resources<</Pattern<</P 5 0 R>>>>", "", "0 0 1 rg 0 0 100 100 re f /Pattern cs /P scn 0 0 100 100 re f", m),
			[]puntoRotos{{5, 5, rojoR}, {50, 50, rojoR}, {93, 71, rojoR}})
	}
}

// Dentro de un patrón, /Multiply se mezcla con lo que hay debajo del patrón, mida lo que mida la celda.
func TestMosaicoQueMultiplica(t *testing.T) {
	for _, p := range []float64{.33, .55, .8, 15, 40, 90, 150} {
		m := flujo0102(fmt.Sprintf("/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 %g %g]/XStep %g/YStep %g/Resources<</ExtGState<</M<</BM/Multiply>>>>>>", p, p, p, p),
			fmt.Sprintf("/M gs 1 1 0 rg 0 0 %g %g re f", p, p))
		for _, lado := range []int{100, 1000} {
			s := dibujo0102(t, pdfRotos("/Resources<</Pattern<</P 5 0 R>>>>", "", "1 0 0 rg 0 0 50 100 re f 0 1 1 rg 50 0 50 100 re f /Pattern cs /P scn 0 0 100 100 re f", m), lado)
			for _, x := range []int{10, 40, 60, 95} {
				i := 3 * (lado*lado/2 + x*lado/100)
				c, q := [3]int{int(s[i]), int(s[i+1]), int(s[i+2])}, rojoR
				if x > 50 {
					q = [3]int{0, 255, 0}
				}
				if !pareceA(c, q) {
					t.Errorf("celda de %g, a %d píxeles: en %d sale %v y debe ser %v", p, lado, x, c, q)
				}
			}
		}
	}
}

// foto0102: una foto de ruido suave de w x h en gris, ya como objeto. valor da el gris de cada píxel.
func foto0102(w, h int, valor func(x, y int) byte) string {
	b := make([]byte, 0, w*h)
	for y := range h {
		for x := range w {
			b = append(b, valor(x, y))
		}
	}
	return flujo0102(fmt.Sprintf("/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceGray/BitsPerComponent 8", w, h), string(b))
}

// Una foto dentro de un patrón de una sola celda se ve como la foto suelta.
func TestFotoEnPatron(t *testing.T) {
	for _, n := range []int{7, 40, 333} {
		r := rand.New(rand.NewSource(int64(n)))
		vs := make([]byte, n*n)
		for i := range vs {
			// Un damero de cuadros de un séptimo de foto, con algo de ruido.
			vs[i] = byte(40 + 150*((i%n*7/n+i/n*7/n)%2) + r.Intn(20))
		}
		foto := foto0102(n, n, func(x, y int) byte { return vs[y*n+x] })
		// En píxeles enteros: suelta se ajusta a ellos.
		suelta := dibujo0102(t, pdfRotos("/Resources<</XObject<</I 5 0 R>>>>", "", "q 80 0 0 70 10 15 cm /I Do Q", foto), 1000)
		m := flujo0102("/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 100 100]/XStep 100/YStep 100/Resources<</XObject<</I 5 0 R>>>>", "q 80 0 0 70 10 15 cm /I Do Q")
		patron := dibujo0102(t, pdfRotos("/Resources<</Pattern<</P 6 0 R>>>>", "", "/Pattern cs /P scn 10 15 80 70 re f", foto, m), 1000)
		iguales0102(t, fmt.Sprint(n), suelta, patron, 10, 1000*1000*3/300)
	}
}

// Una foto con sus píxeles guardados girados y dibujada girada se ve como la derecha.
func TestFotoGiradaUnCuarto(t *testing.T) {
	for _, w := range []int{150, 700} {
		h := w * 3 / 4
		v := func(x, y int) byte { return byte((x*x/7 + y*13 + (x*y)%31*5) % 256) }
		pinta := func(cm, foto string) []byte {
			return dibujo0102(t, pdfRotos("/Resources<</XObject<</I 5 0 R>>>>", "", "q "+cm+" cm /I Do Q", foto), 300)
		}
		derecha := pinta("80 0 0 60 10 20", foto0102(w, h, v))
		girada := pinta("0 60 -80 0 90 20", foto0102(h, w, func(x, y int) byte { return v(y, h-1-x) }))
		media := pinta("-80 0 0 -60 90 80", foto0102(w, h, func(x, y int) byte { return v(w-1-x, h-1-y) }))
		iguales0102(t, fmt.Sprint(w, " media vuelta"), derecha, media, 2, 0)
		iguales0102(t, fmt.Sprint(w, " un cuarto"), derecha, girada, 2, 0)
	}
}

// Recortar con una figura y pintarlo todo deja el mismo borde que pintar la figura.
func TestRecorteComoRelleno(t *testing.T) {
	for semilla := range int64(4) {
		r := rand.New(rand.NewSource(semilla))
		x := func() float64 { return 5 + 90*r.Float64() }
		for _, tipo := range []string{"rectángulo", "curva", "triángulo"} {
			var a, b strings.Builder
			for range 6 {
				c := color0102(r)
				var fig string
				switch tipo {
				case "rectángulo":
					fig = fmt.Sprintf("%.3f %.3f %.3f %.3f re ", x(), x(), 3+r.Float64()*30, 3+r.Float64()*30)
				case "curva":
					fig = fmt.Sprintf("%.3f %.3f m %.3f %.3f %.3f %.3f %.3f %.3f c h ", x(), x(), x(), x(), x(), x(), x(), x())
				default:
					fig = fmt.Sprintf("%.3f %.3f m %.3f %.3f l %.3f %.3f l h ", x(), x(), x(), x(), x(), x())
				}
				fmt.Fprintf(&a, "%s rg %sf ", c, fig)
				fmt.Fprintf(&b, "q %sW n %s rg 0 0 100 100 re f Q ", fig, c)
			}
			iguales0102(t, fmt.Sprint(tipo, semilla), dibujo0102(t, pdfRotos("", "", a.String()), 300), dibujo0102(t, pdfRotos("", "", b.String()), 300), 4, 30)
		}
	}
}

// Una máscara o una opacidad puestas al relleno con contorno (2 Tr, B) dan lo mismo que puestas a un grupo que ya los tiene.
func TestContornoConMascaraSinFondo(t *testing.T) {
	letra := "<</Type/Font/Subtype/Type1/BaseFont/Helvetica-Bold>>"
	for _, c := range []struct {
		dibujo string
		k      float64
	}{{"BT 2 Tr /F 60 Tf 8 30 Td (Rag) Tj ET", 1}, {"BT 2 Tr /F 60 Tf 8 30 Td (Rag) Tj ET", 0.5}, {"20 20 m 80 25 l 50 85 l b", 0.7}, {"BT 2 Tr /F 60 Tf -20 Tc 8 30 Td (Raga) Tj ET", 1}} {
		pinta := ".2 .6 .9 rg .9 .3 .1 RG 3 w " + c.dibujo
		mascara := flujo0102("/Subtype/Form/BBox[0 0 100 100]/Group<</S/Transparency/CS/DeviceGray>>", fmt.Sprintf("%g g 0 0 100 100 re f", c.k))
		grupo := flujo0102("/Subtype/Form/BBox[0 0 100 100]/Group<</S/Transparency>>/Resources<</Font<</F 5 0 R>>>>", pinta)
		rec := "/Resources<</Font<</F 5 0 R>>/XObject<</G 7 0 R>>/ExtGState<</M<</SMask<</S/Luminosity/G 6 0 R>>>>>>>>"
		a := dibujo0102(t, pdfRotos(rec, "", "/M gs "+pinta, letra, mascara, grupo), 400)
		b := dibujo0102(t, pdfRotos(rec, "", "/M gs /G Do", letra, mascara, grupo), 400)
		iguales0102(t, fmt.Sprintf("%.20s %g", c.dibujo, c.k), a, b, 4, 20)
	}
}

// Lo que se usa mil veces no cuesta mil veces: cada caso tardaba de segundos a minutos, o gastaba gigas.
func TestRepetirEsBarato(t *testing.T) {
	letra := func(n string) string { return "<</Type/Font/Subtype/Type1/BaseFont/" + n + ">>" }
	cosida := "<</FunctionType 3/Domain[0 1]/Bounds[.2 .4 .6 .8]/Encode[0 1 0 1 0 1 0 1 0 1]/Functions[" +
		strings.Repeat("<</FunctionType 2/Domain[0 1]/N 1/C0[1 0 0]/C1[0 0 1]>>", 5) + "]>>"
	tabla := flujo0102("/FunctionType 0/Domain[0 1]/Range[0 1 0 1 0 1]/Size[4096]/BitsPerSample 8", strings.Repeat("abcdef", 2048))
	sombra := "<</ShadingType 2/ColorSpace/DeviceRGB/Coords[0 0 100 0]/Function " + cosida + ">>"
	sep := "[/Separation/X/DeviceRGB 5 0 R]"
	dos := func(n int, f string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(strings.NewReplacer("@", "AB"[i%2:i%2+1], "#", fmt.Sprintf("%d %d", i*7%90, i*3%90)).Replace(f))
		}
		return b.String()
	}
	for _, c := range []struct{ nombre, recursos, contenido, obj string }{
		{"fuentes sin número de objeto", "/Font<</A " + letra("Helvetica") + "/B " + letra("Times-Roman") + ">>", dos(30000, "BT /@ 9 Tf # Td (Ab) Tj ET "), tabla},
		{"degradados sin número de objeto", "/Shading<</A " + sombra + "/B " + sombra + ">>", dos(60000, "q # 5 5 re W n /@ sh Q "), tabla},
		{"colores sin número de objeto", "/ColorSpace<</A " + sep + "/B " + sep + ">>", dos(30000, "/@ cs .5 scn # 5 5 re f "), tabla},
		{"textos sin cerrar", "/Font<</A " + letra("Helvetica") + ">>/ExtGState<</G<</ca .5>>>>", "/G gs " + strings.Repeat("BT /A 9 Tf 9 9 Td ", 60000), tabla},
		{"recortes curvos uno dentro de otro", "", strings.Repeat("1 1 m 1 99 99 99 99 1 c h W n 0 0 99 99 re f ", 2500), tabla},
		{"formulario casi en blanco", "/XObject<</F 5 0 R>>", strings.Repeat("/F Do ", 4000), flujo0102("/Subtype/Form/BBox[0 0 100 100]", strings.Repeat(" ", 1<<20)+"9 9 9 9 re f")},
		{"guiones mínimos", "", "[.0025 .0025] 0 d .1 w " + guiones0102(1500), tabla},
		{"patrones dobles", "/Pattern<</P 5 0 R>>", "/Pattern cs /P scn 0 0 100 100 re f /P scn 0 0 100 100 re f", patronesDobles()},
	} {
		b := pdfRotos("/Resources<<"+c.recursos+">>", "", c.contenido, c.obj)
		antes := time.Now()
		dibujo0102(t, b, 200)
		if d := time.Since(antes); d > 1500*time.Millisecond {
			t.Errorf("%s: %v", c.nombre, d)
		}
	}
}

func guiones0102(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "0 %.2f m 100 %.2f l S ", float64(i*37%n)*100/float64(n), float64(i*53%n)*100/float64(n))
	}
	return b.String()
}

// patronesDobles: cada patrón se llena dos veces con el siguiente. Son los objetos del 5 en adelante.
func patronesDobles() string {
	var b strings.Builder
	for i := 5; i < 25; i++ {
		fmt.Fprintf(&b, "%s\nendobj\n%d 0 obj\n", flujo0102(fmt.Sprintf("/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 100 100]/XStep 100/YStep 100/Resources<</Pattern<</P %d 0 R>>>>", i+1),
			"/Pattern cs /P scn 0 0 100 100 re f /P scn 0 0 100 100 re f"), i+1)
	}
	b.WriteString(flujo0102("/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 100 100]/XStep 100/YStep 100/Resources<<>>", "1 0 0 rg 9 9 60 60 re f"))
	return b.String()
}

// De octetos a colores y sumar cajas, con cualquier largo, da lo mismo que a mano.
func TestCajasSinSalirse(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for n := range 70 {
		for _, k := range []int{1, 3} {
			b, o := make([]byte, k*n), make([]float32, 4*n+4)
			r.Read(b)
			o[4*n] = 7
			octetosAColor(o[:4*n], b, k)
			for x := range n {
				for c := range 4 {
					v := float32(1)
					if c < 3 {
						v = float32(b[k*x+c%k]) / 255
					}
					if o[4*x+c] != v {
						t.Fatalf("%d píxeles de %d: el %d es %v", n, k, x, o[4*x:4*x+4])
					}
				}
			}
			if o[4*n] != 7 {
				t.Fatal("se sale")
			}
		}
		px, suma := make([]float32, 4*n), make([]float32, 4*n+4)
		for i := range px {
			px[i] = r.Float32()
		}
		suma[4*n] = 7
		sumarFila(suma[:4*n], px, .25)
		sumarFila(suma[:4*n], px, .5)
		for i, v := range suma[:4*n] {
			a := px[i|3] * .75
			if i&3 < 3 {
				a *= px[i]
			}
			if math.Abs(float64(v-a)) > 1e-6 {
				t.Fatalf("suma %d de %d: %v, y es %v", i, n, v, a)
			}
		}
		if suma[4*n] != 7 {
			t.Fatal("se sale")
		}
		var lados []ladoCajas
		for a := range n {
			for z := a; z < min(n, a+6); z++ {
				l := ladoCajas{primera: uint32(a), ultima: uint32(z), pesoP: .5}
				if z > a {
					l.medias, l.pesoU = uint32(z-a-1), .25
				}
				lados = append(lados, l)
			}
		}
		o := make([]float32, 4*len(lados))
		sumarCajas(o, suma, lados)
		for k, l := range lados {
			for c := range 4 {
				v := suma[4*int(l.primera)+c]*.5 + suma[4*int(l.ultima)+c]*l.pesoU
				for i := range int(l.medias) {
					v += suma[4*(int(l.primera)+1+i)+c]
				}
				if math.Abs(float64(o[4*k+c]-v)) > 1e-5 {
					t.Fatalf("caja %+v: %v, y es %v", l, o[4*k+c], v)
				}
			}
		}
	}
}

// Una foto que se lee por filas se promedia igual que si se tiene entera.
func TestCajasLeidasPorFilas(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	for _, c := range [][2]int{{64, 48}, {301, 77}, {90, 511}} {
		w, h := c[0], c[1]
		datos := make([]byte, 3*w*h)
		r.Read(datos)
		filas := &filasImagen{n: 3, nueva: func() func(int, []byte) {
			return func(y int, o []byte) { copy(o, datos[3*w*y:][:3*w]) }
		}}
		leida := &fuenteImagen{img: &imagenDec{w: w, h: h, opaca: true, bits: &filasBits{oct: filas, w: w, h: h}}}
		px := make([]float32, 4*w*h)
		octetosAColor(px, datos, 3)
		entera := &fuenteImagen{img: &imagenDec{w: w, h: h, opaca: true, px: px}}
		m := Matriz{float64(w) / 2.3, 0, 0, -float64(h) / 1.7, 3, 2 + float64(h)/1.7}
		leida.promediar(m)
		entera.promediar(m)
		if !leida.cajas {
			t.Fatal("no se promedia")
		}
		a, b := make([]float32, 4*w), make([]float32, 4*w)
		for y := range h {
			leida.Fila(y, 0, w, a)
			entera.Fila(y, 0, w, b)
			for i := range a {
				if a[i] != b[i] {
					t.Fatalf("%v, fila %d, valor %d: %v y entera %v", c, y, i, a[i], b[i])
				}
			}
		}
	}
}

// Muchos recortes uno dentro de otro no guardan más que los últimos, y el borde sale igual.
func TestPadresDeRecorte(t *testing.T) {
	r := IRect{0, 0, 40, 40}
	l := NuevoLienzo(r)
	l.bordes = true
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, nil, NuevasCaches(), r)
	var c strings.Builder
	for i := range 200 {
		fmt.Fprintf(&c, "%.2f 2 m 2 38 38 38 38 2 c h W n q 0 0 40 40 re f ", 2+float64(i)/20)
	}
	it.Ejecutar([]byte(c.String()))
	n := 0
	for p := it.gs.Rec; p != nil; p = p.padre {
		n++
	}
	if n > 2*maxPadres+1 {
		t.Errorf("el recorte retiene %d de los de fuera", n-1)
	}
	if n < 2 {
		t.Error("el recorte no sabe cuáles lleva por fuera")
	}
	suma := 0.0
	for _, v := range l.P {
		suma += float64(v)
	}
	if !(suma > 0) || math.IsInf(suma, 0) {
		t.Error("no se ha pintado nada")
	}
}

// Letras medio transparentes que se pisan, en una página tan grande que la dibujan varios hilos: la misma letra la usan a la vez.
func TestLetrasPisadasEnVariosHilos(t *testing.T) {
	a, b := bytesBanda, maxEstimadoBandas
	defer func() { bytesBanda, maxEstimadoBandas = a, b }()
	for _, fuente := range []string{"Helvetica", "Times-Roman"} {
		var c strings.Builder
		c.WriteString("/G gs ")
		r := rand.New(rand.NewSource(int64(len(fuente))))
		for range 60 {
			fmt.Fprintf(&c, "BT %s rg /F %d Tf -9 Tc %.1f %.1f Td (gggggggg) Tj ET ", color0102(r), 20+r.Intn(20), 40*r.Float64(), 90*r.Float64())
		}
		doc := pdfRotos("/Resources<</Font<</F 5 0 R>>/ExtGState<</G<</ca .5>>>>>>", "", c.String(), "<</Type/Font/Subtype/Type1/BaseFont/"+fuente+">>")
		bytesBanda, maxEstimadoBandas = 1<<40, b
		entera := dibujo0102(t, doc, 2100)
		bytesBanda, maxEstimadoBandas = 1<<20, time.Hour
		for range 3 {
			iguales0102(t, fuente, entera, dibujo0102(t, doc, 2100), 1, 0)
		}
	}
}
