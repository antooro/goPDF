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

// rellenoMinimo es rellenoDiminuto para lo más corriente (un solo subtrazado corto), en una sola pasada por los puntos:
// los transforma, saca su caja y los aplana a la vez. Falso si no lo es, y no ha hecho nada.
func (it *Interprete) rellenoMinimo() bool {
	gs, tr := &it.gs, &it.tr
	if len(tr.Ops) < 2 || len(tr.Ops) > 18 || tr.Ops[0] != opMover || !it.diminutoPintable(&gs.Relleno) {
		return false
	}
	// Con un recorte tan pequeño como la figura, puede taparlo entero y entonces se aplaza (ver rellenoAplazable).
	if rc := gs.Rec; rc != nil && min(rc.R.W(), rc.R.H()) <= ladoDiminuto+1 {
		return false
	}
	m, P := gs.CTM, tr.P
	lx, ly := m.Aplicar(P[0], P[1])
	p := append(it.polMin[:0], lx, ly)
	x0, y0, x1, y1 := lx, ly, lx, ly
	i := 2
	for k, op := range tr.Ops[1:] {
		switch op {
		case opLinea:
			lx, ly = m.Aplicar(P[i], P[i+1])
			i += 2
			p = append(p, lx, ly)
			x0, x1, y0, y1 = min(x0, lx), max(x1, lx), min(y0, ly), max(y1, ly)
		case opCurva:
			ax, ay := m.Aplicar(P[i], P[i+1])
			bx, by := m.Aplicar(P[i+2], P[i+3])
			cx, cy := m.Aplicar(P[i+4], P[i+5])
			i += 6
			x0, x1 = min(x0, ax, bx, cx), max(x1, ax, bx, cx)
			y0, y1 = min(y0, ay, by, cy), max(y1, ay, by, cy)
			if !(x1-x0 <= ladoDiminuto && y1-y0 <= ladoDiminuto) {
				return false
			}
			p = aplanarCubica(p, lx, ly, ax, ay, bx, by, cx, cy, tolAplanado)
			lx, ly = cx, cy
		default: // otro subtrazado, o algo detrás del cierre: por el camino de siempre
			if op != opCerrar || k+2 != len(tr.Ops) {
				return false
			}
		}
	}
	if !(x1-x0 <= ladoDiminuto && y1-y0 <= ladoDiminuto) {
		return false
	}
	it.vaciarPend()
	return len(p) < 6 || it.pintarDiminuto(p, &gs.Relleno, gs.AlfaR)
}

