package render

import (
	"bytes"
	"math"
	"reflect"
	"slices"

	"gopdf/pdf"
)

// Letras transparentes que se pisan (ISO 32000-1, 9.3.8). Salvo que el parámetro TK del estado gráfico sea falso, las
// letras de un objeto de texto (BT ... ET) son un solo objeto para la transparencia: donde dos se pisan se ve la última
// sobre el fondo, no una a través de la otra, como en un grupo de exclusión.
//
// Las letras con transparencia se guardan hasta que acaba el objeto de texto. Las que no tocan a ninguna otra se pintan
// como siempre. De las demás se junta la cobertura, quitándole a cada una lo que tapan las siguientes, y se pinta de una
// vez lo que comparte color.
//
// En un contenido enorme, que se interpreta por trozos, no se hace: un trozo puede acabar a mitad de un objeto de texto.

type letraGuardada struct {
	tr   *Trazado
	m    Matriz
	modo int
	caja IRect
	gs   int // en letrasGuardadas.gs
}

type letrasGuardadas struct {
	l  []letraGuardada
	gs []Estado
	// La última de cada sitio: si se repite una letra, de la de antes no se ve nada.
	donde    map[sitioLetra]int
	quitadas int
}

// sitioLetra: qué letra, con qué pintura y dónde, con una resolución a la que dos no se distinguen.
type sitioLetra struct {
	tr       *Trazado
	m        [4]float32
	x, y     int64
	modo, gs int
}

// maxLetrasGuardadas: con más, se pintan las que hay.
const maxLetrasGuardadas = 1 << 15

// transparente dice si lo que pinta una letra en este modo deja ver lo de debajo.
func (gs *Estado) transparente(modo int) bool {
	return gs.Modo != FNormal || gs.Mascara != nil || modo != 1 && modo != 5 && gs.AlfaR < 1 || modo%4 != 0 && gs.AlfaT < 1
}

// opacasConOtras dice si en el objeto de texto que empieza en b[i:] puede cambiar la transparencia: entonces hay que guardar
// todas sus letras, porque una translúcida deja ver el fondo y no las opacas de antes que pise.
//
// Lo buscado se recuerda: sin ET, cada BT volvería a mirar hasta el final.
func (it *Interprete) opacasConOtras(b []byte, i int) bool {
	u := &it.ultBT
	if u.b != &b[0] || u.n != len(b) || i < u.desde {
		*u = busquedaBT{b: &b[0], n: len(b), desde: i, gs: -1, hay: u.hay && u.rec == dirRecursos(it.recursos), rec: u.rec}
	}
	if i >= u.fin {
		u.fin = finTexto(b, i)
	}
	if u.gs < i {
		if u.gs = len(b); i < len(b) {
			if k := bytes.Index(b[i:], []byte("gs")); k >= 0 {
				u.gs = i + k
			}
		}
	}
	if u.gs+2 > u.fin {
		return false
	}
	if r := dirRecursos(it.recursos); u.rec != r || !u.hay {
		u.rec, u.hay, u.cambia = r, true, it.hayNoOpacos()
	}
	return u.cambia
}

// busquedaBT: lo último que ha encontrado opacasConOtras en el contenido que empieza en b y mide n.
type busquedaBT struct {
	b       *byte
	n       int
	desde   int
	fin, gs int     // el final del primer ET y el primer gs desde ahí
	rec     uintptr // los recursos de cambia, si hay
	hay     bool
	cambia  bool // hay algún estado que no es opaco
}

func dirRecursos(r pdf.Dict) uintptr { return reflect.ValueOf(r).Pointer() }

// finTexto da dónde acaba el primer ET de b[i:], o el final.
func finTexto(b []byte, i int) int {
	fin := i
	for {
		k := bytes.Index(b[fin:], []byte("ET"))
		if k < 0 {
			return len(b)
		}
		if fin += k + 2; fin < 3 || pdf.EsBlanco(b[fin-3]) && (fin == len(b) || !pdf.EsRegular(b[fin])) {
			return fin
		}
	}
}

