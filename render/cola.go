package render

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Cola de pintura por franjas.
//
// Muchos rellenos y trazos pequeños de un color liso, en modo normal y sin más recorte que un rectángulo,
// cuestan poco cada uno pero se pintan de uno en uno: ninguno da trabajo para repartirlo entre núcleos. En
// vez de pintarlos en el momento se guardan sus segmentos (o, si son diminutos, su cobertura ya calculada)
// en la cola del lienzo, y al vaciarla cada núcleo rasteriza y compone todos los elementos en orden dentro
// de su franja de filas. El orden de cada píxel es el mismo, así que el resultado también.
//
// La cola se vacía antes de cualquier otra cosa que lea o escriba el lienzo (ver vaciarCola).

type elemCola struct {
	r      IRect // píxeles que puede tocar (ya recortados por el límite)
	s0, s1 int32 // segmentos en cola.segs, o cobertura en cola.cel si celdas
	celdas bool
	poli   bool // s0, s1: vértices de un polígono diminuto en cola.segs (cobertura exacta por celda)
	fut    *futuroTrazo
	modo   uint8
	col    Solida
	alfa   float32
}

type colaFranjas struct {
	segs  []float64
	cel   []float32
	elems []elemCola
	coste int // segmentos por filas tocadas más píxeles: para decidir cuándo vaciar y si en paralelo
	// futuros: elementos que esperan un trazo hecho en otro hilo.
	futuros int
	// Índice por franjas (ver indexarFranjas): los elementos de la franja f son idx[ini[f]:ini[f+1]].
	ini, idx []int32
}

var sinCola = os.Getenv("GOPDF_SINCOLA") != ""

// sinColaAsinc: vaciar la cola llena en el momento, esperando a que se pinte (para comparar).
var sinColaAsinc = os.Getenv("GOPDF_SINCOLAASINC") != ""

const (
	maxSegsCola  = 4096    // elementos con más segmentos se pintan como siempre
	maxCosteCola = 1 << 24 // se vacía al pasar de aquí
)

// Colas ya pintadas, para reutilizar su memoria (las de las grabaciones, ver interpar.go). No es un
// sync.Pool: ese se vacía en cada recolección, y aquí se recoge a menudo.
var colasLibres struct {
	mu    sync.Mutex
	l     []*colaFranjas
	bytes int
}

func tomarCola() *colaFranjas {
	colasLibres.mu.Lock()
	defer colasLibres.mu.Unlock()
	if n := len(colasLibres.l); n > 0 {
		q := colasLibres.l[n-1]
		colasLibres.l = colasLibres.l[:n-1]
		colasLibres.bytes -= q.bytes()
		return q
	}
	// Nueva: con el tamaño de las que se han ido sellando, para no crecer a saltos desde cero.
	return &colaFranjas{segs: make([]float64, 0, tipicoSegs.Load()), elems: make([]elemCola, 0, tipicoElems.Load())}
}

// Tamaño de las colas selladas (ver sellar), como mucho maxTipico.
var tipicoSegs, tipicoElems atomic.Int64

const maxTipico = 4 << 20

func apuntarTipico(a *atomic.Int64, n int) {
	n = min(n, maxTipico)
	for {
		v := a.Load()
		if int64(n) <= v || a.CompareAndSwap(v, int64(n)) {
			return
		}
	}
}

func devolverCola(q *colaFranjas) {
	colasLibres.mu.Lock()
	if b := q.bytes(); colasLibres.bytes+b <= maxBytesColasLibres {
		colasLibres.l = append(colasLibres.l, q)
		colasLibres.bytes += b
	}
	colasLibres.mu.Unlock()
}

// maxBytesColasLibres: memoria que pueden guardar las colas libres (con las grabaciones de los trozos hay
// muchas a la vez; si no se guardan, cada una nueva vuelve a crecer desde cero).
const maxBytesColasLibres = 768 << 20

func (q *colaFranjas) bytes() int {
	return 8*cap(q.segs) + 4*cap(q.cel) + int(unsafe.Sizeof(elemCola{}))*cap(q.elems)
}

func (c *Lienzo) cola() *colaFranjas {
	if c.q == nil {
		c.q = tomarCola()
	}
	return c.q
}

