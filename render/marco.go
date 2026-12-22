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
		return false
	}
	r = r.Interseca(rc.R)
	d := rc.dentro
	return r.Vacio() || r.X0 >= d.X0 && r.Y0 >= d.Y0 && r.X1 <= d.X1 && r.Y1 <= d.Y1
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
	it.gs.Rec = &Recorte{R: t.caja(), marco: t, dentro: d, dueño: it}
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
		rc.copia = &Recorte{R: rc.R, dueño: rc.dueño, compartido: rc.compartido, multihilo: rc.multihilo,
			tr: &tramos{sy0: m.sy0, sy1: m.sy1, ini: append([]int32(nil), m.ini...), iv: append([]float64(nil), m.iv...)}}
	}
	it.gs.Rec = rc.copia
}