// hayNoOpacos dice si alguno de los estados de los recursos no es opaco o no compone en modo normal.
func (it *Interprete) hayNoOpacos() bool {
	d := it.doc
	for _, v := range d.Dic(it.recursos["ExtGState"]) {
		e := d.Dic(v)
		if estadoOpaco(d, e) && estadoNormal(d, e) {
			continue
		}
		return true
	}
	return false
}

// guardarLetra deja para luego una letra que ocupa caja. false: hay que pintarla ya.
func (it *Interprete) guardarLetra(tr *Trazado, m Matriz, modo int, caja IRect) bool {
	gs, g := &it.gs, &it.guardadas
	if len(g.l) == 0 && (gs.SinTK || it.enTrozos || !it.txt.dentro || it.dest.ko || !gs.transparente(modo) && !it.txt.todas) {
		return false
	}
	n := len(g.gs)
	if n == 0 || !mismaPintura(&g.gs[n-1], gs) {
		if gs.Rec != nil {
			gs.Rec.compartido = true
		}
		gs.Mascara.retener()
		g.gs = append(g.gs, *gs)
		n++
	}
	if math.Abs(m[4]) < 1<<30 && math.Abs(m[5]) < 1<<30 {
		k := sitioLetra{tr, [4]float32{float32(m[0]), float32(m[1]), float32(m[2]), float32(m[3])},
			int64(math.Round(m[4] * 1024)), int64(math.Round(m[5] * 1024)), modo, n - 1}
		if g.donde == nil {
			g.donde = map[sitioLetra]int{}
		}
		if i, ok := g.donde[k]; ok {
			if i == len(g.l)-1 {
				return true
			}
			g.l[i].tr = nil
			g.quitadas++
		}
		g.donde[k] = len(g.l)
	}
	g.l = append(g.l, letraGuardada{tr, m, modo, caja, n - 1})
	if len(g.l) >= maxLetrasGuardadas {
		it.pintarGuardadas()
	}
	return true
}

func mismaPintura(a, b *Estado) bool {
	color := func(a, b *Color) bool {
		return a.r == b.r && a.g == b.g && a.b == b.b && a.Patron == b.Patron && a.Esp == b.Esp
	}
	return a.Rec == b.Rec && a.CTM == b.CTM && a.Mascara == b.Mascara && a.Modo == b.Modo && a.AlfaR == b.AlfaR && a.AlfaT == b.AlfaT &&
		color(&a.Relleno, &b.Relleno) && color(&a.Trazo, &b.Trazo) && a.Estilo.Ancho == b.Estilo.Ancho && a.Estilo.Cap == b.Estilo.Cap &&
		a.Estilo.Join == b.Estilo.Join && a.Estilo.Inglete == b.Estilo.Inglete && a.Estilo.Fase == b.Estilo.Fase && slices.Equal(a.Estilo.Guiones, b.Estilo.Guiones)
}

// pintarGuardadas pinta las letras guardadas, si las hay.
func (it *Interprete) pintarGuardadas() {
	g := it.guardadas
	if len(g.l) == 0 {
		return
	}
	it.guardadas = letrasGuardadas{}
	if g.quitadas > 0 {
		g.l = slices.DeleteFunc(g.l, func(x letraGuardada) bool { return x.tr == nil })
	}
	it.vaciarPend()
	previo := it.gs
	defer func() { it.gs = previo }()
	if !slices.ContainsFunc(g.l, func(x letraGuardada) bool { return g.gs[x.gs].transparente(x.modo) }) {
		for i := range g.l {
			x := &g.l[i]
			it.gs = g.gs[x.gs]
			it.pintarLetra(x.tr, x.m, x.modo, x.caja, it.limite())
		}
		return
	}
	for _, grupo := range juntarPisadas(g.l) {
		if len(grupo) > 1 {
			it.pintarPisadas(g.gs, grupo)
			continue
		}
		x := &grupo[0]
		it.gs = g.gs[x.gs]
		it.pintarLetra(x.tr, x.m, x.modo, x.caja, it.limite())
	}
}

