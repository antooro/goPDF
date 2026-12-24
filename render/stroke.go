package render

import (
	"math"
	"os"
	"runtime"
	"slices"
	"sync"
)

// Estilo de trazo.
type Estilo struct {
	Ancho     float64
	Cap, Join int
	Inglete   float64
	Guiones   []float64
	Fase      float64
}

// Trazar convierte el trazado en segmentos de relleno (regla no nula) en dispositivo. Devuelve también un
// factor de tinta: cuando el patrón de guiones es mucho más fino que un píxel, se dibuja la línea continua
// con la proporción de guion como alfa.
func Trazar(t *Trazado, ctm Matriz, e Estilo, l *Lineas) float64 {
	esc := ctm.EscalaMax()
	if esc <= 0 || math.IsNaN(esc) {
		return 1
	}
	tinta := 1.0
	ancho := e.Ancho
	escMin := math.Sqrt(math.Abs(ctm.Det()))
	if escMin <= 0 {
		escMin = esc
	}
	// Ancho 0 (o casi): la línea más fina que se pueda dibujar, un píxel.
	if ancho*escMin < 1e-9 {
		ancho = 1 / escMin
	}
	hw := ancho / 2
	tol := 0.1 / esc
	// Guiones: si el patrón es mucho más fino que un píxel, línea continua con menos tinta; si no, se
	// cortan las polilíneas (conGuiones).
	conGuiones, totalG := false, 0.0
	if len(e.Guiones) > 0 {
		total := 0.0
		on := 0.0
		for k, g := range e.Guiones {
			if g < 0 {
				total = 0
				break
			}
			total += g
			if k%2 == 0 {
				on += g
			}
		}
		if len(e.Guiones)%2 == 1 {
			total *= 2
			on = 0
			for k := 0; k < 2*len(e.Guiones); k++ {
				if k%2 == 0 {
					on += e.Guiones[k%len(e.Guiones)]
				}
			}
		}
		if total > 0 {
			if total*esc < 1.0/16 {
				tinta = on / total
			} else {
				conGuiones, totalG = true, total
			}
		}
	}
	// Por debajo de un cuarto de píxel, uniones y remates no aportan nada visible.
	finoDisp := hw*escMin < 0.25
	if nh := runtime.NumCPU(); !conGuiones && !sinTramos && len(t.Ops) >= 1<<17 && nh > 1 {
		trazarPorTramos(t, hw, e, ctm, l, finoDisp, esc, tol, nh)
		return tinta
	}
	ps := t.Aplanar(Identidad, tol)
	if conGuiones {
		ps = aplicarGuiones(ps, e.Guiones, e.Fase, totalG, esc, e.Cap)
	}
	if nh := runtime.NumCPU(); len(ps) >= 4096 && nh > 1 {
		// Muchos subtrazados: cada hilo hace los contornos de un tramo seguido y luego se juntan en el
		// mismo orden que en secuencia (el rasterizado sale idéntico).
		partes := make([]Lineas, nh)
		var wg sync.WaitGroup
		for h := 0; h < nh; h++ {
			wg.Add(1)
			go func(h int) {
				defer wg.Done()
				lh := &partes[h]
				lh.Reiniciar()
				mio := ps[h*len(ps)/nh : (h+1)*len(ps)/nh]
				lh.S = slices.Grow(lh.S, segsEstimados(mio, finoDisp))
				for _, p := range mio {
					trazarPoli(p, hw, e, ctm, lh, finoDisp, esc)
				}
			}(h)
		}
		wg.Wait()
		total := len(l.S)
		for h := range partes {
			total += len(partes[h].S)
		}
		if total >= 4<<20 {
			// Muchísimos segmentos: no se copian, van como trozos (solo los lee el rasterizador).
			for h := range partes {
				lh := &partes[h]
				if len(lh.S) > 0 {
					l.Trozos = append(l.Trozos, lh.S)
				}
				l.MinX, l.MinY = min(l.MinX, lh.MinX), min(l.MinY, lh.MinY)
				l.MaxX, l.MaxY = max(l.MaxX, lh.MaxX), max(l.MaxY, lh.MaxY)
			}
			return tinta
		}
		l.S = slices.Grow(l.S, total-len(l.S))
		for h := range partes {
			lh := &partes[h]
			l.S = append(l.S, lh.S...)
			l.MinX, l.MinY = min(l.MinX, lh.MinX), min(l.MinY, lh.MinY)
			l.MaxX, l.MaxY = max(l.MaxX, lh.MaxX), max(l.MaxY, lh.MaxY)
		}
		return tinta
	}
	if len(ps) > 0 {
		l.S = slices.Grow(l.S, segsEstimados(ps, finoDisp))
	}
	for _, p := range ps {
		trazarPoli(p, hw, e, ctm, l, finoDisp, esc)
	}
	return tinta
}

