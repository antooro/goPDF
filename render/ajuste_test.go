package render

import (
	"fmt"
	"math"
	"testing"
	"time"

	"gopdf/pdf"
)

func TestAjustarPixeles(t *testing.T) {
	for _, c := range []struct{ m, q Matriz }{
		{Matriz{10.5, 0, 0, -20.2, 3.4, 40.1}, Matriz{11, 0, 0, -22, 3, 41}},
		{Matriz{10, 0, 0, 10, 3.0000001, 4}, Matriz{10, 0, 0, 10, 3, 4}}, // ya encajada
		{Matriz{0, 5.5, -7.5, 0, 9.2, 1.1}, Matriz{0, 6, -9, 0, 10, 1}},  // un cuarto de vuelta
		{Matriz{0.2, 0, 0, 0.2, 5.1, 5.1}, Matriz{1, 0, 0, 1, 5, 5}},     // menos de un píxel
		{Matriz{7, 7, -7, 7, 0.5, 0.5}, Matriz{7, 7, -7, 7, 0.5, 0.5}},   // torcida: como está
	} {
		r := ajustarPixeles(c.m)
		for i := range r {
			if math.Abs(r[i]-c.q[i]) > 1e-6 {
				t.Errorf("%v: sale %v y debe ser %v", c.m, r, c.q)
				break
			}
		}
	}
}

func TestLeerCal(t *testing.T) {
	d := pdfAnotaciones(t, "")
	num := func(v ...float64) (a pdf.Array) {
		for _, x := range v {
			a = append(a, x)
		}
		return
	}
	if _, ok := leerCal(d, pdf.Dict{"WhitePoint": num(0.9505, 1, 1.089)}, 1).(*esICC); !ok {
		t.Error("un gris de gamma 1 no es sRGB")
	}
	if r, _, _ := leerCal(d, pdf.Dict{"Gamma": 2.0}, 1).RGB([]float64{0.5}); absF(r-gammaSRGB(0.25)) > 0.002 {
		t.Errorf("gris 0,5 con gamma 2: sale %v", r)
	}
	srgb := pdf.Dict{"WhitePoint": num(0.9505, 1, 1.089), "Gamma": num(1.8, 1.8, 1.8),
		"Matrix": num(0.4124, 0.2126, 0.0193, 0.3576, 0.7152, 0.1192, 0.1805, 0.0722, 0.9505)}
	r, g, b := leerCal(d, srgb, 3).RGB([]float64{1, 0.5, 0})
	if absF(r-1) > 0.01 || absF(g-gammaSRGB(math.Pow(0.5, 1.8))) > 0.01 || b > 0.02 {
		t.Errorf("salen %v %v %v", r, g, b)
	}
	if _, ok := leerCal(d, pdf.Dict{"Gamma": num(0, -1, 1)}, 3).(esRGB); !ok {
		t.Error("una gamma imposible se queda en sRGB")
	}
}

// Un parche de Coons es el tensorial con los puntos interiores que dice la norma: en una rejilla recta, los de la rejilla.
func TestInterioresParche(t *testing.T) {
	var p, q [16]vertice2
	for i, fila := range ordenTensorial {
		for j, k := range fila {
			p[k].x, p[k].y = float64(i), float64(j)
		}
	}
	q = p
	for k := 12; k < 16; k++ {
		q[k] = vertice2{}
	}
	interiores(&q)
	for k := range p {
		if math.Hypot(p[k].x-q[k].x, p[k].y-q[k].y) > 1e-9 {
			t.Errorf("punto %d: sale (%v, %v) y debe ser (%v, %v)", k, q[k].x, q[k].y, p[k].x, p[k].y)
		}
	}
	g := (&parche{p: p, n: 8}).triangulos(&rasTri{l: NuevoLienzo(IRect{0, 0, 1, 1}), sh: &Sombreado{Esp: esGray{}}, ncomp: 1}, nil)
	if v := g[4*9+2]; math.Abs(v.x-1.5) > 1e-9 || math.Abs(v.y-0.75) > 1e-9 {
		t.Errorf("sale (%v, %v)", v.x, v.y)
	}
	if n := trozosParche(&p); n != 8 {
		t.Errorf("un parche recto va en 8 trozos, no en %d", n)
	}
	p[12].x += 4000
	if n := trozosParche(&p); n != 64 {
		t.Errorf("un parche muy curvo va en 64 trozos, no en %d", n)
	}
}

