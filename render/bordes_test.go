package render

import (
	"fmt"
	"math"
	"testing"

	"gopdf/pdf"
)

// lienzoCon dibuja contenido en un lienzo blanco de una página de w x h.
func lienzoCon(w, h int, contenido string, recursos pdf.Dict) *Lienzo {
	r := IRect{0, 0, w, h}
	l := NuevoLienzo(r)
	l.bordes = true
	for i := range l.P {
		l.P[i] = 1
	}
	it := nuevoInterprete(&pdf.Doc{}, l, Matriz{1, 0, 0, -1, 0, float64(h)}, nil, recursos, NuevasCaches(), r)
	it.Ejecutar([]byte(contenido))
	l.vaciarCola()
	return l
}

// Varias capas opacas bajo el mismo recorte dejan en su borde lo mismo que la última sola.
func TestCapasEnBordeDeRecorte(t *testing.T) {
	const rec = "3.3 2.2 m 17.1 4.6 l 12.7 18.4 l h W n "
	capas := lienzoCon(20, 20, "q "+rec+"1 0 0 rg 0 0 20 20 re f 0 1 0 rg 0 0 20 20 re f 0 0 1 rg 0 0 20 20 re f Q", nil)
	sola := lienzoCon(20, 20, "q "+rec+"0 0 1 rg 0 0 20 20 re f Q", nil)
	partes := 0
	for i := range sola.P {
		if math.Abs(float64(capas.P[i]-sola.P[i])) > 2e-3 {
			t.Fatalf("píxel %d, %d: %v, debería ser %v", i/4%20, i/80, capas.P[i], sola.P[i])
		}
		if sola.P[i] > 0.01 && sola.P[i] < 0.99 {
			partes++
		}
	}
	if partes < 20 {
		t.Fatalf("el recorte solo tiene %d píxeles a medias", partes)
	}
}

// Muchas tiras, cada una menor que un píxel, sobre un fondo opaco con el mismo recorte: el borde es la mezcla de lo que
// sale sin recorte y lo que había. También con sh, que pinta con la cobertura del recorte tal cual.
func TestTirasEnBordeDeRecorte(t *testing.T) {
	const rec = "3.3 2.2 m 17.1 4.6 l 12.7 18.4 l h W n "
	sh := pdf.Dict{"Shading": pdf.Dict{"S": pdf.Dict{"ShadingType": 2, "ColorSpace": pdf.Name("DeviceRGB"),
		"Coords": pdf.Array{0, 0, 20, 0}, "Extend": pdf.Array{true, true},
		"Function": pdf.Dict{"FunctionType": 2, "Domain": pdf.Array{0, 1}, "C0": pdf.Array{1.0, 0.0, 0.0}, "C1": pdf.Array{0.0, 0.0, 1.0}, "N": 1}}}}
	tiras := "0 1 0 rg 0 0 20 20 re f 0 0 1 rg "
	for y := range 20 {
		tiras += fmt.Sprintf("0 %d.1 20 0.7 re f ", y)
	}
	for nombre, dibujo := range map[string]string{"tiras": tiras, "sh": "0 1 0 rg 0 0 20 20 re f /S sh "} {
		con := lienzoCon(20, 20, "q "+rec+dibujo+"Q", sh)
		sin := lienzoCon(20, 20, dibujo, sh)
		k := lienzoCon(20, 20, "q "+rec+"0 g 0 0 20 20 re f Q", nil)
		suma, n := 0.0, 0
		for i := 0; i < len(con.P); i += 4 {
			a := 1 - float64(k.P[i])
			if a < 0.01 || a > 0.99 {
				continue
			}
			for j := range 3 {
				suma += math.Abs(float64(con.P[i+j]) - (a*float64(sin.P[i+j]) + 1 - a))
				n++
			}
		}
		if n < 60 || suma/float64(n) > 4e-3 {
			t.Errorf("%s: se aparta %.4f de media en %d valores", nombre, suma/float64(n), n)
		}
	}
}

