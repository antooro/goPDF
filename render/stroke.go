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
	fino      float64 // lo que mide la línea de ancho 0, si no es un píxel (ver puntoapunto.go)
	Cap, Join int
	Inglete   float64
	Guiones   []float64
	Fase      float64
	puntas    int // esquinas y remates del trazo entero (ver repartirCuerdas)
	// Con una pluma muy grande, las filas que se ven: lo que su contorno tenga del todo por encima o por debajo se resume.
	recorta  bool
	vy0, vy1 float64
}

// Trazar convierte el trazado en segmentos de relleno (regla no nula) en dispositivo. Devuelve también un
// factor de tinta: cuando el patrón de guiones es mucho más fino que un píxel, se dibuja la línea continua
// con la proporción de guion como alfa. Si se da lim, no hace falta lo que quede fuera.
func Trazar(t *Trazado, ctm Matriz, e Estilo, l *Lineas, lim ...IRect) float64 {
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
	pelo := ancho*escMin < 1e-9
	if pelo {
		ancho = max(e.fino, 1) / escMin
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
			if total*esc < 1.0/16 && !t.masCortos(16*total, total) {
				tinta = on / total
				if e.Cap != 0 {
					tinta = tintaConRemates(e.Guiones, total, ancho, e.Cap)
				}
				if e.Cap == 1 {
					e.Join = 1 // en las esquinas hay puntos redondos muy juntos
				}
			} else {
				conGuiones, totalG = true, total
			}
		}
	}
	// Por debajo de un cuarto de píxel, uniones y remates no aportan nada visible.
	finoDisp := hw*esc < 0.25
	t.giro = giroPluma(hw*esc, conGuiones)
	if t.giro > 0 && !pelo && !conGuiones && len(lim) > 0 && t.bordeLejos(ctm, hw, esc, lim[0]) {
		t.giro = giroCurva
	}
	plano := Identidad
	if pelo {
		// Mide un píxel en todas las direcciones, aunque ctm no estire por igual: se traza ya en píxeles.
		hw = max(e.fino, 1) / 2
		finoDisp = false
		t.giro = giroPluma(hw, conGuiones)
		if !conGuiones {
			plano, tol = ctm, 0.1
		}
	}
	t.agudas = t.giro == 0 && e.Join == 0 && e.Inglete > 2 && !finoDisp
	defer func() { t.giro, t.agudas = 0, false }()
	if nh := runtime.NumCPU(); !conGuiones && !sinTramos && len(t.Ops) >= 1<<17 && nh > 1 {
		if pelo {
			ctm, esc = Identidad, 1
		}
		trazarPorTramos(t, plano, hw, e, ctm, l, finoDisp, esc, tol, nh)
		return tinta
	}
	if hw*esc > plumaDisparate {
		tol = max(tol, hw*1e-4) // a esta escala, una décima de píxel es menos de lo que distinguen los números
	}
	if conGuiones {
		tol *= 0.2 // el largo de la curva decide dónde cae cada guion, y si una esquina cae dentro
	}
	ps := t.Aplanar(plano, tol)
	corto := len(ps) < maxSegsCorto && len(t.P) < 2*maxSegsCorto
	pisa := corto && puedePisarse(ps, hw)
	if conGuiones {
		var ver *Rect
		if inv, ok := ctm.Inversa(); ok && len(lim) > 0 {
			// Lo visible, en el espacio del trazado y con lo que puedan sobresalir los remates. Los ingletes no cuentan:
			// solo los hay en las puntas del segmento, y esos guiones se hacen siempre.
			r := lim[0]
			v := Rect{float64(r.X0) - 2, float64(r.Y0) - 2, float64(r.X1) + 2, float64(r.Y1) + 2}.Transformar(inv)
			m := 2 * hw
			ver = &Rect{v.X0 - m, v.Y0 - m, v.X1 + m, v.Y1 + m}
		}
		// Huecos que los remates tapan enteros, o casi (los redondos: menos de 0,02 píxeles de festón).
		tapa := 0.0
		if e.Cap == 2 && !pelo {
			tapa = 2 * hw
		} else if e.Cap == 1 && !pelo {
			tapa = min(2*hw, math.Sqrt(8*hw*0.02/esc))
		}
		enteras := ps
		limite := maxGuiones
		if hw*esc > plumaEnorme || ver == nil && len(lim) > 0 { // sin inversa todo se aplasta en una línea sin área
			limite /= 100
		} else if hw*esc > plumaGrande {
			limite = max(limite/100, int(float64(limite)*plumaGrande/(hw*esc)))
		}
		if !huecosTapados(ps, e, totalG, esc) {
			ps = aplicarGuiones(ps, e.Guiones, e.Fase, totalG, e.Cap, limite, tapa, hw, ver)
		}
		pisa = pisa || corto && (guionesPegados(e, 2*hw) || guionesEnEsquina(enteras, ps, 2*hw))
	}
	if pelo {
		if conGuiones {
			for _, p := range ps {
				for i := 0; i+1 < len(p.P); i += 2 {
					p.P[i], p.P[i+1] = ctm.Aplicar(p.P[i], p.P[i+1])
				}
			}
		}
		ctm, esc = Identidad, 1
	}
	e.repartirCuerdas(ps)
	if len(lim) > 0 && hw*esc > plumaGrande {
		e.recorta, e.vy0, e.vy1 = true, float64(lim[0].Y0)-1, float64(lim[0].Y1)+1
		l.recortada, l.vy0, l.vy1 = true, e.vy0, e.vy1
	}
	if nh := runtime.NumCPU(); len(ps) >= 4096 && nh > 1 {
		// Muchos subtrazados: cada hilo hace los contornos de un tramo seguido y luego se juntan en el
		// mismo orden que en secuencia (el rasterizado sale idéntico).
		// Con copias: las que captura otro hilo y cambian se piden aparte, y sería en todos los trazos.
		ps, hw, e, ctm, finoDisp, esc := ps, hw, e, ctm, finoDisp, esc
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
			lh := &partes[h]
			l.resumidos += lh.resumidos
			l.altoResumido += lh.altoResumido
			l.yRes0, l.yRes1 = min(l.yRes0, lh.yRes0), max(l.yRes1, lh.yRes1)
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
	l.pisa = false
	for _, p := range ps {
		trazarPoli(p, hw, e, ctm, l, finoDisp, esc)
	}
	l.pisa = l.pisa || pisa
	return tinta
}

