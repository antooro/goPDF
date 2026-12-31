package render

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

const (
	// celda de 20x20: abajo a la izquierda roja, arriba a la derecha azul.
	celdaPat = "1 0 0 rg 0 0 10 10 re f 0 0 1 rg 10 10 10 10 re f"
	cabPat   = "/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 20 20] /XStep 20 /YStep 20 "
	usarPat  = "/Pattern cs /P scn 0 0 100 100 re f"
)

func recursosPat(mas string) string {
	return "/Resources << /Pattern << /P 5 0 R /Q 6 0 R >> " + mas + " >>"
}

func TestPatronesCaza(t *testing.T) {
	verde := [3]int{0, 255, 0}
	mult := "<< /BM /Multiply >>"
	dif := "<< /BM /Difference >>"
	for _, c := range []struct {
		n, rec, cont string
		objs         []string
		ps           []puntoRotos
	}{
		// 11.6.7: el patrón es un grupo no aislado; lo de dentro se funde también con lo que ya hay en la página.
		{"celda con Multiply", "", "1 1 0 rg 0 0 100 100 re f " + usarPat,
			[]string{objFlujo(cabPat+"/Resources << /ExtGState << /G "+mult+" >> >>", "/G gs 0 1 1 rg 0 0 10 10 re f")},
			[]puntoRotos{{5, 95, verde}, {15, 95, amR}, {45, 55, verde}}},
		{"celda con Difference, trazo", "", "1 1 0 rg 0 0 100 100 re f /Pattern CS /P SCN 40 w 0 20 m 100 20 l S",
			[]string{objFlujo(cabPat+"/Resources << /ExtGState << /G "+dif+" >> >>", "/G gs 1 1 1 rg 0 0 10 10 re f")},
			[]puntoRotos{{5, 95, azulR}, {15, 95, amR}, {5, 55, amR}}},
		{"celda con Multiply pintada con Multiply", "/ExtGState << /G " + mult + " >>", "1 1 0 rg 0 0 100 100 re f /G gs " + usarPat,
			[]string{objFlujo(cabPat+"/Resources << /ExtGState << /G "+mult+" >> >>", "/G gs 0 1 1 rg 0 0 10 10 re f")},
			[]puntoRotos{{5, 95, verde}, {15, 95, amR}}},
		{"celda con Multiply a medio pintar", "/ExtGState << /G << /ca .5 >> >>", "1 1 0 rg 0 0 100 100 re f /G gs " + usarPat,
			[]string{objFlujo(cabPat+"/Resources << /ExtGState << /G "+mult+" >> >>", "/G gs 0 1 1 rg 0 0 10 10 re f")},
			[]puntoRotos{{5, 95, [3]int{128, 255, 0}}, {15, 95, amR}}},
		// Celdas pegadas que se funden con el fondo: ni costuras ni bordes comidos, tampoco en el filo de lo que se pinta.
		{"celdas pegadas con Difference", "", "1 1 0 rg 0 0 100 100 re f /Pattern cs /P scn 20 20 60 60 re f",
			[]string{objFlujo("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 3.3 4.7] /XStep 3.3 /YStep 4.7 /Matrix [1 0 0 1 .4 .3] /Resources << /ExtGState << /G "+dif+" >> >>",
				"/G gs 1 1 1 rg 0 0 3.3 4.7 re f")},
			[]puntoRotos{{20, 20, azulR}, {20, 47, azulR}, {33, 79, azulR}, {79, 79, azulR}, {79, 41, azulR}, {19, 50, amR}, {80, 50, amR}}},
		// Un patrón heredado sigue anclado a la página, aunque el grupo que lo usa se dibuje aparte y a otra escala.
		{"grupo aislado que hereda el patrón", "/XObject << /X 6 0 R >>", "/Pattern cs /P scn q .5 0 0 .5 20 0 cm /X Do Q q .5 0 0 .5 30 50 cm /X Do Q",
			[]string{objFlujo(cabPat, celdaPat), objFlujo("/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Group << /S /Transparency /I true >>", "0 0 100 100 re f")},
			[]puntoRotos{{25, 95, rojoR}, {35, 85, azulR}, {45, 95, rojoR}, {35, 95, blancoR}, {45, 35, rojoR}, {55, 25, azulR}, {35, 25, azulR}, {35, 35, blancoR}}},
		// Sin inversa no hay rejilla que pintar.
		{"matriz a cero", "", usarPat, []string{objFlujo(cabPat+"/Matrix [0 0 0 0 0 0]", celdaPat)}, []puntoRotos{{5, 95, blancoR}, {50, 50, blancoR}}},
		{"matriz singular", "", usarPat, []string{objFlujo(cabPat+"/Matrix [1 1 1 1 0 0]", celdaPat)}, []puntoRotos{{5, 95, blancoR}, {50, 50, blancoR}}},
		// Un nombre que no está, o un patrón que no vale, deja el color que había.
		{"patrón que falta", "", "/Pattern cs /P scn /Falta scn 0 0 100 100 re f", []string{objFlujo(cabPat, celdaPat)}, []puntoRotos{{5, 95, rojoR}, {15, 85, azulR}}},
		{"patrón sin color al que le faltan componentes", "/ColorSpace << /C [/Pattern /DeviceRGB] >>", "/C cs 1 0 0 /P scn 0 1 /P scn 0 0 100 100 re f",
			[]string{objFlujo("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 20 20] /XStep 20 /YStep 20", "0 0 10 10 re f")}, []puntoRotos{{5, 95, rojoR}, {15, 85, blancoR}}},
		{"patrón sin sombreado", "", "/Pattern cs /P scn /Q scn 0 0 100 100 re f", []string{objFlujo(cabPat, celdaPat), "<< /PatternType 2 >>"}, []puntoRotos{{5, 95, rojoR}, {15, 85, azulR}}},
		{"patrón de tipo 3", "", "/Pattern cs /P scn /Q scn 0 0 100 100 re f",
			[]string{objFlujo(cabPat, celdaPat), objFlujo("/PatternType 3 /PaintType 1 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9", "0 1 0 rg 0 0 9 9 re f")},
			[]puntoRotos{{5, 95, rojoR}, {15, 85, azulR}}},
		{"patrón sin tipo", "", usarPat, []string{objFlujo("/PaintType 1 /TilingType 1 /BBox [0 0 9 9] /XStep 9 /YStep 9", "0 1 0 rg 0 0 9 9 re f")}, []puntoRotos{{5, 95, blancoR}}},
	} {
		mirarRotos(t, c.n, pdfRotos(recursosPat(c.rec), "", c.cont, c.objs...), c.ps)
	}
}

