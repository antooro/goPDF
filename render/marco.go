package render

import (
	"math"
	"sync"
	"unsafe"
)

// Recortes rectangulares con los bordes a mitad de píxel: lo normal en un PDF, porque los recortes se escriben
// en puntos. Se guardan como intervalos (marco) para la cobertura de los bordes, pero además se sabe qué
// píxeles quedan dentro del todo (dentro): lo que se pinta entero ahí no nota el recorte y va por los mismos
// caminos rápidos que sin él.

// libre dice si el recorte no cambia nada de lo que se pinte en los píxeles r (ya recortados a rc.R).
func (rc *Recorte) libre(r IRect) bool {
	if rc.esRect() {
		return true
	}
	if rc.marco == nil {
		return rc.lleno(r)
	}
	r = r.Interseca(rc.R)
	d := rc.dentro
	return r.Vacio() || r.X0 >= d.X0 && r.Y0 >= d.Y0 && r.X1 <= d.X1 && r.Y1 <= d.Y1
}

// pocasPreguntas: las que se contestan mirando los intervalos, con cerrojo. Si hay más, sale a cuenta calcular la cobertura.
const pocasPreguntas = 8

// lleno dice si un recorte con cualquier forma cubre enteros los píxeles r.
func (rc *Recorte) lleno(r IRect) bool {
	// Lo de siempre, millones de veces por página: un punto dentro de un recorte ya calculado.
	if f := rc.filas.Load(); f != nil && f.cov == rc.lista.Load() && r.X0 < r.X1 && r.Y0 < r.Y1 {
		c, m := &f.cov.R, &rc.R
		if r.X0 >= max(c.X0, m.X0) && r.X1 <= min(c.X1, m.X1) && r.Y0 >= max(c.Y0, m.Y0) && r.Y1 <= min(c.Y1, m.Y1) {
			x0, x1, y := int32(r.X0-c.X0), int32(r.X1-c.X0), r.Y0
			for y < r.Y1 && f.x[y-c.Y0][0] <= x0 && x1 <= f.x[y-c.Y0][1] {
				y++
			}
			if y == r.Y1 {
				return true
			}
		}
	}
	return rc.llenoDespacio(r)
}

func (rc *Recorte) llenoDespacio(r IRect) bool {
	if h := rc.holgada; !h.Vacio() {
		if r = r.Interseca(h); r.Interseca(rc.R) != r {
			return r.Vacio()
		}
	}
	if r = r.Interseca(rc.R); r.Vacio() {
		return true
	}
	if rc.lista.Load() == nil && rc.tr != nil && rc.preguntas.Load() < pocasPreguntas {
		rc.preguntas.Add(1)
		if rc.tramos().contiene(r) {
			return true
		}
	}
	c := rc.cobertura() // puede estrechar rc.R (ver Recorte.ops): lo de fuera ya no está cubierto
	if r.X0 < c.R.X0 || r.Y0 < c.R.Y0 || r.X1 > c.R.X1 || r.Y1 > c.R.Y1 {
		return false
	}
	f := rc.filas.Load()
	if f == nil || f.cov != c {
		f = nuevasFilasLlenas(c)
		rc.filas.Store(f)
	}
	w := c.R.W()
	x0, x1 := int32(r.X0-c.R.X0), int32(r.X1-c.R.X0)
	for y := r.Y0; y < r.Y1; y++ {
		if q := f.x[y-c.R.Y0]; q[0] <= x0 && x1 <= q[1] {
			continue
		}
		for _, v := range c.A[(y-c.R.Y0)*w+r.X0-c.R.X0:][:r.W()] {
			if v < 1 {
				return false
			}
		}
	}
	return true
}

// contiene dice si cada subfila de r cae entera en su primer intervalo. No hace falta calcular ninguna cobertura.
func (t *tramos) contiene(r IRect) bool {
	x0, x1 := float64(r.X0), float64(r.X1)
	for sy := r.Y0 * SUB; sy < r.Y1*SUB; sy++ {
		if f := t.fila(sy); len(f) != 2 || f[0] > x0 || f[1] < x1 {
			return false
		}
	}
	return true
}

// filasLlenas guarda, por cada fila de cov, un tramo [x0, x1) cubierto entero: el más largo. Los recortes se preguntan
// millones de veces por figuras de pocos píxeles, y casi todas caen en él.
type filasLlenas struct {
	cov *Cobertura
	x   [][2]int32
}

func nuevasFilasLlenas(c *Cobertura) *filasLlenas {
	if c.llenas != nil {
		return &filasLlenas{cov: c, x: c.llenas}
	}
	w := c.R.W()
	f := &filasLlenas{cov: c, x: make([][2]int32, c.R.H())}
	paralelo(0, c.R.H(), w*c.R.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			f.x[y] = masLlena(c.A[y*w:][:w])
		}
	})
	return f
}