// tintaConRemates da qué parte de la línea tapan unos guiones finísimos contando sus remates: cada uno se mete
// medio ancho en los huecos de al lado, y si el hueco es menor que el ancho puede no quedar nada de él.
func tintaConRemates(g []float64, total, ancho float64, remate int) float64 {
	vacio := 0.0
	n := len(g)
	if n%2 == 1 {
		n *= 2 // con una lista impar, a la segunda vuelta los guiones son huecos
	}
	for k := 1; k < n; k += 2 {
		h := g[k%len(g)]
		if h <= 0 {
			continue
		}
		tapado := min(h, ancho)
		if remate == 1 {
			// Dos semicírculos enfrentados: la media, a lo ancho, de lo que tapan del hueco.
			if u := h / ancho; u < 1 {
				tapado = ancho * (math.Asin(u) + u*math.Sqrt(1-u*u)) / 2
			} else {
				tapado = ancho * math.Pi / 4
			}
		}
		vacio += h - tapado
	}
	return max(0, min(1, 1-vacio/total))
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
func trazarPorTramos(t *Trazado, plano Matriz, hw float64, e Estilo, ctm Matriz, l *Lineas, fino bool, esc, tol float64, nh int) {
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
				out, buf = t.aplanarOps(ops[a:b], P[pa:pb], plano, tol, out[:0], buf[:0])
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

// tramosDirectos: en cuántas partes se reparte un trazo de trazarDirecto. Fijo, para que las sumas salgan igual con
// cualquier número de núcleos.
const tramosDirectos = 16

// trazarDirecto hace el contorno y la cobertura de un trazado enorme (dentro de r) sin guardar sus segmentos, que
// pueden ser cientos de MB: cada tramo acumula las áreas según hace los contornos, y al final se suman los tramos.
// Falso si el trazo no es de los que lo aprovechan, y entonces no ha hecho nada.
func trazarDirecto(t *Trazado, ctm Matriz, e Estilo, r IRect) (*Cobertura, bool) {
	esc, escMin := ctm.EscalaMax(), math.Sqrt(math.Abs(ctm.Det()))
	w, h := r.W(), r.H()
	if len(e.Guiones) > 0 || len(t.Ops) < 1<<19 || runtime.NumCPU() == 1 || r.Vacio() || (w+2)*h > len(t.Ops)*4 ||
		!(escMin > 0) || math.IsInf(esc, 0) || e.Ancho*escMin < 1e-9 {
		return nil, false
	}
	hw, tol := e.Ancho/2, 0.1/esc
	fino := hw*esc < 0.25
	t.giro = giroPluma(hw*esc, false)
	t.agudas = t.giro == 0 && e.Join == 0 && e.Inglete > 2 && !fino
	defer func() { t.giro, t.agudas = 0, false }()
	cortes, usa := t.tramos(tramosDirectos)
	nt := len(cortes) - 1
	accs, rngs := make([][]float32, nt), make([][]int32, nt)
	var wg sync.WaitGroup
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			ops, P := t.Ops[cortes[c]:cortes[c+1]], t.P[usa[c]:usa[c+1]]
			acc, rng := pedirAcc((w+2)*h), rangosVacios(h)
			accs[c], rngs[c] = acc, rng
			lh := NuevasLineas()
			lh.directa = &areasDirectas{acc: acc, rng: rng, ox: r.X0, oy: r.Y0, w: w, h: h}
			var out []Polilinea
			var buf []float64
			for a, pa := 0, 0; a < len(ops); {
				b := min(a+loteTramo/4, len(ops))
				for b < len(ops) && ops[b] != opMover {
					b++
				}
				pb := pa + numerosOps(ops[a:b])
				out, buf = t.aplanarOps(ops[a:b], P[pa:pb], Identidad, tol, out[:0], buf[:0])
				for k := 0; k < len(out); k += 256 {
					lh.S = lh.S[:0]
					for _, p := range out[k:min(k+256, len(out))] {
						trazarPoli(p, hw, e, ctm, lh, fino, esc)
					}
					acumular(lh.S, acc, rng, float64(r.X0), float64(r.Y0), w, h, 0, h)
				}
				a, pa = b, pb
			}
		}(c)
	}
	wg.Wait()
	cov := &Cobertura{R: r, A: pedirCov(w * h), Fil: rngs[0]}
	st := w + 2
	paralelo(0, h, w*h*nt, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			q := rngs[0][2*y : 2*y+2]
			d := accs[0][y*st : y*st+st]
			for c := 1; c < nt; c++ {
				x0, x1 := rngs[c][2*y], rngs[c][2*y+1]
				if x0 > x1 {
					continue
				}
				x1 = min(x1+1, int32(st-1))
				f := accs[c][y*st+int(x0) : y*st+int(x1)+1]
				o := d[x0:][:len(f)]
				for i, v := range f {
					o[i] += v
				}
				q[0], q[1] = min(q[0], x0), max(q[1], rngs[c][2*y+1])
			}
		}
		integrar(accs[0], rngs[0], cov.A, w, h, ya, yb, modoNoNulo)
	})
	for c := range accs {
		devolverAcc(accs[c], rngs[c], w)
	}
	return cov, true
}

