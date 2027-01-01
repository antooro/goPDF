package render

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Cobertura es una máscara densa de valores en [0, 1] sobre el rectángulo R (fila a fila).
type Cobertura struct {
	R IRect
	A []float32
	// Fil, si no es nil, da para cada fila el intervalo [a, b] (relativo a R.X0) fuera del cual la cobertura
	// es cero. Sirve para no recorrer la caja entera de figuras finas y en diagonal.
	Fil []int32
	// retenida: la usa una grabación (ver Lienzo.grab), no vuelve al pool. La de un recorte la pueden retener varios hilos.
	retenida atomic.Bool
	// En la de un recorte, lo que había en su borde; en otra, el recorte por el que ya está multiplicada (ver bordes.go).
	fb  *fondoBorde
	rec *Cobertura
	// llenas, si no es nil: por cada fila, un tramo [x0, x1) cubierto entero.
	llenas [][2]int32
}

func (c *Cobertura) retener() {
	if c != nil {
		c.retenida.Store(true)
		c.rec.retener()
	}
}

// areaFilas suma la anchura de los intervalos de cada fila.
func areaFilas(rng []int32) int {
	t := 0
	for y := 0; 2*y+1 < len(rng); y++ {
		if a, b := rng[2*y], rng[2*y+1]; a <= b {
			t += int(b-a) + 1
		}
	}
	return t
}

// Util es el número de píxeles que pueden tener cobertura.
func (c *Cobertura) Util() int {
	if c.Fil == nil {
		return c.R.W() * c.R.H()
	}
	return areaFilas(c.Fil)
}

func rangosVacios(h int) []int32 {
	r := make([]int32, 2*h)
	for i := 0; i < h; i++ {
		r[2*i], r[2*i+1] = 1<<30, -1
	}
	return r
}

// devolverAcc deja a cero lo tocado del acumulador y lo devuelve al pool.
func devolverAcc(acc []float32, rng []int32, w int) {
	st := w + 2
	for y := 0; 2*y+1 < len(rng); y++ {
		a, b := int(rng[2*y]), int(rng[2*y+1])
		if a > b {
			continue
		}
		clear(acc[y*st+a : y*st+min(st, b+1)])
	}
	poolAcc.Put(acc[:0])
}

// Lineas es una lista de segmentos en coordenadas de dispositivo: x0 y0 x1 y1 seguidos.
type Lineas struct {
	// Si recortada, lo de fuera de las filas [vy0, vy1) está resumido (ver plumaTrazo.soltar), con resumidos segmentos menos.
	recortada bool
	vy0, vy1  float64
	resumidos int
	// Lo que subía y bajaba lo resumido de más, y entre qué filas iba.
	altoResumido, yRes0, yRes1 float64
	S                          []float64
	MinX, MinY, MaxX, MaxY     float64
	// Trozos: más segmentos, que van detrás de S y en este orden (los contornos de un trazo enorme hechos
	// en paralelo, sin copiarlos a S). Solo los lee el rasterizador; quien encola mira NSegs.
	Trozos [][]float64
	limpio []float64 // memoria de trabajo de trazarPoli
	// directa: si no es nil, los segmentos se suman ahí en vez de añadirse (ver trazarDirecto).
	directa *areasDirectas
	// pisa: son de un trazo corto que quizá se pisa a sí mismo (ver trazosolape.go).
	pisa bool
}

// NSegs: número de segmentos, con los de los trozos.
func (l *Lineas) NSegs() int {
	n := len(l.S) / 4
	for _, t := range l.Trozos {
		n += len(t) / 4
	}
	return n
}

// listas: S y los trozos, en orden.
func (l *Lineas) listas() [][]float64 {
	if len(l.Trozos) == 0 {
		return [][]float64{l.S}
	}
	return append([][]float64{l.S}, l.Trozos...)
}

func NuevasLineas() *Lineas {
	return &Lineas{MinX: math.Inf(1), MinY: math.Inf(1), MaxX: math.Inf(-1), MaxY: math.Inf(-1)}
}