// masLlena: el tramo más largo de a cubierto entero.
func masLlena(a []float32) (r [2]int32) {
	ini := 0
	for x := 0; x <= len(a); x++ {
		if x < len(a) && a[x] >= 1 {
			x += iguales(a[x+1:], 1)
			continue
		}
		if int32(x-ini) > r[1]-r[0] {
			r = [2]int32{int32(ini), int32(x)}
		}
		if x < len(a) && a[x] == 0 {
			x += iguales(a[x+1:], 0)
		}
		ini = x + 1
	}
	return r
}

// iguales cuenta, de ocho en ocho, los primeros valores de a que son justo v.
func iguales(a []float32, v float32) int {
	k := uint64(math.Float32bits(v))
	k |= k << 32
	n := 0
	for ; n+8 <= len(a); n += 8 {
		p := (*[4]uint64)(unsafe.Pointer(&a[n]))
		if (p[0]^k)|(p[1]^k)|(p[2]^k)|(p[3]^k) != 0 {
			break
		}
	}
	return n
}

// marcoHecho es lo que comparten los recortes con el mismo rectángulo: hay documentos que ponen el de la página delante
// de cada palabra.
type marcoHecho struct {
	q      Rect
	lim    IRect // los píxeles enteros que lo limitan
	caja   IRect
	dentro IRect
	t      *tramos

	una sync.Once
	cov *Cobertura
}

func (m *marcoHecho) cobertura() *Cobertura {
	m.una.Do(func() { m.cov = m.exacta() })
	if m.cov == nil {
		return nil
	}
	return &Cobertura{R: m.cov.R, A: m.cov.A}
}

// recortarMarco recorta con q, un rectángulo paralelo a los ejes, si el recorte de ahora también es un rectángulo. Falso
// si no.
func (it *Interprete) recortarMarco(q Rect, lim IRect) bool {
	rc := it.gs.Rec
	if !rc.esRect() {
		if rc.hecho == nil {
			return false
		}
		// Un rectángulo dentro de otro es otro rectángulo.
		f := rc.hecho
		if q.X0 <= f.q.X0 && q.Y0 <= f.q.Y0 && q.X1 >= f.q.X1 && q.Y1 >= f.q.Y1 {
			return true
		}
		q = Rect{max(q.X0, f.q.X0), max(q.Y0, f.q.Y0), min(q.X1, f.q.X1), min(q.Y1, f.q.Y1)}
		lim = f.lim
	}
	d := IRect{int(math.Ceil(q.X0)), int(math.Ceil(q.Y0)), int(math.Floor(q.X1)), int(math.Floor(q.Y1))}.Interseca(lim)
	if d.Vacio() {
		return false
	}
	var h *marcoHecho
	for _, m := range it.marcos {
		if m != nil && m.q == q && m.lim == lim {
			h = m
			break
		}
	}
	if h == nil {
		base := it.rectBase(lim)
		borde := []Polilinea{{P: []float64{q.X0, q.Y0, q.X1, q.Y0, q.X1, q.Y1, q.X0, q.Y1}, Cerrada: true}}
		it.trTemp = tramosDeTrazado(borde, it.dest.R, false, base.sy0, base.sy1, it.trTemp)
		t := intersecar(base, it.trTemp, nil, nil)
		h = &marcoHecho{q: q, lim: lim, caja: q.Pixeles().Interseca(lim), dentro: d, t: t}
		it.marcos[it.sigMarco%len(it.marcos)] = h
		it.sigMarco++
	}
	it.gs.Rec = &Recorte{R: h.caja, marco: h.t, hecho: h, dentro: h.dentro, dueño: it, padre: padreDe(rc), recto: true, q: q}
	it.gs.Rec.fuera = fueraDe(it.gs.Rec.padre)
	return true
}

// sinMarco deja el recorte del estado, si es un marco, como uno de intervalos cualquiera (que se puede seguir
// recortando, o aplazar pintura en él).
func (it *Interprete) sinMarco() {
	rc := it.gs.Rec
	if rc == nil || rc.marco == nil {
		return
	}
	rc.muCov.Lock()
	defer rc.muCov.Unlock()
	if rc.copia == nil {
		m := rc.marco
		rc.copia = &Recorte{R: rc.R, dueño: rc.dueño, compartido: rc.compartido, multihilo: rc.multihilo, padre: rc.padre, origen: rc, recto: rc.recto, q: rc.q, figura: &figuraRecorte{marco: rc.hecho},
			tr: &tramos{sy0: m.sy0, sy1: m.sy1, ini: append([]int32(nil), m.ini...), iv: append([]float64(nil), m.iv...)}}
	}
	it.gs.Rec = rc.copia
}