// segsEstimados: floats de segmentos que dejan los contornos de ps (los dos lados de cada tramo, más la
// unión si no es fino), para reservar de una vez en vez de crecer copiando (la memoria que no se llega a
// tocar no cuesta nada).
func segsEstimados(ps []Polilinea, fino bool) int {
	n := 0
	for _, p := range ps {
		n += len(p.P) / 2
	}
	if fino {
		return 10*n + 64
	}
	return 16*n + 64
}

// minSalto: periodos seguidos fuera de lo visible a partir de los que se saltan sin cortar los guiones uno a uno.
const minSalto = 64

// tramoVisible da entre qué posiciones (0 a 1) del segmento está dentro de r; si no lo toca, da 1, 1.
func tramoVisible(x0, y0, x1, y1 float64, r *Rect) (float64, float64) {
	a, b := 0.0, 1.0
	for _, e := range [2][4]float64{{x0, x1 - x0, r.X0, r.X1}, {y0, y1 - y0, r.Y0, r.Y1}} {
		if e[1] == 0 {
			if e[0] < e[2] || e[0] > e[3] {
				return 1, 1
			}
			continue
		}
		p, q := (e[2]-e[0])/e[1], (e[3]-e[0])/e[1]
		a, b = max(a, min(p, q)), min(b, max(p, q))
	}
	if !(a < b) {
		return 1, 1
	}
	return a, b
}