// Miles de patrones distintos en una página: las teselas que ya no caben se sueltan.
func TestPatronesCazaPesoTeselas(t *testing.T) {
	c := NuevasCaches()
	for i := range 40 {
		x := &tesela{px: make([]float32, 1<<21)}
		c.mu.Lock()
		c.guardada(x)
		c.teselas[teselaClave{a: int64(i)}] = x
		c.mu.Unlock()
	}
	n := 0
	for _, x := range c.teselas {
		n += 8 * cap(x.px)
	}
	if n > maxPesoTeselas || len(c.teselas) == 0 {
		t.Errorf("quedan %d MB en %d teselas", n>>20, len(c.teselas))
	}
}

// Una celda muy sesgada se filtra con texeles de toda la tesela: una ampliación para todos los hilos, no una para cada uno.
func TestPatronesCazaMemoriaSesgada(t *testing.T) {
	b := pdfRotos(recursosPat(""), "", usarPat, objFlujo("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 .5 44] /XStep .5 /YStep 44 /Matrix [7.283 0 2.723 .0001 0 2]",
		"1 0 0 rg 0 0 .3 44 re f 0 0 1 rg 0 0 .5 9 re f"))
	var antes, tras runtime.MemStats
	d, err := pdf.AbrirDatos(b)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := d.Pagina(1)
	runtime.ReadMemStats(&antes)
	DibujarPagina(d, p, 500, 500, NuevasCaches())
	runtime.ReadMemStats(&tras)
	if n := (tras.TotalAlloc - antes.TotalAlloc) >> 20; n > 400 {
		t.Errorf("pide %d MB", n)
	}
}

