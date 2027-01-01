package render

import (
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"gopdf/pdf"
)

// Saltos: al dibujar por bandas (ver dibujarPorBandas), cada una ejecuta el mismo contenido, y casi todo cae fuera de
// ella. La primera que lo ejecuta entero apunta qué filas puede tocar cada trozo que no deja nada detrás (un trazado
// que se pinta, una cadena de texto, lo que va entre q y su Q), y las demás se saltan sin leerlos los que no tocan las
// suyas. Lo que se salta no habría pintado nada: cada píxel recibe lo mismo y en el mismo orden.

// salto es el trozo [ini, fin) de un contenido y las filas del dispositivo que puede tocar, [y0, y1). Con fin 0 no se
// puede saltar. texto, si no es -1, es dónde queda el texto al acabar.
type salto struct {
	ini, fin int32
	y0, y1   int32
	texto    int32
}

// saltosContenido son los de un contenido, por orden de ini; uno que contiene a otros va antes que ellos.
type saltosContenido struct {
	l      []salto
	textos []posTexto
	guia   *guiaSaltos // si aún se están apuntando
}

// guiaSaltos son los del contenido de la página según los apunta la primera banda. Las demás la siguen: se saltan lo ya
// apuntado y solo esperan si la alcanzan. El tramo en que ella llena las cachés no lo pasan paradas.
type guiaSaltos struct {
	mu        sync.Mutex
	cond      sync.Cond
	l         []salto
	textos    []posTexto
	hasta     int // están todos los que empiezan antes
	acabada   bool
	largo     bool // quien apunta está con algo largo: no se le espera
	esperando int
	ultima    time.Time // cuándo se publicó por última vez; solo la mira quien apunta
}

func nuevaGuiaSaltos() *guiaSaltos {
	g := &guiaSaltos{}
	g.cond.L = &g.mu
	return g
}

const (
	operadoresGuia = 64                     // cada cuántos se mira si toca publicar
	pasoSinGuia    = 16                     // octetos que se leen sin guía antes de volver a mirarla
	ritmoGuia      = 100 * time.Microsecond // despertar a quien espera cuesta: no más a menudo
)

// publicar deja ver lo apuntado hasta ahora.
func (g *guiaSaltos) publicar(a *apunteSaltos, acabada, largo bool) {
	n, hasta := len(a.s.l), int(a.previo)
	if !acabada {
		if a.junto >= 0 && a.juntos < maxSaltosJuntos {
			if f := a.s.l[a.junto].fin; f == a.previo || f == a.tramo { // aún puede crecer
				n, hasta = int(a.junto), int(a.s.l[a.junto].ini)
			}
		}
		if a.tramo >= 0 {
			hasta = min(hasta, int(a.tramo))
		}
	}
	g.mu.Lock()
	g.l, g.textos, g.hasta, g.acabada, g.largo = a.s.l[:n], a.s.textos, hasta, acabada, largo
	if g.esperando > 0 {
		g.cond.Broadcast()
	}
	g.mu.Unlock()
}

// acabar despierta a los que esperan, aunque la banda que apuntaba se haya abandonado.
func (g *guiaSaltos) acabar() {
	g.mu.Lock()
	g.acabada = true
	g.cond.Broadcast()
	g.mu.Unlock()
}

// mirar espera a que se sepa qué saltos empiezan en i y pone en s los que haya. Da hasta dónde están todos; o, si quien los
// apunta tiene para rato, hasta dónde seguir leyendo sin ellos: se hace algo de más, pero con un hilo que estaría parado.
func (g *guiaSaltos) mirar(s *saltosContenido, i int, espera *time.Duration) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hasta <= i && !g.acabada && !g.largo {
		t := time.Now()
		g.esperando++
		for g.hasta <= i && !g.acabada && !g.largo {
			g.cond.Wait()
		}
		g.esperando--
		*espera += time.Since(t)
	}
	s.l, s.textos = g.l, g.textos
	if g.acabada {
		s.guia = nil
		return math.MaxInt
	}
	if g.hasta <= i {
		return i + pasoSinGuia
	}
	return g.hasta
}

