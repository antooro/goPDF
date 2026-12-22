package render

import (
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// mapaSolape dice, por teselas, cómo se pisan las piezas de un relleno no nulo de geometría fina. El modelo de
// densidad (1 - e^-área, ver modoDensidad) vale donde caen al azar unas encima de otras; donde no se pisan, o se
// montan un poco y no dejan huecos, la cobertura es la suma de áreas (con 1 como máximo). Un mismo relleno puede
// tener de las dos cosas y de lo que hay en medio: el orden es la parte del camino de la primera a la segunda.
type mapaSolape struct {
	r    IRect
	w, h int // en teselas
	// Lo que falta en la línea de cada tesela desde lo que daría la densidad hasta lo cubierto de verdad (gana) y
	// hasta la suma de áreas (hueco): el orden es gana/hueco. Van por separado para que al interpolar entre teselas
	// pese más la que más distingue los dos modelos.
	gana, hueco []float32
}

const (
	ladoSolape = 16 // píxeles por tesela; se mira una línea horizontal de cada una (con más mejora poco y cuesta mucho)
	// maxSinSolape: parte cubierta entre suma de lo que cubre cada pieza a partir de la que no hay solape.
	maxSinSolape = 0.97
	// ordenMin, ordenMax: por debajo del primero lo medido no se distingue bastante del azar y vale la densidad; por
	// encima del segundo, la suma de áreas.
	ordenMin, ordenMax = 0.7, 0.95
)

// corteSolape es un corte de la línea con un borde: su x (float32, nunca negativa) en los bits altos, para que ordenar los
// cortes sea ordenar enteros, y en el bajo si el borde suma una vuelta.
type corteSolape uint64

func nuevoCorte(x float32, d int32) corteSolape {
	return corteSolape(math.Float32bits(x+0))<<32 | corteSolape(d+1)>>1
}

// medirSolape mide el solape de ps en las teselas de lim, como solapeFino pero en cada una.
func medirSolape(ps []Polilinea, lim IRect) *mapaSolape {
	m := &mapaSolape{r: lim, w: (lim.W() + ladoSolape - 1) / ladoSolape, h: (lim.H() + ladoSolape - 1) / ladoSolape}
	m.gana, m.hueco = make([]float32, m.w*m.h), make([]float32, m.w*m.h)
	var sig atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), m.h) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cortes := make([][]corteSolape, m.w)
			base := make([]int32, m.w+1) // vueltas que entran antes de la ventana de la tesela
			for {
				f := int(sig.Add(1)) - 1
				if f >= m.h {
					return
				}
				m.fila(ps, f, cortes, base)
			}
		}()
	}
	wg.Wait()
	return m
}

// fila mide las teselas de la fila f en la línea horizontal de su mitad: lo que cubren en ella las piezas juntas y,
// píxel a píxel, lo que darían la densidad y la suma de áreas.
func (m *mapaSolape) fila(ps []Polilinea, f int, cortes [][]corteSolape, base []int32) {
	alto := min(ladoSolape, m.r.H()-f*ladoSolape)
	// Apartada de valores redondos, para no caer justo en vértices.
	y := float64(m.r.Y0+f*ladoSolape) + float64(alto)*0.5 + 0.0123
	x0 := float64(m.r.X0)
	for c := range cortes {
		cortes[c] = cortes[c][:0]
	}
	clear(base)
	for _, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		ax, ay := p.P[2*n-2], p.P[2*n-1]
		for i := 0; i < n; i++ {
			bx, by := p.P[2*i], p.P[2*i+1]
			if (ay <= y) != (by <= y) {
				d := int32(1)
				if by < ay {
					d = -1
				}
				x := ax + (bx-ax)*(y-ay)/(by-ay) - x0
				c := 0
				if x > 0 {
					c = min(int(min(x, 1e9))/ladoSolape, m.w)
				}
				if c < m.w {
					if u := x - float64(c*ladoSolape); u < 0 {
						base[c] += d
					} else {
						cortes[c] = append(cortes[c], nuevoCorte(float32(u), d))
					}
				}
			}
			ax, ay = bx, by
		}
	}
	v := int32(0)
	for c := range cortes {
		v += base[c]
		k := cortes[c]
		slices.Sort(k)
		ant, union := float32(0), float32(0)
		var px [ladoSolape]float32 // suma de áreas en cada píxel de la línea
		tramo := func(x float32) {
			if v != 0 {
				union += x - ant
				n := float32(max(v, -v))
				for i := int(ant); i < ladoSolape && ant < x; i++ {
					fin := min(x, float32(i+1))
					px[i] += n * (fin - ant)
					ant = fin
				}
			}
			ant = x
		}
		for _, e := range k {
			tramo(math.Float32frombits(uint32(e >> 32)))
			v += int32(e&1)*2 - 1
		}
		tramo(ladoSolape)
		azar, suma := float32(0), float32(0)
		for _, s := range px {
			if s > 0 {
				azar += float32(1 - math.Exp(-float64(s)))
				suma += min(s, 1)
			}
		}
		m.gana[f*m.w+c], m.hueco[f*m.w+c] = union-azar, suma-azar
	}
}

// aplicar lleva la cobertura calculada como densidad hacia la suma de áreas (con 1 como máximo), que se recupera de
// ella, según el orden de cada sitio, interpolado entre los centros de las teselas.
func (m *mapaSolape) aplicar(cov *Cobertura) {
	r := cov.R.Interseca(m.r)
	// vecinas da las dos teselas entre las que cae el píxel k y el peso de la segunda.
	vecinas := func(k, n int) (int, int, float32) {
		t := (float32(k)+0.5)/ladoSolape - 0.5
		a := int(math.Floor(float64(t)))
		return max(a, 0), min(a+1, n-1), t - float32(a)
	}
	paralelo(r.Y0, r.Y1, r.W()*r.H(), func(ya, yb int) {
		gana, hueco := make([]float32, m.w), make([]float32, m.w)
		for y := ya; y < yb; y++ {
			fila := cov.A[(y-cov.R.Y0)*cov.R.W():]
			fa, fb, q := vecinas(y-m.r.Y0, m.h)
			for c := range gana {
				gana[c] = m.gana[fa*m.w+c]*(1-q) + m.gana[fb*m.w+c]*q
				hueco[c] = m.hueco[fa*m.w+c]*(1-q) + m.hueco[fb*m.w+c]*q
			}
			for x := r.X0; x < r.X1; x++ {
				a := &fila[x-cov.R.X0]
				if *a <= 0 || *a >= 1 {
					continue
				}
				ca, cb, q := vecinas(x-m.r.X0, m.w)
				g, h := gana[ca]*(1-q)+gana[cb]*q, hueco[ca]*(1-q)+hueco[cb]*q
				orden := float32(1) // sin nada que mirar cerca, la suma de áreas
				if h > 1e-6 {
					orden = max(0, min((g/h-ordenMin)/(ordenMax-ordenMin), 1))
				}
				if orden > 0 {
					area := float32(1)
					if *a < 1-1/math.E {
						area = float32(-math.Log1p(-float64(*a)))
					}
					*a += orden * (area - *a)
				}
			}
		}
	})
}
