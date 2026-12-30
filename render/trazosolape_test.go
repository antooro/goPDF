package render

import (
	"gopdf/pdf"
	"math"
	"math/rand"
	"testing"
)

// Un trazo fino que pasa muchas veces por la misma zona: su cobertura es la de lo que tapa, no la suma de las pasadas. La
// respuesta sale de dibujarlo dieciséis veces más grande, donde el trazo es más ancho que un píxel.
func TestTrazoPisado(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	var tr Trazado
	tr.Mover(50, 50)
	for range 400 {
		tr.Linea(10+80*r.Float64(), 10+80*r.Float64())
	}
	media := func(esc float64, corregir bool) float64 {
		l := NuevasLineas()
		Trazar(&tr, Matriz{esc, 0, 0, esc, 0, 0}, Estilo{Ancho: 0.2, Inglete: 10}, l)
		lado := int(100 * esc)
		c := Rasterizar(l, IRect{0, 0, lado, lado}, false)
		if ps, si := trazoPisado(l); corregir {
			if !si {
				t.Fatal("no se ve que el trazo se pisa")
			}
			quitarPisado(ps, c)
		}
		return mediaCob(c, int(20*esc), int(20*esc), int(80*esc), int(80*esc))
	}
	bien, suma, m := media(16, true), media(1, false), media(1, true)
	if math.Abs(m-bien) > 0.01 {
		t.Errorf("cobertura %.4f, se esperaba %.4f", m, bien)
	}
	if suma < bien+0.03 {
		t.Errorf("la suma, %.4f, debería pasarse de %.4f", suma, bien)
	}
}

// Una línea que no se pisa se queda como estaba.
func TestTrazoSinPisar(t *testing.T) {
	var tr Trazado
	tr.Mover(5, 50)
	for i := 1; i <= 900; i++ {
		x := float64(i) / 10
		tr.Linea(5+x, 50+30*math.Sin(x/9))
	}
	l := NuevasLineas()
	Trazar(&tr, Matriz{1, 0, 0, 1, 0, 0}, Estilo{Ancho: 0.4, Inglete: 10}, l)
	if _, si := trazoPisado(l); si {
		t.Error("una línea que no se cruza no se pisa")
	}
}

// Un trazo repasado miles de veces: fuera de él no queda nada, y dentro está lleno.
func TestTrazoHondo(t *testing.T) {
	c := []byte("0 0 1 RG 12 w 1 J 1 j 40 40 m ")
	for range 4000 {
		c = append(c, "160 75.3 l 52.7 161.1 l 40 40 l "...)
	}
	l := NuevoLienzo(IRect{0, 0, 200, 200})
	it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, pdf.Dict{}, NuevasCaches(), IRect{0, 0, 200, 200})
	it.Ejecutar(append(c, 'S'))
	l.vaciarCola()
	for _, p := range [][3]float32{{100, 20, 0}, {20, 60, 0}, {180, 75, 0}, {80, 90, 0}, {130, 130, 0}, {100, 57, 1}, {46, 100, 1}} {
		if a := l.P[4*(int(p[1])*200+int(p[0]))+3]; a != p[2] {
			t.Errorf("en (%g, %g): %g en vez de %g", p[0], p[1], a, p[2])
		}
	}
}