// posTexto es lo que cambia en el texto activo al mostrar una cadena.
type posTexto struct {
	tm, tlm Matriz
	dentro  bool
	bloque  int
}

// claveSaltos: el contenido y todo lo que decide qué filas toca. (El color y el recorte no: solo pueden quitar.)
type claveSaltos struct {
	b       *byte
	n       int
	ctm     Matriz
	ancho   float64
	inglete float64
	texto   EstadoTexto
	oculto  int
}

const (
	minContenidoSaltos = 256 // octetos: con menos no compensa apuntar
	maxSaltosGuardados = 64  // contenidos distintos de una página
	margenSaltos       = 3   // filas de más a cada lado: ajustes a píxeles enteros y suavizado
	maxSaltosJuntos    = 32  // trazados seguidos que además se pueden saltar de una vez
)

var sinSaltos = os.Getenv("GOPDF_SINSALTOS") != ""

// almacenSaltos: los de una página, que comparten sus bandas.
type almacenSaltos struct {
	mu sync.Mutex
	m  map[claveSaltos]*saltosContenido
}

func (a *almacenSaltos) buscar(k claveSaltos) (s *saltosContenido, lleno bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.m[k], len(a.m) >= maxSaltosGuardados
}

func (a *almacenSaltos) guardar(k claveSaltos, s *saltosContenido) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		a.m = map[claveSaltos]*saltosContenido{}
	}
	if a.m[k] == nil {
		a.m[k] = s
	}
}

// ejecutarConSaltos es Ejecutar en una banda. Falso, y no ha hecho nada, si este contenido no lo admite.
func (it *Interprete) ejecutarConSaltos(b []byte) bool {
	if it.enBandas == nil || it.enCopia || it.enGlifo || sinSaltos || len(b) < minContenidoSaltos || len(b) > math.MaxInt32 || !it.tr.Vacio() || it.recPend != 0 {
		return false
	}
	e := &it.gs.Estilo
	k := claveSaltos{&b[0], len(b), it.gs.CTM, e.Ancho, e.Inglete, it.gs.Texto, it.oculto}
	if !k.ctm.Finita() || k.ancho != k.ancho || k.inglete != k.inglete {
		return false
	}
	if g := it.guia; g != nil {
		it.guia = nil
		if it.dest.R.Y0 > 0 {
			it.saltos = &saltosContenido{guia: g}
			it.ejecutarSeguido(b)
			it.saltos = nil
			return true
		}
		a := &apunteSaltos{tramo: -1, junto: -1, guia: g}
		it.apunte = a
		it.ejecutarSeguido(b)
		it.apunte = nil
		g.publicar(a, true, false)
		return true
	}
	s, lleno := it.enBandas.saltos.buscar(k)
	if s == nil && lleno {
		return false
	}
	if s != nil {
		it.saltos = s
		it.ejecutarSeguido(b)
		it.saltos = nil
		return true
	}
	a := &apunteSaltos{tramo: -1, junto: -1}
	it.apunte = a
	it.ejecutarSeguido(b)
	it.apunte = nil
	it.enBandas.saltos.guardar(k, &a.s)
	return true
}

// apunteSaltos apunta los saltos de un contenido mientras se ejecuta.
type apunteSaltos struct {
	s      saltosContenido
	previo int32 // dónde acabó el operador anterior
	tramo  int32 // dónde empezó el trazado en curso; -1 si no se podrá saltar
	y0, y1 int32 // filas que toca el operador en curso
	junto  int32 // el salto que reúne los trazados seguidos, o -1
	juntos int
	q      []abiertoSaltos
	guia   *guiaSaltos // dónde se publican, si alguien los sigue
	cuenta int
}

