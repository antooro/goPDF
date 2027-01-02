package render

import (
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Cola de pintura por franjas.
//
// Muchos rellenos y trazos pequeños de un color liso, en modo normal y con un recorte cualquiera,
// cuestan poco cada uno pero se pintan de uno en uno: ninguno da trabajo para repartirlo entre núcleos. En
// vez de pintarlos en el momento se guardan sus segmentos (o, si son diminutos, su cobertura ya calculada)
// en la cola del lienzo, y al vaciarla cada núcleo rasteriza y compone todos los elementos en orden dentro
// de su franja de filas. El orden de cada píxel es el mismo, así que el resultado también.
//
// La cola se vacía antes de cualquier otra cosa que lea o escriba el lienzo (ver vaciarCola).

// elemCola: un elemento, compacto y sin punteros (hay millones a la vez: ni el recolector los recorre ni hay que
// poner a cero la memoria al crecer).
type elemCola struct {
	r cajaCola // píxeles que puede tocar (ya recortados por el límite)
	// Según tipo: segmentos o vértices en cola.segs, cobertura en cola.cel, el centro en cola.segs (s0) y la forma
	// en cola.puntos (s1), o el trazo en cola.futs (s0).
	s0, s1 int32
	// grupo: índice en la cola del primer elemento de una serie de trazos de tinta parcial (guiones más
	// finos que un píxel) del mismo color, seguidos; -1 si no es de una. Ver componerGrupo.
	grupo int32
	col   Solida
	alfa  float32
	modo  uint8
	tipo  uint8
	rec   uint16 // recorte por el que se multiplica su cobertura: cola.recs[rec-1]; 0, ninguno (solo elemSegs, elemFuturo, elemCeldas y elemJunta)
}

const (
	elemSegs     = iota // segmentos
	elemCeldas          // cobertura ya calculada
	elemPoli            // polígono diminuto (cobertura exacta por celda)
	elemLleno           // r entero de col, opaco (el fondo de la página, ver encolarLleno)
	elemFuturo          // un trazo que se hace en otro hilo
	elemPunto           // una forma repetida (ver pintarPunto)
	elemPixel           // un solo píxel, con la cobertura ya en alfa
	elemGlifo           // una letra sin aplanar, en cola.glifos (s0): cada franja que la toca saca sus segmentos
	elemPar             // dos píxeles seguidos (en fila o en columna), con sus coberturas en s0 y s1
	elemCuadrado        // un rectángulo diminuto (ver encolarCuadrado)
	elemJunta           // el lado que comparten dos rellenos (ver juntas.go)
)

// cajaCola es un IRect en 16 bytes.
type cajaCola struct{ x0, y0, x1, y1 int32 }

func enCola(r IRect) cajaCola {
	return cajaCola{int32(r.X0), int32(r.Y0), int32(r.X1), int32(r.Y1)}
}

func (r cajaCola) rect() IRect { return IRect{int(r.x0), int(r.y0), int(r.x1), int(r.y1)} }

// conSitio da l con sitio para n más; si crece, al doble (append crece un 25 % y con millones de elementos copia
// cada uno varias veces).
func conSitio[T any](l []T, n int) []T {
	if len(l)+n <= cap(l) {
		return l
	}
	return append(make([]T, 0, max(2*cap(l), len(l)+n, 64)), l...)
}

type colaFranjas struct {
	segs  []float64
	cel   []float32
	elems []elemCola
	// Lo que apuntan los elementos: formas repetidas y trazos en marcha.
	puntos []*formaPunto
	futs   []*futuroTrazo
	recs   []*Cobertura
	glifos []glifoCola
	coste  int // segmentos por filas tocadas más píxeles: para decidir cuándo vaciar y si en paralelo
	// Índice por franjas (ver indexarFranjas): los elementos de la franja f son idx[ini[f]:ini[f+1]].
	ini, idx []int32
	aMedida  bool // copia ajustada (ver compacta)
	menudas  bool // tiene marcas menudas (ver menudas.go)
	// Los elementos de los que falta saber si se pisan, y la cuenta de su página (ver mirarPisados).
	porVer  []int32
	pisados *cuentaPisados
}

// glifoCola: una letra, con lo que la lleva a píxeles. Su trazado es el de la fuente, y no cambia.
type glifoCola struct {
	tr *Trazado
	m  Matriz
}

// maxAltoGlifo: filas de una letra que se guarda sin aplanar. Las más altas tocarían
// muchas, y cada una repetiría el trabajo.
const maxAltoGlifo = 48

// encolarGlifo guarda el relleno de una letra. caja son los píxeles que puede tocar. Falso si no se puede (y no ha hecho
// nada).
func (c *Lienzo) encolarGlifo(tr *Trazado, m Matriz, caja, lim IRect, col Solida, alfa float32, rec *Cobertura) bool {
	r := caja.Interseca(lim).Interseca(c.R)
	if sinCola || c.ko || alfa <= 0 || len(tr.P) > maxSegsCola || r.H() > maxAltoGlifo {
		return false
	}
	if rec != nil {
		r = r.Interseca(rec.R)
	}
	if r.Vacio() {
		return true
	}
	q := c.cola()
	nr := q.recorteCola(rec)
	q.glifos = append(conSitio(q.glifos, 1), glifoCola{tr, m})
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), tipo: elemGlifo, s0: int32(len(q.glifos) - 1), modo: modoNoNulo, col: col, alfa: alfa, grupo: -1, rec: nr})
	q.coste += len(tr.P)*(1+r.H()/16) + r.W()*r.H()
	if q.coste > maxCosteCola || len(q.recs) >= 1<<15 {
		c.vaciarColaAsinc()
	}
	return true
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