// sinTramos: GOPDF_SINTRAMOS=1 traza los trazados enormes aplanándolos enteros primero (para comparar).
var sinTramos = os.Getenv("GOPDF_SINTRAMOS") != ""

// loteTramo: operadores que aplana de una vez cada hilo de trazarPorTramos (y luego, más hasta el siguiente
// moveto).
const loteTramo = 4096

// trazarPorTramos es lo que hace Trazar sin guiones con un trazado enorme, sin aplanarlo entero (cientos de
// MB de polilíneas que se leen una vez): cada hilo toma un tramo seguido de subtrazados (ver tramos), lo
// aplana por lotes de subtrazados enteros y hace los contornos de cada lote según sale, en trozos de
// segmentos que no se copian. Las polilíneas son las mismas que aplanando todo y los segmentos salen en el
// mismo orden que trazando en secuencia: el rasterizado es idéntico.
func trazarPorTramos(t *Trazado, hw float64, e Estilo, ctm Matriz, l *Lineas, fino bool, esc, tol float64, nh int) {
	cortes, usa := t.tramos(nh)
	nt := len(cortes) - 1
	partes := make([]Lineas, nt)
	trozos := make([][][]float64, nt)
	var wg sync.WaitGroup
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			ops, P := t.Ops[cortes[c]:cortes[c+1]], t.P[usa[c]:usa[c+1]]
			lh := &partes[c]
			lh.Reiniciar()
			var out []Polilinea
			var buf []float64
			for a, pa := 0, 0; a < len(ops); {
				b := min(a+loteTramo, len(ops))
				for b < len(ops) && ops[b] != opMover {
					b++
				}
				pb := pa + numerosOps(ops[a:b])
				out, buf = t.aplanarOps(ops[a:b], P[pa:pb], Identidad, tol, out[:0], buf[:0])
				// Un trozo nuevo si lo que se espera no cabe en el actual (si aun así crece, da igual).
				if est := segsEstimados(out, fino); cap(lh.S)-len(lh.S) < est {
					if len(lh.S) > 0 {
						trozos[c] = append(trozos[c], lh.S)
					}
					lh.S = make([]float64, 0, max(est, 1<<20))
				}
				for _, p := range out {
					trazarPoli(p, hw, e, ctm, lh, fino, esc)
				}
				a, pa = b, pb
			}
			if len(lh.S) > 0 {
				trozos[c] = append(trozos[c], lh.S)
			}
		}(c)
	}
	wg.Wait()
	// Como al juntar las partes en Trazar: muchos segmentos van como trozos; si no, seguidos en l.S.
	total := len(l.S)
	for _, tc := range trozos {
		for _, s := range tc {
			total += len(s)
		}
	}
	muchos := total >= 4<<20
	if !muchos {
		l.S = slices.Grow(l.S, total-len(l.S))
	}
	for c := range partes {
		lh := &partes[c]
		for _, s := range trozos[c] {
			if muchos {
				l.Trozos = append(l.Trozos, s)
			} else {
				l.S = append(l.S, s...)
			}
		}
		l.MinX, l.MinY = min(l.MinX, lh.MinX), min(l.MinY, lh.MinY)
		l.MaxX, l.MaxY = max(l.MaxX, lh.MaxX), max(l.MaxY, lh.MaxY)
	}
}