// encolarLineas guarda un relleno de las líneas l dentro de lim. Falso si no se puede encolar (y entonces la
// cola ya está vacía, para que quien llama pinte directamente).
func (c *Lienzo) encolarLineas(l *Lineas, lim IRect, modo int, col Solida, alfa float32) bool {
	if sinCola || len(l.Trozos) > 0 || len(l.S)/4 > maxSegsCola || alfa <= 0 {
		c.vaciarCola()
		return false
	}
	if l.Vacia() {
		return true
	}
	r := l.Caja().Pixeles()
	r.X1++ // la última columna puede recibir área (como en RasterizarModo)
	r = r.Interseca(lim).Interseca(c.R)
	if r.Vacio() {
		return true
	}
	q := c.cola()
	s0 := len(q.segs)
	q.segs = append(q.segs, l.S...)
	q.elems = append(q.elems, elemCola{r: r, s0: int32(s0), s1: int32(len(q.segs)), modo: uint8(modo), col: col, alfa: alfa})
	// Cada franja que toca recorre todos sus segmentos; y luego hay que componer su área.
	q.coste += len(l.S)/4*(1+r.H()/16) + r.W()*r.H()
	if q.coste > maxCosteCola || len(q.segs) > 1<<24 {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarCeldas guarda una cobertura ya calculada (w x h celdas desde r.X0, r.Y0).
func (c *Lienzo) encolarCeldas(r IRect, cel []float32, col Solida, alfa float32) bool {
	if sinCola {
		return false
	}
	q := c.cola()
	s0 := len(q.cel)
	q.cel = append(q.cel, cel...)
	q.elems = append(q.elems, elemCola{r: r, s0: int32(s0), s1: int32(len(q.cel)), celdas: true, col: col, alfa: alfa})
	q.coste += 8 + len(cel)
	if q.coste > maxCosteCola || len(q.cel) > 1<<24 {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarPoligono guarda un polígono diminuto (como mucho 16 vértices, en píxeles del dispositivo) que
// cubre los píxeles r; al vaciar la cola, cada franja calcula su cobertura exacta con areaEnCelda.
func (c *Lienzo) encolarPoligono(r IRect, p []float64, col Solida, alfa float32) bool {
	if sinCola || len(p) > 32 || r.W() > 4 || r.H() > 4 {
		return false
	}
	q := c.cola()
	s0 := len(q.segs)
	q.segs = append(q.segs, p...)
	q.elems = append(q.elems, elemCola{r: r, s0: int32(s0), s1: int32(len(q.segs)), poli: true, col: col, alfa: alfa})
	q.coste += 8 + 16*r.W()*r.H()
	if q.coste > maxCosteCola || len(q.segs) > 1<<24 {
		c.vaciarColaAsinc()
	}
	return true
}

// futuroTrazo: la cobertura de un trazo que se está haciendo en otro hilo (ver trazarAparte).
type futuroTrazo struct {
	listo chan struct{}
	cov   *Cobertura
	tinta float32
}

// encolarFuturo guarda un trazo que pinta fut.cov (cuando esté) con col y alfa·fut.tinta dentro de lim.
func (c *Lienzo) encolarFuturo(fut *futuroTrazo, lim IRect, col Solida, alfa float32) bool {
	if sinCola {
		return false
	}
	r := lim.Interseca(c.R)
	if r.Vacio() {
		return false
	}
	q := c.cola()
	q.elems = append(q.elems, elemCola{r: r, fut: fut, col: col, alfa: alfa})
	q.coste += r.W() * r.H()
	q.futuros++
	if q.futuros > 64 {
		c.vaciarColaAsinc()
	}
	return true
}

// trabajoFranja: memoria de cada núcleo al vaciar.
type trabajoFranja struct {
	acc []float32
	rng []int32
	cov []float32
	// Memoria de trabajo de areaEnCelda: cada recorte por un lado de la celda como mucho duplica los
	// vértices: 16 → 256, caben. Aquí y no en la pila: no hace falta ponerla a cero en cada elemento.
	ta, tb [512]float64
}

var poolFranja sync.Pool

// pendiente: hay colas por pintar (sin contar la que está en vuelo).
func (c *Lienzo) pendiente() bool {
	return len(c.qLista) > 0 || (c.q != nil && len(c.q.elems) > 0)
}

// tomarPendiente devuelve, en orden, las colas por pintar, y deja el lienzo sin ninguna.
func (c *Lienzo) tomarPendiente() []*colaFranjas {
	l := c.qLista
	c.qLista = nil
	if c.q != nil && len(c.q.elems) > 0 {
		l = append(l, c.q)
		c.q = nil
	}
	return l
}

// vaciarCola pinta todo lo encolado, también lo que se esté pintando en otro hilo, y espera a que esté.
func (c *Lienzo) vaciarCola() {
	if c == nil {
		return
	}
	if c.grab != nil {
		c.sellar()
		return
	}
	c.esperarVuelo()
	if !c.pendiente() {
		return
	}
	qs := c.tomarPendiente()
	c.pintarColas(qs)
	for _, q := range qs {
		devolverCola(q)
	}
}

// vaciarColaAsinc entrega lo encolado a otro hilo para que lo pinte y deja una cola vacía para seguir
// encolando. Como mucho hay una tanda en vuelo: la siguiente espera a que acabe (cada píxel sigue
// recibiendo los elementos en orden). Lo que lea o escriba el lienzo por otro camino pasa antes por
// vaciarCola.
func (c *Lienzo) vaciarColaAsinc() {
	if c.grab != nil {
		c.sellar()
		return
	}
	if sinColaAsinc {
		c.vaciarCola()
		return
	}
	c.esperarVuelo()
	if !c.pendiente() {
		return
	}
	c.lanzarColas(c.tomarPendiente())
}

// lanzarColas pinta qs en otro hilo. No puede haber otra tanda en vuelo.
func (c *Lienzo) lanzarColas(qs []*colaFranjas) {
	c.qVuelo = qs
	ch := make(chan struct{})
	c.vuelo = ch
	go func() {
		defer close(ch)
		defer func() {
			if r := recover(); r != nil {
				c.panicVuelo = r // se relanza en el hilo del intérprete (ver esperarVuelo)
			}
		}()
		c.pintarColas(qs)
	}()
}

// adoptarCola pinta una cola ya llena (grabada por otro intérprete, ver interpar.go) detrás de todo lo
// pendiente. Si se está pintando otra tanda no la espera: se queda pendiente (ver relanzar).
func (c *Lienzo) adoptarCola(q *colaFranjas) {
	if len(q.elems) == 0 {
		devolverCola(q)
		return
	}
	if c.q != nil && len(c.q.elems) > 0 {
		c.qLista = append(c.qLista, c.q)
		c.q = nil
	}
	c.qLista = append(c.qLista, q)
	c.relanzar()
}

// relanzar: si no se está pintando nada, pinta (en otro hilo) lo pendiente.
func (c *Lienzo) relanzar() {
	if c.pendiente() && (c.vuelo == nil || terminado(c.vuelo)) {
		c.vaciarColaAsinc()
	}
}

func terminado(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// sellar cierra la cola de un lienzo que graba: lo que venga después va detrás.
func (c *Lienzo) sellar() {
	if q := c.q; q != nil && len(q.elems) > 0 {
		apuntarTipico(&tipicoSegs, len(q.segs))
		apuntarTipico(&tipicoElems, len(q.elems))
		c.grab.cmds = append(c.grab.cmds, cmdGrab{cola: q})
		c.q = nil
	}
}

// directo hace f, que lee o escribe los píxeles de d, en su orden: después de lo encolado. En un lienzo que
// graba, se apunta para hacerlo luego en el lienzo de verdad.
func (c *Lienzo) directo(f func(d *Lienzo)) {
	if c.grab != nil {
		c.sellar()
		c.grab.cmds = append(c.grab.cmds, cmdGrab{f: f})
		return
	}
	c.vaciarCola()
	f(c)
}

// esperarVuelo espera a que acabe la tanda de colas que se pinta en otro hilo, si la hay.
func (c *Lienzo) esperarVuelo() {
	if c.vuelo == nil {
		return
	}
	<-c.vuelo
	c.vuelo = nil
	qs := c.qVuelo
	c.qVuelo = nil
	if r := c.panicVuelo; r != nil {
		c.panicVuelo = nil // las colas se quedaron a medias: no se reutilizan
		panic(r)
	}
	for _, q := range qs {
		devolverCola(q)
	}
}

// pintarColas pinta las colas qs, en orden, en el lienzo y las deja vacías.
func (c *Lienzo) pintarColas(qs []*colaFranjas) {
	coste := 0
	for _, q := range qs {
		coste += q.coste
		if q.futuros > 0 {
			for i := range q.elems {
				if f := q.elems[i].fut; f != nil {
					<-f.listo
					q.elems[i].alfa *= f.tinta
				}
			}
		}
	}
	h := c.R.H()
	n := runtime.NumCPU()
	alto := 16
	if coste < 1<<16 || n == 1 || c.serie {
		alto = h // poco trabajo: todo en este hilo, de una vez
	} else if h/alto < 4*n {
		alto = max(1, h/(4*n))
	}
	nf := (h + alto - 1) / alto
	if nf > 1 {
		for _, q := range qs {
			c.indexarFranjas(q, alto, nf)
		}
	}
	franja := func(f int) {
		ya, yb := c.R.Y0+f*alto, min(c.R.Y0+(f+1)*alto, c.R.Y1)
		var t *trabajoFranja
		if v := poolFranja.Get(); v != nil {
			t = v.(*trabajoFranja)
		} else {
			t = &trabajoFranja{}
		}
		for _, q := range qs {
			var lista []int32
			if q.ini != nil {
				lista = q.idx[q.ini[f]:q.ini[f+1]]
			}
			c.pintarFranja(q, ya, yb, t, lista)
		}
		poolFranja.Put(t)
	}
	if nf == 1 {
		franja(0)
	} else {
		var sig atomic.Int64
		var wg sync.WaitGroup
		for g := 0; g < min(n, nf); g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					f := int(sig.Add(1)) - 1
					if f >= nf {
						return
					}
					franja(f)
				}
			}()
		}
		wg.Wait()
	}
	for _, q := range qs {
		if q.futuros > 0 {
			for i := range q.elems {
				if f := q.elems[i].fut; f != nil && f.cov != nil {
					f.cov.Soltar()
					f.cov = nil
				}
			}
			clear(q.elems)
			q.futuros = 0
		}
		q.segs = q.segs[:0]
		q.cel = q.cel[:0]
		q.elems = q.elems[:0]
		q.coste = 0
		q.ini = nil // (q.idx se queda: su memoria se reutiliza)
	}
}

// indexarFranjas deja en q.ini y q.idx, para cada franja de alto filas, sus elementos en orden. Sin él cada
// franja recorre la cola entera para quedarse con los suyos: con millones de elementos diminutos y decenas
// de franjas, cada elemento se mira decenas de veces.
func (c *Lienzo) indexarFranjas(q *colaFranjas, alto, nf int) {
	if len(q.elems) < 256 {
		q.ini = nil
		return
	}
	ini := make([]int32, nf+2)
	rango := func(e *elemCola) (int, int) {
		y0, y1 := max(e.r.Y0, c.R.Y0), min(e.r.Y1, c.R.Y1)
		if y0 >= y1 {
			return 0, -1
		}
		return (y0 - c.R.Y0) / alto, (y1 - 1 - c.R.Y0) / alto
	}
	for i := range q.elems {
		a, b := rango(&q.elems[i])
		for f := a; f <= b; f++ {
			ini[f+2]++
		}
	}
	for f := 2; f < len(ini); f++ {
		ini[f] += ini[f-1]
	}
	total := int(ini[nf+1])
	if cap(q.idx) < total {
		q.idx = make([]int32, total)
	}
	idx := q.idx[:total]
	// ini[f+1] hace de posición de escritura de la franja f; al acabar, ini[f+1] es el comienzo de f+1.
	for i := range q.elems {
		a, b := rango(&q.elems[i])
		for f := a; f <= b; f++ {
			idx[ini[f+1]] = int32(i)
			ini[f+1]++
		}
	}
	q.ini, q.idx = ini[:nf+1], idx
}

// pintarFranja rasteriza y compone, en orden, la parte de cada elemento entre las filas ya e yb. Si lista
// no es nil, solo esos elementos (los de la franja, ver indexarFranjas).
func (c *Lienzo) pintarFranja(q *colaFranjas, ya, yb int, t *trabajoFranja, lista []int32) {
	W := c.R.W()
	n := len(q.elems)
	if lista != nil {
		n = len(lista)
	}
	for k := 0; k < n; k++ {
		i := k
		if lista != nil {
			i = int(lista[k])
		}
		e := &q.elems[i]
		y0, y1 := max(ya, e.r.Y0), min(yb, e.r.Y1)
		if y0 >= y1 {
			continue
		}
		if e.fut != nil {
			// Como Componer con una pintura sólida normal: por filas, solo las columnas que la cobertura
			// puede tener distintas de cero.
			cov := e.fut.cov
			if cov == nil || e.alfa <= 0 {
				continue
			}
			r := c.R.Interseca(cov.R)
			for y := max(y0, r.Y0); y < min(y1, r.Y1); y++ {
				x0, x1 := r.X0, r.X1
				if cov.Fil != nil {
					f := 2 * (y - cov.R.Y0)
					if cov.Fil[f] > cov.Fil[f+1] {
						continue
					}
					x0 = max(x0, cov.R.X0+int(cov.Fil[f]))
					x1 = min(x1, cov.R.X0+int(cov.Fil[f+1])+1)
					if x0 >= x1 {
						continue
					}
				}
				dst := c.P[4*((y-c.R.Y0)*W+(x0-c.R.X0)):]
				cv := cov.A[(y-cov.R.Y0)*cov.R.W()+(x0-cov.R.X0):]
				componerSolidaCob(dst[:4*(x1-x0)], cv[:x1-x0], e.col, e.alfa)
			}
			continue
		}
		w := e.r.W()
		if e.poli {
			var cel [4]float32
			p := q.segs[e.s0:e.s1]
			dentro := celdaUnica(e.r)
			for y := y0; y < y1; y++ {
				for x := 0; x < w; x++ {
					v, _ := areaEnCelda(p, dentro, float64(e.r.X0+x), float64(y), t.ta[:], t.tb[:])
					cel[x] = min(v, 1)
				}
				dst := c.P[4*((y-c.R.Y0)*W+(e.r.X0-c.R.X0)):]
				componerSolidaCob(dst[:4*w], cel[:w], e.col, e.alfa)
			}
			continue
		}
		if e.celdas {
			cel := q.cel[e.s0:e.s1]
			for y := y0; y < y1; y++ {
				dst := c.P[4*((y-c.R.Y0)*W+(e.r.X0-c.R.X0)):]
				componerSolidaCob(dst[:4*w], cel[(y-e.r.Y0)*w:(y-e.r.Y0+1)*w], e.col, e.alfa)
			}
			continue
		}
		hh := y1 - y0
		st := w + 2
		if cap(t.acc) < st*hh {
			t.acc = make([]float32, st*hh)
		}
		acc := t.acc[:st*hh]
		if cap(t.rng) < 2*hh {
			t.rng = make([]int32, 2*hh)
		}
		rng := t.rng[:2*hh]
		for k := 0; k < hh; k++ {
			rng[2*k], rng[2*k+1] = 1<<30, -1
		}
		if cap(t.cov) < w*hh {
			t.cov = make([]float32, w*hh)
		}
		cov := t.cov[:w*hh]
		acumular(q.segs[e.s0:e.s1], acc, rng, e.r.X0, y0, w, hh, 0, hh)
		integrar(acc, rng, cov, w, hh, 0, hh, int(e.modo))
		for k := 0; k < hh; k++ {
			a, b := int(rng[2*k]), int(rng[2*k+1])
			if a > b {
				continue
			}
			// Lo tocado del acumulador vuelve a cero para el siguiente elemento.
			clear(acc[k*st+a : k*st+min(st, b+1)])
			x0, x1 := max(0, a), min(w, b+1)
			if x0 >= x1 {
				continue
			}
			y := y0 + k
			dst := c.P[4*((y-c.R.Y0)*W+(e.r.X0+x0-c.R.X0)):]
			componerSolidaCob(dst[:4*(x1-x0)], cov[k*w+x0:k*w+x1], e.col, e.alfa)
		}
	}
}

// vaciarColaPropia vacía la cola al acabar un contenido, salvo si el lienzo es el del intérprete padre (un
// formulario sin grupo, un glifo Type3): entonces se sigue acumulando y la vacía quien pinte después.
func (it *Interprete) vaciarColaPropia() {
	if it.dest != it.destPadre {
		it.dest.vaciarCola()
	}
}