// compacta copia una cola casi vacía a otra de su medida, para que quien graba siga con el búfer grande en vez de
// dejarlo ocupado hasta que se pinte. nil si la cola aprovecha bien el suyo o es pequeña.
func (q *colaFranjas) compacta() *colaFranjas {
	usado := 8*len(q.segs) + 4*len(q.cel) + int(unsafe.Sizeof(glifoCola{}))*len(q.glifos) + int(unsafe.Sizeof(elemCola{}))*len(q.elems)
	if b := q.bytes(); b < 1<<20 || usado > b/4 {
		return nil
	}
	return &colaFranjas{
		segs:    append(make([]float64, 0, len(q.segs)), q.segs...),
		cel:     append(make([]float32, 0, len(q.cel)), q.cel...),
		elems:   append(make([]elemCola, 0, len(q.elems)), q.elems...),
		coste:   q.coste,
		puntos:  append([]*formaPunto(nil), q.puntos...),
		futs:    append([]*futuroTrazo(nil), q.futs...),
		recs:    append([]*Cobertura(nil), q.recs...),
		glifos:  append([]glifoCola(nil), q.glifos...),
		aMedida: true,
		menudas: q.menudas,
		porVer:  append([]int32(nil), q.porVer...),
		pisados: q.pisados,
	}
}

func devolverCola(q *colaFranjas) {
	if q.aMedida {
		return // pequeña: quien la tomara tendría que hacerla crecer
	}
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
	return 8*cap(q.segs) + 4*cap(q.cel) + int(unsafe.Sizeof(glifoCola{}))*cap(q.glifos) + int(unsafe.Sizeof(elemCola{}))*cap(q.elems)
}

// soltar vacía l sin que su memoria siga sujetando lo que apuntaba.
func soltar[T any](l []T) []T {
	clear(l)
	return l[:0]
}

func (c *Lienzo) cola() *colaFranjas {
	if c.q == nil {
		c.q = tomarCola()
	}
	return c.q
}

// encolarLineas guarda un relleno de las líneas l dentro de lim. Falso si no se puede encolar (y entonces la
// cola ya está vacía, para que quien llama pinte directamente).
func (c *Lienzo) encolarLineas(l *Lineas, lim IRect, modo int, col Solida, alfa float32, rec *Cobertura) bool {
	return c.encolarLineasT(l, lim, modo, col, alfa, false, rec, nil)
}

// recorteCola apunta en q el recorte rec (nil, ninguno) y devuelve lo que va en elemCola.rec.
func (q *colaFranjas) recorteCola(rec *Cobertura) uint16 {
	if rec == nil {
		return 0
	}
	if n := len(q.recs); n == 0 || q.recs[n-1] != rec {
		q.recs = append(q.recs, rec)
		q.coste += len(rec.A) // sujeta su memoria: con muchos recortes distintos, la cola se vacía antes
	}
	return uint16(len(q.recs))
}

// recortar multiplica la cobertura cov de la fila y, desde la columna x, por el recorte de e.
func (q *colaFranjas) recortar(e *elemCola, cov []float32, x, y int) {
	if e.rec == 0 {
		return
	}
	c := q.recs[e.rec-1]
	f := c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0:][:len(cov)]
	for i, v := range f {
		cov[i] *= v
	}
}

