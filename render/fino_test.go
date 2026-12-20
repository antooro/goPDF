package render

import (
	"math"
	"math/rand"
	"testing"
)

func rasterFino(ps []Polilinea) (*Cobertura, int) {
	modo := modoNoNulo
	if geometriaFina(ps) && solapeFino(ps) < 0.97 {
		modo = modoDensidad
	}
	l := NuevasLineas()
	LineasRelleno(ps, l)
	return RasterizarModo(l, IRect{0, 0, 100, 100}, modo), modo
}

func mediaCob(c *Cobertura, x0, y0, x1, y1 int) float64 {
	s := 0.0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			s += float64(c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0])
		}
	}
	return s / float64((x1-x0)*(y1-y0))
}

// Un mosaico de piezas finas que no se tocan cubre su zona entera: nada de densidad.
func TestFinoMosaico(t *testing.T) {
	var ps []Polilinea
	// Tiras de 0,05 px de alto que tapizan [10,90]²: finas, sin solapes.
	for y := 10.0; y < 90; y += 0.05 {
		ps = append(ps, Polilinea{P: []float64{10, y, 90, y, 90, y + 0.05, 10, y + 0.05}, Cerrada: true})
	}
	if !geometriaFina(ps) {
		t.Fatalf("el mosaico no se ve fino")
	}
	c, modo := rasterFino(ps)
	if modo != modoNoNulo {
		t.Errorf("el mosaico no se solapa: solape %.3f", solapeFino(ps))
	}
	if m := mediaCob(c, 20, 20, 80, 80); math.Abs(m-1) > 0.01 {
		t.Errorf("mosaico: cobertura %.3f, se esperaba 1", m)
	}
}

// Agujas finísimas que se cruzan al azar: la unión es 1 - e^-(suma de áreas).
func TestFinoAgujas(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	var ps []Polilinea
	const ancho = 0.004
	suma := 0.0
	for k := 0; k < 40000; k++ {
		x0, y0 := r.Float64()*100, r.Float64()*100
		a := r.Float64() * math.Pi
		dx, dy := math.Cos(a)*60, math.Sin(a)*60
		nx, ny := -dy/60*ancho/2, dx/60*ancho/2
		ps = append(ps, Polilinea{P: []float64{x0 - nx, y0 - ny, x0 + dx, y0 + dy, x0 + nx, y0 + ny}, Cerrada: true})
		suma += 60 * ancho / 2
	}
	c, modo := rasterFino(ps)
	if modo != modoDensidad {
		t.Fatalf("las agujas deberían ir por densidad (solape %.3f)", solapeFino(ps))
	}
	// Densidad media muy aproximada en el centro: se compara con la de la suma exacta por píxel.
	m := mediaCob(c, 40, 40, 60, 60)
	if m > 0.9 || m < 0.3 {
		t.Errorf("agujas: cobertura media %.3f fuera de lo razonable", m)
	}
	lineal := NuevasLineas()
	LineasRelleno(ps, lineal)
	cs := RasterizarModo(lineal, IRect{0, 0, 100, 100}, modoNoNulo)
	if ms := mediaCob(cs, 40, 40, 60, 60); ms <= m+0.05 {
		t.Errorf("con solapes la densidad debería quedar por debajo de la suma recortada: %.3f vs %.3f", m, ms)
	}
	_ = suma
	// Y debe ser 1 - e^-A con A la suma exacta de cada píxel (aquí casi siempre por debajo de 1).
	esperado := 0.0
	for y := 40; y < 60; y++ {
		for x := 40; x < 60; x++ {
			esperado += 1 - math.Exp(-float64(cs.A[(y-cs.R.Y0)*cs.R.W()+x-cs.R.X0]))
		}
	}
	esperado /= 400
	if math.Abs(esperado-m) > 0.01 {
		t.Errorf("agujas: cobertura %.3f, esperada %.3f", m, esperado)
	}
}
