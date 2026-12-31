package render

import (
	"math/rand"
	"testing"
	"time"
)

// Los triángulos se pintan del último al primero, cada píxel una vez: tiene que salir lo mismo que uno a uno y en su orden.
func TestMallaDelUltimoAlPrimero(t *testing.T) {
	const w, h = 90, 70
	azar := rand.New(rand.NewSource(3))
	sh := &Sombreado{Esp: esRGB{}}
	for _, lado := range []float64{4, 40, 300} {
		uno := &rasTri{l: NuevoLienzo(IRect{0, 0, w, h}), sh: sh, ncomp: 3}
		lote := &loteTri{ras: &rasTri{l: NuevoLienzo(IRect{0, 0, w, h}), sh: sh, ncomp: 3}}
		for range 300 {
			var v [3]vertice
			x, y := azar.Float64()*w, azar.Float64()*h
			for k := range v {
				v[k].x, v[k].y = x+(azar.Float64()-0.5)*lado, y+(azar.Float64()-0.5)*lado
				v[k].c = [8]float64{azar.Float64(), azar.Float64(), azar.Float64()}
			}
			uno.tri(&v[0], &v[1], &v[2])
			lote.tri(&v[0], &v[1], &v[2])
		}
		lote.pintar()
		for i, a := range uno.l.P {
			if b := lote.ras.l.P[i]; a != b {
				t.Fatalf("lado %v, píxel %d,%d: %v y no %v", lado, i/4%w, i/4/w, b, a)
			}
		}
	}
}

// Una malla de triángulos enormes que se tapan unos a otros no cuesta lo que miden todos.
func TestMallaMuyTapada(t *testing.T) {
	const lado, n = 1000, 60000
	azar := rand.New(rand.NewSource(4))
	lote := &loteTri{ras: &rasTri{l: NuevoLienzo(IRect{0, 0, lado, lado}), sh: &Sombreado{Esp: esRGB{}}, ncomp: 3}}
	t0 := time.Now()
	for range n {
		var v [3]vertice
		for k := range v {
			v[k].x, v[k].y = azar.Float64()*lado, azar.Float64()*lado
		}
		lote.tri(&v[0], &v[1], &v[2])
	}
	lote.pintar()
	if d := time.Since(t0); d > 8*time.Second {
		t.Fatalf("%d triángulos: %v", n, d)
	}
}