// abiertoSaltos: una q cuya Q no ha llegado.
type abiertoSaltos struct {
	k         int32 // su salto, o -1
	y0, y1    int32
	marcas    int // contenido marcado abierto, que tiene que ser el mismo al acabar
	minMarcas int
	txt       textoActivo
}

const (
	filaMin = math.MinInt32
	filaMax = math.MaxInt32
)

// nota apunta que el operador en curso puede tocar r (en píxeles).
func (a *apunteSaltos) nota(r Rect) {
	if !(r.Y0 > -1e9 && r.Y1 < 1e9 && r.Y0 <= r.Y1) {
		if r.Y0 == math.Inf(1) && r.Y1 == math.Inf(-1) {
			return // un trazado sin puntos
		}
		a.todo()
		return
	}
	a.y0 = min(a.y0, int32(math.Floor(r.Y0))-margenSaltos)
	a.y1 = max(a.y1, int32(math.Ceil(r.Y1))+margenSaltos)
}

// todo apunta que el operador en curso puede tocar cualquier fila.
func (a *apunteSaltos) todo() { a.y0, a.y1 = filaMin, filaMax }

func (a *apunteSaltos) pos(ta *textoActivo) int32 {
	a.s.textos = append(a.s.textos, posTexto{ta.tm, ta.tlm, ta.dentro, ta.bloque})
	return int32(len(a.s.textos) - 1)
}

// operadorApuntado ejecuta un operador que acaba en fin y apunta lo que puede tocar.
func (it *Interprete) operadorApuntado(op []byte, ops []operando, fin int) {
	a := it.apunte
	a.y0, a.y1 = filaMax, filaMin
	previo := a.previo
	a.previo = int32(fin)
	texto := false
	acaba := false // el operador acaba un trazado
	abre, cierra := false, false
	switch string(op) {
	case "m", "l", "c", "v", "y", "h", "re":
		if a.tramo < 0 && it.tr.Vacio() && it.recPend == 0 {
			a.tramo = previo
		}
	case "f", "F", "f*":
		a.nota(it.tr.Caja(it.gs.CTM))
		acaba = true
	case "S", "s", "B", "B*", "b", "b*":
		e := &it.gs.Estilo
		g := e.Ancho * it.gs.CTM.EscalaMax()
		x := g/2 + g*math.Abs(e.Inglete) + 2
		if r := it.tr.Caja(it.gs.CTM); r.Y0 <= r.Y1 || r.Y0 != r.Y0 {
			a.nota(Rect{r.X0 - x, r.Y0 - x, r.X1 + x, r.Y1 + x})
		}
		acaba = true
	case "n":
		acaba = true
	case "q":
		abre = true
	case "Q":
		cierra = true
	case "Tj", "TJ", "'":
		texto = true
		if t := &it.gs.Texto; it.oculto > 0 || t.Fuente == nil || t.Tr >= 4 || it.enGlifo { // en un glifo, con el estado de fuera
			a.todo()
		}
		a.tramo = -1
	case "\"": // además cambia el espaciado: no se salta
		if t := &it.gs.Texto; it.oculto > 0 || t.Fuente == nil || t.Tr >= 4 {
			a.todo()
		}
		a.tramo = -1
	case "Do":
		a.nota(it.cajaXObjeto(ops))
		a.tramo = -1
	case "sh", "d0", "d1", "ET":
		if op[0] == 'd' && it.enGlifo {
			break // solo dicen cómo es el glifo
		}
		if op[0] != 'E' || it.txt.recorte != nil {
			a.todo()
		}
		a.tramo = -1
	default:
		a.tramo = -1
	}
	if abre {
		k := int32(-1)
		if it.tr.Vacio() && it.recPend == 0 && len(it.pila) < 4000 {
			k = int32(len(a.s.l))
			a.s.l = append(a.s.l, salto{ini: previo, texto: -1})
		}
		a.q = append(a.q, abiertoSaltos{k, filaMax, filaMin, len(it.marcas), len(it.marcas), it.txt})
		a.tramo = -1
	}
	recorta := it.recPend != 0
	largo := string(op) == "Do" || string(op) == "sh"
	if g := a.guia; g != nil {
		// Antes de algo largo, lo que hay; si no, de vez en cuando.
		a.cuenta++
		if largo || a.cuenta%operadoresGuia == 0 {
			if t := time.Now(); largo || t.Sub(g.ultima) > ritmoGuia {
				g.ultima = t
				if !largo {
					a.previo = previo // este aún no
				} // uno largo no apunta ningún salto suyo: nadie tiene que esperar a que acabe
				g.publicar(a, false, largo)
				a.previo = int32(fin)
			}
		}
	}
	it.operador(op, ops)
	if largo && a.guia != nil {
		a.guia.publicar(a, false, false)
	}
	if n := len(a.q); n > 0 {
		x := &a.q[n-1]
		x.y0, x.y1 = min(x.y0, a.y0), max(x.y1, a.y1)
		x.minMarcas = min(x.minMarcas, len(it.marcas))
	}
	switch {
	case acaba:
		if a.tramo >= 0 && !recorta {
			a.trazado(salto{a.tramo, int32(fin), a.y0, a.y1, -1})
		}
		a.tramo = -1
	case texto:
		if a.y0 != filaMin {
			a.s.l = append(a.s.l, salto{previo, int32(fin), a.y0, a.y1, a.pos(&it.txt)})
		}
	case cierra:
		a.tramo = -1
		n := len(a.q)
		if n == 0 {
			return
		}
		x := a.q[n-1]
		a.q = a.q[:n-1]
		if x.k >= 0 && it.tr.Vacio() && it.recPend == 0 && x.marcas == len(it.marcas) && x.minMarcas == x.marcas && it.txt.recorte == x.txt.recorte {
			s := &a.s.l[x.k]
			s.y0, s.y1 = x.y0, x.y1
			if it.txt != x.txt {
				s.texto = a.pos(&it.txt)
			}
			atomic.StoreInt32(&s.fin, int32(fin)) // lo último: puede haber quien lo esté mirando
		}
		if n > 1 {
			p := &a.q[n-2]
			p.y0, p.y1, p.minMarcas = min(p.y0, x.y0), max(p.y1, x.y1), min(p.minMarcas, x.minMarcas)
		}
	}
}

