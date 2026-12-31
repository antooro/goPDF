package render

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func adorno(n int) *Lineas {
	l := &Lineas{}
	px, py := 0.0, 0.0
	for i := 0; i <= n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		r := 20 + 6*math.Sin(5*a)
		x, y := 100+r*math.Cos(a), 100+r*math.Sin(a)
		if i > 0 {
			l.S = append(l.S, px, py, x, y)
		}
		px, py = x, y
	}
	l.MinX, l.MinY, l.MaxX, l.MaxY = 74, 74, 126, 126
	return l
}

func BenchmarkPisado(b *testing.B) {
	for _, n := range []int{8, 40, 200, 1000} {
		l := adorno(n)
		it := new(cuentaPisados)
		b.Run(string(rune('a'+n%26)), func(b *testing.B) {
			for range b.N {
				if it.rellenoPisado(l.S, IRect{0, 0, 500, 500}) {
					b.Fatal("no se pisa")
				}
			}
		})
	}
}

func TestCortarBusca(t *testing.T) {
	g := rand.New(rand.NewPCG(3, 9))
	for v := range 3000 {
		l := &Lineas{MinX: 1e9, MinY: 1e9, MaxX: -1e9, MaxY: -1e9}
		for range 1 + g.IntN(3) {
			n := 3 + g.IntN(30)
			ps := make([]float64, 2*n)
			for i := range ps {
				if ps[i] = 40 * g.Float64(); v%3 == 0 {
					ps[i] = math.Round(ps[i])
				}
			}
			for i := range n {
				j := (i + 1) % n
				l.S = append(l.S, ps[2*i], ps[2*i+1], ps[2*j], ps[2*j+1])
				l.MinX, l.MaxX = min(l.MinX, ps[2*i]), max(l.MaxX, ps[2*i])
				l.MinY, l.MaxY = min(l.MinY, ps[2*i+1]), max(l.MaxY, ps[2*i+1])
			}
		}
		r := l.Caja().Pixeles()
		if r.Vacio() {
			continue
		}
		var a, b [lineasBuscar][]corteLinea
		cortarLineas([]Polilinea{{P: l.S, Sueltas: true}}, r, 0, lineasBuscar, lineasBuscar/float64(r.H()), escalaCortes(r.W()), a[:])
		cortarBusca(l.S, r, escalaCortes(r.W()), &b)
		for k := range a {
			slices.Sort(a[k])
			slices.Sort(b[k])
			if n := len(b[k]); n&1 != 0 {
				t.Fatalf("%d, línea %d: %d cortes", v, k, n)
			}
			if v%3 != 0 && !slices.Equal(a[k], b[k]) {
				t.Fatalf("%d, línea %d:\n%v\n%v", v, k, a[k], b[k])
			}
		}
	}
}