// segsEstimados: floats de segmentos que dejan los contornos de ps (un cuadrilátero por tramo, más la
// unión si no es fino), para reservar de una vez en vez de crecer copiando (la memoria que no se llega a
// tocar no cuesta nada).
func segsEstimados(ps []Polilinea, fino bool) int {
	n := 0
	for _, p := range ps {
		n += len(p.P) / 2
	}
	if fino {
		return 16*n + 64
	}
	return 32*n + 64
}

func aplicarGuiones(ps []Polilinea, g []float64, fase, total, esc float64, remate int) []Polilinea {
	var out []Polilinea
	n := len(g)
	if n%2 == 1 {
		g = append(append([]float64{}, g...), g...)
		n *= 2
	}
	limite := 5_000_000
	for _, p := range ps {
		pts := p.P
		if p.Cerrada && len(pts) >= 4 {
			pts = append(append([]float64{}, pts...), pts[0], pts[1])
		}
		// Estado del patrón al principio de cada subtrazado.
		f := math.Mod(fase, total)
		if f < 0 {
			f += total
		}
		k := 0
		for f > g[k] || f == g[k] && f > 0 { // un guion de longitud cero al empezar se queda
			f -= g[k]
			k = (k + 1) % n
		}
		restante := g[k] - f
		on := k%2 == 0
		var cur []float64
		if on {
			cur = append(cur, pts[0], pts[1])
		}
		for i := 0; i+3 < len(pts); i += 2 {
			x0, y0, x1, y1 := pts[i], pts[i+1], pts[i+2], pts[i+3]
			lseg := math.Hypot(x1-x0, y1-y0)
			pos := 0.0
			for lseg-pos > restante {
				pos += restante
				t := pos / lseg
				x, y := x0+(x1-x0)*t, y0+(y1-y0)*t
				if on {
					if remate == 2 && len(cur) == 2 && cur[0] == x && cur[1] == y {
						// Un guion de longitud cero con remates cuadrados es un cuadrado orientado como la
						// línea (8.4.3.6): se le da un largo despreciable para no perder la dirección.
						x, y = x+(x1-x0)/lseg*1e-6*total, y+(y1-y0)/lseg*1e-6*total
					}
					cur = append(cur, x, y)
					out = append(out, Polilinea{P: cur})
					cur = nil
				} else {
					cur = append(cur[:0], x, y)
				}
				on = !on
				k = (k + 1) % n
				restante = g[k]
				if limite--; limite < 0 {
					return out
				}
				if restante <= 0 {
					restante = 0
					if g[(k+1)%n] <= 0 {
						restante = 1e-9 * total
					}
				}
			}
			restante -= lseg - pos
			if on {
				cur = append(cur, x1, y1)
			}
		}
		if on && len(cur) >= 4 {
			out = append(out, Polilinea{P: cur})
		}
	}
	return out
}