// encolarLineasT es encolarLineas; con ver, hay que mirar si se pisa (ver mirarPisados); con tinta, el elemento es un trazo de tinta parcial y se agrupa con el
// anterior si también lo es y del mismo color (ver componerGrupo).
func (c *Lienzo) encolarLineasT(l *Lineas, lim IRect, modo int, col Solida, alfa float32, tinta bool, rec *Cobertura, ver *cuentaPisados) bool {
	if sinCola || c.ko || len(l.Trozos) > 0 || len(l.S)/4 > maxSegsCola || alfa <= 0 {
		c.vaciarCola()
		return false
	}
	if l.Vacia() {
		return true
	}
	r := l.Caja().Pixeles()
	r.X1++ // la última columna puede recibir área (como en RasterizarModo)
	r = r.Interseca(lim).Interseca(c.R)
	if rec != nil {
		r = r.Interseca(rec.R)
	}
	if r.Vacio() {
		return true
	}
	q := c.cola()
	nr := q.recorteCola(rec)
	s0 := len(q.segs)
	q.segs = append(conSitio(q.segs, len(l.S)), l.S...)
	grupo := int32(-1)
	if tinta && !sinGrupos {
		grupo = int32(len(q.elems))
		if n := len(q.elems); n > 0 {
			if p := &q.elems[n-1]; p.grupo >= 0 && p.col == col && p.modo == uint8(modo) && p.rec == nr {
				grupo = p.grupo
			}
		}
	}
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(s0), s1: int32(len(q.segs)), modo: uint8(modo), col: col, alfa: alfa, grupo: grupo, rec: nr})
	if ver != nil {
		q.porVer, q.pisados = append(q.porVer, int32(len(q.elems)-1)), ver
	}
	// Cada franja que toca recorre todos sus segmentos; y luego hay que componer su área.
	q.coste += len(l.S)/4*(1+r.H()/16) + r.W()*r.H()
	// Un grupo no se corta por coste (cortado, sus trozos se componen por separado y vuelven las costuras):
	// se vacía cuando llega algo que no es del grupo.
	if q.coste > maxCosteCola && grupo < 0 || len(q.segs) > 1<<24 || len(q.recs) >= 1<<15 {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarLleno guarda un relleno opaco de todo el lienzo con col (el fondo de la página): así se pinta cada
// franja justo antes de lo que va encima, en la misma pasada y con la franja aún en la caché, en vez de en
// una pasada propia por todo el lienzo. Falso si no se puede encolar (y la cola queda vacía).
func (c *Lienzo) encolarLleno(col Solida) bool {
	if sinCola || c.ko || c.grab != nil || c.R.Vacio() {
		c.vaciarCola()
		return false
	}
	q := c.cola()
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(c.R), tipo: elemLleno, col: col, alfa: 1, grupo: -1})
	q.coste += c.R.W() * c.R.H()
	if q.coste > maxCosteCola {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarCeldas guarda una cobertura ya calculada (w x h celdas desde r.X0, r.Y0).
func (c *Lienzo) encolarCeldas(r IRect, cel []float32, col Solida, alfa float32, rec *Cobertura) bool {
	if sinCola || c.ko {
		return false
	}
	q := c.cola()
	nr := q.recorteCola(rec)
	s0 := len(q.cel)
	q.cel = append(q.cel, cel...)
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(s0), s1: int32(len(q.cel)), tipo: elemCeldas, col: col, alfa: alfa, grupo: -1, rec: nr})
	q.coste += 8 + len(cel)
	if len(q.recs) >= 1<<15 || q.coste > maxCosteCola || len(q.cel) > 1<<24 {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarPixel guarda el píxel (x, y) con opacidad a (cobertura incluida).
func (c *Lienzo) encolarPixel(x, y int, col Solida, a float32) bool {
	if sinCola || c.ko {
		return false
	}
	if a <= 0 {
		return true
	}
	q := c.cola()
	q.elems = append(conSitio(q.elems, 1), elemCola{r: cajaCola{int32(x), int32(y), int32(x + 1), int32(y + 1)}, tipo: elemPixel, col: col, alfa: a, grupo: -1})
	q.coste += 24
	if q.coste > maxCosteCola {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarPoligono guarda un polígono diminuto (como mucho 16 vértices, en píxeles del dispositivo) que
// cubre los píxeles r; al vaciar la cola, cada franja calcula su cobertura exacta con areaEnCelda.
func (c *Lienzo) encolarPoligono(r IRect, p []float64, col Solida, alfa float32) bool {
	if sinCola || c.ko || len(p) > 32 || r.W() > 4 || r.H() > 4 {
		return false
	}
	q := c.cola()
	if w, h := r.W(), r.H(); w <= 2 && h <= 2 {
		// Sus coberturas ya: ocupan mucho menos que los vértices, y con millones de polígonos lo que se nota es la
		// memoria que se estrena.
		var cel [4]float32
		areasEnCeldas(p, r, &cel)
		if w*h > 2 {
			return c.encolarCeldas(r, cel[:], col, alfa, nil)
		}
		q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(math.Float32bits(cel[0])), s1: int32(math.Float32bits(cel[1])),
			tipo: elemPar, col: col, alfa: alfa, grupo: -1})
		q.coste += 24
		if q.coste > maxCosteCola {
			c.vaciarColaAsinc()
		}
		return true
	}
	s0 := len(q.segs)
	q.segs = append(conSitio(q.segs, len(p)), p...)
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(s0), s1: int32(len(q.segs)), tipo: elemPoli, col: col, alfa: alfa, grupo: -1})
	q.coste += 8 + 16*r.W()*r.H()
	if q.coste > maxCosteCola || len(q.segs) > 1<<24 {
		c.vaciarColaAsinc()
	}
	return true
}

// encolarPunto guarda la forma f con el centro en (x, y), que cae en los píxeles r.
func (c *Lienzo) encolarPunto(r IRect, f *formaPunto, x, y float64, col Solida, alfa float32) bool {
	if sinCola || c.ko {
		return false
	}
	q := c.cola()
	s0 := len(q.segs)
	if n := len(q.puntos); n == 0 || q.puntos[n-1] != f {
		q.puntos = append(q.puntos, f)
	}
	q.segs = append(conSitio(q.segs, 2), x, y)
	q.menudas = true
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(s0), s1: int32(len(q.puntos) - 1), tipo: elemPunto, col: col, alfa: alfa, grupo: -1})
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
func (c *Lienzo) encolarFuturo(fut *futuroTrazo, lim IRect, col Solida, alfa float32, rec *Cobertura) bool {
	if sinCola || c.ko {
		return false
	}
	r := lim.Interseca(c.R)
	if rec != nil {
		r = r.Interseca(rec.R)
	}
	if r.Vacio() {
		return false
	}
	q := c.cola()
	q.elems = append(conSitio(q.elems, 1), elemCola{r: enCola(r), s0: int32(len(q.futs)), tipo: elemFuturo, col: col, alfa: alfa, grupo: -1, rec: q.recorteCola(rec)})
	q.coste += r.W() * r.H()
	q.futs = append(q.futs, fut)
	if len(q.futs) > 64 {
		c.vaciarColaAsinc()
	}
	return true
}