// juntarPisadas reparte las letras en grupos cuyas cajas no se tocan, cada uno en el orden de l.
func juntarPisadas(l []letraGuardada) [][]letraGuardada {
	padre := make([]int, len(l))
	orden := make([]int, len(l))
	for i := range l {
		padre[i], orden[i] = i, i
	}
	raiz := func(i int) int {
		for padre[i] != i {
			padre[i] = padre[padre[i]]
			i = padre[i]
		}
		return i
	}
	slices.SortFunc(orden, func(a, b int) int { return l[a].caja.X0 - l[b].caja.X0 })
	for k, i := range orden {
		for _, j := range orden[k+1:] {
			if l[j].caja.X0 >= l[i].caja.X1 {
				break
			}
			if l[i].caja.Y0 < l[j].caja.Y1 && l[j].caja.Y0 < l[i].caja.Y1 {
				if a, b := raiz(i), raiz(j); a != b {
					padre[max(a, b)] = min(a, b)
				}
			}
		}
	}
	var r [][]letraGuardada
	cual := make([]int, len(l))
	for i := range l {
		if p := raiz(i); p == i {
			cual[i] = len(r)
			r = append(r, []letraGuardada{l[i]})
		} else {
			r[cual[p]] = append(r[cual[p]], l[i])
		}
	}
	return r
}

// maxCapas: píxeles de capas que se tienen a la vez en pintarPisadas.
const maxCapas = 16 << 20

// tanda: letras seguidas con la misma pintura, y lo que ocupan.
type tanda struct {
	ini, fin int
	caja     IRect
}

// pintarPisadas pinta letras que se pisan. De cada una se ve lo que no tapan las siguientes, así que se recorren de la última
// a la primera llevando en libre lo que queda sin tapar de cada píxel. Pero se pintan en su orden: las capas de cada
// tanda se guardan hasta tenerlas todas. Si no caben, se hacen por bloques (ver pintarBloques).
func (it *Interprete) pintarPisadas(gs []Estado, l []letraGuardada) {
	var tandas []tanda
	var todo IRect
	for i := range l {
		it.gs = gs[l[i].gs]
		c := l[i].caja.Interseca(it.limite())
		if c.Vacio() {
			continue
		}
		todo = unirCajas(todo, c)
		if n := len(tandas); n > 0 && l[tandas[n-1].ini].gs == l[i].gs {
			tandas[n-1].fin, tandas[n-1].caja = i+1, unirCajas(tandas[n-1].caja, c)
		} else {
			tandas = append(tandas, tanda{i, i + 1, c})
		}
	}
	if len(tandas) == 0 {
		return
	}
	// Bloques: donde empieza cada uno, en tandas.
	bloques, lleno := []int{0}, 0
	for i, t := range tandas {
		n := 2 * t.caja.W() * t.caja.H()
		if lleno > 0 && lleno+n > max(maxCapas, 8*todo.W()*todo.H()) {
			bloques, lleno = append(bloques, i), 0
		}
		lleno += n
	}
	bloques = append(bloques, len(tandas))

	libre := &Cobertura{R: todo, A: make([]float32, todo.W()*todo.H())}
	for i := range libre.A {
		libre.A[i] = 1
	}
	it.pintarBloques(gs, l, tandas, bloques, &loDeDetras{libre: libre, puesto: &Cobertura{R: todo, A: make([]float32, len(libre.A))}})
}

// loDeDetras: lo que hacen en cada píxel las tandas que van detrás de una.
type loDeDetras struct {
	libre  *Cobertura // lo que dejan sin tapar
	puesto *Cobertura // lo que tapan, contando la opacidad. Nil si alguna no se mezcla de la forma normal
}