// trazado apunta el de un trazado, y lo reúne con los que lo tocan.
func (a *apunteSaltos) trazado(s salto) {
	if a.junto >= 0 && a.s.l[a.junto].fin == s.ini && a.juntos < maxSaltosJuntos {
		j := &a.s.l[a.junto]
		j.fin, j.y0, j.y1 = s.fin, min(j.y0, s.y0), max(j.y1, s.y1)
		a.juntos++
	} else {
		a.junto, a.juntos = int32(len(a.s.l)), 1
		a.s.l = append(a.s.l, s)
	}
	a.s.l = append(a.s.l, s)
}

// cajaXObjeto es lo que puede tocar un Do, en píxeles; infinita si no se sabe.
func (it *Interprete) cajaXObjeto(ops []operando) Rect {
	todo := Rect{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)}
	if len(ops) == 0 || ops[len(ops)-1].t != tNombre {
		return todo
	}
	d := it.doc
	s := d.Str(d.Dic(it.recursos["XObject"])[pdf.Name(ops[len(ops)-1].s)])
	if s == nil {
		return todo
	}
	switch d.Nombre(s.Dict["Subtype"]) {
	case "Image":
		return Rect{0, 0, 1, 1}.Transformar(it.gs.CTM)
	case "Form":
		m := Identidad
		if v := d.Nums(s.Dict["Matrix"]); len(v) == 6 {
			m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
		}
		if c := d.Nums(s.Dict["BBox"]); len(c) >= 4 {
			return Rect{min(c[0], c[2]), min(c[1], c[3]), max(c[0], c[2]), max(c[1], c[3])}.Transformar(m.Mul(it.gs.CTM))
		}
	}
	return todo
}

