package render

import (
	"cmp"
	"math"
	"math/rand"
	"slices"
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

// unionFila da la parte de cada píxel de la fila y que cubre la unión de ps, exacta en n líneas horizontales.
func unionFila(ps []Polilinea, y, ancho, n int) []float64 {
	type corte struct {
		x float64
		d int
	}
	u := make([]float64, ancho+1)
	for s := range n {
		yy := float64(y) + (float64(s)+0.5)/float64(n)
		var c []corte
		for _, p := range ps {
			m := len(p.P) / 2
			for i := range m {
				if p.Sueltas && i&1 == 1 {
					continue
				}
				j := (i + 1) % m
				ax, ay, bx, by := p.P[2*i], p.P[2*i+1], p.P[2*j], p.P[2*j+1]
				if (ay <= yy) != (by <= yy) {
					d := 1
					if by < ay {
						d = -1
					}
					c = append(c, corte{ax + (bx-ax)*(yy-ay)/(by-ay), d})
				}
			}
		}
		slices.SortFunc(c, func(a, b corte) int { return cmp.Compare(a.x, b.x) })
		v := 0
		for k, e := range c {
			if v != 0 {
				for a, z := max(c[k-1].x, 0), min(e.x, float64(ancho)); a < z; {
					i := int(a)
					f := min(z, float64(i+1))
					u[i] += (f - a) / float64(n)
					a = f
				}
			}
			v += e.d
		}
	}
	return u[:ancho]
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

// Un relleno con agujas cruzadas y, unidas a ellas en el mismo subtrazado, tiras de un píxel que se tocan: las
// tiras salen macizas y las agujas, por densidad.
func TestFinoMezcla(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	p := []float64{0, 0}
	volver := func(q ...float64) { p = append(append(p, q...), q[0], q[1], 0, 0) }
	for k := 0; k < 60000; k++ {
		x0, y0, a := 50+r.Float64()*50, r.Float64()*100, r.Float64()*math.Pi
		dx, dy := math.Cos(a)*20, math.Sin(a)*20
		if x0+dx < 45 || x0+dx > 100 {
			dx, dy = -dx, -dy
		}
		nx, ny := -dy/20*0.01, dx/20*0.01
		volver(x0-nx, y0-ny, x0+dx, y0+dy, x0+nx, y0+ny)
	}
	for x := 0.0; x < 32; x++ {
		volver(x, 32, x+1, 32, x+1, 64, x, 64)
	}
	ps := []Polilinea{{P: p, Cerrada: true}}
	if !geometriaFina([]Polilinea{{P: p[:360000], Cerrada: true}}) {
		t.Fatal("no se ve fino")
	}
	l := NuevasLineas()
	LineasRelleno(ps, l)
	lim := IRect{0, 0, 100, 100}
	c := RasterizarModo(l, lim, modoDensidad)
	medirSolape(ps, lim).aplicar(c)
	if m := mediaCob(c, 2, 34, 30, 62); m < 0.99 {
		t.Errorf("tiras que se tocan: cobertura %.3f, se esperaba 1", m)
	}
	exacta := 0.0
	for y := 40; y < 60; y++ {
		for _, u := range unionFila(ps, y, 100, 16)[70:80] {
			exacta += u / 200
		}
	}
	if m := mediaCob(c, 70, 40, 80, 60); math.Abs(m-exacta) > 0.005 {
		t.Errorf("agujas: cobertura %.4f, y la unión es %.4f", m, exacta)
	}
}

// Piezas finas que se montan un poco unas en otras, sin dejar huecos, cubren la zona entera; la densidad, no.
func TestFinoMontadas(t *testing.T) {
	lim := IRect{0, 0, 100, 100}
	var ps []Polilinea
	// Inclinadas, para que no caigan igual en todos los píxeles.
	for x := -10.0; x < 110; x += 0.06 {
		ps = append(ps, Polilinea{P: []float64{x, 0, x + 0.075, 0, x + 7.075, 100, x + 7, 100}, Cerrada: true})
	}
	if !geometriaFina(ps) || solapeFino(ps) >= maxSinSolape {
		t.Fatal("no se ve fino y con solapes")
	}
	l := NuevasLineas()
	LineasRelleno(ps, l)
	cov := RasterizarModo(l, lim, modoDensidad)
	if m := mediaCob(cov, 20, 20, 80, 80); math.Abs(m-0.713) > 0.02 {
		t.Errorf("densidad %.3f, se esperaba 0.713", m)
	}
	medirSolape(ps, lim).aplicar(cov)
	if m := mediaCob(cov, 20, 20, 80, 80); m < 0.99 {
		t.Errorf("cobertura %.3f, se esperaba 1", m)
	}
}

// Contornos en sentidos contrarios en un mismo píxel: si no se tocan, sus áreas se suman aunque se solapen sus
// cajas; un agujero resta; dos iguales en sentidos contrarios no pintan nada.
func TestOrientarContornos(t *testing.T) {
	vuelta := func(p []float64) []float64 {
		var q []float64
		for k := len(p) - 2; k >= 0; k -= 2 {
			q = append(q, p[k], p[k+1])
		}
		return q
	}
	// Dos escuadras encajadas (cajas solapadas, sin tocarse), de área 0,28 cada una.
	a := []float64{5, 5, 5.8, 5, 5.8, 5.2, 5.2, 5.2, 5.2, 5.8, 5, 5.8}
	b := []float64{5.3, 5.9, 5.3, 5.7, 5.7, 5.7, 5.7, 5.3, 5.9, 5.3, 5.9, 5.9}
	fuera := []float64{4.5, 4.5, 6.5, 4.5, 6.5, 6.5, 4.5, 6.5}
	area := func(ps ...[]float64) float64 {
		var q []Polilinea
		for _, p := range ps {
			q = append(q, Polilinea{P: p, Cerrada: true})
		}
		l := NuevasLineas()
		LineasRelleno(q, l)
		c := Rasterizar(l, IRect{0, 0, 10, 10}, false)
		s := 0.0
		if c != nil {
			for _, v := range c.A {
				s += float64(v)
			}
		}
		return s
	}
	abs := func(p []float64) float64 { return math.Abs(areaDoble(p)) / 2 }
	sa, sb := abs(a), abs(b)
	casos := []struct {
		nombre string
		ps     [][]float64
		quiero float64
	}{
		{"mismo sentido", [][]float64{a, b}, sa + sb},
		{"sentidos contrarios", [][]float64{a, vuelta(b)}, sa + sb},
		{"al revés", [][]float64{vuelta(a), b}, sa + sb},
		{"agujero", [][]float64{fuera, vuelta(a)}, 4 - sa},
		{"iguales y contrarios", [][]float64{a, vuelta(a)}, 0},
	}
	if areaDoble(a)*areaDoble(b) < 0 {
		b = vuelta(b)
		casos[0].ps[1], casos[1].ps[1], casos[2].ps[1] = b, vuelta(b), b
	}
	if areaDoble(a) < 0 {
		t.Fatal("a debería girar en sentido positivo")
	}
	for _, c := range casos {
		if s := area(c.ps...); math.Abs(s-c.quiero) > 0.01 {
			t.Errorf("%s: área %.3f, se esperaba %.3f", c.nombre, s, c.quiero)
		}
	}
}