// trabajoFranja: memoria de cada núcleo al vaciar.
type trabajoFranja struct {
	arreglos []arregloBorde // ver bordes.go
	regla    memoriaRegla
	acc      []float32
	rng      []int32
	cov      []float32
	// Memoria de trabajo de areaEnCelda: cada recorte por un lado de la celda como mucho duplica los
	// vértices: 16 → 256, caben. Aquí y no en la pila: no hace falta ponerla a cero en cada elemento.
	ta, tb [512]float64
	tramos []int32 // ver tramosFranja
	quitar []int32 // ver tramosFranja
	letras []letraPlana
	// Para aplanar las letras (ver elemGlifo).
	lineas   Lineas
	polis    []Polilinea
	puntos   []float64
	corridos []float64 // los segmentos en su sitio, si hay que corregirla
	paso     Lienzo    // el de paso de la franja, con los píxeles en pix (ver pintarColas)
	pix      []float32
	tinta    [][]tintaPix
	mask     mascarasPunto
	// Grupo de trazos de tinta parcial (ver componerGrupo), en las filas de la franja y el ancho del lienzo:
	// suma de coberturas con tinta, suma de coberturas, y 1 - producto de (1 - cobertura con tinta).
	gS, gC, gU []float32
	gR         []int32 // columnas tocadas por fila (relativas a c.R.X0)
	gY0, gY1   int     // filas tocadas (relativas a la franja)
}

// letraPlana son los segmentos del relleno de una letra con su tamaño, puesta en el origen. En un texto la misma letra sale
// muchas veces, y cada vez la tocan varias franjas: solo cambia el sitio.
type letraPlana struct {
	tr   *Trazado
	m    [4]float64
	segs []float64
}

const (
	bitsLetras     = 7   // 128 letras por hilo
	maxSegsGuardar = 256 // las más complicadas se aplanan cada vez: ocuparían demasiado
)

// aplanarGlifo da los segmentos del relleno de una letra, hasta la próxima llamada, y lo que hay que sumarles.
func (t *trabajoFranja) aplanarGlifo(g *glifoCola) (segs []float64, dx, dy float64) {
	if t.letras == nil {
		t.letras = make([]letraPlana, 1<<bitsLetras)
	}
	lin := [4]float64{g.m[0], g.m[1], g.m[2], g.m[3]}
	h := uint64(uintptr(unsafe.Pointer(g.tr))>>4) * 0x9E3779B97F4A7C15
	h ^= (math.Float64bits(lin[0]) + 3*math.Float64bits(lin[1])) * 0xC2B2AE3D27D4EB4F
	h ^= h >> 29
	e := &t.letras[h*0x9E3779B97F4A7C15>>(64-bitsLetras)]
	if e.tr != g.tr || e.m != lin {
		m := Matriz{lin[0], lin[1], lin[2], lin[3], 0, 0}
		l := t.lineas.Reiniciar()
		t.polis, t.puntos = g.tr.aplanarOps(g.tr.Ops, g.tr.P, m, tolGlifo(m), t.polis[:0], t.puntos[:0])
		LineasRelleno(t.polis, l)
		if len(l.S) > 4*maxSegsGuardar {
			return l.S, g.m[4], g.m[5]
		}
		e.tr, e.m, e.segs = g.tr, lin, append(e.segs[:0], l.S...)
	}
	return e.segs, g.m[4], g.m[5]
}

// correr añade a dst los segmentos segs corridos (dx, dy).
func correr(dst, segs []float64, dx, dy float64) []float64 {
	dst = append(dst, segs...)
	for k := 0; k+1 < len(dst); k += 2 {
		dst[k] += dx
		dst[k+1] += dy
	}
	return dst
}

// sumarGrupo añade a la cobertura del grupo la fila y de un miembro: cov desde la columna x, con tinta alfa.
func (t *trabajoFranja) sumarGrupo(c *Lienzo, ya, yb, y, x int, cov []float32, alfa float32) {
	W, hh := c.R.W(), yb-ya
	if len(t.gR) != 2*hh || cap(t.gS) < W*hh {
		if cap(t.gS) < W*hh {
			t.gS, t.gC, t.gU = make([]float32, W*hh), make([]float32, W*hh), make([]float32, W*hh)
		}
		if cap(t.gR) < 2*hh {
			t.gR = make([]int32, 2*hh)
		}
		t.gR = t.gR[:2*hh]
		for k := range hh {
			t.gR[2*k], t.gR[2*k+1] = 1<<30, -1
		}
		t.gY0, t.gY1 = hh, 0
	}
	k := y - ya
	x0 := x - c.R.X0
	o := k*W + x0
	s, cc, u := t.gS[o:o+len(cov)], t.gC[o:o+len(cov)], t.gU[o:o+len(cov)]
	for i, v := range cov {
		a := v * alfa
		s[i] += a
		cc[i] += v
		u[i] += a - u[i]*a
	}
	t.gR[2*k] = min(t.gR[2*k], int32(x0))
	t.gR[2*k+1] = max(t.gR[2*k+1], int32(x0+len(cov)))
	t.gY0, t.gY1 = min(t.gY0, k), max(t.gY1, k+1)
}