// diminutoPintable: el estado permite pintar directamente con el color col (liso, sin fusión, sin
// máscara).
func (it *Interprete) diminutoPintable(col *Color) bool {
	gs := &it.gs
	if it.dest.ko || gs.Modo != FNormal || gs.Mascara != nil || col.Patron != nil {
		return false
	}
	return !sinColor(col.Esp)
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
	if !it.gs.Rec.libre(IRect{x0, y0, x1, y1}) {
		return it.diminutoEnBorde(IRect{x0, y0, x1, y1}, p, Solida{col.r, col.g, col.b}, alfa)
	}
	if x0 < lim.X0 || y0 < lim.Y0 || x1 > lim.X1 || y1 > lim.Y1 {
		return false
	}
	if alfa <= 0 {
		return true
	}
	if x1 <= x0+2 && y1 <= y0+2 {
		if q, ok := rectanguloDe(p); ok && it.dest.encolarCuadrado(IRect{x0, y0, x1, y1}, q, Solida{col.r, col.g, col.b}, alfa) {
			return true
		}
	}
	if x1 == x0+1 && y1 == y0+1 {
		// Entero en un píxel: su cobertura es su área, y no hace falta guardar el polígono.
		a := float32(math.Abs(areaDoble(p)) / 2)
		if it.dest.encolarPixel(x0, y0, Solida{col.r, col.g, col.b}, alfa*min(a, 1)) {
			return true
		}
	}
	// Con la cola, la cobertura se calcula al vaciarla, en el núcleo de cada franja.
	if it.dest.encolarPoligono(IRect{x0, y0, x1, y1}, p, Solida{col.r, col.g, col.b}, alfa) {
		return true
	}
	var cel [(ladoDiminuto + 1) * (ladoDiminuto + 1)]float32 // sin alinear, toca uno más por lado
	var ta, tb [96]float64
	w := x1 - x0
	for cy := y0; cy < y1; cy++ {
		for cx := x0; cx < x1; cx++ {
			v, ok := areaEnCelda(p, IRect{x0, y0, x1, y1}, cx, cy, ta[:], tb[:])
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
	if it.dest.encolarCeldas(IRect{x0, y0, x1, y1}, celdas, Solida{col.r, col.g, col.b}, alfa, nil) {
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

// diminutoEnBorde pinta el polígono p, que ocupa los píxeles r, cuando toca el borde del recorte. La cobertura va sin recortar, y con
// ella el recorte: con muchos en el mismo píxel (planos rellenos a base de puntos) hay que cuidar su borde (ver bordes.go).
func (it *Interprete) diminutoEnBorde(r IRect, p []float64, col Solida, alfa float32) bool {
	rc := it.gs.Rec.cobertura()
	lim := it.limite().Interseca(r).Interseca(rc.R)
	if lim.Vacio() || alfa <= 0 {
		return true
	}
	var cel [(ladoDiminuto + 1) * (ladoDiminuto + 1)]float32 // sin alinear, toca uno más por lado
	var ta, tb [96]float64
	if lim.W()*lim.H() > len(cel) {
		return false
	}
	k := 0
	for y := lim.Y0; y < lim.Y1; y++ {
		for x := lim.X0; x < lim.X1; x++ {
			v, ok := areaEnCelda(p, r, x, y, ta[:], tb[:])
			if !ok {
				return false
			}
			cel[k] = min(v, 1)
			k++
		}
	}
	return it.dest.encolarCeldas(lim, cel[:k], col, alfa, rc)
}

// areaEnCelda: área (sin signo) de la parte del polígono p dentro del cuadrado [cx, cx+1] x [cy, cy+1], uno de los
// píxeles de r. r contiene a p: los lados del cuadrado que coinciden con los de r no cortan nada (recortar por
// ellos dejaría los mismos vértices, en el mismo orden) y se saltan. a y b son memoria de trabajo. ok=false si
// el polígono recortado no cabe en ella.
func areaEnCelda(p []float64, r IRect, cx, cy int, a, b []float64) (float32, bool) {
	if len(p) > len(a) {
		return 0, false
	}
	n := 0
	if cx > r.X0 {
		if n = recortarPlano(p, b, 0, float64(cx), true); n < 0 {
			return 0, false
		}
		p, a, b = b[:2*n], b, a
	}
	if cx+1 < r.X1 {
		if n = recortarPlano(p, b, 0, float64(cx+1), false); n < 0 {
			return 0, false
		}
		p, a, b = b[:2*n], b, a
	}
	if cy > r.Y0 {
		if n = recortarPlano(p, b, 1, float64(cy), true); n < 0 {
			return 0, false
		}
		p, a, b = b[:2*n], b, a
	}
	if cy+1 < r.Y1 {
		if n = recortarPlano(p, b, 1, float64(cy+1), false); n < 0 {
			return 0, false
		}
		p = b[:2*n]
	}
	return float32(math.Abs(areaDoble(p)) / 2), true
}

// areasEnCeldas deja en cel la cobertura del polígono p en cada píxel de r, que lo contiene y mide como mucho 2 x 2.
//
// Sin recortar el polígono: por el teorema de Green, el área de lo que queda a la izquierda de x = 0 es la integral de
// min(x, 0) dy por el contorno, y se suma lado a lado; igual con lo de arriba y con el cuarto de arriba a la izquierda.
// Lo demás sale restando. Las áreas van dobles y con signo.
func areasEnCeldas(p []float64, r IRect, cel *[4]float32) {
	w, h := r.W(), r.H()
	ox, oy := float64(r.X0+1), float64(r.Y0+1)
	var total, izq, arr, arrI float64
	n := len(p)
	x0, y0 := p[n-2]-ox, p[n-1]-oy
	for k := 0; k+1 < n; k += 2 {
		x1, y1 := p[k]-ox, p[k+1]-oy
		total += x0*y1 - x1*y0
		if w == 2 {
			izq += ladoBajoCero(x0, x1) * (y1 - y0)
		}
		if h == 2 {
			arr -= ladoBajoCero(y0, y1) * (x1 - x0)
			if w == 2 && (y0 < 0 || y1 < 0) {
				// La parte del lado con y < 0.
				ax, ay, bx, by := x0, y0, x1, y1
				if ay > 0 {
					ax, ay = ax+(bx-ax)*ay/(ay-by), 0
				} else if by > 0 {
					bx, by = ax+(bx-ax)*ay/(ay-by), 0
				}
				arrI += ladoBajoCero(ax, bx) * (by - ay)
			}
		}
		x0, y0 = x1, y1
	}
	if w < 2 {
		izq, arrI = total, arr
	}
	if h < 2 {
		arr, arrI = total, izq
	}
	medio := func(v float64) float32 { return min(float32(math.Abs(v)/2), 1) }
	cel[0] = medio(arrI)
	if w == 2 {
		cel[1] = medio(arr - arrI)
	}
	if h == 2 {
		cel[w] = medio(izq - arrI)
		if w == 2 {
			cel[3] = medio(total - izq - arr + arrI)
		}
	}
}

// ladoBajoCero: el doble de la integral de min(v, 0) cuando v va de a a b en una longitud 1.
func ladoBajoCero(a, b float64) float64 {
	if a <= 0 && b <= 0 {
		return a + b
	}
	if a >= 0 && b >= 0 {
		return 0
	}
	if a < 0 {
		return a * a / (a - b)
	}
	return b * b / (b - a)
}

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