// Dos rellenos con una fuente que comparten un lado inclinado no dejan ver el fondo entre ellos.
func TestRellenosPegados(t *testing.T) {
	r := IRect{0, 0, 24, 24}
	mitad := func(x0, x1, x2, x3 float64) *Cobertura {
		tr := &Trazado{}
		tr.Mover(x0, 0)
		tr.Linea(x1, 0)
		tr.Linea(x2, 24)
		tr.Linea(x3, 24)
		tr.Cerrar()
		l := NuevasLineas()
		LineasRelleno(tr.Aplanar(Identidad, tolAplanado), l)
		return Rasterizar(l, r, false)
	}
	color := &fuenteMedia{r: 0.25, g: 0.5, b: 0.75, a: 1}
	pintar := func(entre bool) (peor float64) {
		l := NuevoLienzo(r)
		for i := range l.P {
			l.P[i] = 1
		}
		a, b := mitad(0, 9.3, 14.8, 0), mitad(9.3, 24, 24, 14.8)
		l.Componer(a, r, Pintura{Fuente: color, Alfa: 1})
		if entre {
			l.Componer(nil, IRect{0, 0, 1, 1}, Pintura{Fuente: color, Alfa: 1})
		}
		l.Componer(b, r, Pintura{Fuente: color, Alfa: 1})
		for i := 0; i < len(l.P); i += 4 {
			peor = max(peor, math.Abs(float64(l.P[i])-0.25))
		}
		return peor
	}
	if p := pintar(false); p > 5e-3 {
		t.Errorf("queda una rendija de %v", p)
	}
	// Dos veces la misma figura, con un borde justo a medio píxel: no están pegadas.
	l := NuevoLienzo(r)
	for i := range l.P {
		l.P[i] = 1
	}
	for range 2 {
		l.Componer(mitad(0, 9.5, 9.5, 0), r, Pintura{Fuente: color, Alfa: 1})
	}
	if v := l.P[4*(12*24+9)]; math.Abs(float64(v)-0.4375) > 1e-3 {
		t.Errorf("la misma figura dos veces deja %v en el borde", v)
	}
	if p := pintar(true); p < 0.1 {
		t.Errorf("con otra pintura entre medias no se corrige: %v", p)
	}
}

// Solo se toma por un trozo la imagen que comparte un lado con otra.
func TestSinPareja(t *testing.T) {
	img := func(w, h int) *pdf.Stream {
		return &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Image"), "Width": w, "Height": h}}
	}
	a, b, c := img(100, 50), img(100, 20), img(70, 30)
	it := &Interprete{doc: &pdf.Doc{}, recursos: pdf.Dict{"XObject": pdf.Dict{"A": a, "B": b, "C": c}}}
	if it.sinPareja(a) || it.sinPareja(b) || !it.sinPareja(c) {
		t.Errorf("a %v, b %v, c %v", it.sinPareja(a), it.sinPareja(b), it.sinPareja(c))
	}
}

// Dos recortes que comparten un lado a mitad de píxel: lo que se pinta con uno y con otro no deja ver el fondo.
func TestRecortesVecinos(t *testing.T) {
	const a, b = "q 0 0 10.4 20 re W n ", "q 10.4 0 20 20 re W n "
	for _, c := range []struct {
		con string
		v   float64
	}{
		{a + "0 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q " + b + "0 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q", 0},
		{a + "0 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q " + b + "0.5 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q", 0.3},
		{b + "0.5 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q " + a + "0 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q", 0.3},
		// Con algo pintado entre medias, sin recorte, ya no se sabe: como siempre.
		{a + "0 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q 1 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f " + b + "0 g 0 0 m 40 0 l 40 9 l 39 20 l 0 20 l f Q", 0.4},
	} {
		if v := lienzoCon(40, 20, c.con, nil).P[4*(10*40+10)]; math.Abs(float64(v)-c.v) > 0.01 {
			t.Errorf("%s: %.3f; tenía que ser %.3f", c.con, v, c.v)
		}
	}
}