// capasTanda da lo que se ve del relleno y del trazo de una tanda, y la añade a lo de detrás.
func (it *Interprete) capasTanda(gs []Estado, l []letraGuardada, t tanda, d *loDeDetras) (relleno, trazo *Cobertura) {
	it.gs = gs[l[t.ini].gs]
	if it.gs.Modo != FNormal {
		d.puesto = nil
	}
	if d.libre.nada(t.caja) {
		return nil, nil
	}
	modoR, modoT := false, false
	for j := t.ini; j < t.fin; j++ {
		modoR = modoR || l[j].modo != 1 && l[j].modo != 5
		modoT = modoT || l[j].modo%4 != 0
	}
	if modoR {
		relleno = &Cobertura{R: t.caja, A: make([]float32, t.caja.W()*t.caja.H())}
	}
	if modoT {
		trazo = &Cobertura{R: t.caja, A: make([]float32, t.caja.W()*t.caja.H())}
	}
	it.destaparTanda(gs, l, t, d.libre, relleno, trazo)
	// Las capas no se pisan, pero al poner una sobre otra en un píxel que se reparten se lleva una parte de la de antes: se
	// compensa.
	if d.puesto != nil {
		trazo.compensar(d.puesto, it.gs.AlfaT, it.gs.Mascara)
		relleno.compensar(d.puesto, it.gs.AlfaR, it.gs.Mascara)
	}
	return relleno, trazo
}

// pintarBloques pinta, en orden, las tandas de los bloques que hay entre los cortes. d es lo que hacen las que van detrás de
// todos ellos, y lo cambia. Con varios parte los cortes en dos mitades: apunta lo que tapa la segunda, pinta la
// primera y después la segunda. Se guarda una copia por nivel y cada letra se rasteriza una vez por nivel.
func (it *Interprete) pintarBloques(gs []Estado, l []letraGuardada, tandas []tanda, cortes []int, d *loDeDetras) {
	if len(cortes) > 2 {
		m := len(cortes) / 2
		copia := &loDeDetras{libre: &Cobertura{R: d.libre.R, A: slices.Clone(d.libre.A)}}
		if d.puesto != nil {
			copia.puesto = &Cobertura{R: d.puesto.R, A: slices.Clone(d.puesto.A)}
		}
		for i := cortes[len(cortes)-1] - 1; i >= cortes[m]; i-- {
			it.capasTanda(gs, l, tandas[i], copia)
		}
		it.pintarBloques(gs, l, tandas, cortes[:m+1], copia)
		it.pintarBloques(gs, l, tandas, cortes[m:], d)
		return
	}
	type capa struct{ relleno, trazo *Cobertura }
	ini, fin := cortes[0], cortes[1]
	capas := make([]capa, fin-ini)
	for i := fin - 1; i >= ini; i-- {
		capas[i-ini].relleno, capas[i-ini].trazo = it.capasTanda(gs, l, tandas[i], d)
	}
	for i, c := range capas {
		it.gs = gs[l[tandas[ini+i].ini].gs]
		if c.relleno != nil {
			it.pintar(it.conRecorte(c.relleno), &it.gs.Relleno, it.gs.AlfaR)
		}
		if c.trazo != nil {
			it.pintar(it.conRecorte(c.trazo), &it.gs.Trazo, it.gs.AlfaT)
		}
		capas[i] = capa{}
	}
}

// destaparTanda recorre las letras de una tanda de la última a la primera: suma lo que se ve de cada una a las capas y lo
// quita de libre.
func (it *Interprete) destaparTanda(gs []Estado, l []letraGuardada, t tanda, libre, relleno, trazo *Cobertura) {
	it.gs = gs[l[t.ini].gs]
	lim := it.limite()
	for i := t.fin - 1; i >= t.ini; i-- {
		x := &l[i]
		if libre.nada(x.caja.Interseca(lim)) {
			continue // fuera, o tapada del todo
		}
		covR, covT := it.coberturasLetra(x.tr, x.m, x.modo, lim)
		if covR != nil && covT != nil {
			quitar(covR, covT)
		}
		sumarLibre(relleno, covR, libre)
		sumarLibre(trazo, covT, libre)
		// La forma de la letra es la suma de las dos, que ya no se pisan.
		taparCon(libre, covR, covT)
	}
}

