package render

import (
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