// masCortos dice si hay subtrazados más cortos que largo, que no tienen tantos guiones como huecos porque cada uno empieza el
// patrón de nuevo, y si son una buena parte del trazo: así los guiones de periodo total que salen no son muchos más que los
// subtrazados.
func (t *Trazado) masCortos(largo, total float64) bool {
	const maxFinos = 1 << 18
	cortos, suma, este, p := 0.0, 0.0, 0.0, 0
	var x, y, sx, sy float64
	for i, op := range t.Ops {
		n := numerosOps(t.Ops[i : i+1])
		v := t.P[p : p+n]
		p += n
		if op == opMover {
			if este < largo {
				cortos += este
			}
			este = 0
			x, y = v[0], v[1]
			sx, sy = x, y
			continue
		}
		d := 0.0
		for k := 0; k+1 < len(v); k += 2 {
			d += math.Hypot(v[k]-x, v[k+1]-y)
			x, y = v[k], v[k+1]
		}
		if op == opCerrar {
			d = math.Hypot(sx-x, sy-y)
			x, y = sx, sy
		}
		este += d
		if suma += d; !(suma <= maxFinos*total) {
			return false
		}
	}
	if este < largo {
		cortos += este
	}
	return cortos > 0 && 8*cortos >= suma
}

// muchosGuiones: a partir de cuántos se mira si se ven (ver huecosTapados).
const muchosGuiones = 1 << 14

// huecosTapados dice si con remates redondos no queda a la vista ningún hueco entre los guiones: la línea es tan ancha que
// cada par de remates vecinos se juntan a menos de 1/16 de píxel del borde. Solo importa si son muchos, que cada uno sería
// un círculo enorme.
func huecosTapados(ps []Polilinea, e Estilo, total, esc float64) bool {
	if e.Cap != 1 {
		return false
	}
	hw := e.Ancho / 2
	for k := 1; k < 2*len(e.Guiones); k += 2 {
		g := e.Guiones[k%len(e.Guiones)] / 2
		if !(g < hw) || !((hw-math.Sqrt(hw*hw-g*g))*esc < 1.0/16) {
			return false
		}
	}
	largo := 0.0
	for _, p := range ps {
		for i := 0; i+3 < len(p.P); i += 2 {
			largo += math.Hypot(p.P[i+2]-p.P[i], p.P[i+3]-p.P[i+1])
		}
	}
	return largo > muchosGuiones*total
}

// maxGuiones: medios guiones que se hacen como mucho en un trazo. Con una pluma de más de plumaEnorme píxeles (de radio) nada
// queda lejos de ver y cada guion puede tapar la página, así que se hacen cien veces menos. Entre plumaGrande y ella, en
// proporción.
const (
	maxGuiones  = 5_000_000
	plumaGrande = 64
	plumaEnorme = 1 << 14
)