// compensar sube c, que se va a pintar con opacidad alfa por mascara, para que tras pintar encima lo que lleva puesto quede
// lo que era, y lo suma a puesto.
func (c *Cobertura) compensar(puesto *Cobertura, alfa float32, mascara *Cobertura) {
	if c == nil {
		return
	}
	r := c.R.Interseca(puesto.R)
	for y := r.Y0; y < r.Y1; y++ {
		fc := c.A[(y-c.R.Y0)*c.R.W()+(r.X0-c.R.X0):][:r.W()]
		fp := puesto.A[(y-puesto.R.Y0)*puesto.R.W()+(r.X0-puesto.R.X0):]
		for x, v := range fc {
			if v <= 0 {
				continue
			}
			a := alfa
			if mascara != nil {
				a *= mascara.en(x+r.X0, y)
			}
			if p := fp[x]; p > 0 && p < 1-1e-3 {
				fc[x] = min(v/(1-p), 1)
			}
			fp[x] = min(fp[x]+v*a, 1)
		}
	}
}

// nada dice si c está a cero en todo r.
func (c *Cobertura) nada(r IRect) bool {
	r = r.Interseca(c.R)
	for y := r.Y0; y < r.Y1; y++ {
		for _, v := range c.A[(y-c.R.Y0)*c.R.W()+(r.X0-c.R.X0):][:max(r.W(), 0)] {
			if v != 0 {
				return false
			}
		}
	}
	return true
}

func unirCajas(a, b IRect) IRect {
	if a.Vacio() {
		return b
	}
	return IRect{min(a.X0, b.X0), min(a.Y0, b.Y0), max(a.X1, b.X1), max(a.Y1, b.Y1)}
}

// taparCon quita de a lo que cubre una letra de relleno b y trazo c, que no se pisan: a·(1-b-c).
func taparCon(a, b, c *Cobertura) {
	switch {
	case b == nil && c == nil:
	case c == nil:
		quitar(a, b)
	case b == nil:
		quitar(a, c)
	default:
		r := a.R.Interseca(IRect{min(b.R.X0, c.R.X0), min(b.R.Y0, c.R.Y0), max(b.R.X1, c.R.X1), max(b.R.Y1, c.R.Y1)})
		for y := r.Y0; y < r.Y1; y++ {
			for x := r.X0; x < r.X1; x++ {
				if v := &a.A[(y-a.R.Y0)*a.R.W()+x-a.R.X0]; *v != 0 {
					*v *= 1 - min(b.en(x, y)+c.en(x, y), 1)
				}
			}
		}
	}
}

func (c *Cobertura) en(x, y int) float32 {
	if x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
		return 0
	}
	return min(c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0], 1)
}

// sumarLibre suma a la capa a lo que se ve de b: b·libre.
func sumarLibre(a, b, libre *Cobertura) {
	if a == nil || b == nil {
		return
	}
	r := a.R.Interseca(b.R).Interseca(libre.R)
	for y := r.Y0; y < r.Y1; y++ {
		fa := a.A[(y-a.R.Y0)*a.R.W()+(r.X0-a.R.X0):][:r.W()]
		fb := b.A[(y-b.R.Y0)*b.R.W()+(r.X0-b.R.X0):][:r.W()]
		fl := libre.A[(y-libre.R.Y0)*libre.R.W()+(r.X0-libre.R.X0):][:r.W()]
		for x := range fa {
			fa[x] = min(fa[x]+min(fb[x], 1)*fl[x], 1)
		}
	}
}

// coberturasLetra: lo que cubren el relleno y el trazo de una letra (nil: nada).
func (it *Interprete) coberturasLetra(tr *Trazado, m Matriz, modo int, lim IRect) (relleno, trazo *Cobertura) {
	if modo != 1 && modo != 5 {
		l := it.lineas.Reiniciar()
		LineasRelleno(it.aplanarGlifo(tr, m, tolGlifo(m)), l)
		relleno = rasterizarLetra(tr, l, lim)
	}
	if modo%4 != 0 {
		trazo = it.trazoLetra(tr, m, lim)
	}
	return relleno, trazo
}
