package render

import (
	"math"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
)

// En un relleno de piezas finísimas puede haber también piezas grandes, y a esas no les va la estimación de las finas
// (ver corregirSolapes), que además se orientan todas igual: el agujero de un anillo dejaría de restar. Se apartan, se
// dibujan exactas y se juntan con lo demás. Pueden ir enganchadas a las finas en un mismo subtrayecto, por un puente
// de ida y vuelta, así que no basta con mirar los subtrayectos enteros.

const (
	maxGrosorFino  = 0.25 // píxeles; ver geometriaFina
	maxGrosorMedio = 1    // ver medirFinura
	minGrosorGr    = 0.75 // de una pieza que se aparta: 2·área / perímetro
	maxParteGr     = 0.1  // del perímetro total: si hay más, no son unas pocas entre las finas
)

// medidaPieza: área con signo y perímetro.
type medidaPieza struct{ area, perim float64 }

func (m medidaPieza) gruesa() bool { return 2*math.Abs(m.area) >= minGrosorGr*m.perim }

// separarGruesas saca de ps las piezas gruesas. Un lazo de un subtrayecto (lo que hay entre dos pasos por el mismo punto)
// se puede cortar y poner aparte sin cambiar el número de vueltas en ningún sitio. Devuelve ps sin nada que hacer si
// no hay ninguna o son demasiadas.
func separarGruesas(ps []Polilinea) (finas, gruesas []Polilinea) {
	type parte struct {
		resto   []float64 // nil: no se le ha cortado nada
		lazos   []Polilinea
		entera  bool
		tot, gr float64
	}
	partes := make([]parte, len(ps))
	var sig atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), len(ps)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var c cortadorLazos
			for {
				// De muchas en muchas: suelen ser cientos de miles de tres puntos.
				b := int(sig.Add(256))
				a := b - 256
				if a >= len(ps) {
					return
				}
				for i := a; i < min(b, len(ps)); i++ {
					q, r := ps[i].P, &partes[i]
					if len(q) < 6 || ps[i].Sueltas {
						continue
					}
					m := medirPieza(q)
					r.tot = m.perim
					if len(q) > 12 {
						r.resto, r.lazos, r.gr = c.cortar(q)
					} else if m.gruesa() {
						r.entera, r.gr = true, m.perim
					}
				}
			}
		}()
	}
	wg.Wait()
	tot, gr := 0.0, 0.0
	for i := range partes {
		tot += partes[i].tot
		gr += partes[i].gr
	}
	if gr == 0 || gr > maxParteGr*tot {
		return ps, nil
	}
	finas = make([]Polilinea, 0, len(ps))
	for i, r := range partes {
		switch {
		case r.entera:
			gruesas = append(gruesas, ps[i])
		case r.lazos != nil:
			finas = append(finas, Polilinea{P: r.resto, Cerrada: ps[i].Cerrada})
			gruesas = append(gruesas, r.lazos...)
		default:
			finas = append(finas, ps[i])
		}
	}
	// Todas juntas, en el sentido en que se ponen las finas (ver orientarPiezas), por si se suman con ellas.
	neta := 0.0
	areas := make([]float64, len(gruesas))
	for _, p := range gruesas {
		neta += medirPieza(p.P).area
	}
	if neta < 0 {
		for i := range areas {
			areas[i] = -1
		}
		orientarPiezas(gruesas, areas)
	}
	return finas, gruesas
}

func medirPieza(q []float64) (m medidaPieza) {
	x0, y0 := q[len(q)-2], q[len(q)-1]
	for k := 0; k+1 < len(q); k += 2 {
		x, y := q[k], q[k+1]
		m.area += x0*y - x*y0
		m.perim += math.Hypot(x-x0, y-y0)
		x0, y0 = x, y
	}
	m.area /= 2
	return m
}

// cortadorLazos es la memoria de trabajo de cortar.
type cortadorLazos struct {
	tabla []int32 // índice + 1 en pila
	pila  []puntoLazo
}

type puntoLazo struct {
	x, y float64
	h    uint64
	m    medidaPieza // de lo recorrido hasta aquí, sin lo cortado
	ant  int32       // lo que había en la tabla: el paso anterior por el mismo punto, o 0
}