// poligono añade un polígono (espacio de usuario) transformado, siempre con la misma orientación.
func poligono(l *Lineas, m Matriz, p []float64) {
	n := len(p) / 2
	if n < 3 {
		return
	}
	area := 0.0
	for k := 0; k < n; k++ {
		j := (k + 1) % n
		area += p[2*k]*p[2*j+1] - p[2*j]*p[2*k+1]
	}
	if m.Det() < 0 {
		area = -area
	}
	// Los vértices se transforman según se usan (sin arrays en la pila, que habría que poner a cero en
	// cada llamada; da lo mismo: la misma cuenta para cada vértice).
	if n > 64 {
		n = 64
	}
	if area >= 0 {
		x0, y0 := m.Aplicar(p[0], p[1])
		xa, ya := x0, y0
		for k := 0; k < n; k++ {
			xb, yb := x0, y0
			if k+1 < n {
				xb, yb = m.Aplicar(p[2*k+2], p[2*k+3])
			}
			l.Add(xa, ya, xb, yb)
			xa, ya = xb, yb
		}
	} else {
		xl, yl := m.Aplicar(p[2*n-2], p[2*n-1])
		xa, ya := xl, yl
		for k := n - 1; k >= 0; k-- {
			xb, yb := xl, yl
			if k > 0 {
				xb, yb = m.Aplicar(p[2*k-2], p[2*k-1])
			}
			l.Add(xa, ya, xb, yb)
			xa, ya = xb, yb
		}
	}
}

func circulo(l *Lineas, m Matriz, cx, cy, r, esc float64) {
	rd := r * esc
	n := 8
	if rd > 2 {
		n = int(min(60, math.Ceil(math.Pi/math.Acos(max(-1, 1-0.1/rd)))))
		if n < 8 {
			n = 8
		}
	}
	if l.tmp == nil {
		l.tmp = new([128]float64)
	}
	p := l.tmp
	for k := 0; k < n; k++ {
		a := 2 * math.Pi * float64(k) / float64(n)
		p[2*k] = cx + r*math.Cos(a)
		p[2*k+1] = cy + r*math.Sin(a)
	}
	poligono(l, m, p[:2*n])
}

// radioPunto: radio (en píxeles) a partir del cual el punto de un trazo de longitud cero es un círculo de
// verdad; por debajo basta un octógono con su misma área.
const radioPunto = 1.0

// puntoDeTrazo añade a q el polígono que pinta un trazo de longitud cero en (x, y) con ese remate: nada si no
// es redondo, o si es un círculo de radio en píxeles rd >= radioPunto.
func puntoDeTrazo(q []float64, x, y, hw, rd float64, remate int) []float64 {
	if remate == 1 && rd < radioPunto {
		// Octógono regular de área pi·hw²: circunradio hw·sqrt(pi / (2·sqrt 2)) y sus proyecciones a 22,5°.
		const r = 1.0539263 // sqrt(pi/(2*sqrt(2)))
		a, b := hw*r*0.92387953, hw*r*0.38268343
		return append(q, x+a, y-b, x+a, y+b, x+b, y+a, x-b, y+a, x-a, y+b, x-a, y-b, x-b, y-a, x+b, y-a)
	}
	return q
}