// saltar mira, con i donde acabó un operador, si los saltos que empiezan ahí se pueden dar. Da la posición donde sigue
// el contenido, el primer salto que queda por mirar y dónde empieza.
func (it *Interprete) saltar(i, k int) (int, int, int) {
	s := it.saltos
	for {
		if k >= len(s.l) {
			if s.guia == nil {
				return i, k, math.MaxInt
			}
			if hasta := s.guia.mirar(s, i, &it.espera); k >= len(s.l) {
				return i, k, hasta
			}
		}
		x := &s.l[k]
		if int(x.ini) > i {
			return i, k, int(x.ini)
		}
		k++
		fin := atomic.LoadInt32(&x.fin)
		if int(x.ini) < i || fin == 0 || int(x.y0) < it.dest.R.Y1 && int(x.y1) > it.dest.R.Y0 {
			continue
		}
		if x.texto >= 0 {
			if int(x.texto) >= len(s.textos) {
				continue // se acaba de apuntar: el sitio no lo tenemos
			}
			p := &s.textos[x.texto]
			if p.bloque != it.txt.bloque {
				it.pintarGuardadas()
			}
			it.txt.tm, it.txt.tlm, it.txt.dentro, it.txt.bloque = p.tm, p.tlm, p.dentro, p.bloque
		}
		if x.y0 <= x.y1 {
			it.pintarFondo() // de haberlo pintado, el fondo iría delante
		}
		it.ultRec = nil
		i = int(fin)
	}
}

// imagenEnLinea apunta la caja de una imagen en línea, que no pasa por operadorApuntado.
func (a *apunteSaltos) imagenEnLinea(it *Interprete) {
	a.tramo = -1
	a.y0, a.y1 = filaMax, filaMin
	a.nota(Rect{0, 0, 1, 1}.Transformar(it.gs.CTM))
	if n := len(a.q); n > 0 {
		x := &a.q[n-1]
		x.y0, x.y1 = min(x.y0, a.y0), max(x.y1, a.y1)
	}
}

// Glifos Type 3: cada uno es un contenido, y con el texto de una página entera cada banda los ejecutaba todos. La primera
// vez que se dibuja uno se apunta qué filas toca respecto a su origen; con la misma matriz son siempre las mismas.

// claveT3: un glifo y lo que decide qué filas toca desde su origen.
type claveT3 struct {
	f       *Tipo
	code    int
	m       [4]float64
	ancho   float64
	inglete float64
}

// filasT3: las que puede tocar, desde la del origen.
type filasT3 struct {
	y0, y1 float64
	todas  bool // no se sabe
	vacio  bool // ninguna
}

// filasDeGlifo marca, en la pila de q de un apunte, la entrada que reúne el glifo entero.
const filasDeGlifo = -7

// filasGlifo reúne lo apuntado de un glifo con el origen en la fila y.
func (a *apunteSaltos) filasGlifo(y float64) filasT3 {
	if len(a.q) == 0 || a.q[0].k != filasDeGlifo {
		return filasT3{todas: true} // sobra alguna Q
	}
	y0, y1 := int32(filaMax), int32(filaMin)
	for _, x := range a.q {
		y0, y1 = min(y0, x.y0), max(y1, x.y1)
	}
	if y0 == filaMin || y1 == filaMax {
		return filasT3{todas: true}
	}
	if y0 > y1 {
		return filasT3{vacio: true}
	}
	return filasT3{y0: float64(y0) - y, y1: float64(y1) - y}
}

// en da las filas con el origen en y. Una de más a cada lado: las cajas se apuntaron redondeadas.
func (c filasT3) en(y float64) (y0, y1 int32) {
	a, b := math.Floor(c.y0+y)-1, math.Ceil(c.y1+y)+1
	switch {
	case c.vacio:
		return filaMax, filaMin
	case c.todas || !(a > -1e9 && b < 1e9):
		return filaMin, filaMax
	}
	return int32(a), int32(b)
}