func (l *Lineas) Add(x0, y0, x1, y1 float64) {
	if y0 == y1 {
		// Las horizontales no aportan área, pero sí caja (para trazos finos da igual).
		return
	}
	if math.IsNaN(x0+y0+x1+y1) || math.IsInf(x0+y0+x1+y1, 0) {
		return
	}
	l.S = append(l.S, x0, y0, x1, y1)
	l.MinX = min(l.MinX, x0, x1)
	l.MaxX = max(l.MaxX, x0, x1)
	l.MinY = min(l.MinY, y0, y1)
	l.MaxY = max(l.MaxY, y0, y1)
}

// Reiniciar vacía las líneas conservando la memoria.
func (l *Lineas) Reiniciar() *Lineas {
	l.S = l.S[:0]
	clear(l.Trozos)
	l.Trozos = l.Trozos[:0]
	l.pisa, l.recortada, l.resumidos = false, false, 0
	l.altoResumido, l.yRes0, l.yRes1 = 0, math.Inf(1), math.Inf(-1)
	l.MinX, l.MinY, l.MaxX, l.MaxY = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	return l
}

var poolCov almacenPix // todos a cero

// pedirCov da un búfer de cobertura a cero. Lo que vuelve al pool vuelve a cero (ver Soltar).
func pedirCov(n int) []float32 {
	if n < 1<<14 {
		return make([]float32, n) // las pequeñas (glifos) no pasan por el pool
	}
	if b := poolCov.tomar(n); b != nil {
		return b
	}
	// Capacidad redondeada a potencia de dos: así las coberturas de tamaños parecidos se reutilizan.
	c := 1 << 14
	for c < n {
		c <<= 1
	}
	return make([]float32, n, c)
}

// Soltar devuelve la memoria de una cobertura que ya no se va a usar.
func (c *Cobertura) Soltar() {
	if c == nil || c.retenida.Load() || cap(c.A) < 1<<14 {
		return
	}
	w := c.R.W()
	if c.Fil == nil || len(c.Fil) != 2*c.R.H() {
		clear(c.A)
	} else {
		for y := 0; y < c.R.H(); y++ {
			a, b := int(c.Fil[2*y]), int(c.Fil[2*y+1])
			if a <= b {
				clear(c.A[y*w+a : y*w+min(w, b+1)])
			}
		}
	}
	poolCov.guardar(c.A)
	c.A = nil
}

// resumir apunta que un segmento de y0 a y1 no se guarda.
func (l *Lineas) resumir(y0, y1 float64) {
	l.resumidos++
	l.altoResumido += math.Abs(y1 - y0)
	l.yRes0, l.yRes1 = min(l.yRes0, y0, y1), max(l.yRes1, y0, y1)
}

// largo: los segmentos de S, con los que se han resumido.
func (l *Lineas) largo() int { return len(l.S)/4 + l.resumidos }

func (l *Lineas) Caja() Rect { return Rect{l.MinX, l.MinY, l.MaxX, l.MaxY} }

func (l *Lineas) Vacia() bool { return len(l.S) == 0 && len(l.Trozos) == 0 }

var poolAcc = sync.Pool{}

func pedirAcc(n int) []float32 {
	if v := poolAcc.Get(); v != nil {
		b := v.([]float32)
		if cap(b) >= n {
			// Lo que vuelve al pool vuelve a cero (ver devolverAcc).
			return b[:n]
		}
	}
	return make([]float32, n)
}

// Rasterizar calcula la cobertura de las líneas dentro de lim, con la regla no nula o par-impar.
func Rasterizar(l *Lineas, lim IRect, parImpar bool) *Cobertura {
	m := modoNoNulo
	if parImpar {
		m = modoParImpar
	}
	return RasterizarModo(l, lim, m)
}

const (
	modoNoNulo = iota
	modoParImpar
	// modoDensidad: la suma de áreas se toma como densidad de muchos subtrazados finos e independientes
	// (cobertura 1 - e^-a), que es lo que se ve cuando miles de figuras menores que un píxel se solapan.
	modoDensidad
	// modoTrazoPisado: no nulo, y luego se quita lo que cuenta de más donde se pisan las líneas (ver trazosolape.go).
	modoTrazoPisado
)