// Los tonos de imprenta: el papel es blanco del todo, las tintas llenas son las de siempre y el cian agota el rojo antes
// del 100%.
func TestTonosCMYK(t *testing.T) {
	for _, c := range []struct{ c, q [4]float64 }{
		{[4]float64{0, 0, 0, 0}, [4]float64{255, 255, 255, 0}},
		{[4]float64{1, 0, 0, 0}, [4]float64{0, 174, 239, 3}},
		{[4]float64{0, 1, 0, 0}, [4]float64{236, 0, 140, 3}},
		{[4]float64{0, 0, 1, 0}, [4]float64{255, 242, 0, 5}},
		{[4]float64{0, 0, 0, 1}, [4]float64{35, 31, 32, 4}},
		{[4]float64{1, 1, 1, 1}, [4]float64{0, 0, 0, 1}},
		{[4]float64{0.75, 0, 0, 0}, [4]float64{0, 188, 242, 9}},
		{[4]float64{0, 0, 0, 0.5}, [4]float64{147, 149, 151, 5}},
	} {
		r, g, b := esCMYK{}.RGB(c.c[:])
		for k, v := range [3]float32{r, g, b} {
			if math.Abs(float64(v)*255-c.q[k]) > c.q[3] {
				t.Errorf("%v: sale %.0f %.0f %.0f y debe ser %v", c.c, r*255, g*255, b*255, c.q[:3])
				break
			}
		}
	}
	for v := 0.0; v <= 1; v += 1.0 / 5003 {
		if absF(luzASRGB(float32(v))-gammaSRGB(v)) > 2e-4 {
			t.Fatalf("luzASRGB(%v) = %v y debe ser %v", v, luzASRGB(float32(v)), gammaSRGB(v))
		}
	}
}

func BenchmarkCMYK(b *testing.B) {
	c := []float64{0.3, 0.2, 0.6, 0.1}
	for b.Loop() {
		esCMYK{}.RGB(c)
	}
}

// Una malla en retícula cuya fila no cabe en sus datos no pinta nada ni reserva lo que pida el fichero; una de verdad, sí.
func TestReticulaFilaEnorme(t *testing.T) {
	malla := func(fila string) string {
		datos := ""
		for _, v := range [][2]byte{{0, 0}, {255, 0}, {0, 255}, {255, 255}} {
			datos += string([]byte{v[0], v[1], 255, 0, 0})
		}
		return fmt.Sprintf("<< /ShadingType 5 /ColorSpace /DeviceRGB /BitsPerCoordinate 8 /BitsPerComponent 8 /VerticesPerRow %s /Decode [0 10 0 10 0 1 0 1 0 1] /Length %d >>\nstream\n%s\nendstream", fila, len(datos), datos)
	}
	for _, c := range []struct {
		fila string
		c    [3]byte
	}{{"2", [3]byte{255, 0, 0}}, {"3", [3]byte{255, 255, 255}}, {"2147483647", [3]byte{255, 255, 255}}, {"-1", [3]byte{255, 255, 255}}} {
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
			form("/BBox [0 0 10 10] /Resources << /Shading << /S 7 0 R >> >>", "/S sh"), malla(c.fila))
		ini := time.Now()
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		img := DibujarPagina(d, p, 100, 100, NuevasCaches())
		if q := [3]byte(img[3*(50*100+50):]); q != c.c {
			t.Errorf("fila %s: sale %v y debe ser %v", c.fila, q, c.c)
		}
		if tarda := time.Since(ini); tarda > 5*time.Second {
			t.Errorf("fila %s: tarda %v", c.fila, tarda)
		}
	}
}