func trazarPoli(p Polilinea, hw float64, e Estilo, m Matriz, l *Lineas, fino bool, esc float64) {
	pts := p.P
	// Quita puntos repetidos (en memoria de l, que se reutiliza: solo se usa aquí).
	limpio := l.limpio[:0]
	for i := 0; i+1 < len(pts); i += 2 {
		if n := len(limpio); n >= 2 && limpio[n-2] == pts[i] && limpio[n-1] == pts[i+1] {
			continue
		}
		limpio = append(limpio, pts[i], pts[i+1])
	}
	l.limpio = limpio
	pts = limpio
	cerrada := p.Cerrada
	if cerrada && len(pts) >= 4 {
		n := len(pts)
		if pts[n-2] == pts[0] && pts[n-1] == pts[1] {
			pts = pts[:n-2]
		}
	}
	n := len(pts) / 2
	if n == 1 {
		// Un subtrazado de longitud cero (8.5.3.2) solo pinta con remates redondos, y es un círculo: los
		// cuadrados no tendrían orientación. Un moveto suelto no pinta nada, con ningún remate.
		if len(p.P) == 2 && !p.Cerrada {
			return
		}
		var q [16]float64
		poligono(l, m, puntoDeTrazo(q[:0], pts[0], pts[1], hw, hw*esc, e.Cap))
		if e.Cap == 1 && hw*esc >= radioPunto {
			circulo(l, m, pts[0], pts[1], hw, esc)
		}
		return
	}
	segs := n - 1
	if cerrada {
		segs = n
	}
	for k := 0; k < segs; k++ {
		x0, y0 := pts[2*k], pts[2*k+1]
		j := (k + 1) % n
		x1, y1 := pts[2*j], pts[2*j+1]
		dx, dy := x1-x0, y1-y0
		ln := math.Hypot(dx, dy)
		if ln == 0 {
			continue
		}
		nx, ny := -dy/ln*hw, dx/ln*hw
		ax, ay, bx, by := x0, y0, x1, y1
		if !cerrada && (e.Cap == 2 || fino && e.Cap == 1) {
			ex, ey := dx/ln*hw, dy/ln*hw
			if e.Cap == 1 {
				// Tan fino, del semicírculo solo cuenta su área: un rectángulo que mide lo mismo.
				ex, ey = ex*math.Pi/4, ey*math.Pi/4
			}
			if k == 0 {
				ax, ay = ax-ex, ay-ey
			}
			if k == segs-1 {
				bx, by = bx+ex, by+ey
			}
		}
		poligono(l, m, []float64{ax + nx, ay + ny, bx + nx, by + ny, bx - nx, by - ny, ax - nx, ay - ny})
	}
	if fino {
		return
	}
	// Uniones.
	join := func(k int) {
		i := (k + n - 1) % n
		j := (k + 1) % n
		px, py := pts[2*k], pts[2*k+1]
		d0x, d0y := px-pts[2*i], py-pts[2*i+1]
		d1x, d1y := pts[2*j]-px, pts[2*j+1]-py
		l0, l1 := math.Hypot(d0x, d0y), math.Hypot(d1x, d1y)
		if l0 == 0 || l1 == 0 {
			return
		}
		d0x, d0y, d1x, d1y = d0x/l0, d0y/l0, d1x/l1, d1y/l1
		cruz := d0x*d1y - d0y*d1x
		if math.Abs(cruz) < 1e-12 && d0x*d1x+d0y*d1y > 0 {
			return
		}
		switch e.Join {
		case 1:
			circulo(l, m, px, py, hw, esc)
		default:
			// Lado exterior.
			s := 1.0
			if cruz > 0 {
				s = -1
			}
			n0x, n0y := -d0y*hw*s, d0x*hw*s
			n1x, n1y := -d1y*hw*s, d1x*hw*s
			if e.Join == 0 {
				cosT := d0x*d1x + d0y*d1y
				// razón de inglete = 1/sin(theta/2), con theta el ángulo entre los segmentos
				sinMedio := math.Sqrt(max(0, (1-cosT)/2))
				_ = sinMedio
				cosMedio := math.Sqrt(max(0, (1+cosT)/2))
				if cosMedio > 1e-9 && 1/cosMedio <= e.Inglete {
					// Punto del inglete: bisectriz de las normales.
					bx, by := n0x+n1x, n0y+n1y
					bl := math.Hypot(bx, by)
					if bl > 0 {
						d := hw / cosMedio
						mx, my := px+bx/bl*d, py+by/bl*d
						poligono(l, m, []float64{px, py, px + n0x, py + n0y, mx, my, px + n1x, py + n1y})
						return
					}
				}
			}
			poligono(l, m, []float64{px, py, px + n0x, py + n0y, px + n1x, py + n1y})
		}
	}
	if cerrada {
		for k := 0; k < n; k++ {
			join(k)
		}
	} else {
		for k := 1; k < n-1; k++ {
			join(k)
		}
		if e.Cap == 1 {
			circulo(l, m, pts[0], pts[1], hw, esc)
			circulo(l, m, pts[2*n-2], pts[2*n-1], hw, esc)
		}
	}
}