// componerGrupo pinta el grupo acumulado con el color col y lo deja a cero. Los trazos de un grupo son
// líneas continuas que representan guiones mucho más finos que un píxel, con la proporción de guion como
// tinta. Componerlos uno tras otro atenúa dos veces los píxeles que comparten dos trazos contiguos (el borde
// de uno y el del siguiente), y deja una costura: donde las coberturas suman como mucho 1 las piezas caben
// sin solaparse y la tinta del píxel es la suma; donde suman más se solapan de verdad, y vale el producto
// (como al componerlos por separado). El recorte, que es el de todos (el de e), se aplica al final.
func (t *trabajoFranja) componerGrupo(c *Lienzo, ya int, col Solida, q *colaFranjas, e *elemCola) {
	W := c.R.W()
	for k := t.gY0; k < t.gY1; k++ {
		x0, x1 := int(t.gR[2*k]), int(t.gR[2*k+1])
		t.gR[2*k], t.gR[2*k+1] = 1<<30, -1
		if x0 >= x1 {
			continue
		}
		o := k * W
		s, cc, u := t.gS[o+x0:o+x1], t.gC[o+x0:o+x1], t.gU[o+x0:o+x1]
		for i := range s {
			if cc[i] <= 1+1e-3 {
				u[i] = min(s[i], 1)
			}
		}
		y := ya + k
		dst := c.P[4*((y-c.R.Y0)*W+x0):]
		q.recortar(e, u, c.R.X0+x0, y)
		t.arreglos = t.arreglos[:0]
		if e.rec != 0 && c.bordes {
			t.arreglos = c.antesDeBorde(q.recs[e.rec-1], y, c.R.X0+x0, u, 1, nil, nil, t.arreglos)
		}
		componerSolidaCob(dst[:4*(x1-x0)], u, col, 1)
		sumarArreglos(t.arreglos)
		clear(s)
		clear(cc)
		clear(u)
	}
	t.gY0, t.gY1 = len(t.gR)/2, 0
}

// sinGrupos desactiva los grupos de trazos de tinta parcial (para comparar).
var sinGrupos = os.Getenv("GOPDF_SINGRUPOS") != ""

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
	c.pintarColas(qs, nil)
	for _, q := range qs {
		devolverCola(q)
	}
}