func RasterizarModo(l *Lineas, lim IRect, modo int) *Cobertura {
	parImpar := modo
	if l.Vacia() {
		return nil
	}
	r := l.Caja().Pixeles()
	r.X1++ // la última columna puede recibir área
	r = r.Interseca(lim)
	if r.Vacio() {
		return nil
	}
	w, h := r.W(), r.H()
	cov := &Cobertura{R: r, A: pedirCov(w * h)}
	// Para máscaras grandes repartimos por franjas horizontales.
	listas := l.listas()
	nseg := l.NSegs()
	trabajo := nseg*8 + w*h
	nw := runtime.NumCPU()
	// Lo que cuesta acumular es proporcional al perímetro en celdas, no a la caja: una línea diagonal fina
	// tiene una caja enorme y casi nada que hacer.
	perim := 0.0
	if trabajo >= 1<<20 && h >= 64 && nseg*8 < 1<<20 {
		// (con nseg·8 >= 2^20 el perímetro no cambia la decisión)
		for _, S := range listas {
			for k := 0; k+3 < len(S); k += 4 {
				perim += math.Abs(S[k+2]-S[k]) + math.Abs(S[k+3]-S[k+1])
			}
		}
	}
	if trabajo < 1<<20 || h < 64 || nw == 1 || float64(nseg)*8+perim*4 < 1<<20 {
		acc := pedirAcc((w + 2) * h)
		rng := rangosVacios(h)
		for _, S := range listas {
			acumular(S, acc, rng, float64(r.X0), float64(r.Y0), w, h, 0, h)
		}
		// Integrar sí escala con el área tocada: en paralelo si es mucha.
		paralelo(0, h, areaFilas(rng), func(ya, yb int) {
			integrar(acc, rng, cov.A, w, h, ya, yb, parImpar)
		})
		devolverAcc(acc, rng, w)
		cov.Fil = rng
		return cov
	}
	// Franjas: cada una recorre los segmentos que la cruzan.
	nf := nw * 4
	if nf > h {
		nf = h
	}
	alto := (h + nf - 1) / nf
	fil := make([]int32, 2*h)
	if nseg >= 1<<16 {
		rasterizarClasificado(listas, nseg, r, alto, cov, fil, modo, nw)
		cov.Fil = fil
		return cov
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, nw)
	for f := 0; f < nf; f++ {
		ya, yb := f*alto, min((f+1)*alto, h)
		if ya >= yb {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(f, ya, yb int) {
			defer wg.Done()
			defer func() { <-sem }()
			// Cada franja recorre todos los segmentos (acumular descarta deprisa los que no la cruzan), en
			// el mismo orden: sin repartir ni copiar nada antes.
			acc := pedirAcc((w + 2) * (yb - ya))
			rng := rangosVacios(yb - ya)
			acumular(l.S, acc, rng, float64(r.X0), float64(r.Y0+ya), w, yb-ya, 0, yb-ya)
			integrar(acc, rng, cov.A[ya*w:yb*w], w, yb-ya, 0, yb-ya, parImpar)
			devolverAcc(acc, rng, w)
			copy(fil[2*ya:2*yb], rng)
		}(f, ya, yb)
	}
	wg.Wait()
	cov.Fil = fil
	return cov
}

// rasterizarClasificado es el reparto por franjas para muchos segmentos: en vez de que cada franja
// recorra todos, primero se apunta (en paralelo, por piezas seguidas) qué segmentos cruza cada franja, y
// luego cada franja acumula solo los suyos, en el mismo orden relativo. Los que no la cruzan no le
// aportan nada (acumular los descarta), así que el resultado es idéntico.
func rasterizarClasificado(listas [][]float64, nseg int, r IRect, alto int, cov *Cobertura, fil []int32, modo, nw int) {
	w, h := r.W(), r.H()
	nf := (h + alto - 1) / alto
	type pieza struct {
		s   []float64
		cub [][]int32 // por franja, desplazamientos (en float64) de sus segmentos en s
	}
	objetivo := 4 * max(1<<14, nseg/(2*nw)+1)
	var piezas []*pieza
	for _, S := range listas {
		for a := 0; a+3 < len(S); a += objetivo {
			piezas = append(piezas, &pieza{s: S[a:min(len(S), a+objetivo)]})
		}
	}
	// Franja f: filas absolutas [Y0 + f·alto, Y0 + min((f+1)·alto, h)), las mismas que abajo.
	aya := func(f int) float64 { return float64(r.Y0 + f*alto) }
	ayb := func(f int) float64 { return float64(r.Y0 + min((f+1)*alto, h)) }
	var sig atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < min(nw, len(piezas)); g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(sig.Add(1)) - 1
				if i >= len(piezas) {
					return
				}
				pz := piezas[i]
				pz.cub = make([][]int32, nf)
				s := pz.s
				for k := 0; k+3 < len(s); k += 4 {
					lo, hi := min(s[k+1], s[k+3]), max(s[k+1], s[k+3])
					// La franja f cuenta si hi > aya(f) y lo < ayb(f) (como el filtro de acumular).
					fa := int(math.Floor((lo - float64(r.Y0)) / float64(alto)))
					fa = max(0, min(fa, nf-1))
					for fa > 0 && ayb(fa-1) > lo {
						fa--
					}
					for fa < nf && !(ayb(fa) > lo) {
						fa++
					}
					for f := fa; f < nf && aya(f) < hi; f++ {
						pz.cub[f] = append(pz.cub[f], int32(k))
					}
				}
			}
		}()
	}
	wg.Wait()
	sig.Store(0)
	for g := 0; g < min(nw, nf); g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				f := int(sig.Add(1)) - 1
				if f >= nf {
					return
				}
				ya, yb := f*alto, min((f+1)*alto, h)
				acc := pedirAcc((w + 2) * (yb - ya))
				rng := rangosVacios(yb - ya)
				for _, pz := range piezas {
					for _, k := range pz.cub[f] {
						acumular(pz.s[k:k+4], acc, rng, float64(r.X0), float64(r.Y0+ya), w, yb-ya, 0, yb-ya)
					}
				}
				integrar(acc, rng, cov.A[ya*w:yb*w], w, yb-ya, 0, yb-ya, modo)
				devolverAcc(acc, rng, w)
				copy(fil[2*ya:2*yb], rng)
			}
		}()
	}
	wg.Wait()
}