// cortar recorre el contorno q y, cada vez que vuelve a un punto por el que ya ha pasado, mira lo que ha rodeado desde
// entonces: si es una pieza gruesa, la aparta. Lo demás se queda en su sitio.
func (c *cortadorLazos) cortar(q []float64) (resto []float64, lazos []Polilinea, perim float64) {
	n := len(q) / 2
	tam := 1 << bits.Len(uint(2*n))
	if len(c.tabla) < tam {
		c.tabla = make([]int32, tam)
	}
	t := c.tabla[:tam]
	clear(t)
	c.pila = c.pila[:0]
	var m medidaPieza
	for k := 0; k <= n; k++ { // el último, otra vez el primero
		x, y := q[2*(k%n)], q[2*(k%n)+1]
		if len(c.pila) > 0 {
			a := &c.pila[len(c.pila)-1]
			m.area += (a.x*y - x*a.y) / 2
			m.perim += math.Hypot(x-a.x, y-a.y)
		}
		h := huellaPunto(x, y)
		z := int(h) & (tam - 1)
		for t[z] != 0 {
			if a := &c.pila[t[z]-1]; a.h == h && a.x == x && a.y == y {
				break
			}
			z = (z + 1) & (tam - 1)
		}
		if t[z] == 0 {
			c.pila = append(c.pila, puntoLazo{x, y, h, m, 0})
			t[z] = int32(len(c.pila))
			continue
		}
		i := int(t[z]) - 1
		a := c.pila[i]
		if l := (medidaPieza{m.area - a.m.area, m.perim - a.m.perim}); l.gruesa() && l.area != 0 {
			p := make([]float64, 0, 2*(len(c.pila)-i))
			for _, b := range c.pila[i:] {
				p = append(p, b.x, b.y)
			}
			lazos = append(lazos, Polilinea{P: p, Cerrada: true})
			perim += l.perim
			// Fuera de la pila, y sus puntos de la tabla: al revés de como entraron, así que no rompen ninguna cadena.
			for j := len(c.pila) - 1; j > i; j-- {
				z := int(c.pila[j].h) & (tam - 1)
				for t[z] != int32(j+1) {
					z = (z + 1) & (tam - 1)
				}
				t[z] = c.pila[j].ant
			}
			c.pila = c.pila[:i+1]
			m = a.m
			continue
		}
		if k < n { // un lazo que se queda: el punto se repite, y desde ahora manda el último paso
			c.pila = append(c.pila, puntoLazo{x, y, h, m, t[z]})
			t[z] = int32(len(c.pila))
		}
	}
	if lazos == nil {
		return nil, nil, 0
	}
	resto = make([]float64, 0, 2*len(c.pila))
	for _, b := range c.pila {
		resto = append(resto, b.x, b.y)
	}
	return resto, lazos, perim
}

// unirAlAzar junta dos coberturas que no guardan relación: 1-(1-a)(1-b). Puede devolver una de las dos; la otra se suelta.
func unirAlAzar(a, b *Cobertura) *Cobertura {
	if a == nil || b == nil {
		if a == nil {
			return b
		}
		return a
	}
	r := IRect{min(a.R.X0, b.R.X0), min(a.R.Y0, b.R.Y0), max(a.R.X1, b.R.X1), max(a.R.Y1, b.R.Y1)}
	w := r.W()
	s := &Cobertura{R: r, A: make([]float32, w*r.H())}
	paralelo(r.Y0, r.Y1, w*r.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			f := s.A[(y-r.Y0)*w:][:w]
			if y >= a.R.Y0 && y < a.R.Y1 {
				copy(f[a.R.X0-r.X0:], a.A[(y-a.R.Y0)*a.R.W():][:a.R.W()])
			}
			if y >= b.R.Y0 && y < b.R.Y1 {
				f = f[b.R.X0-r.X0:]
				for x, v := range b.A[(y-b.R.Y0)*b.R.W():][:b.R.W()] {
					if v > 0 {
						f[x] = 1 - (1-min(f[x], 1))*(1-min(v, 1))
					}
				}
			}
		}
	})
	a.Soltar()
	b.Soltar()
	return s
}
