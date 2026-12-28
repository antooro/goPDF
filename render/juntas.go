package render

import (
	"math"
	"os"
)

// Juntas entre rellenos lisos.
//
// Es lo de pegados.go para dos rellenos opacos de color liso, uno justo después del otro, que comparten un lado: en los
// píxeles del lado, uno cubre u y el otro 1-u, y componiendo el segundo sobre el primero asoma u·(1-u) del fondo. Como los
// dos son opacos no hace falta saber qué había: antes de pintar el segundo, esos píxeles se dejan enteros del color del
// primero, y al pintarlo encima queda la mezcla exacta de los dos.

// sinJuntas: no buscarlas (para comparar).
var sinJuntas = os.Getenv("GOPDF_SINJUNTAS") != ""

const (
	maxPuntosJunta = 32
	tolJunta       = 1.0 / 256 // píxeles entre los dos lados
	minJunta       = 1.0       // píxeles de lado compartido
)

// rellenoLiso: el último relleno, si es un polígono opaco de color liso y no se ha pintado nada después.
type rellenoLiso struct {
	vale bool
	p    []float64
	col  Solida
	rec  *Recorte
}

// poligonoLiso da el único subtrazado de ps, si es un polígono de pocos puntos.
func poligonoLiso(ps []Polilinea) []float64 {
	if len(ps) == 0 || len(ps) > 4 || ps[0].Sueltas || sinJuntas {
		return nil
	}
	var p []float64
	for _, q := range ps {
		if len(q.P) < 6 {
			continue // un punto suelto (el que deja re) o una línea: no pintan
		}
		if p != nil {
			return nil
		}
		p = q.P
	}
	if n := len(p); n >= 4 && p[0] == p[n-2] && p[1] == p[n-1] {
		p = p[:n-2]
	}
	if len(p) < 6 || len(p) > 2*maxPuntosJunta {
		return nil
	}
	return p
}

func areaPoligono(p []float64) (a float64) {
	n := len(p)
	for i := 0; i < n; i += 2 {
		j := (i + 2) % n
		a += p[i]*p[j+1] - p[j]*p[i+1]
	}
	return a / 2
}

// ladoComun da los píxeles de los lados que comparten p y q, cada uno por una parte; vacío si no comparten.
func ladoComun(p, q []float64) IRect {
	inf := math.Inf(1)
	caja := func(p []float64) (x0, y0, x1, y1 float64) {
		x0, y0, x1, y1 = inf, inf, -inf, -inf
		for i := 0; i < len(p); i += 2 {
			x0, x1, y0, y1 = min(x0, p[i]), max(x1, p[i]), min(y0, p[i+1]), max(y1, p[i+1])
		}
		return
	}
	ax0, ay0, ax1, ay1 := caja(p)
	bx0, by0, bx1, by1 := caja(q)
	if ax0 > bx1+tolJunta || bx0 > ax1+tolJunta || ay0 > by1+tolJunta || by0 > ay1+tolJunta {
		return IRect{}
	}
	igual := areaPoligono(p)*areaPoligono(q) > 0 // giran igual: el lado común va en sentidos contrarios
	x0, y0, x1, y1 := inf, inf, -inf, -inf
	for i := 0; i < len(p); i += 2 {
		k := (i + 2) % len(p)
		ax, ay := p[i], p[i+1]
		dx, dy := p[k]-ax, p[k+1]-ay
		l := math.Hypot(dx, dy)
		if !(l >= minJunta) {
			continue
		}
		dx, dy = dx/l, dy/l
		if e := math.Round(ax); dx == 0 && math.Abs(ax-e) < tolJunta {
			continue // entre dos píxeles: no hay nada que repartir
		}
		if e := math.Round(ay); dy == 0 && math.Abs(ay-e) < tolJunta {
			continue
		}
		for j := 0; j < len(q); j += 2 {
			m := (j + 2) % len(q)
			ux, uy, vx, vy := q[j]-ax, q[j+1]-ay, q[m]-ax, q[m+1]-ay
			if math.Abs(ux*dy-uy*dx) > tolJunta || math.Abs(vx*dy-vy*dx) > tolJunta {
				continue
			}
			s, t := ux*dx+uy*dy, vx*dx+vy*dy
			if (s > t) != igual {
				continue
			}
			s, t = max(0, min(s, t)), min(l, max(s, t))
			if t-s < minJunta {
				continue
			}
			x0, x1 = min(x0, ax+s*dx, ax+t*dx), max(x1, ax+s*dx, ax+t*dx)
			y0, y1 = min(y0, ay+s*dy, ay+t*dy), max(y1, ay+s*dy, ay+t*dy)
		}
	}
	if x0 > x1 {
		return IRect{}
	}
	return Rect{x0, y0, x1, y1}.Pixeles()
}

