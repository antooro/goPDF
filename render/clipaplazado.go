package render

import (
	"math"
	"os"
	"runtime"
	"sort"
	"sync/atomic"
)

// Recortes aplazados. Cada recorte de intervalos (ver clipspans.go) se aplica fila a fila sin mirar las
// demás filas, y la pintura aplazada que libera (el anillo que queda fuera) también cae en su fila. Así que
// una cadena de recortes seguidos se puede apuntar y aplicar después de una vez, repartiendo las filas entre
// los núcleos: cada franja aplica todas las intersecciones, en orden, a sus filas. Las cuentas de cada
// subfila son las mismas que en serie y en el mismo orden, así que el resultado es idéntico.

var sinClipAplazado = os.Getenv("GOPDF_SINCLIPAPLAZADO") != ""

// opRecorte es una intersección pendiente.
type opRecorte struct {
	ps       []Polilinea // trazado aplanado, en píxeles (copia propia)
	lim      IRect
	parImpar bool
	pp       *pinturaPend // si no es nil, lo que se pierde se suma a su acumulador con el color de entonces
	color    [3]float32

	// Calculado por preparar. Un polígono monótono en y (ver tramosMonotono) recorrido desde su vértice
	// más bajo kmin: las aristas [0, nu) del recorrido suben y las [nu, m) bajan.
	miny, maxy float64
	mono       bool
	kmin, nu   int
}

// preparar calcula lo que cada franja necesita de op para no recorrer todo el trazado.
func (op *opRecorte) preparar() {
	op.miny, op.maxy = math.Inf(1), math.Inf(-1)
	for _, p := range op.ps {
		for k := 1; k < len(p.P); k += 2 {
			op.miny = min(op.miny, p.P[k])
			op.maxy = max(op.maxy, p.P[k])
		}
	}
	if len(op.ps) != 1 {
		return
	}
	P := op.ps[0].P
	m := len(P) / 2
	if m < 3 {
		return
	}
	for _, v := range P {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return
		}
	}
	// Los mismos cambios de sentido que cuenta tramosMonotono: tiene que haber exactamente dos.
	cambios, prev, primero := 0, 0, 0
	kmin := 0
	for k := 0; k < m; k++ {
		if P[2*k+1] < P[2*kmin+1] {
			kmin = k
		}
		j := (k + 1) % m
		d := 0
		if P[2*j+1] > P[2*k+1] {
			d = 1
		} else if P[2*j+1] < P[2*k+1] {
			d = -1
		}
		if d == 0 {
			continue
		}
		if prev == 0 {
			primero = d
		} else if d != prev {
			cambios++
		}
		prev = d
	}
	if prev != 0 && prev != primero {
		cambios++
	}
	if cambios != 2 {
		return
	}
	nu := m
	for j := 0; j < m; j++ {
		k := (kmin + j) % m
		if P[2*((k+1)%m)+1] < P[2*k+1] {
			nu = j
			break
		}
	}
	op.mono, op.kmin, op.nu = true, kmin, nu
}

