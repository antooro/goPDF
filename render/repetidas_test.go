package render

import (
	"math"
	"math/rand"
	"testing"
)

func agujasAlAzar(r *rand.Rand, n int) []Polilinea {
	var ps []Polilinea
	for range n {
		x0, y0, a := r.Float64()*100, r.Float64()*100, r.Float64()*2*math.Pi
		dx, dy := math.Cos(a)*40, math.Sin(a)*40
		nx, ny := -dy/40*0.01, dx/40*0.01
		ps = append(ps, Polilinea{P: []float64{x0 - nx, y0 - ny, x0 + dx, y0 + dy, x0 + nx, y0 + ny}, Cerrada: true})
	}
	return ps
}

func coberturaDe(ps []Polilinea, modo int) []float32 {
	l := NuevasLineas()
	LineasRelleno(ps, l)
	r := IRect{0, 0, 100, 100}
	c := RasterizarModo(l, r, modo)
	out := make([]float32, r.W()*r.H())
	for y := c.R.Y0; y < c.R.Y1; y++ {
		copy(out[y*100+c.R.X0:], c.A[(y-c.R.Y0)*c.R.W():(y-c.R.Y0+1)*c.R.W()])
	}
	return out
}

func difMax(a, b []float32) float64 {
	m := 0.0
	for i := range a {
		m = max(m, math.Abs(float64(a[i]-b[i])))
	}
	return m
}

// Las piezas repetidas (con otro vértice inicial y en otro orden) y unidas por puentes de ida y vuelta quedan en las
// distintas, una vez cada una.
func TestSimplificarAristas(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	unas := agujasAlAzar(r, 3000)
	var ps []Polilinea
	for v := range 4 {
		for _, k := range r.Perm(len(unas)) {
			if v > 0 && k%2 == 0 {
				continue // la mitad no se repite
			}
			g := r.Intn(3)
			var q []float64
			for i := range 3 {
				q = append(q, unas[k].P[2*((g+i)%3)], unas[k].P[2*((g+i)%3)+1])
			}
			ps = append(ps, Polilinea{P: q, Cerrada: true})
		}
	}
	// De diez en diez en un solo subtrayecto.
	var conPuentes []Polilinea
	for i := 0; i+10 <= len(ps); i += 10 {
		var q []float64
		for _, p := range ps[i : i+10] {
			q = append(append(q, p.P...), p.P[0], p.P[1])
		}
		for k := 9; k >= 1; k-- {
			q = append(q, ps[i+k-1].P[0], ps[i+k-1].P[1])
		}
		conPuentes = append(conPuentes, Polilinea{P: q, Cerrada: true})
	}
	conPuentes = append(conPuentes, ps[len(ps)/10*10:]...)
	esperado := coberturaDe(unas, modoDensidad)
	for i, x := range [][]Polilinea{ps, conPuentes} {
		s := simplificarAristas(x)
		n := 0
		for _, p := range s {
			if !p.Sueltas {
				t.Fatalf("caso %d: no simplifica", i)
			}
			n += len(p.P) / 4
		}
		if n != 3*len(unas) {
			t.Errorf("caso %d: %d aristas, y son %d", i, n, 3*len(unas))
		}
		if d := difMax(coberturaDe(s, modoDensidad), esperado); d > 1e-3 {
			t.Errorf("caso %d: difiere en %v", i, d)
		}
		if a, b := solapeFino(s), solapeFino(unas); math.Abs(a-b) > 1e-6 {
			t.Errorf("caso %d: solape %v, y es %v", i, a, b)
		}
	}
	// Sin repeticiones, tal cual.
	if s := simplificarAristas(unas); &s[0] != &unas[0] {
		t.Error("toca un trazado sin repeticiones")
	}
}

// Dos piezas pegadas, una de ellas repetida: el lado común no permite dejarlas en una vez, y solo se quita lo que se anula.
func TestSimplificarAristasPegadas(t *testing.T) {
	var ps []Polilinea
	r := rand.New(rand.NewSource(1))
	for range 2000 {
		x, y := r.Float64()*90, r.Float64()*90
		a := Polilinea{P: []float64{x, y, x + 8, y, x + 8, y + 0.02}, Cerrada: true}
		b := Polilinea{P: []float64{x, y, x + 8, y + 0.02, x, y + 0.02}, Cerrada: true}
		ps = append(ps, a, a, a, b)
	}
	s := simplificarAristas(ps)
	if d := difMax(coberturaDe(s, modoDensidad), coberturaDe(ps, modoDensidad)); d > 1e-3 {
		t.Errorf("cambia el número de vueltas: %v", d)
	}
}
