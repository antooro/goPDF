package render

import (
	"math"
	"testing"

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
	var p, q [16]vertice
	for i, fila := range ordenTensorial {
		for j, k := range fila {
			p[k].x, p[k].y = float64(i), float64(j)
		}
	}
	q = p
	for k := 12; k < 16; k++ {
		q[k] = vertice{}
	}
	interiores(&q)
	for k := range p {
		if math.Hypot(p[k].x-q[k].x, p[k].y-q[k].y) > 1e-9 {
			t.Errorf("punto %d: sale (%v, %v) y debe ser (%v, %v)", k, q[k].x, q[k].y, p[k].x, p[k].y)
		}
	}
	if v := tensorial(&p, 0.5, 0.25); math.Abs(v.x-1.5) > 1e-9 || math.Abs(v.y-0.75) > 1e-9 {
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
