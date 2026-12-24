// Package render dibuja páginas PDF en memoria.
package render

import "math"

// Matriz afín [a b c d e f]: x' = a x + c y + e, y' = b x + d y + f.
type Matriz [6]float64

var Identidad = Matriz{1, 0, 0, 1, 0, 0}

// Mul devuelve m seguida de n (primero m, luego n): el orden de PDF para "m cm" sobre la CTM n.
func (m Matriz) Mul(n Matriz) Matriz {
	return Matriz{
		m[0]*n[0] + m[1]*n[2],
		m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2],
		m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4],
		m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

func (m Matriz) Aplicar(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// Vector aplica solo la parte lineal.
func (m Matriz) Vector(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y, m[1]*x + m[3]*y
}

func (m Matriz) Det() float64 { return m[0]*m[3] - m[1]*m[2] }

func (m Matriz) Inversa() (Matriz, bool) {
	d := m.Det()
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return Matriz{}, false
	}
	return Matriz{
		m[3] / d, -m[1] / d, -m[2] / d, m[0] / d,
		(m[2]*m[5] - m[3]*m[4]) / d,
		(m[1]*m[4] - m[0]*m[5]) / d,
	}, true
}

// Escala es el factor de escala medio (raíz del determinante).
func (m Matriz) Escala() float64 { return math.Sqrt(math.Abs(m.Det())) }

// EscalaMax es la mayor elongación de la parte lineal.
func (m Matriz) EscalaMax() float64 {
	a := math.Hypot(m[0], m[1])
	b := math.Hypot(m[2], m[3])
	return max(a, b)
}

func (m Matriz) Finita() bool {
	for _, v := range m {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// Rect es un rectángulo en coordenadas reales.
type Rect struct{ X0, Y0, X1, Y1 float64 }

func (r Rect) Vacio() bool { return !(r.X1 > r.X0 && r.Y1 > r.Y0) }

func (r Rect) Interseca(s Rect) Rect {
	return Rect{max(r.X0, s.X0), max(r.Y0, s.Y0), min(r.X1, s.X1), min(r.Y1, s.Y1)}
}

func (r Rect) Une(s Rect) Rect {
	if r.Vacio() {
		return s
	}
	if s.Vacio() {
		return r
	}
	return Rect{min(r.X0, s.X0), min(r.Y0, s.Y0), max(r.X1, s.X1), max(r.Y1, s.Y1)}
}

func (r Rect) mover(x, y float64) Rect { return Rect{r.X0 + x, r.Y0 + y, r.X1 + x, r.Y1 + y} }

// Transformar devuelve la caja de r transformado por m.
func (r Rect) Transformar(m Matriz) Rect {
	xs := [4]float64{}
	ys := [4]float64{}
	xs[0], ys[0] = m.Aplicar(r.X0, r.Y0)
	xs[1], ys[1] = m.Aplicar(r.X1, r.Y0)
	xs[2], ys[2] = m.Aplicar(r.X1, r.Y1)
	xs[3], ys[3] = m.Aplicar(r.X0, r.Y1)
	out := Rect{xs[0], ys[0], xs[0], ys[0]}
	for k := 1; k < 4; k++ {
		out.X0 = min(out.X0, xs[k])
		out.X1 = max(out.X1, xs[k])
		out.Y0 = min(out.Y0, ys[k])
		out.Y1 = max(out.Y1, ys[k])
	}
	return out
}

// IRect es un rectángulo de píxeles [X0, X1) x [Y0, Y1).
type IRect struct{ X0, Y0, X1, Y1 int }

func (r IRect) Vacio() bool { return r.X1 <= r.X0 || r.Y1 <= r.Y0 }
func (r IRect) W() int      { return r.X1 - r.X0 }
func (r IRect) H() int      { return r.Y1 - r.Y0 }

func (r IRect) Interseca(s IRect) IRect {
	o := IRect{max(r.X0, s.X0), max(r.Y0, s.Y0), min(r.X1, s.X1), min(r.Y1, s.Y1)}
	if o.Vacio() {
		return IRect{}
	}
	return o
}

func (r IRect) Une(s IRect) IRect {
	if r.Vacio() {
		return s
	}
	if s.Vacio() {
		return r
	}
	return IRect{min(r.X0, s.X0), min(r.Y0, s.Y0), max(r.X1, s.X1), max(r.Y1, s.Y1)}
}

// Pixeles devuelve los píxeles que toca r.
func (r Rect) Pixeles() IRect {
	if r.Vacio() || math.IsNaN(r.X0) || math.IsNaN(r.Y0) || math.IsNaN(r.X1) || math.IsNaN(r.Y1) {
		return IRect{}
	}
	const lim = 1 << 30
	f := func(v float64) int {
		if v < -lim {
			return -lim
		}
		if v > lim {
			return lim
		}
		return int(math.Floor(v))
	}
	c := func(v float64) int {
		if v < -lim {
			return -lim
		}
		if v > lim {
			return lim
		}
		return int(math.Ceil(v))
	}
	return IRect{f(r.X0), f(r.Y0), c(r.X1), c(r.Y1)}
}
