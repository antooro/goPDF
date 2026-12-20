package render

import "math"

// Rellenos diminutos: un polígono que cabe en unos pocos píxeles (los millones de edificios y manzanas de
// un plano visto de lejos) se pinta sin pasar por el rasterizador general. Para cada píxel de su caja se
// recorta el polígono con el cuadrado del píxel y su área es la cobertura, la misma que daría el
// rasterizador (que también cubre por área).

const ladoDiminuto = 3 // como mucho 3x3 píxeles

// rellenoDiminuto pinta el trazado actual si es un único polígono diminuto. Devuelve false si no lo es (y
// entonces no ha hecho nada).
func (it *Interprete) rellenoDiminuto() bool {
	gs := &it.gs
	cj := it.tr.Caja(gs.CTM)
	if !(cj.X1-cj.X0 <= ladoDiminuto && cj.Y1-cj.Y0 <= ladoDiminuto) || !it.diminutoPintable(&gs.Relleno) {
		return false
	}
	var p []float64
	for _, q := range it.tr.Aplanar(gs.CTM, tolAplanado) {
		if len(q.P) < 6 {
			continue
		}
		if p != nil {
			return false // varios subtrazados: que decida el rasterizador cómo se combinan
		}
		p = q.P
	}
	if p == nil {
		return true // nada que pintar
	}
	return it.pintarDiminuto(p, &gs.Relleno, gs.AlfaR)
}

// diminutoPintable: el estado permite pintar directamente con el color col (liso, sin fusión, sin
// máscara, con un recorte rectangular).
func (it *Interprete) diminutoPintable(col *Color) bool {
	gs := &it.gs
	if gs.Modo != FNormal || gs.Mascara != nil || col.Patron != nil || !gs.Rec.esRect() {
		return false
	}
	_, esPat := col.Esp.(esPatron)
	return !esPat
}

// pintarDiminuto pinta el polígono p (en píxeles del dispositivo) con el color col y opacidad alfa, si
// cabe en ladoDiminuto x ladoDiminuto píxeles dentro del límite. Devuelve false si no ha pintado nada.
// Quien llama comprueba antes diminutoPintable.
func (it *Interprete) pintarDiminuto(p []float64, col *Color, alfa float32) bool {
	n := len(p) / 2
	if n < 3 || n > 16 {
		return false
	}
	bx0, by0, bx1, by1 := p[0], p[1], p[0], p[1]
	for k := 1; k < n; k++ {
		bx0, bx1 = min(bx0, p[2*k]), max(bx1, p[2*k])
		by0, by1 = min(by0, p[2*k+1]), max(by1, p[2*k+1])
	}
	if !(bx1-bx0 <= ladoDiminuto && by1-by0 <= ladoDiminuto) {
		return false
	}
	x0, y0 := int(math.Floor(bx0)), int(math.Floor(by0))
	x1, y1 := int(math.Ceil(bx1)), int(math.Ceil(by1))
	x1, y1 = max(x1, x0+1), max(y1, y0+1)
	lim := it.limite()
	if x0 < lim.X0 || y0 < lim.Y0 || x1 > lim.X1 || y1 > lim.Y1 {
		return false
	}
	if alfa <= 0 {
		return true
	}
	// Con la cola, la cobertura se calcula al vaciarla, en el núcleo de cada franja.
	if it.dest.encolarPoligono(IRect{x0, y0, x1, y1}, p, Solida{col.r, col.g, col.b}, alfa) {
		return true
	}
	var cel [ladoDiminuto * ladoDiminuto]float32
	var ta, tb [96]float64
	w := x1 - x0
	dentro := celdaUnica(IRect{x0, y0, x1, y1})
	for cy := y0; cy < y1; cy++ {
		for cx := x0; cx < x1; cx++ {
			v, ok := areaEnCelda(p, dentro, float64(cx), float64(cy), ta[:], tb[:])
			if !ok {
				return false
			}
			cel[(cy-y0)*w+(cx-x0)] = v
		}
	}
	celdas := cel[:w*(y1-y0)]
	for i, v := range celdas {
		celdas[i] = min(v, 1)
	}
	if it.dest.encolarCeldas(IRect{x0, y0, x1, y1}, celdas, Solida{col.r, col.g, col.b}, alfa) {
		return true
	}
	sr, sg, sb := col.r, col.g, col.b
	it.dest.directo(func(d *Lienzo) {
		for cy := y0; cy < y1; cy++ {
			fila := d.P[4*((cy-d.R.Y0)*d.R.W()+(x0-d.R.X0)):]
			for cx := 0; cx < w; cx++ {
				a := cel[(cy-y0)*w+cx]
				if a <= 0 {
					continue
				}
				a = min(a, 1) * alfa
				q := fila[4*cx : 4*cx+4 : 4*cx+4]
				if a >= 1 {
					q[0], q[1], q[2], q[3] = sr, sg, sb, 1
					continue
				}
				k := 1 - a
				q[0] = q[0]*k + sr*a
				q[1] = q[1]*k + sg*a
				q[2] = q[2]*k + sb*a
				q[3] = q[3]*k + a
			}
		}
	})
	return true
}