// vaciarYConvertir pinta lo encolado y pasa el lienzo entero a RGB de 8 bits en out, en una sola pasada por
// franjas: cada una se pinta y se convierte mientras está en la caché, y los hilos se despiertan una vez.
func (c *Lienzo) vaciarYConvertir(out []byte) {
	w := c.R.W()
	var plantilla []byte // una fila entera del color del fondo, en RGB
	// l: el lienzo donde está pintada la franja, el mismo c o uno de paso (ver pintarColas).
	conv := func(l *Lienzo, ya, yb int, tramos []int32) {
		a, b, d := ya-c.R.Y0, yb-c.R.Y0, ya-l.R.Y0
		if tramos == nil {
			convertirRGB(l.P[4*d*w:4*(d+b-a)*w], out[3*a*w:3*b*w])
			return
		}
		// Fuera del tramo de cada fila no hay más que el fondo: sus bytes, sin pasar por el lienzo.
		for k := 0; k < b-a; k++ {
			fila := out[3*(a+k)*w : 3*(a+k+1)*w]
			x0, x1 := int(tramos[2*k]), int(tramos[2*k+1])
			if x0 >= x1 {
				copy(fila, plantilla)
				continue
			}
			copy(fila[:3*x0], plantilla)
			convertirRGB(l.P[4*((d+k)*w+x0):4*((d+k)*w+x1)], fila[3*x0:3*x1])
			copy(fila[3*x1:], plantilla[3*x1:])
		}
	}
	c.esperarVuelo()
	if c.grab == nil && c.serie && !c.pendiente() {
		conv(c, c.R.Y0, c.R.Y1, nil)
		return
	}
	if c.grab != nil || !c.pendiente() {
		paralelo(c.R.Y0, c.R.Y1, w*c.R.H(), func(ya, yb int) { conv(c, ya, yb, nil) })
		return
	}
	qs := c.tomarPendiente()
	if e := &qs[0].elems[0]; e.tipo == elemLleno && e.r == enCola(c.R) {
		r, g, b := aByteSinSaltos(e.col.R), aByteSinSaltos(e.col.G), aByteSinSaltos(e.col.B)
		plantilla = make([]byte, 3*w)
		for i := 0; i < len(plantilla); i += 3 {
			plantilla[i], plantilla[i+1], plantilla[i+2] = r, g, b
		}
	}
	c.pintarColas(qs, conv)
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
		c.pintarColas(qs, nil)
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
		if p := q.compacta(); p != nil {
			c.grab.cmds = append(c.grab.cmds, cmdGrab{cola: p})
			q.segs, q.cel, q.elems, q.menudas, q.porVer = q.segs[:0], q.cel[:0], q.elems[:0], false, q.porVer[:0]
			q.coste, q.puntos, q.futs, q.recs = 0, soltar(q.puntos), soltar(q.futs), soltar(q.recs)
			q.glifos = soltar(q.glifos)
			return
		}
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

// altoFranjaBanda: filas de las franjas en que se pinta una banda (ver dibujarPorBandas).
const altoFranjaBanda = 16

// pintarColas pinta las colas qs, en orden, en el lienzo y las deja vacías. Si tras no es nil, se llama con
// las filas de cada franja (del lienzo entero) en cuanto está pintada. Entonces, si lo primero es un fondo
// (ver encolarLleno), el fondo solo se pinta en el lienzo, fila a fila, entre la primera y la última columna
// que toca algo más (tramos, relativos a c.R.X0): fuera de ahí cada píxel es el del fondo, y tras lo sabe.
func (c *Lienzo) pintarColas(qs []*colaFranjas, tras func(l *Lienzo, ya, yb int, tramos []int32)) {
	c.ultimo = nil
	mirarPisados(qs)
	coste := 0
	menudas := false
	for _, q := range qs {
		coste += q.coste
		menudas = menudas || q.menudas
		if len(q.futs) > 0 {
			for i := range q.elems {
				if e := &q.elems[i]; e.tipo == elemFuturo {
					f := q.futs[e.s0]
					<-f.listo
					e.alfa *= f.tinta
				}
			}
		}
	}
	h := c.R.H()
	if menudas && c.tinta == nil {
		c.tinta = make([][]tintaPix, h)
	}
	n := runtime.NumCPU()
	alto := 16
	if c.serie && tras != nil {
		alto = altoFranjaBanda // en este hilo, pero sin salir de la caché
	} else if (coste < 1<<16 && tras == nil) || n == 1 || c.serie {
		alto = h // poco trabajo: todo en este hilo, de una vez
	} else if h/alto < 4*n {
		alto = max(1, h/(4*n))
	}
	nf := (h + alto - 1) / alto
	if nf > 1 {
		paralelo(0, len(qs), coste, func(a, b int) {
			for _, q := range qs[a:b] {
				c.indexarFranjas(q, alto, nf)
			}
		})
	}
	var fondo *elemCola
	if tras != nil && len(qs) > 0 && len(qs[0].elems) > 0 {
		if e := &qs[0].elems[0]; e.tipo == elemLleno && e.r == enCola(c.R) {
			fondo = e
		}
	}
	var filaFondo []float32 // una fila entera del fondo
	if fondo != nil {
		filaFondo = make([]float32, 4*c.R.W())
		for i := 0; i+3 < len(filaFondo); i += 4 {
			filaFondo[i], filaFondo[i+1], filaFondo[i+2], filaFondo[i+3] = fondo.col.R, fondo.col.G, fondo.col.B, 1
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
		var tramos []int32
		l := c
		if fondo != nil {
			// El fondo tapa lo que hubiera y tras se lleva el resultado: la franja se pinta en un lienzo de paso de su
			// tamaño, que cabe en la caché y cada hilo reutiliza. El de la página entera ni se toca.
			if n := 4 * c.R.W() * (yb - ya); cap(t.pix) < n {
				t.pix = make([]float32, n)
			}
			l = &t.paso
			l.R, l.P, l.bordes = IRect{c.R.X0, ya, c.R.X1, yb}, t.pix[:4*c.R.W()*(yb-ya)], c.bordes
			l.tinta = nil
			if menudas {
				if cap(t.tinta) < yb-ya {
					t.tinta = make([][]tintaPix, yb-ya)
				}
				l.tinta = t.tinta[:yb-ya]
				l.vez++
			}
			tramos = l.tramosFranja(qs, f, ya, yb, filaFondo, t)
		}
		for i, q := range qs {
			var lista []int32
			if q.ini != nil {
				lista = q.idx[q.ini[f]:q.ini[f+1]]
			}
			l.pintarFranja(q, ya, yb, t, lista, fondo != nil && i == 0)
		}
		if tras != nil {
			tras(l, ya, yb, tramos)
		}
		poolFranja.Put(t)
	}
	if nf == 1 || c.serie {
		for f := range nf {
			franja(f)
		}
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
		for _, f := range q.futs {
			if f.cov != nil {
				f.cov.Soltar()
				f.cov = nil
			}
		}
		q.futs = soltar(q.futs)
		q.puntos = soltar(q.puntos)
		q.recs = soltar(q.recs)
		q.glifos = soltar(q.glifos)
		q.segs = q.segs[:0]
		q.cel = q.cel[:0]
		q.elems = q.elems[:0]
		q.coste = 0
		q.menudas = false
		q.porVer = q.porVer[:0]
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
		y0, y1 := max(int(e.r.y0), c.R.Y0), min(int(e.r.y1), c.R.Y1)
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

// tramosFranja: para cada fila de la franja f (filas ya a yb), las columnas entre la primera y la última que
// toca algún elemento que no sea el fondo (qs[0].elems[0]), y pinta el fondo (fila) en ellas. Quedan en t.tramos.
//
// Los elementos del mismo color que el fondo que caen donde aún no hay nada más (un rectángulo blanco sobre el papel) no
// cambian ningún píxel: no cuentan, y los de la primera cola se apuntan en t.quitar para no pintarlos.
func (c *Lienzo) tramosFranja(qs []*colaFranjas, f, ya, yb int, fila []float32, t *trabajoFranja) []int32 {
	hh := yb - ya
	if cap(t.tramos) < 2*hh {
		t.tramos = make([]int32, 2*hh)
	}
	tr := t.tramos[:2*hh]
	W := c.R.W()
	for k := 0; k < hh; k++ {
		tr[2*k], tr[2*k+1] = int32(W), 0
	}
	t.quitar = t.quitar[:0]
	papel := qs[0].elems[0].col
	for qi, q := range qs {
		n := len(q.elems)
		var lista []int32
		if q.ini != nil {
			lista = q.idx[q.ini[f]:q.ini[f+1]]
			n = len(lista)
		}
		for j := 0; j < n; j++ {
			i := j
			if lista != nil {
				i = int(lista[j])
			}
			if qi == 0 && i == 0 {
				continue
			}
			e := &q.elems[i]
			y0, y1 := max(ya, int(e.r.y0)), min(yb, int(e.r.y1))
			x0, x1 := int32(max(int(e.r.x0), c.R.X0)-c.R.X0), int32(min(int(e.r.x1), c.R.X1)-c.R.X0)
			if x0 >= x1 {
				continue
			}
			if qi == 0 && e.col == papel && e.grupo < 0 {
				libre := true
				for k := y0 - ya; k < y1-ya && libre; k++ {
					libre = x1 <= tr[2*k] || x0 >= tr[2*k+1]
				}
				if libre {
					t.quitar = append(t.quitar, int32(i))
					continue
				}
			}
			for y := y0; y < y1; y++ {
				k := y - ya
				tr[2*k], tr[2*k+1] = min(tr[2*k], x0), max(tr[2*k+1], x1)
			}
		}
	}
	for k := 0; k < hh; k++ {
		x0, x1 := int(tr[2*k]), int(tr[2*k+1])
		if x0 >= x1 {
			continue
		}
		copy(c.P[4*((ya-c.R.Y0+k)*W+x0):4*((ya-c.R.Y0+k)*W+x1)], fila)
	}
	return tr
}

// pintarFranja rasteriza y compone, en orden, la parte de cada elemento entre las filas ya e yb. Si lista
// no es nil, solo esos elementos (los de la franja, ver indexarFranjas). Con sinFondo, sin el primero (el
// fondo, ya pintado por tramosFranja) ni los de t.quitar.
func (c *Lienzo) pintarFranja(q *colaFranjas, ya, yb int, t *trabajoFranja, lista []int32, sinFondo bool) {
	W := c.R.W()
	n := len(q.elems)
	if lista != nil {
		n = len(lista)
	}
	var quitar []int32
	if sinFondo {
		quitar = t.quitar
	}
	for k := 0; k < n; k++ {
		i := k
		if lista != nil {
			i = int(lista[k])
		}
		if sinFondo && i == 0 {
			continue
		}
		if len(quitar) > 0 && int(quitar[0]) == i {
			quitar = quitar[1:]
			continue
		}
		e := &q.elems[i]
		y0, y1 := max(ya, int(e.r.y0)), min(yb, int(e.r.y1))
		if y0 >= y1 {
			continue
		}
		if e.tipo == elemPixel {
			d := c.P[4*((y0-c.R.Y0)*W+(int(e.r.x0)-c.R.X0)):]
			d = d[:4:4]
			a := e.alfa
			if a >= 1 {
				d[0], d[1], d[2], d[3] = e.col.R, e.col.G, e.col.B, 1
				continue
			}
			k := 1 - a
			d[0], d[1], d[2], d[3] = d[0]*k+e.col.R*a, d[1]*k+e.col.G*a, d[2]*k+e.col.B*a, d[3]*k+a
			continue
		}
		r := e.r.rect()
		if e.tipo == elemLleno {
			x0, x1 := r.X0-c.R.X0, r.X1-c.R.X0
			cr, cg, cb := e.col.R, e.col.G, e.col.B
			for y := y0; y < y1; y++ {
				p := c.P[4*((y-c.R.Y0)*W+x0) : 4*((y-c.R.Y0)*W+x1)]
				for i := 0; i+3 < len(p); i += 4 {
					p[i], p[i+1], p[i+2], p[i+3] = cr, cg, cb, 1
				}
			}
			continue
		}
		if e.tipo == elemFuturo {
			// Como Componer con una pintura sólida normal: por filas, solo las columnas que la cobertura
			// puede tener distintas de cero.
			cov := q.futs[e.s0].cov
			if cov == nil || e.alfa <= 0 {
				continue
			}
			r := c.R.Interseca(cov.R).Interseca(r)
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
				q.recortar(e, cv[:x1-x0], x0, y)
				if e.rec != 0 && c.bordes {
					t.arreglos = c.antesDeBorde(q.recs[e.rec-1], y, x0, cv[:x1-x0], e.alfa, nil, nil, t.arreglos[:0])
				}
				componerSolidaCob(dst[:4*(x1-x0)], cv[:x1-x0], e.col, e.alfa)
				if e.rec != 0 && c.bordes {
					sumarArreglos(t.arreglos)
				}
			}
			continue
		}
		w := r.W()
		if e.tipo == elemCuadrado {
			c.pintarCuadrado(e, y0, y1, c.vez)
			continue
		}
		if e.tipo == elemJunta {
			c.pintarJunta(q, e, y0, y1, t)
			continue
		}
		if e.tipo == elemPunto {
			forma := q.puntos[e.s1]
			if e.alfa >= 1 && w <= 2 && r.H() <= 2 && c.pintarMarca(q, e, forma, y0, y1, t) {
				continue
			}
			if w == 1 && r.H() == 1 {
				// Entero en un píxel: su cobertura es su área.
				a := e.alfa * min(forma.area, 1)
				d := c.P[4*((y0-c.R.Y0)*W+(r.X0-c.R.X0)):]
				d = d[:4:4]
				k := 1 - a
				d[0], d[1], d[2], d[3] = d[0]*k+e.col.R*a, d[1]*k+e.col.G*a, d[2]*k+e.col.B*a, d[3]*k+a
				continue
			}
			cx, cy := q.segs[e.s0], q.segs[e.s0+1]
			var p [16]float64
			n := len(forma.p)
			for i := 0; i+1 < n; i += 2 {
				p[i], p[i+1] = forma.p[i]+cx, forma.p[i+1]+cy
			}
			var cel [4]float32
			if w <= 2 && r.H() <= 2 {
				areasEnCeldas(p[:n], r, &cel)
				for y := y0; y < y1; y++ {
					dst := c.P[4*((y-c.R.Y0)*W+(r.X0-c.R.X0)):]
					componerSolidaCob(dst[:4*w], cel[(y-r.Y0)*w:][:w], e.col, e.alfa)
				}
				continue
			}
			for y := y0; y < y1; y++ {
				for x := 0; x < w; x++ {
					v, _ := areaEnCelda(p[:n], r, r.X0+x, y, t.ta[:], t.tb[:])
					cel[x] = min(v, 1)
				}
				dst := c.P[4*((y-c.R.Y0)*W+(r.X0-c.R.X0)):]
				componerSolidaCob(dst[:4*w], cel[:w], e.col, e.alfa)
			}
			continue
		}
		if e.tipo == elemPar {
			cel := [2]float32{math.Float32frombits(uint32(e.s0)), math.Float32frombits(uint32(e.s1))}
			for y := y0; y < y1; y++ {
				dst := c.P[4*((y-c.R.Y0)*W+(r.X0-c.R.X0)):]
				componerSolidaCob(dst[:4*w], cel[(y-r.Y0)*w:][:w], e.col, e.alfa)
			}
			continue
		}
		if e.tipo == elemPoli {
			var cel [4]float32
			p := q.segs[e.s0:e.s1]
			for y := y0; y < y1; y++ {
				for x := 0; x < w; x++ {
					v, _ := areaEnCelda(p, r, r.X0+x, y, t.ta[:], t.tb[:])
					cel[x] = min(v, 1)
				}
				dst := c.P[4*((y-c.R.Y0)*W+(r.X0-c.R.X0)):]
				componerSolidaCob(dst[:4*w], cel[:w], e.col, e.alfa)
			}
			continue
		}
		if e.tipo == elemCeldas {
			cel := q.cel[e.s0:e.s1]
			for y := y0; y < y1; y++ {
				dst := c.P[4*((y-c.R.Y0)*W+(r.X0-c.R.X0)):]
				cv := cel[(y-r.Y0)*w : (y-r.Y0+1)*w]
				if e.rec == 0 {
					componerSolidaCob(dst[:4*w], cv, e.col, e.alfa)
					continue
				}
				q.recortar(e, cv, r.X0, y) // cada fila es de una sola franja
				if c.bordes {
					t.arreglos = c.antesDeBorde(q.recs[e.rec-1], y, r.X0, cv, e.alfa, nil, nil, t.arreglos[:0])
				}
				componerSolidaCob(dst[:4*w], cv, e.col, e.alfa)
				if c.bordes {
					sumarArreglos(t.arreglos)
				}
			}
			continue
		}
		hh := y1 - y0
		st := w + 2
		if cap(t.acc) < st*hh {
			t.acc = make([]float32, max(st*hh, 2*cap(t.acc)))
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
			t.cov = make([]float32, max(w*hh, 2*cap(t.cov)))
		}
		cov := t.cov[:w*hh]
		segs := q.segs
		ox, oy := float64(r.X0), float64(y0)
		cruzada := false
		if e.tipo == elemGlifo {
			var dx, dy float64
			g := &q.glifos[e.s0]
			segs, dx, dy = t.aplanarGlifo(g)
			ox -= dx
			oy -= dy
			if g.tr.seCruza() {
				cruzada = true
				t.corridos = correr(t.corridos[:0], segs, dx, dy)
			}
		} else {
			segs = segs[e.s0:e.s1]
		}
		acumular(segs, acc, rng, ox, oy, w, hh, 0, hh)
		integrar(acc, rng, cov, w, hh, 0, hh, int(e.modo&^modoPisado))
		if cruzada {
			t.regla.corregirRegla(t.corridos, cov, r.X0, y0, w, hh, false)
		} else if e.modo&modoPisado != 0 {
			t.regla.corregirRegla(segs, cov, r.X0, y0, w, hh, e.modo&modoParImpar != 0)
		} else if e.modo == modoTrazoPisado {
			t.regla.corregirRegla(segs, cov, r.X0, y0, w, hh, false)
		}
		if e.grupo >= 0 {
			// Miembro de un grupo: su cobertura se suma a la del grupo, que se compone de una vez al acabar.
			for k := 0; k < hh; k++ {
				a, b := int(rng[2*k]), int(rng[2*k+1])
				if a > b {
					continue
				}
				clear(acc[k*st+a : k*st+min(st, b+1)])
				x0, x1 := max(0, a), min(w, b+1)
				if x0 < x1 {
					t.sumarGrupo(c, ya, yb, y0+k, r.X0+x0, cov[k*w+x0:k*w+x1], e.alfa)
				}
			}
			sig := k + 1
			for sig < n {
				j := sig
				if lista != nil {
					j = int(lista[sig])
				}
				if int(q.elems[j].r.y0) < yb && int(q.elems[j].r.y1) > ya || q.elems[j].grupo != e.grupo {
					break
				}
				sig++ // del grupo pero no toca la franja
			}
			fin := sig >= n
			if !fin {
				j := sig
				if lista != nil {
					j = int(lista[sig])
				}
				fin = q.elems[j].grupo != e.grupo
			}
			if fin {
				t.componerGrupo(c, ya, e.col, q, e)
			}
			continue
		}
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
			dst := c.P[4*((y-c.R.Y0)*W+(r.X0+x0-c.R.X0)):]
			q.recortar(e, cov[k*w+x0:k*w+x1], r.X0+x0, y)
			if e.rec != 0 && c.bordes {
				t.arreglos = c.antesDeBorde(q.recs[e.rec-1], y, r.X0+x0, cov[k*w+x0:k*w+x1], e.alfa, nil, nil, t.arreglos[:0])
			}
			componerSolidaCob(dst[:4*(x1-x0)], cov[k*w+x0:k*w+x1], e.col, e.alfa)
			if e.rec != 0 && c.bordes {
				sumarArreglos(t.arreglos)
			}
		}
	}
}

// vaciarColaPropia vacía la cola al acabar un contenido, salvo si el lienzo es el del intérprete padre (un
// formulario sin grupo, un glifo Type3): entonces se sigue acumulando y la vacía quien pinte después.
func (it *Interprete) vaciarColaPropia() {
	if it.dest != it.destPadre && !it.colaParaQuienLlama {
		it.dest.vaciarCola()
	}
}
