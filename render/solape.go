package render

import (
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// mapaSolape dice, por teselas, dónde se pisan las piezas de un relleno no nulo de geometría fina. El modelo de
// densidad (1 - e^-área, ver modoDensidad) solo vale donde hay muchas piezas menores que un píxel unas encima
// de otras; donde no se pisan, la suma de áreas ya es la cobertura exacta, y un mismo relleno puede tener de las
// dos cosas.
type mapaSolape struct {
	r      IRect
	w, h   int    // en teselas
	exacta []bool // la tesela no tiene solapes: vale la suma de áreas
	dudosa []bool // en lo que se miró de la tesela no hay casi nada
}

const (
	ladoSolape   = 16 // píxeles por tesela
	lineasSolape = 1  // líneas horizontales que se miran de cada una (con más mejora poco y cuesta mucho)
	// minSolape: píxeles cubiertos por línea, de los ladoSolape, para fiarse de lo medido.
	minSolape = 2.0
	// maxSinSolape: parte cubierta entre suma de lo que cubre cada pieza a partir de la que no hay solape.
	maxSinSolape = 0.97
)

type corteSolape struct {
	x float32
	d int32
}

// medirSolape mide el solape de ps en las teselas de lim, como solapeFino pero en cada una.
func medirSolape(ps []Polilinea, lim IRect) *mapaSolape {
	m := &mapaSolape{r: lim, w: (lim.W() + ladoSolape - 1) / ladoSolape, h: (lim.H() + ladoSolape - 1) / ladoSolape}
	m.exacta, m.dudosa = make([]bool, m.w*m.h), make([]bool, m.w*m.h)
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
	m.completar()
	return m
}

// completar decide las teselas de las que se sabe poco (el borde de una figura que apenas asoma donde se miró):
// como la mayoría de las de al lado de las que sí se sabe; si no hay o empatan, exactas.
func (m *mapaSolape) completar() {
	for f := 0; f < m.h; f++ {
		for c := 0; c < m.w; c++ {
			if !m.dudosa[f*m.w+c] {
				continue
			}
			votos := 0
			for g := max(f-1, 0); g <= min(f+1, m.h-1); g++ {
				for d := max(c-1, 0); d <= min(c+1, m.w-1); d++ {
					switch k := g*m.w + d; {
					case m.dudosa[k]:
					case m.exacta[k]:
						votos++
					default:
						votos--
					}
				}
			}
			m.exacta[f*m.w+c] = votos >= 0
		}
	}
}

func (m *mapaSolape) fila(ps []Polilinea, f int, cortes [][]corteSolape, base []int32) {
	union, suma := make([]float64, m.w), make([]float64, m.w)
	alto := min(ladoSolape, m.r.H()-f*ladoSolape)
	for k := 0; k < lineasSolape; k++ {
		// Apartada de valores redondos, para no caer justo en vértices.
		y := float64(m.r.Y0+f*ladoSolape) + float64(alto)*(float64(k)+0.5)/lineasSolape + 0.0123
		m.linea(ps, y, cortes, base, union, suma)
	}
	for c := range union {
		m.dudosa[f*m.w+c] = suma[c] < minSolape*lineasSolape
		m.exacta[f*m.w+c] = suma[c] > 0 && union[c] >= maxSinSolape*suma[c]
	}
}

// linea añade a cada tesela lo que cubren en la línea horizontal y las piezas juntas (union) y por separado (suma).
func (m *mapaSolape) linea(ps []Polilinea, y float64, cortes [][]corteSolape, base []int32, union, suma []float64) {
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
						cortes[c] = append(cortes[c], corteSolape{float32(u), d})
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
		slices.SortFunc(k, func(a, b corteSolape) int {
			switch {
			case a.x < b.x:
				return -1
			case a.x > b.x:
				return 1
			}
			return 0
		})
		ant := float32(0)
		tramo := func(x float32) {
			if v != 0 {
				l := float64(x - ant)
				union[c] += l
				suma[c] += math.Abs(float64(v)) * l
			}
			ant = x
		}
		for _, e := range k {
			tramo(e.x)
			v += e.d
		}
		tramo(ladoSolape)
	}
}

// aplicar cambia, en las teselas sin solapes, la cobertura calculada como densidad por la suma de áreas (con 1
// como máximo), que se recupera de ella.
func (m *mapaSolape) aplicar(cov *Cobertura) {
	r := cov.R.Interseca(m.r)
	paralelo(r.Y0, r.Y1, r.W()*r.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := cov.A[(y-cov.R.Y0)*cov.R.W():]
			ex := m.exacta[(y-m.r.Y0)/ladoSolape*m.w:]
			for x := r.X0; x < r.X1; {
				c := (x - m.r.X0) / ladoSolape
				fin := min(m.r.X0+(c+1)*ladoSolape, r.X1)
				if ex[c] {
					for ; x < fin; x++ {
						if a := &fila[x-cov.R.X0]; *a >= 1-1/math.E {
							*a = 1
						} else if *a > 0 {
							*a = float32(-math.Log1p(-float64(*a)))
						}
					}
				}
				x = fin
			}
		}
	})
}