// minVarios: píxeles desde los que compensa ir de cuatro en cuatro. En los tramos de una forma diminuta, la llamada cuesta
// más de lo que ahorra.
const minVarios = 8

// integrar convierte las áreas acumuladas en cobertura, fila a fila.
func integrar(acc []float32, rng []int32, out []float32, w, h, ya, yb int, modo int) {
	st := w + 2
	for y := ya; y < yb; y++ {
		x0, x1 := 0, w
		if rng != nil {
			if rng[2*y] > rng[2*y+1] {
				continue
			}
			x0, x1 = int(rng[2*y]), min(w, int(rng[2*y+1])+1)
		}
		fila := acc[y*st+x0 : y*st+st]
		o := out[y*w+x0 : y*w+w]
		w := x1 - x0
		if modo == modoDensidad {
			var s float32
			for x := 0; x < w; x++ {
				s += fila[x]
				t := s
				if t < 0 {
					t = -t
				}
				o[x] = 1 - float32(math.Exp(-float64(t)))
			}
			continue
		}
		n, s := 0, float32(0)
		if w >= minVarios {
			n, s = integrarVarios(fila, o, w, modo == modoParImpar)
		}
		if modo == modoParImpar {
			for x := n; x < w; x++ {
				s += fila[x]
				t := s
				if t < 0 {
					t = -t
				}
				t = t - 2*float32(math.Floor(float64(t*0.5)))
				if t > 1 {
					t = 2 - t
				}
				o[x] = t
			}
		} else {
			for x := n; x < w; x++ {
				s += fila[x]
				t := s
				if t < 0 {
					t = -t
				}
				if t > 1 {
					t = 1
				}
				o[x] = t
			}
		}
	}
}

// areasDirectas: dónde se acumulan áreas (ver acumular): w x h píxeles desde (ox, oy).
type areasDirectas struct {
	acc          []float32
	rng          []int32
	ox, oy, w, h int
}

// maxFilamento: ancho en píxeles por debajo del que un segmento se suma como un filamento.
const maxFilamento = 1.0 / 64