// tramosOp son los intervalos de op en las subfilas [lo, hi): lo mismo que tramosDeTrazado, pero en un
// polígono monótono solo mira las aristas que cruzan esas subfilas (búsqueda binaria en cada lado).
func tramosOp(op *opRecorte, lo, hi int, t *tramos) *tramos {
	if !op.mono {
		return tramosDeTrazado(op.ps, op.lim, op.parImpar, lo, hi, t)
	}
	P, lim := op.ps[0].P, op.lim
	m := len(P) / 2
	sy0 := max(int(math.Ceil(op.miny*SUB-0.5)), lim.Y0*SUB, lo)
	sy1 := min(int(math.Ceil(op.maxy*SUB-0.5)), lim.Y1*SUB, hi)
	t.sy0, t.sy1 = sy0, max(sy0, sy1)
	n := t.sy1 - t.sy0
	if cap(t.ini) >= n+1 {
		t.ini = t.ini[:n+1]
	} else {
		t.ini = make([]int32, n+1)
	}
	t.ini[0] = 0
	t.iv = t.iv[:0]
	if n == 0 {
		return t
	}
	if cap(t.iv) >= 2*n {
		t.iv = t.iv[:2*n]
	} else {
		t.iv = make([]float64, 2*n)
	}
	nada := math.NaN()
	for k := range t.iv {
		t.iv[k] = nada
	}
	sy1 = t.sy1
	y := func(j int) float64 { return P[2*((op.kmin+j)%m)+1] } // y del vértice j del recorrido
	sub := func(v float64) int { return int(math.Ceil(v*SUB - 0.5)) }
	arista := func(j int) { // la misma cuenta que tramosMonotono para la arista j del recorrido
		k := (op.kmin + j) % m
		jj := (k + 1) % m
		x0, y0, x1, y1 := P[2*k], P[2*k+1], P[2*jj], P[2*jj+1]
		lado := 0
		if y0 > y1 {
			x0, y0, x1, y1 = x1, y1, x0, y0
			lado = 1
		}
		a := max(sub(y0), sy0)
		b := min(sub(y1), sy1)
		if a >= b {
			return
		}
		dxdy := (x1 - x0) / (y1 - y0)
		iv := t.iv[2*(a-sy0)+lado : 2*(b-sy0-1)+lado+1]
		for i := 0; i < len(iv); i += 2 {
			yc := (float64(a+i>>1) + 0.5) / SUB
			iv[i] = x0 + (yc-y0)*dxdy
		}
	}
	nu := op.nu
	// Lado que sube: y(j) crece con j.
	ja := sort.Search(nu, func(j int) bool { return sub(y(j+1)) > sy0 })
	jb := sort.Search(nu, func(j int) bool { return sub(y(j)) >= sy1 })
	for j := ja; j < jb; j++ {
		arista(j)
	}
	// Lado que baja: y(j) decrece con j.
	ja = nu + sort.Search(m-nu, func(i int) bool { return sub(y(nu+i+1)) < sy1 })
	jb = nu + sort.Search(m-nu, func(i int) bool { return sub(y(nu+i)) <= sy0 })
	for j := ja; j < jb; j++ {
		arista(j)
	}
	lx0, lx1 := float64(lim.X0), float64(lim.X1)
	w := 0
	fin := t.ini[1 : n+1]
	for k := range fin {
		f := t.iv[2*k : 2*k+2 : 2*k+2]
		x0, x1 := max(min(f[0], f[1]), lx0), min(max(f[0], f[1]), lx1)
		if x1 > x0 { // falso también con NaN
			d := t.iv[w : w+2 : w+2]
			d[0], d[1] = x0, x1
			w += 2
		}
		fin[k] = int32(w)
	}
	t.iv = t.iv[:w]
	return t
}

// Tope de lo apuntado: al pasarlo se aplica (memoria acotada).
const (
	maxOpsRecorte  = 1 << 15
	maxPtosRecorte = 1 << 22
)

// aplazar apunta la intersección del recorte con ps (que se copia) y estrecha R a una caja que la contiene.
func (rc *Recorte) aplazar(ps []Polilinea, lim IRect, parImpar bool, pp *pinturaPend) {
	n := 0
	for _, p := range ps {
		n += len(p.P)
	}
	buf := make([]float64, 0, n)
	cp := make([]Polilinea, len(ps))
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i, p := range ps {
		ini := len(buf)
		buf = append(buf, p.P...)
		cp[i] = p
		cp[i].P = buf[ini:len(buf):len(buf)]
		for k := 0; k+1 < len(p.P); k += 2 {
			x0, x1 = min(x0, p.P[k]), max(x1, p.P[k])
			y0, y1 = min(y0, p.P[k+1]), max(y1, p.P[k+1])
		}
	}
	op := opRecorte{ps: cp, lim: lim, parImpar: parImpar, pp: pp}
	if pp != nil {
		op.color = pp.color
	}
	rc.mu.Lock()
	rc.ops = append(rc.ops, op)
	rc.nPtos += n
	lleno := len(rc.ops) >= maxOpsRecorte || rc.nPtos >= maxPtosRecorte
	rc.mu.Unlock()
	rc.olvidarCov()
	rc.holgada = IRect{}
	// Caja que contiene el resultado: la de antes con la del trazado (en píxeles enteros, hacia fuera).
	if x0 <= x1 && !math.IsNaN(x0+y0+x1+y1) {
		caja := IRect{int(math.Floor(max(x0, -1e9))), int(math.Floor(max(y0, -1e9))),
			int(math.Ceil(min(x1, 1e9))), int(math.Ceil(min(y1, 1e9)))}
		rc.R = rc.R.Interseca(caja)
	} else {
		rc.R = IRect{}
	}
	if lleno {
		rc.tramos()
	}
}

// tramos aplica las intersecciones pendientes y devuelve los intervalos del recorte.
func (rc *Recorte) tramos() *tramos {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.ops) == 0 {
		return rc.tr
	}
	rc.tr = aplicarOps(rc.tr, rc.ops)
	clear(rc.ops)
	rc.ops = rc.ops[:0]
	rc.nPtos = 0
	rc.repuesto = nil
	if r := rc.tr.caja(); r != rc.R {
		rc.R, rc.holgada = r, rc.R
	}
	return rc.tr
}