// areaEnCelda: área (sin signo) de la parte del polígono p dentro del cuadrado [cx, cx+1] x [cy, cy+1].
// a y b son memoria de trabajo. ok=false si el polígono recortado no cabe en ella. dentro: p está entero
// en el cuadrado (ver celdaUnica).
func areaEnCelda(p []float64, dentro bool, cx, cy float64, a, b []float64) (float32, bool) {
	if dentro && len(p) <= len(a) {
		// Ya está dentro: los recortes lo dejarían igual (mismos vértices, en el mismo orden).
		return float32(math.Abs(areaDoble(p)) / 2), true
	}
	n := copy(a, p) / 2
	if n = recortarPlano(a[:2*n], b, 0, cx, true); n < 0 {
		return 0, false
	}
	if n = recortarPlano(b[:2*n], a, 0, cx+1, false); n < 0 {
		return 0, false
	}
	if n = recortarPlano(a[:2*n], b, 1, cy, true); n < 0 {
		return 0, false
	}
	if n = recortarPlano(b[:2*n], a, 1, cy+1, false); n < 0 {
		return 0, false
	}
	return float32(math.Abs(areaDoble(a[:2*n])) / 2), true
}

// celdaUnica: el polígono de pintarDiminuto, con su rectángulo de píxeles r (suelo y techo de la caja de
// sus vértices, al menos un píxel), está entero en una celda (todos sus vértices en [cx, cx+1] x [cy, cy+1],
// con las comparaciones de recortarPlano) si y solo si r mide 1 x 1, y entonces es la de r. Si r es más
// ancho, la caja pasa de suelo(x0)+1 y ninguna celda de r la contiene (igual en vertical). Así no hay que
// mirar los vértices en cada celda.
func celdaUnica(r IRect) bool { return r.W() == 1 && r.H() == 1 }

// areaDoble: el doble del área con signo del polígono cerrado a.
func areaDoble(a []float64) float64 {
	n := len(a) / 2
	s := 0.0
	for k := 0; k < n; k++ {
		j := k + 1
		if j == n {
			j = 0
		}
		s += a[2*k]*a[2*j+1] - a[2*j]*a[2*k+1]
	}
	return s
}

// recortarPlano deja en dst la parte de src (polígono cerrado) con coordenada eje >= v (mayor) o <= v.
// Devuelve el número de vértices, o -1 si no caben en dst.
func recortarPlano(src, dst []float64, eje int, v float64, mayor bool) int {
	n := len(src) / 2
	m := 0
	if n == 0 {
		return 0
	}
	dentro := func(k int) bool {
		if mayor {
			return src[2*k+eje] >= v
		}
		return src[2*k+eje] <= v
	}
	for k := 0; k < n; k++ {
		j := k + 1
		if j == n {
			j = 0
		}
		if 2*m+4 > len(dst) {
			return -1
		}
		dk, dj := dentro(k), dentro(j)
		if dk {
			dst[2*m], dst[2*m+1] = src[2*k], src[2*k+1]
			m++
		}
		if dk != dj {
			t := (v - src[2*k+eje]) / (src[2*j+eje] - src[2*k+eje])
			x := src[2*k] + t*(src[2*j]-src[2*k])
			y := src[2*k+1] + t*(src[2*j+1]-src[2*k+1])
			if eje == 0 {
				x = v
			} else {
				y = v
			}
			dst[2*m], dst[2*m+1] = x, y
			m++
		}
	}
	return m
}