// filamento suma un segmento de (x0, y0) a (x1, y1) tan estrecho que su contorno serían dos lados casi iguales que
// se restan: reparte su área entre los píxeles que cruza su eje, según el tramo que hay en cada uno. Se aparta de la
// cobertura exacta solo donde cambia de píxel, y muy poco. El signo es el que dejan los
// contornos de poligono (se suman en la misma rejilla).
//
// No vale para los que van casi a lo largo de una fila o columna: por el borde entre dos píxeles, su área se reparte
// entre los dos. Ver segmento.
func (g *areasDirectas) filamento(x0, y0, x1, y1, area float64) {
	x0, y0, x1, y1 = x0-float64(g.ox), y0-float64(g.oy), x1-float64(g.ox), y1-float64(g.oy)
	fw, fh := float64(g.w), float64(g.h)
	if !(x0 >= 0 && x1 >= 0 && y0 >= 0 && y1 >= 0 && x0 < fw && x1 < fw && y0 < fh && y1 < fh) {
		a, b := tramoVisible(x0, y0, x1, y1, &Rect{0, 0, fw, fh})
		if !(a < b) {
			return
		}
		dx, dy := x1-x0, y1-y0
		x0, y0, x1, y1 = x0+a*dx, y0+a*dy, x0+b*dx, y0+b*dy
		x0, x1 = clampf(x0, 0, fw), clampf(x1, 0, fw)
		y0, y1 = clampf(y0, 0, fh), clampf(y1, 0, fh)
		area *= b - a
	}
	cx, cy, fx, fy := int(x0), int(y0), int(x1), int(y1)
	if cx == fx && cy == fy {
		g.pixel(cx, cy, area)
		return
	}
	dx, dy := x1-x0, y1-y0
	// Los cortes con las columnas y con las filas, por orden: el siguiente de cada uno y cuánto hay entre dos.
	tx, ty, px, py := 2.0, 2.0, 0.0, 0.0
	sx, sy := 1, 1
	if cx != fx {
		px = 1 / math.Abs(dx)
		if dx > 0 {
			tx = (float64(cx+1) - x0) * px
		} else {
			sx = -1
			tx = (x0 - float64(cx)) * px
		}
	}
	if cy != fy {
		py = 1 / math.Abs(dy)
		if dy > 0 {
			ty = (float64(cy+1) - y0) * py
		} else {
			sy = -1
			ty = (y0 - float64(cy)) * py
		}
	}
	t := 0.0
	for n := (fx-cx)*sx + (fy-cy)*sy; n > 0; n-- {
		if tx < ty {
			g.pixel(cx, cy, area*(tx-t))
			t = tx
			tx += px
			cx += sx
		} else {
			g.pixel(cx, cy, area*(ty-t))
			t = ty
			ty += py
			cy += sy
		}
	}
	g.pixel(cx, cy, area*(1-t))
}

// rect suma el rectángulo derecho de esquinas opuestas (x0, y0) y (x1, y1): lo mismo que acumular sus dos lados
// verticales (los horizontales no aportan nada).
func (g *areasDirectas) rect(x0, y0, x1, y1 float64) {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	x0, x1 = max(x0-float64(g.ox), 0), min(x1-float64(g.ox), float64(g.w))
	y0, y1 = max(y0-float64(g.oy), 0), min(y1-float64(g.oy), float64(g.h))
	if !(x0 < x1 && y0 < y1) {
		return // fuera (o NaN)
	}
	a, b := int(x0), int(x1)
	fa, fb := float32(x0-float64(a)), float32(x1-float64(b))
	st := g.w + 2
	for y := int(y0); float64(y) < y1; y++ {
		d := float32(min(float64(y+1), y1) - max(float64(y), y0))
		q := g.rng[2*y : 2*y+2 : 2*y+2]
		q[0], q[1] = min(q[0], int32(a)), max(q[1], int32(b+1))
		f := g.acc[y*st+a : y*st+b+2]
		t, u := d*fa, d*fb
		f[0] -= d - t
		f[1] -= t
		f[b-a] += d - u
		f[b-a+1] += u
	}
}

