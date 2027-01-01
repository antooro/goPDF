package render

import (
	"math"
	"math/rand"
	"testing"
)

// Con una pluma muy grande, lo que se ve en unas filas es lo mismo se pida la página entera o solo esas filas.
func TestPlumaGrandePorFilas(t *testing.T) {
	const w, h = 120, 160
	r := rand.New(rand.NewSource(5))
	for vuelta := range 150 {
		tr := &Trazado{}
		tr.Mover(r.Float64()*400-150, r.Float64()*400-150)
		for range 1 + r.Intn(4) {
			if r.Intn(2) == 0 {
				tr.Linea(r.Float64()*400-150, r.Float64()*400-150)
			} else {
				tr.Curva(r.Float64()*400-150, r.Float64()*400-150, r.Float64()*400-150, r.Float64()*400-150, r.Float64()*400-150, r.Float64()*400-150)
			}
		}
		e := Estilo{Ancho: 140 + 200*r.Float64(), Cap: r.Intn(3), Join: r.Intn(3), Inglete: 10}
		if vuelta%2 == 0 {
			e.Guiones = []float64{20 + 60*r.Float64(), 10 + 40*r.Float64()}
		}
		m := Matriz{1, 0.3 * r.Float64(), 0.2, 1 - 2*float64(r.Intn(2)), 0, 60}
		pinta := func(y0, y1 int) *Cobertura {
			lim := IRect{0, y0, w, y1}
			l := NuevasLineas()
			Trazar(tr, m, e, l, lim)
			return RasterizarModo(l, lim, modoNoNulo)
		}
		valor := func(c *Cobertura, x, y int) float64 {
			if c == nil || x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
				return 0
			}
			return float64(c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0])
		}
		todo := pinta(0, h)
		for y := 0; y < h; y += 40 {
			c := pinta(y, y+40)
			for j := y; j < y+40; j++ {
				for x := range w {
					if a, b := valor(todo, x, j), valor(c, x, j); math.Abs(a-b) > 2e-3 {
						t.Fatalf("vuelta %d, píxel %d, %d: %v y %v", vuelta, x, j, a, b)
					}
				}
			}
		}
	}
}

// Miles de rayas con una pluma enorme: cada banda solo guarda los trozos de contorno que pasan por ella.
func TestPlumaGrandePocosTrozos(t *testing.T) {
	tr := &Trazado{}
	tr.Mover(5, 1)
	tr.Linea(5, 100000)
	l := NuevasLineas()
	Trazar(tr, Identidad, Estilo{Ancho: 900, Cap: 1, Inglete: 10, Guiones: []float64{3}}, l, IRect{0, 100, 200, 120})
	n := len(l.S)
	for _, s := range l.Trozos {
		n += len(s)
	}
	if n /= 4; n == 0 || n > 50 {
		t.Fatal("trozos:", n)
	}
}

// Lo que el contorno hace por encima de las filas que se ven se resume, pero sigue dando las mismas vueltas a lo de debajo.
func TestPlumaGrandeVueltas(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	for vuelta := range 200 {
		tr := &Trazado{}
		tr.Mover(r.Float64()*600-250, r.Float64()*600-250)
		for range 1 + r.Intn(4) {
			tr.Linea(r.Float64()*600-250, r.Float64()*600-250)
		}
		if r.Intn(3) == 0 {
			tr.Cerrar()
		}
		e := Estilo{Ancho: 140 + 100*r.Float64(), Cap: r.Intn(3), Join: r.Intn(3), Inglete: 10}
		if vuelta%2 == 0 {
			e.Guiones = []float64{40, 30}
		}
		vueltas := func(lim IRect, x, y float64) (n int) {
			l := NuevasLineas()
			Trazar(tr, Identidad, e, l, lim)
			for i := 0; i+3 < len(l.S); i += 4 {
				x0, y0, x1, y1 := l.S[i], l.S[i+1], l.S[i+2], l.S[i+3]
				if (x0 <= x) != (x1 <= x) && y0+(x-x0)/(x1-x0)*(y1-y0) < y {
					if x0 < x1 {
						n++
					} else {
						n--
					}
				}
			}
			return n
		}
		for range 20 {
			x, y := r.Float64()*100+0.123, 50+10*r.Float64()
			if a, b := vueltas(IRect{0, -5000, 100, 5000}, x, y), vueltas(IRect{0, 50, 100, 60}, x, y); a != b {
				t.Fatalf("vuelta %d, en %g, %g: %d y %d", vuelta, x, y, a, b)
			}
		}
	}
}
