package render

import (
	"math"
	"math/rand"
	"testing"
)

// TestComponerLetras: componer de cuatro en cuatro da los mismos bits que de uno en uno.
func TestComponerLetras(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for vez := range 3000 {
		n := r.Intn(40)
		cv, d := make([]float32, n), make([]float32, 4*n)
		tipo := r.Intn(4)
		for i := range cv {
			switch k := r.Intn(4); {
			case tipo == 0 || k == 0:
			case tipo == 1 || k == 1:
				cv[i] = 1
			default:
				cv[i] = r.Float32()*1.02 - 0.01
			}
		}
		for i := range d {
			d[i] = r.Float32()
		}
		s, alfa := Solida{R: r.Float32(), G: r.Float32(), B: r.Float32()}, float32(1)
		if r.Intn(2) == 0 {
			alfa = r.Float32()
		}
		e := append([]float32(nil), d...)
		componerSolidaCob(d, cv, s, alfa)
		for i := range cv { // de uno en uno no pasa por componerVarios
			componerSolidaCob(e[4*i:4*i+4], cv[i:i+1], s, alfa)
		}
		for i := range d {
			if d[i] != e[i] {
				t.Fatalf("vez %d, píxel %d de %d (cobertura %v, alfa %v): %v, no %v", vez, i/4, n, cv[i/4], alfa, d[i], e[i])
			}
		}
	}
}

// TestIntegrarLetras: la suma de cuatro en cuatro da la misma cobertura que sumando en doble precisión.
func TestIntegrarLetras(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for vez := range 3000 {
		w, modo := 1+r.Intn(60), modoNoNulo
		if vez%2 == 1 {
			modo = modoParImpar
		}
		acc, o := make([]float32, w+2), make([]float32, w)
		for i := range acc {
			switch r.Intn(5) {
			case 0:
				acc[i] = r.Float32()*2 - 1
			case 1:
				acc[i] = float32(r.Intn(3) - 1)
			}
		}
		integrar(acc, nil, o, w, 1, 0, 1, int(modo))
		s := 0.0
		for i := range o {
			s += float64(acc[i])
			q := min(math.Abs(s), 1)
			if modo == modoParImpar {
				if q = math.Mod(math.Abs(s), 2); q > 1 {
					q = 2 - q
				}
			}
			if math.Abs(q-float64(o[i])) > 1e-5 {
				t.Fatalf("vez %d, casilla %d de %d: %v, no %v", vez, i, w, o[i], q)
			}
		}
	}
}

// TestMasLlena: saltando de ocho en ocho sale el mismo tramo que mirando uno a uno.
func TestMasLlena(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for range 3000 {
		a := make([]float32, r.Intn(80))
		for i := 0; i < len(a); {
			v := []float32{0, 1, 0.5}[r.Intn(3)]
			for n := r.Intn(30); n >= 0 && i < len(a); n-- {
				a[i] = v
				i++
			}
		}
		var q [2]int32
		ini := 0
		for x := 0; x <= len(a); x++ {
			if x < len(a) && a[x] >= 1 {
				continue
			}
			if int32(x-ini) > q[1]-q[0] {
				q = [2]int32{int32(ini), int32(x)}
			}
			ini = x + 1
		}
		if g := masLlena(a); g != q {
			t.Fatalf("%v: %v, no %v", a, g, q)
		}
	}
}
