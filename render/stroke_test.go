package render

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// Un trazado enorme sin guiones, trazado por tramos (aplanando y haciendo contornos a la vez), deja los
// mismos segmentos, en el mismo orden y con la misma caja, que aplanándolo entero primero.
func TestTrazarPorTramos(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	viejo := sinTramos
	defer func() { sinTramos = viejo }()
	for caso := 0; caso < 12; caso++ {
		var tr Trazado
		n := 1<<17 + r.Intn(1<<16)
		// Pocos subtrazados largos o muchos cortos (en Trazar, por debajo de 4096 polilíneas se traza en
		// secuencia).
		largo := []int{3, 40, 100000}[caso%3]
		x, y := 500.0, 500.0
		for k := 0; len(tr.Ops) < n; k++ {
			if k%largo == 0 || r.Intn(200) == 0 {
				x, y = r.Float64()*1000, r.Float64()*1000
				tr.Mover(x, y)
				if r.Intn(50) == 0 {
					continue // subtrazado de un punto
				}
			}
			switch r.Intn(10) {
			case 0:
				tr.Curva(x+r.Float64()*20-10, y+r.Float64()*20-10, x+r.Float64()*20-10, y+r.Float64()*20-10, x+r.Float64()*20-10, y+r.Float64()*20-10)
			case 1:
				tr.Cerrar()
			case 2:
				tr.Linea(x, y) // punto repetido
			case 3:
				tr.Rect(x, y, r.Float64()*5, r.Float64()*5)
			default:
				x, y = x+r.Float64()*10-5, y+r.Float64()*10-5
				tr.Linea(x, y)
			}
		}
		e := Estilo{Ancho: []float64{0, 0.1, 1, 3}[caso%4], Cap: r.Intn(3), Join: r.Intn(3), Inglete: 10}
		if caso%5 == 4 {
			e.Guiones = []float64{0.001, 0.001} // mucho más fino que un píxel: línea continua con menos tinta
		}
		ctm := Matriz{1, 0, 0, -1, 0, 1000}
		if caso%2 == 1 {
			ctm = Matriz{0.6, 0.3, -0.2, 0.8, 10, 20}
		}
		trazar := func(tramos bool) (*Lineas, float64) {
			sinTramos = !tramos
			l := NuevasLineas()
			l.Add(1, 2, 3, 4) // algo de antes
			c := tr           // cada uno con su propia memoria de aplanar
			c.bufOut, c.bufP, c.bufPPar = nil, nil, nil
			tinta := Trazar(&c, ctm, e, l)
			return l, tinta
		}
		a, ta := trazar(true)
		b, tb := trazar(false)
		sa, sb := slices.Concat(a.listas()...), slices.Concat(b.listas()...)
		if len(sa) == 0 || ta != tb || !slices.Equal(sa, sb) || a.MinX != b.MinX || a.MinY != b.MinY ||
			a.MaxX != b.MaxX || a.MaxY != b.MaxY {
			t.Fatalf("caso %d (%+v): por tramos %d floats, tinta %v, caja %v %v %v %v; entero %d, tinta %v, caja %v %v %v %v",
				caso, e, len(sa), ta, a.MinX, a.MinY, a.MaxX, a.MaxY, len(sb), tb, b.MinX, b.MinY, b.MaxX, b.MaxY)
		}
		if math.IsInf(a.MinX, 0) {
			t.Fatal("sin caja")
		}
	}
}

// Trazos de longitud cero (8.5.3.2): solo pintan con remates redondos; un moveto suelto, nunca. Un guion de
// longitud cero sí pinta con remates cuadrados, orientado como la línea.
func TestTrazoLongitudCero(t *testing.T) {
	area := func(tr *Trazado, e Estilo) float64 {
		l := NuevasLineas()
		Trazar(tr, Identidad, e, l)
		c := Rasterizar(l, IRect{0, 0, 100, 100}, false)
		if c == nil {
			return 0
		}
		s := 0.0
		for _, v := range c.A {
			s += float64(v)
		}
		return s
	}
	for _, ancho := range []float64{0.2, 1, 10} {
		circ := math.Pi * ancho * ancho / 4
		for cap, quiero := range []float64{0, circ, 0} {
			punto := &Trazado{}
			punto.Mover(50.3, 50.6)
			punto.Linea(50.3, 50.6)
			if a := area(punto, Estilo{Ancho: ancho, Cap: cap}); math.Abs(a-quiero) > 0.12*circ {
				t.Errorf("punto de ancho %g con remate %d: área %g, se esperaba %g", ancho, cap, a, quiero)
			}
			suelto := &Trazado{}
			suelto.Mover(50.3, 50.6)
			if a := area(suelto, Estilo{Ancho: ancho, Cap: cap}); a != 0 {
				t.Errorf("moveto suelto con remate %d: área %g", cap, a)
			}
		}
	}
	linea := &Trazado{}
	linea.Mover(10, 10)
	linea.Linea(70, 70)
	// Cuadrados de 4x4 cada 20 unidades: a 0, 20, 40, 60 y 80 de una línea de 84,85.
	if a := area(linea, Estilo{Ancho: 4, Cap: 2, Guiones: []float64{0, 20}}); math.Abs(a-5*16) > 17 {
		t.Errorf("guiones de longitud cero con remate cuadrado: área %g, se esperaba 80", a)
	}
}