// aplicarOps devuelve base ∩ ops[0] ∩ ops[1] ∩ ..., por franjas de filas en paralelo. base no se toca.
func aplicarOps(base *tramos, ops []opRecorte) *tramos {
	// Franjas de píxeles enteros (las subfilas de un píxel, juntas: la pintura aplazada se suma por píxel).
	py0, py1 := divAbajo(base.sy0, SUB), divAbajo(base.sy1+SUB-1, SUB)
	alto := py1 - py0
	if alto <= 0 {
		return &tramos{sy0: base.sy0, sy1: base.sy0, ini: []int32{0}}
	}
	nf := min(alto, 4*runtime.NumCPU())
	res := make([]*tramos, nf)
	// Preparar las operaciones, también en paralelo.
	var sigOp atomic.Int64
	prep := func() {
		for {
			i := int(sigOp.Add(256)) - 256
			if i >= len(ops) {
				return
			}
			for k := i; k < min(i+256, len(ops)); k++ {
				ops[k].preparar()
			}
		}
	}
	hilos := min(runtime.NumCPU(), nf)
	hecho := make(chan struct{}, hilos)
	for h := 1; h < hilos; h++ {
		go func() {
			prep()
			hecho <- struct{}{}
		}()
	}
	prep()
	for h := 1; h < hilos; h++ {
		<-hecho
	}
	var sig atomic.Int32
	trabajar := func() {
		var a, b, tmp tramos
		for {
			f := int(sig.Add(1)) - 1
			if f >= nf {
				return
			}
			ya, yb := py0+alto*f/nf, py0+alto*(f+1)/nf
			sya, syb := max(ya*SUB, base.sy0), min(yb*SUB, base.sy1)
			// Copia de las filas de base de la franja.
			cur := &a
			cur.sy0, cur.sy1 = sya, max(sya, syb)
			cur.ini = append(cur.ini[:0], 0)
			cur.iv = cur.iv[:0]
			for sy := cur.sy0; sy < cur.sy1; sy++ {
				cur.iv = append(cur.iv, base.fila(sy)...)
				cur.ini = append(cur.ini, int32(len(cur.iv)))
			}
			otro := &b
			for i := range ops {
				op := &ops[i]
				// Solo las subfilas en las que queda algo.
				lo, hi := cur.sy0, cur.sy1
				for lo < hi && cur.ini[lo-cur.sy0] == cur.ini[lo-cur.sy0+1] {
					lo++
				}
				for hi > lo && cur.ini[hi-1-cur.sy0] == cur.ini[hi-cur.sy0] {
					hi--
				}
				if lo >= hi {
					break // vacío: las intersecciones que faltan no cambian nada ni quitan nada
				}
				nuevo := tramosOp(op, lo, hi, &tmp)
				var quitado func(sy int, x0, x1 float64)
				if pp := op.pp; pp != nil {
					col := op.color
					quitado = func(sy int, x0, x1 float64) { sumarTramo(pp.acc, pp.r, sy, x0, x1, col) }
				}
				otro = intersecar(cur, nuevo, otro, quitado)
				cur, otro = otro, cur
			}
			// Guardar una copia compacta de la franja (cur y otro se reutilizan en la siguiente).
			t := &tramos{sy0: sya, sy1: max(sya, syb)}
			t.ini = make([]int32, 0, t.sy1-t.sy0+1)
			t.ini = append(t.ini, 0)
			for sy := t.sy0; sy < t.sy1; sy++ {
				t.iv = append(t.iv, cur.fila(sy)...)
				t.ini = append(t.ini, int32(len(t.iv)))
			}
			res[f] = t
			a, b = *cur, *otro
		}
	}
	for h := 1; h < hilos; h++ {
		go func() {
			trabajar()
			hecho <- struct{}{}
		}()
	}
	trabajar()
	for h := 1; h < hilos; h++ {
		<-hecho
	}
	// Juntar las franjas.
	out := &tramos{sy0: base.sy0, sy1: base.sy1}
	n := 0
	for _, t := range res {
		n += len(t.iv)
	}
	out.iv = make([]float64, 0, n)
	out.ini = make([]int32, 0, base.sy1-base.sy0+1)
	out.ini = append(out.ini, 0)
	for _, t := range res {
		for sy := t.sy0; sy < t.sy1; sy++ {
			out.iv = append(out.iv, t.fila(sy)...)
			out.ini = append(out.ini, int32(len(out.iv)))
		}
	}
	return out
}
