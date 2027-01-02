package render

import (
	"math"
	"sync/atomic"
)

// Los intervalos de un recorte (ver clipspans.go) son exactos a lo ancho, pero a lo alto solo hay SUB por píxel. Mientras el
// recorte es una figura sola no hacen falta: lo que cubre de cada píxel es su área, como en un relleno.

// maxPtosFigura: coordenadas de un trazado que se guardan para esto.
const maxPtosFigura = 1 << 14

type figuraRecorte struct {
	ps       []Polilinea
	parImpar bool
	marco    *marcoHecho               // en vez de lo demás
	hecha    atomic.Pointer[Cobertura] // ver devolver
}

// ponerFigura apunta que rc es el trazado ps dentro de los píxeles r.
func (rc *Recorte) ponerFigura(ps []Polilinea, parImpar bool, r IRect) {
	n := 0
	for _, p := range ps {
		n += len(p.P)
	}
	if n > maxPtosFigura {
		return
	}
	buf := make([]float64, 0, n)
	f := &figuraRecorte{ps: make([]Polilinea, len(ps)), parImpar: parImpar}
	c := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for i, p := range ps {
		ini := len(buf)
		buf = append(buf, p.P...)
		f.ps[i] = p
		f.ps[i].P = buf[ini:len(buf):len(buf)]
		for k := 0; k+1 < len(p.P); k += 2 {
			c = Rect{min(c.X0, p.P[k]), min(c.Y0, p.P[k+1]), max(c.X1, p.P[k]), max(c.Y1, p.P[k+1])}
		}
	}
	if !(c.X0 <= c.X1 && c.Y0 <= c.Y1) {
		return
	}
	rc.figura, rc.R = f, c.Pixeles().Interseca(r)
}

// cobertura de la figura, en todo r.
func (f *figuraRecorte) cobertura(r IRect) *Cobertura {
	if c := f.hecha.Swap(nil); c != nil && c.R == r {
		return c
	}
	return f.hacer(r)
}

// devolver deja c, que es de cobertura y ya no se usa, para el siguiente que la pida: se suele pedir dos veces seguidas, para
// lo aplazado y para el recorte. Solo se la lleva uno, que puede soltarla o cambiarla.
func (f *figuraRecorte) devolver(c *Cobertura) {
	f.hecha.Store(c)
}

func (f *figuraRecorte) hacer(r IRect) *Cobertura {
	var c *Cobertura
	if f.marco != nil {
		c = f.marco.cobertura()
	} else {
		l := NuevasLineas()
		LineasRelleno(f.ps, l)
		c = new(cuentaPisados).rasterizarRecorte(f.ps, l, r, f.parImpar)
	}
	if c == nil {
		return &Cobertura{}
	}
	if c.R == r {
		return &Cobertura{R: r, A: c.A}
	}
	t := &Cobertura{R: r, A: make([]float32, r.W()*r.H())}
	s := c.R.Interseca(r)
	for y := s.Y0; y < s.Y1; y++ {
		copy(t.A[(y-r.Y0)*r.W()+s.X0-r.X0:], c.A[(y-c.R.Y0)*c.R.W()+s.X0-c.R.X0:][:s.W()])
	}
	return t
}

// exacta es lo que cubre un rectángulo: lo que cubre a lo ancho por lo que cubre a lo alto.
func (m *marcoHecho) exacta() *Cobertura {
	r := m.caja
	if r.Vacio() {
		return nil
	}
	eje := func(a, b float64, n0, n int) []float32 {
		v := make([]float32, n)
		for i := range v {
			p := float64(n0 + i)
			v[i] = float32(max(0, min(b, p+1)-max(a, p)))
		}
		return v
	}
	ancho, alto := eje(m.q.X0, m.q.X1, r.X0, r.W()), eje(m.q.Y0, m.q.Y1, r.Y0, r.H())
	w := r.W()
	c := &Cobertura{R: r, A: pedirCov(w * r.H()), llenas: make([][2]int32, r.H())}
	entera := masLlena(ancho)
	for y, v := range alto {
		fila := c.A[y*w:][:w]
		if y > 0 && v == alto[y-1] {
			copy(fila, c.A[(y-1)*w:][:w])
		} else {
			for x, u := range ancho {
				fila[x] = u * v
			}
		}
		if v == 1 {
			c.llenas[y] = entera
		}
	}
	return c
}
