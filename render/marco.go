package render

import "math"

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

// lleno dice si un recorte con cualquier forma cubre enteros los píxeles r.
func (rc *Recorte) lleno(r IRect) bool {
	if r = r.Interseca(rc.R); r.Vacio() {
		return true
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

// filasLlenas guarda, por cada fila de cov, un tramo [x0, x1) cubierto entero: el más largo. Los recortes se preguntan
// millones de veces por figuras de pocos píxeles, y casi todas caen en él.
type filasLlenas struct {
	cov *Cobertura
	x   [][2]int32
}

func nuevasFilasLlenas(c *Cobertura) *filasLlenas {
	w := c.R.W()
	f := &filasLlenas{cov: c, x: make([][2]int32, c.R.H())}
	for y := range f.x {
		ini := 0
		a := c.A[y*w:][:w]
		for x := 0; x <= w; x++ {
			if x < w && a[x] >= 1 {
				continue
			}
			if int32(x-ini) > f.x[y][1]-f.x[y][0] {
				f.x[y] = [2]int32{int32(ini), int32(x)}
			}
			ini = x + 1
		}
	}
	return f
}

// recortarMarco recorta con el trazado actual si es un rectángulo paralelo a los ejes y el recorte de ahora
// también es un rectángulo, de píxeles enteros. Falso si no.
func (it *Interprete) recortarMarco(lim IRect) bool {
	if !it.gs.Rec.esRect() {
		return false
	}
	q, ok := it.rectanguloRecto()
	if !ok {
		return false
	}
	d := IRect{int(math.Ceil(q.X0)), int(math.Ceil(q.Y0)), int(math.Floor(q.X1)), int(math.Floor(q.Y1))}.Interseca(lim)
	if d.Vacio() {
		return false
	}
	base := tramosRect(lim)
	nuevo := tramosDeTrazado(it.tr.Aplanar(it.gs.CTM, tolAplanado), it.dest.R, false, base.sy0, base.sy1, it.trTemp)
	it.trTemp = nuevo
	t := intersecar(base, nuevo, nil, nil)
	it.gs.Rec = &Recorte{R: t.caja(), marco: t, dentro: d, dueño: it, padre: padreDe(it.gs.Rec)}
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
		rc.copia = &Recorte{R: rc.R, dueño: rc.dueño, compartido: rc.compartido, multihilo: rc.multihilo, padre: rc,
			tr: &tramos{sy0: m.sy0, sy1: m.sy1, ini: append([]int32(nil), m.ini...), iv: append([]float64(nil), m.iv...)}}
	}
	it.gs.Rec = rc.copia
}