// Fundir las celdas con el fondo tiene un tope por página: patrones que se funden dentro de otros no la eternizan.
func TestPatronesCazaTopeFundido(t *testing.T) {
	gs := " /ExtGState << /G << /BM /Hue >> >>"
	rec := func(n string) string { return "/Resources << /Pattern << /Q " + n + " 0 R >>" + gs + " >>" }
	b := pdfRotos(recursosPat(""), "", usarPat+usarPat+usarPat,
		objFlujo("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 60 60] /XStep 2 /YStep 2 "+rec("6"), "/G gs /Pattern cs /Q scn 0 0 60 60 re f"),
		objFlujo("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 30 30] /XStep 3 /YStep 3 "+rec("7"), "/G gs /Pattern cs /Q scn 0 0 30 30 re f"),
		objFlujo("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 20 20] /XStep 5 /YStep 5 /Resources <<"+gs+" >>", "/G gs 1 0 0 rg 0 0 9 9 re f"))
	ini := time.Now()
	dibujarRotos(t, "hondos", b)
	if s := time.Since(ini); s > 20*time.Second {
		t.Error("tarda", s)
	}
}

// Lo que se funde con el fondo, las juntas de sus celdas y el tope dan lo mismo por bandas, por trozos y de una vez.
func TestPatronesCazaCaminos(t *testing.T) {
	sin, kb, ub, ip, tm, tM, est, mf := sinBandas, bytesBanda, umbralLexPar, sinInterPar, trozoMin, trozoMax, maxEstimadoBandas, maxFundido
	defer func() {
		sinBandas, bytesBanda, umbralLexPar, sinInterPar, trozoMin, trozoMax, maxEstimadoBandas, maxFundido = sin, kb, ub, ip, tm, tM, est, mf
	}()
	trozoMin, trozoMax, maxEstimadoBandas, maxFundido = 100, 100, time.Minute, 2e8
	gs := " /Resources << /ExtGState << /G << /BM /Multiply >> >> >>"
	celda := func(m string, lado int) string {
		return objFlujo(fmt.Sprintf("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %d %d] /XStep %d /YStep %d /Matrix [%s]", lado, lado, lado, lado, m)+gs,
			fmt.Sprintf("/G gs .2 .8 .5 rg 0 0 %d %d re f .9 .2 .1 rg 0 0 %d 4 re f 0 0 4 %d re f", lado, lado, lado, lado))
	}
	for _, n := range []int{3, 90} {
		// En un trozo, el grupo se dibuja más tarde que lo que viene detrás: tiene que contar en su orden.
		c := "1 1 .5 rg 0 0 100 60 re f /X Do "
		for i := range n {
			c += fmt.Sprintf("q /C cs .%d .5 .1 /S scn %d %d 20 20 re f\nQ /Pattern cs /%s scn %d %d %d %d re f\n", 1+i%9, i*11%70, i*17%70, []string{"P", "Q", "R"}[i%3], i*7%40, i*13%50, 20+i*5%40, 15+i*11%30)
		}
		b := pdfRotos("/Resources << /Pattern << /P 5 0 R /Q 6 0 R /R 7 0 R /S 9 0 R >> /XObject << /X 8 0 R >> /ColorSpace << /C [/Pattern /DeviceRGB] >> >>", "", c, celda(".9 .31 -.31 .9 3 2", 9), celda("1.01 0 0 1.013 .3 .4", 7), celda("1 0 .2 1 0 0", 11),
			objFlujo("/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Group << /S /Transparency >> /Resources << /Pattern << /P 5 0 R >> /ExtGState << /G << /BM /Multiply >> >> >>",
				strings.Repeat("/Pattern cs /P scn 40 50 50 45 re f\n", n/4)),
			objFlujo("/PatternType 1 /PaintType 2 /TilingType 1 /BBox [0 0 8 8] /XStep 8 /YStep 8"+gs, "/G gs 0 0 5 5 re f 2 2 5 5 re f"))
		d, err := pdf.AbrirDatos(b)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := d.Pagina(1)
		dibujar := func() []byte { return slices.Clone(DibujarPagina(d, p, 900, 900, NuevasCaches())) }
		sinBandas, sinInterPar = true, true
		bien := dibujar()
		for _, x := range []struct {
			nombre  string
			bandas  bool
			kb, lex int
		}{{"bandas", true, kb, ub}, {"bandas finas", true, 256 << 10, ub}, {"trozos", false, kb, 10}} {
			sinBandas, bytesBanda, umbralLexPar, sinInterPar = !x.bandas, x.kb, x.lex, false
			mal := 0
			for i, v := range dibujar() {
				if e := int(v) - int(bien[i]); e > 2 || e < -2 {
					mal++
				}
			}
			if mal > 0 {
				t.Errorf("%d usos, %s: %d valores distintos", n, x.nombre, mal)
			}
			umbralLexPar = ub
		}
	}
}