// segmento suma el rectángulo de eje (ax, ay)-(bx, by) y media anchura (nx, ny), en el espacio de m, que en píxeles
// mide como mucho ancho a lo ancho. Falso si hay que hacerlo con su contorno.
func (g *areasDirectas) segmento(m Matriz, ax, ay, bx, by, nx, ny, ancho float64) bool {
	ux, uy := m.Aplicar(ax, ay)
	vx, vy := m.Aplicar(bx, by)
	dx, dy := math.Abs(vx-ux), math.Abs(vy-uy)
	if dx == 0 || dy == 0 {
		if m[1] == 0 && m[2] == 0 || m[0] == 0 && m[3] == 0 {
			px, py := m.Aplicar(ax+nx, ay+ny)
			qx, qy := m.Aplicar(bx-nx, by-ny)
			g.rect(px, py, qx, qy)
			return true
		}
		return false
	}
	if ancho > maxFilamento || min(dx, dy) < 8*ancho {
		return false
	}
	g.filamento(ux, uy, vx, vy, 2*math.Abs(((bx-ax)*ny-(by-ay)*nx)*m.Det()))
	return true
}

// pixel suma area a la cobertura de un píxel.
func (g *areasDirectas) pixel(x, y int, area float64) {
	if uint(x) >= uint(g.w) || uint(y) >= uint(g.h) {
		return
	}
	a := float32(area)
	f := g.acc[y*(g.w+2)+x:]
	f = f[:2:2]
	f[0] -= a
	f[1] += a
	q := g.rng[2*y : 2*y+2 : 2*y+2]
	q[0], q[1] = min(q[0], int32(x)), max(q[1], int32(x+1))
}

// acumular reparte el área con signo de cada segmento en acc (w+2 columnas por fila), relativo a (ox, oy).
// Solo se tocan las filas [ya, yb).
func acumular(segs []float64, acc []float32, rng []int32, ox, oy float64, w, h, ya, yb int) {
	fw := float64(w)
	// Filas [ya, yb) en coordenadas absolutas: un segmento entero por encima o por debajo no aporta nada.
	aya, ayb := float64(ya)+oy, float64(yb)+oy
	for k := 0; k+3 < len(segs); k += 4 {
		if sy0, sy1 := segs[k+1], segs[k+3]; (sy0 <= aya && sy1 <= aya) || (sy0 >= ayb && sy1 >= ayb) {
			continue
		}
		x0, y0 := segs[k]-ox, segs[k+1]-oy
		x1, y1 := segs[k+2]-ox, segs[k+3]-oy
		// Recorte horizontal: lo que queda a la izquierda se pega a x = 0; a la derecha, a x = w.
		if x0 < 0 && x1 < 0 {
			linea(acc, rng, w, ya, yb, 0, y0, 0, y1)
			continue
		}
		if x0 >= fw && x1 >= fw {
			// A la derecha: no cubre nada, pero lo de su izquierda sigue cubierto hasta el final de la fila.
			marcarDerecha(rng, w, ya, yb, y0, y1)
			continue
		}
		if (x0 < 0) != (x1 < 0) || (x0 > fw) != (x1 > fw) {
			// Partimos en los bordes.
			cortes := [4]float64{}
			nc := 0
			if (x0 < 0) != (x1 < 0) {
				cortes[nc] = (0 - x0) / (x1 - x0)
				nc++
			}
			if (x0 > fw) != (x1 > fw) {
				cortes[nc] = (fw - x0) / (x1 - x0)
				nc++
			}
			if nc == 2 && cortes[0] > cortes[1] {
				cortes[0], cortes[1] = cortes[1], cortes[0]
			}
			px, py := x0, y0
			for c := 0; c <= nc; c++ {
				t := 1.0
				if c < nc {
					t = cortes[c]
				}
				qx, qy := x0+(x1-x0)*t, y0+(y1-y0)*t
				mx := (px + qx) / 2
				if mx < 0 {
					linea(acc, rng, w, ya, yb, 0, py, 0, qy)
				} else if mx > fw {
					marcarDerecha(rng, w, ya, yb, py, qy)
				} else {
					linea(acc, rng, w, ya, yb, clampf(px, 0, fw), py, clampf(qx, 0, fw), qy)
				}
				px, py = qx, qy
			}
			continue
		}
		linea(acc, rng, w, ya, yb, x0, y0, x1, y1)
	}
}

func clampf(v, a, b float64) float64 {
	if v < a {
		return a
	}
	if v > b {
		return b
	}
	return v
}