// antesDeLiso arregla, si la hay, la junta del último relleno liso con ps, que se va a encolar con color col y recorte rec.
func (it *Interprete) antesDeLiso(ps []Polilinea, lim IRect, rec *Cobertura) {
	u, p := &it.liso, poligonoLiso(ps)
	if !u.vale || p == nil || it.gs.AlfaR < 1 || u.rec != it.gs.Rec {
		return
	}
	if r := ladoComun(u.p, p).Interseca(lim); !r.Vacio() {
		it.dest.encolarJunta(u.p, p, r, u.col, rec)
	}
}

// trasLiso apunta el relleno que se acaba de encolar.
func (it *Interprete) trasLiso(ps []Polilinea, col Solida) {
	u, p := &it.liso, poligonoLiso(ps)
	if u.vale = p != nil && it.gs.AlfaR >= 1; u.vale {
		u.p, u.col, u.rec = append(u.p[:0], p...), col, it.gs.Rec
	}
}

// encolarJunta guarda la junta de a y b, que cae en r: donde los dos se reparten el píxel, quedará de color col.
func (c *Lienzo) encolarJunta(a, b []float64, r IRect, col Solida, rec *Cobertura) {
	r = r.Interseca(c.R)
	if rec != nil {
		r = r.Interseca(rec.R)
	}
	if sinCola || c.ko || r.Vacio() {
		return
	}
	q := c.cola()
	nr := q.recorteCola(rec)
	s0 := len(q.segs)
	for _, p := range [2][]float64{a, b} {
		for i, n := 0, len(p); i < n; i += 2 {
			j := (i + 2) % n
			q.segs = append(q.segs, p[i], p[i+1], p[j], p[j+1])
		}
	}
	// alfa lleva cuántos segmentos son de a.
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(s0), s1: int32(len(q.segs)), tipo: elemJunta, col: col,
		alfa: float32(len(a) / 2), grupo: -1, rec: nr})
	q.coste += (len(a)+len(b))/2*(1+r.H()/16) + 2*r.W()*r.H()
}

// pintarJunta pinta las filas [y0, y1) de una junta.
func (c *Lienzo) pintarJunta(q *colaFranjas, e *elemCola, y0, y1 int, t *trabajoFranja) {
	r := e.r.rect()
	w, h := r.W(), y1-y0
	st := w + 2
	if cap(t.acc) < st*h {
		t.acc = make([]float32, max(st*h, 2*cap(t.acc)))
	}
	if cap(t.rng) < 2*h {
		t.rng = make([]int32, 2*h)
	}
	if cap(t.cov) < (2*h+1)*w {
		t.cov = make([]float32, max((2*h+1)*w, 2*cap(t.cov)))
	}
	acc, rng := t.acc[:st*h], t.rng[:2*h]
	segs, na := q.segs[e.s0:e.s1], 4*int(e.alfa)
	for i, s := range [2][]float64{segs[:na], segs[na:]} {
		for k := range h {
			rng[2*k], rng[2*k+1] = 1<<30, -1
		}
		cov := t.cov[i*w*h:][:w*h]
		clear(cov)
		acumular(s, acc, rng, float64(r.X0), float64(y0), w, h, 0, h)
		integrar(acc, rng, cov, w, h, 0, h, modoNoNulo)
		for k := range h {
			if a, b := int(rng[2*k]), int(rng[2*k+1]); a <= b {
				clear(acc[k*st+a : k*st+min(st, b+1)])
			}
		}
	}
	dentro := t.cov[2*w*h:][:w]
	for k := range h {
		u, v := t.cov[k*w:][:w], t.cov[(h+k)*w:][:w]
		hay := false
		for x, a := range u {
			dentro[x] = 0
			if s := a + v[x]; a > 0 && a < 1 && v[x] > 0 && v[x] < 1 && s >= 1-tolPegados && s <= 1+tolPegados {
				dentro[x], hay = 1, true
			}
		}
		if !hay {
			continue
		}
		q.recortar(e, dentro, r.X0, y0+k)
		d := c.P[4*((y0+k-c.R.Y0)*c.R.W()+r.X0-c.R.X0):]
		for x, a := range dentro {
			if a >= 1 { // en el borde del recorte se queda como estaba
				d[4*x], d[4*x+1], d[4*x+2], d[4*x+3] = e.col.R, e.col.G, e.col.B, 1
			}
		}
	}
}