// aplicarGuiones corta las polilíneas en guiones. Los que caen lejos de ver (si no es nil) no se hacen, y los separados
// por un hueco de hasta tapa en una misma recta, van en uno: decenas de remates pisados saturarían
// los bordes. Salvo que los remates (de largo medio) que se quitan salgan de ella más que los que quedan.
func aplicarGuiones(ps []Polilinea, g []float64, fase, total float64, remate, limite int, tapa, medio float64, ver *Rect) []Polilinea {
	var out []Polilinea
	n := len(g)
	if n%2 == 1 {
		g = append(append([]float64{}, g...), g...)
		n *= 2
	}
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
		finSeg, finPos := -1, 0.0 // dónde acabó el último guion
		if on {
			cur = append(cur, pts[0], pts[1])
		}
		for i := 0; i+3 < len(pts); i += 2 {
			x0, y0, x1, y1 := pts[i], pts[i+1], pts[i+2], pts[i+3]
			lseg := math.Hypot(x1-x0, y1-y0)
			pos := 0.0
			if !(lseg < 1e14*total) {
				// Tan largo que sumar un guion a la posición no la mueve: no se corta.
				if on {
					cur = append(cur, x1, y1)
				}
				continue
			}
			va, vb := 0.0, lseg
			if ver != nil && lseg > minSalto*total {
				va, vb = tramoVisible(x0, y0, x1, y1, ver)
				va, vb = va*lseg, vb*lseg
			}
			for lseg-pos > restante {
				if !on && (pos < va || pos > vb) {
					// En un hueco y fuera de la vista: tantos periodos enteros como quepan hasta lo visible o el final.
					hasta := lseg
					if pos < va {
						hasta = va
					}
					if q := math.Floor((hasta-pos)/total) - 2; q >= minSalto {
						pos += q * total
					}
				}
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
					finSeg, finPos = i, pos
				} else if finSeg == i && pos-finPos <= tapa && (pos >= medio || len(out[len(out)-1].P) == 4) &&
					(finPos+medio <= lseg || pos+g[(k+1)%n] <= lseg) {
					u := len(out) - 1
					cur = out[u].P[:len(out[u].P)-2]
					out = out[:u]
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
	if fino && len(pts) == 4 && !p.Cerrada && e.Cap == 0 && l.directa != nil {
		// Lo más corriente en un dibujo: un segmento suelto. Sin copiar nada.
		dx, dy := pts[2]-pts[0], pts[3]-pts[1]
		if ln := math.Hypot(dx, dy); ln > 0 && l.directa.segmento(m, pts[0], pts[1], pts[2], pts[3], -dy/ln*hw, dx/ln*hw, 2*hw*esc) {
			return
		}
	}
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
			pl := nuevaPluma(l, m, hw, esc, &e)
			pl.circulo(pts[0], pts[1])
		}
		return
	}
	pl := nuevaPluma(l, m, hw, esc, &e)
	if l.directa != nil && 2*hw*esc <= maxFilamento {
		// Tan fino que las uniones no aportan nada visible: tramo a tramo, sin contorno.
		segs := n - 1
		if cerrada {
			segs = n
		}
		for k := range segs {
			j := (k + 1) % n
			seg := [4]float64{pts[2*k], pts[2*k+1], pts[2*j], pts[2*j+1]}
			ln := math.Hypot(seg[2]-seg[0], seg[3]-seg[1])
			dx, dy := (seg[2]-seg[0])/ln*hw, (seg[3]-seg[1])/ln*hw
			if !cerrada && e.Cap != 0 {
				sale := 1.0
				if e.Cap == 1 {
					sale = math.Pi / 4
				}
				if k == 0 {
					seg[0], seg[1] = seg[0]-dx*sale, seg[1]-dy*sale
				}
				if k == segs-1 {
					seg[2], seg[3] = seg[2]+dx*sale, seg[3]+dy*sale
				}
			}
			if !l.directa.segmento(m, seg[0], seg[1], seg[2], seg[3], -dy, dx, 2*hw*esc) {
				pl.linea(seg[:], false, 0)
			}
		}
		return
	}
	pl.linea(pts, cerrada, e.Cap)
}