// linea acumula un segmento ya recortado en horizontal (0 <= x <= w).
func linea(acc []float32, rng []int32, w, ya, yb int, x0, y0, x1, y1 float64) {
	if y0 == y1 {
		return
	}
	dir := float64(1)
	if y0 > y1 {
		dir = -1
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	fya, fyb := float64(ya), float64(yb)
	if y1 <= fya || y0 >= fyb {
		return
	}
	dxdy := (x1 - x0) / (y1 - y0)
	x := x0
	if y0 < fya {
		x += (fya - y0) * dxdy
		y0 = fya
	}
	if y1 > fyb {
		y1 = fyb
	}
	st, fw := w+2, float64(w)
	xr := x // por dónde sigue la recta; x va siempre dentro de [0, w], a salvo del redondeo del recorte horizontal
	x = min(max(x, 0), fw)
	yi0 := int(y0)
	yi1 := int(math.Ceil(y1))
	if x0 == x1 && yi1-yi0 > 2 {
		// Vertical: todas las filas que cruza enteras reciben lo mismo.
		xaf := math.Floor(x)
		i, xmf := int(xaf), x-xaf
		fila := func(y int, d float64) {
			if rng != nil {
				q := rng[2*y : 2*y+2 : 2*y+2]
				q[0], q[1] = min(q[0], int32(i)), max(q[1], int32(i+1))
			}
			q := acc[y*st+i : y*st+i+2 : y*st+i+2]
			q[0] += float32(d - d*xmf)
			q[1] += float32(d * xmf)
		}
		fila(yi0, (float64(yi0+1)-y0)*dir)
		fila(yi1-1, (y1-float64(yi1-1))*dir)
		a, b := float32(dir-dir*xmf), float32(dir*xmf)
		if rng != nil {
			for q := rng[2*(yi0+1) : 2*(yi1-1)]; len(q) >= 2; q = q[2:] {
				q[0], q[1] = min(q[0], int32(i)), max(q[1], int32(i+1))
			}
		}
		for k, fin := (yi0+1)*st+i, (yi1-1)*st+i; k < fin; k += st {
			q := (*[2]float32)(acc[k:])
			q[0] += a
			q[1] += b
		}
		return
	}
	for y := yi0; y < yi1; y++ {
		fy := float64(y)
		dy := min(fy+1, y1) - max(fy, y0)
		if dy <= 0 {
			continue
		}
		xn := min(max(xr+dxdy*dy, 0), fw)
		d := dy * dir
		xa, xb := min(x, xn), max(x, xn)
		xaf := math.Floor(xa)
		xai := int(xaf)
		xbc := math.Ceil(xb)
		xbi := int(xbc)
		// Celdas tocadas en esta fila: de xai a max(xbi, xai+1).
		if rng != nil {
			q := rng[2*y : 2*y+2 : 2*y+2]
			q[0], q[1] = min(q[0], int32(xai)), max(q[1], int32(max(xbi, xai+1)))
		}
		base := y * st
		if xbi <= xai+1 {
			xmf := 0.5*(x+xn) - xaf
			acc[base+xai] += float32(d - d*xmf)
			acc[base+xai+1] += float32(d * xmf)
		} else {
			s := 1 / (xb - xa)
			x0f := xa - xaf
			a0 := 0.5 * s * (1 - x0f) * (1 - x0f)
			x1f := xb - xbc + 1
			am := 0.5 * s * x1f * x1f
			acc[base+xai] += float32(d * a0)
			if xbi == xai+2 {
				acc[base+xai+1] += float32(d * (1 - a0 - am))
			} else {
				a1 := s * (1.5 - x0f)
				acc[base+xai+1] += float32(d * (a1 - a0))
				ds := float32(d * s)
				for xi := xai + 2; xi < xbi-1; xi++ {
					acc[base+xi] += ds
				}
				a2 := a1 + float64(xbi-xai-3)*s
				acc[base+xbi-1] += float32(d * (1 - a2 - am))
			}
			acc[base+xbi] += float32(d * am)
		}
		x, xr = xn, xn
	}
}

// marcarDerecha extiende hasta el final las filas que cruza un segmento descartado por estar a la derecha.
func marcarDerecha(rng []int32, w, ya, yb int, y0, y1 float64) {
	if rng == nil {
		return
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	a := max(ya, int(math.Floor(y0)))
	b := min(yb, int(math.Ceil(y1)))
	for y := a; y < b; y++ {
		rng[2*y+1] = int32(w + 1)
	}
}
