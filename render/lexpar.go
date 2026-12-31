package render

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"gopdf/pdf"
)

// Lectura en paralelo de contenidos enormes. El texto se corta en trozos por saltos de línea y cada trozo se
// convierte en fichas (números, operadores y el resto de operandos) en su propio hilo. Luego se ejecutan en
// orden, sin volver a leer texto.
//
// El corte es especulativo: un trozo empieza tras un salto de línea, pero ese punto puede caer dentro de una
// cadena, un array, un diccionario o un comentario que vienen de antes. Por eso el trozo anterior, al leer,
// sigue hasta llegar al comienzo del siguiente: si se detiene justo ahí, el corte era bueno (leer desde un
// límite de ficha real es determinista); si se pasa, el trozo siguiente se vuelve a leer desde donde se paró.

// Las fichas de un trozo: los números en nums, los demás operandos en otros (con cuántos números
// había antes de cada uno, que da el orden entre ambos) y los operadores en ops (posición<<8 | largo).
type fichas struct {
	ini, fin int // [ini, fin) del contenido
	para     int // límite con el que se leyó
	nums     []float64
	otros    []otroOp
	raros    []operando // ver otroOp
	ops      []fichaOp
	bi       bool     // hay una imagen en línea: no se usa este camino
	espacios [][]byte // los de los cs de vivas
	vivas    []int32  // los operadores que cuentan para el estado final (ver vivas.go), si podado
	podado   bool
	w        bool // hay un recorte (W, W*): la pasada de estado necesita la geometría (ver interpar.go)
}

// fichaOp: un operador leído. Todo junto (una sola lista que crece, no cuatro).
type fichaOp struct {
	// cod: su código (ver codigoOp) | cuántos otros operandos lleva << 8 (hasta 255) | cuántos números << 16
	// (hasta 65535).
	cod uint32
	// Dónde empieza, desde ini (hasta 1<<24) << 8 | su largo (hasta 255).
	pos uint32
	// Cuántos números y otros operandos hay antes (sus operandos son lo que hay entre el operador anterior
	// y él).
	n, x int32
}

// opDe: el nombre del operador o (de unas fichas que empiezan en ini de b).
func opDe(b []byte, ini int, o fichaOp) []byte {
	if c := uint8(o.cod); c != 0 {
		return nombreOp[c]
	}
	p := ini + int(o.pos>>8)
	return b[p : p+int(o.pos&255)]
}

// nombreCrudo lee el nombre que empieza en b[i] ('/'). Sin '#' no se copia: es b[a:z] (que dura lo que la
// página; nadie cambia los bytes de un operando) y copia es nil. Devuelve también dónde sigue (j).
func nombreCrudo(b []byte, i int) (a, z int, copia []byte, j int) {
	j = i + 1
	for j < len(b) && pdf.EsRegular(b[j]) {
		if b[j] == '#' {
			nm, j := pdf.LeerNombre(b, i)
			return 0, 0, []byte(nm), j
		}
		j++
	}
	return i + 1, j, nil, j
}

// literalCruda lee la cadena entre paréntesis que empieza en b[i]. Sin escapes ni retornos de carro no se
// copia (ver nombreCrudo).
func literalCruda(b []byte, i int) (a, z int, copia []byte, j int) {
	nivel := 1
	for j := i + 1; j < len(b); j++ {
		switch b[j] {
		case '\\', '\r':
			s, j := pdf.LeerLiteral(b, i)
			return 0, 0, []byte(s), j
		case '(':
			nivel++
		case ')':
			nivel--
			if nivel == 0 {
				return i + 1, j, nil, j + 1
			}
		}
	}
	s, j := pdf.LeerLiteral(b, i)
	return 0, 0, []byte(s), j
}

// listaCruda: si en b[i] ('[') empieza un array como los de TJ, solo con cadenas entre paréntesis (sin escapes ni otros
// paréntesis dentro) y números corrientes, y con alguna cadena, da dónde sigue; si no, 0. Un array así no hace falta
// convertirlo en objetos: se recorre tal cual (ver mostrarLista).
func listaCruda(b []byte, i int) int {
	hay := false
	for j := i + 1; j < len(b); {
		switch c := b[j]; {
		case c == '(':
			for j++; j < len(b) && b[j] != ')'; j++ {
				if b[j] == '\\' || b[j] == '\r' || b[j] == '(' {
					return 0
				}
			}
			j++
			hay = true
		case c == ']':
			if !hay {
				return 0
			}
			return j + 1
		case pdf.EsBlanco(c):
			j++
		case c == '-' || c == '.' || c >= '0' && c <= '9':
			// Con más de 15 caracteres, la lectura rápida ya no redondea igual.
			k, cif, puntos := j, 0, 0
			if c == '-' {
				k++
			}
			for ; k < len(b) && (b[k] == '.' || b[k] >= '0' && b[k] <= '9'); k++ {
				if b[k] == '.' {
					puntos++
				} else {
					cif++
				}
			}
			if cif == 0 || cif > 15 || puntos > 1 || k >= len(b) || b[k] != '(' && b[k] != ']' && !pdf.EsBlanco(b[k]) {
				return 0
			}
			j = k
		default:
			return 0
		}
	}
	return 0
}

// otroOp: un operando que no es un número, sin punteros (el recolector no recorre las listas de fichas ni
// hay barreras al llenarlas). Un nombre o una cadena que están tal cual en el contenido son b[ini+a:ini+z]
// (t es tNombre, tCadena o tLista); lo demás (copiado: con escapes, hexadecimal, arrays, diccionarios, true...) va en
// raros[a] (t es tRaro).
type otroOp struct {
	t    uint8
	a, z uint32
	n    int32 // cuántos números había antes
}

const tRaro = 255

// raro guarda un operando que no está tal cual en el contenido.
func (t *fichas) raro(n int, o operando) otroOp {
	t.raros = append(t.raros, o)
	return otroOp{t: tRaro, a: uint32(len(t.raros) - 1), n: int32(n)}
}

// operandoOtro da el operando x de t (leídas de b).
func (t *fichas) operandoOtro(b []byte, x int) operando {
	o := t.otros[x]
	if o.t == tRaro {
		return t.raros[o.a]
	}
	a, z := t.ini+int(o.a), t.ini+int(o.z)
	return operando{t: o.t, s: b[a:z:z]}
}

// maxBuscaPintar: hasta dónde se busca un sitio mejor para cortar (ver trasPintar); en trozos pequeños, menos.
const maxBuscaPintar = 32 << 10

// trasPintar busca en b[q:lim] un operador que deja el trazado acabado (o un ET) y da dónde empieza lo siguiente; 0 si
// no lo hay. Un corte en medio de un trazado también vale, pero entonces el trozo siguiente no puede pintarlo hasta que
// este acabe entero, y si a todos les pasa van en fila en vez de a la vez. Que caiga dentro de una cadena da igual que
// con cualquier otro corte: se nota al leer.
func trasPintar(b []byte, q, lim int) int {
	for i := q; i+3 < lim; i++ {
		if !pdf.EsBlanco(b[i]) {
			continue
		}
		j := i + 2
		switch c := b[i+1]; {
		case c == 'E' && b[i+2] == 'T':
			j++
		case c == 'f' || c == 'F' || c == 'S' || c == 'B' || c == 'b' || c == 's':
			if b[j] == '*' {
				j++
			}
		default:
			continue
		}
		if !pdf.EsBlanco(b[j]) {
			continue
		}
		for j < lim && pdf.EsBlanco(b[j]) {
			j++
		}
		if j < lim {
			return j
		}
	}
	return 0
}

// umbralLexPar: tamaño a partir del cual el contenido se lee en paralelo.
var umbralLexPar = 8 << 20

// Tamaño de los trozos (las pruebas los hacen diminutos para tener miles de límites entre trozos).
var trozoMin, trozoMax = 1 << 20, 1 << 20

// sinMapaSep: leer todas las fichas de una en una (para comparar).
var sinMapaSep = os.Getenv("GOPDF_SINMAPA") != ""

// leerFichas lee desde ini hasta llegar (en un límite de ficha) a para o más allá, y deja en t.fin dónde paró.
func leerFichas(b []byte, ini, para int, t *fichas) {
	t.ini = ini
	t.bi, t.w, t.podado = false, false, false
	t.nums = t.nums[:0]
	t.ops = t.ops[:0]
	finN, finX := 0, 0 // números y otros que había en el operador anterior
	t.otros, t.raros = t.otros[:0], t.raros[:0]
	i := ini
	mapa := mapaSep{base: -letrasMapa - 1}
	for i < len(b) {
		// Lo más frecuente, seguido; lo demás, de una en una.
		if !sinMapaSep {
			i, finN, finX = mapa.leerSeguidas(b, i, para, t, finN, finX)
		}
		c := b[i]
		if pdf.EsBlanco(c) {
			i = saltarIguales(b, i+1, len(b))
			continue
		}
		if i >= para { // también delante de un comentario: si no, una racha de ellos se leería entera en cada trozo
			break
		}
		if c == '%' {
			i = finComentario(b, i)
			continue
		}
		switch {
		case c == '/':
			a, z, copia, j := nombreCrudo(b, i)
			i = j
			if copia != nil {
				t.otros = append(t.otros, t.raro(len(t.nums), operando{t: tNombre, s: copia}))
			} else {
				t.otros = append(t.otros, otroOp{t: tNombre, a: uint32(a - ini), z: uint32(z - ini), n: int32(len(t.nums))})
			}
			continue
		case c == '(':
			a, z, copia, j := literalCruda(b, i)
			i = j
			if copia != nil {
				t.otros = append(t.otros, t.raro(len(t.nums), operando{t: tCadena, s: copia}))
			} else {
				t.otros = append(t.otros, otroOp{t: tCadena, a: uint32(a - ini), z: uint32(z - ini), n: int32(len(t.nums))})
			}
			continue
		case c == '<':
			if i+1 < len(b) && b[i+1] == '<' {
				o, j := leerObjetoContenido(b, i)
				i = j
				t.otros = append(t.otros, t.raro(len(t.nums), operando{t: tObj, o: o}))
				continue
			}
			s, j := pdf.LeerHex(b, i)
			i = j
			t.otros = append(t.otros, t.raro(len(t.nums), operando{t: tCadena, s: []byte(s)}))
			continue
		case c == '[':
			if j := listaCruda(b, i); j > 0 {
				t.otros = append(t.otros, otroOp{t: tLista, a: uint32(i - ini), z: uint32(j - ini), n: int32(len(t.nums))})
				i = j
				continue
			}
			o, j := leerObjetoContenido(b, i)
			i = j
			t.otros = append(t.otros, t.raro(len(t.nums), operando{t: tObj, o: o}))
			continue
		case c == ']' || c == '>' || c == ')' || c == '{' || c == '}':
			i++
			continue
		case c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9'):
			v, j := leerNumeroRapido(b, i)
			i = j
			t.nums = append(t.nums, v)
			continue
		}
		j := i
		for j < len(b) && pdf.EsRegular(b[j]) {
			j++
		}
		if j == i {
			i++
			continue
		}
		op := b[i:j]
		if len(op) == 2 && op[0] == 'B' && op[1] == 'I' {
			// Una imagen en línea lleva datos binarios: desde aquí se lee por el camino normal.
			t.bi = true
			t.fin = j
			return
		}
		switch string(op) {
		case "true", "false", "null":
			t.otros = append(t.otros, t.raro(len(t.nums), operando{t: tOtro, n: b2f(string(op) == "true")}))
			i = j
			continue
		}
		if j-i > 255 || i-ini >= 1<<24 {
			// Operador absurdo (o un trozo enorme): se pasa entero por el camino normal.
			t.bi = true
			t.fin = j
			return
		}
		if op[0] == 'W' && (len(op) == 1 || (len(op) == 2 && op[1] == '*')) {
			t.w = true
		}
		nn, nx := min(len(t.nums)-finN, 65535), min(len(t.otros)-finX, 255)
		t.ops = append(t.ops, fichaOp{cod: uint32(codigoOp(op)) | uint32(nx)<<8 | uint32(nn)<<16,
			pos: uint32(i-ini)<<8 | uint32(j-i), n: int32(len(t.nums)), x: int32(len(t.otros))})
		finN, finX = len(t.nums), len(t.otros)
		i = j
	}
	t.fin = i
	t.buscarVivas(b)
}

// fuenteCont: el contenido entero (b) o un Flujo que aún se está descomprimiendo (f).
type fuenteCont struct {
	b []byte
	f *pdf.Flujo
}

// hasta devuelve el contenido disponible, esperando a que haya al menos n bytes si aún no han llegado.
// Si devuelve menos de n, ya es todo.
func (s fuenteCont) hasta(n int) []byte {
	if s.f == nil {
		return s.b
	}
	return s.f.Hasta(n)
}

// estimado: el tamaño del contenido entero, o lo que se cree por ahora.
func (s fuenteCont) estimado() int {
	if s.f == nil {
		return len(s.b)
	}
	return s.f.Estimado()
}

func (s fuenteCont) todo() []byte {
	if s.f == nil {
		return s.b
	}
	return s.f.Todo()
}

// margenTrozo: lo que se espera de más tras el final de un trozo antes de leerlo (lo que asoma la última
// ficha). Si no basta, el trozo se vuelve a leer con todo.
const margenTrozo = 256 << 10

// ejecutarParalelo interpreta b leyéndolo en paralelo.
func (it *Interprete) ejecutarParalelo(b []byte) { it.ejecutarTrozos(fuenteCont{b: b}, len(b)) }

// EjecutarFlujo interpreta un contenido que se está descomprimiendo: se lee y ejecuta según llega.
func (it *Interprete) EjecutarFlujo(f *pdf.Flujo) {
	if sinLexPar {
		it.Ejecutar(f.Todo())
		return
	}
	it.ejecutarTrozos(fuenteCont{f: f}, f.Estimado())
}

// pilaFichas: los búferes de fichas libres. Se toma siempre el último que se dejó (aún en caché) y solo se hacen
// los que de verdad coinciden en uso, como mucho quedan.
type pilaFichas struct {
	mu     sync.Mutex
	hay    sync.Cond
	l      []*fichas
	quedan int // los que aún se pueden hacer
	e      int // tamaño de los nuevos
}

func (p *pilaFichas) tomar() *fichas {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.l) == 0 {
		if p.quedan > 0 {
			p.quedan--
			return &fichas{nums: make([]float64, 0, p.e*3/4), ops: make([]fichaOp, 0, p.e/3),
				otros: make([]otroOp, 0, p.e/12)}
		}
		p.hay.Wait()
	}
	n := len(p.l) - 1
	f := p.l[n]
	p.l = p.l[:n]
	return f
}

func (p *pilaFichas) poner(f *fichas) {
	p.mu.Lock()
	p.l = append(p.l, f)
	p.mu.Unlock()
	p.hay.Signal()
}

// ejecutarTrozos lee src en paralelo por trozos y los ejecuta en orden. est es su tamaño (o una estimación
// por arriba, si aún no ha llegado entero).
func (it *Interprete) ejecutarTrozos(src fuenteCont, est int) {
	it.enTrozos = true
	defer func() { it.enTrozos, it.ultRec = false, nil }()
	marcaIP(-2, "inicio")
	nh := runtime.NumCPU()
	// Trozos medianos con un número fijo de búferes que se reciclan: las fichas de un trozo se ejecutan poco
	// después de leerse (aún en caché) y la memoria no crece con el contenido (cientos de MB de fichas
	// nuevas cuestan fallos de página).
	tam := max(trozoMin, min(trozoMax, est/(4*nh)))
	// Los primeros trozos, más pequeños (tam/16, tam/8...): la ejecución empieza cuando el primero está
	// leído, y el contenido puede estar aún llegando (descomprimiéndose).
	paso0 := max(64<<10, tam/16)
	// Los últimos también se van encogiendo: con todos iguales, al final un hilo se queda con uno entero y los demás
	// miran. Pero solo unos pocos, que lo que falta es una estimación. De tam a tam/64 encogiendo 1/(4*nh) cada vez son
	// unos 17*nh, y otros 4*nh hasta acabar: si no llegasen, los últimos volverían a crecer.
	cortos := 32 * nh
	// Cota del número de trozos; si el contenido resulta mayor, lo que sobra se lee por el camino normal.
	n := est/tam + 2 + 5 + cortos
	if src.f != nil {
		n += 3 * est / tam // puede comprimir mucho mejor de lo que se supone
	}
	tr := make([]*fichas, n)
	hechos := make([]chan struct{}, n)
	for k := range hechos {
		hechos[k] = make(chan struct{})
	}
	nb := 3*nh + 4
	libres := pilaFichas{e: tam/4 + 1024, quedan: nb}
	libres.hay.L = &libres.mu
	var parar atomic.Bool
	defer func() {
		// Si se sale antes de tiempo (imagen en línea), los lectores que esperan un búfer terminan: cada uno
		// devuelve el suyo al salir, y basta con uno libre para despertar al siguiente.
		parar.Store(true)
		libres.poner(&fichas{})
	}()
	// Comienzos especulativos: lo primero que no es blanco tras un salto de línea, a unos tam bytes del
	// anterior. Los calcula un solo hilo según llegan los datos (cada byte se mira una vez) y los publica en
	// cortes; cortesFin indica que no hay más (y total, el tamaño del contenido entero).
	var cortesMu sync.Mutex
	cortesCond := sync.Cond{L: &cortesMu}
	cortes := []int{0}
	cortesFin, total := false, 0
	go func() {
		publicar := func(q int, fin bool) {
			cortesMu.Lock()
			if fin {
				cortesFin, total = true, q
			} else {
				cortes = append(cortes, q)
			}
			cortesCond.Broadcast()
			cortesMu.Unlock()
		}
		ultimo := 0
		paso := min(paso0, tam)
		for p := paso; ; {
			if len(cortes) > n || parar.Load() {
				publicar(len(src.todo()), true)
				return
			}
			q, pide, salto := p, p+64<<10, false
			for {
				b := src.hasta(pide)
				todo := len(b) < pide
				if !salto {
					for q < len(b) && b[q] != '\n' && b[q] != '\r' {
						q++
					}
					salto = q < len(b)
				}
				if salto {
					for q < len(b) && pdf.EsBlanco(b[q]) {
						q++
					}
					if q < len(b) {
						if r := trasPintar(b, q, min(len(b), q+min(maxBuscaPintar, tam/32))); r > 0 {
							q = r
						}
						break
					}
				}
				if todo {
					// Sin más saltos de línea: desde más adelante tampoco los habrá.
					publicar(len(b), true)
					return
				}
				pide = len(b) + max(1<<20, len(b)/4)
			}
			if q > ultimo {
				publicar(q, false)
				ultimo = q
				p = q
			}
			paso = min(2*paso, tam)
			if c := max(tam/64, (src.estimado()-p)/(4*nh)); c < paso && cortos > 0 {
				paso = c
				cortos--
			}
			p += paso
		}
	}()
	// corte espera al comienzo del trozo k (o al final del contenido si no lo hay: fin).
	corte := func(k int) (int, bool) {
		cortesMu.Lock()
		defer cortesMu.Unlock()
		for k >= len(cortes) && !cortesFin {
			cortesCond.Wait()
		}
		if k < len(cortes) {
			return cortes[k], false
		}
		return total, true
	}
	// leer lee el trozo [ini, para) con los datos que haya; si la última ficha puede seguir en lo que aún
	// no ha llegado, lo vuelve a leer con todo.
	leer := func(ini, para int, f *fichas) {
		b := src.hasta(para + margenTrozo)
		leerFichas(b, ini, para, f)
		if f.fin >= len(b) && len(b) >= para+margenTrozo {
			leerFichas(src.todo(), ini, para, f)
		}
		f.para = para
	}
	var sig sync.Mutex
	prox := 0
	for w := 0; w < nh; w++ {
		go func() {
			for {
				// Primero el búfer y luego el número de trozo: así los trozos se toman en orden y el que se
				// ejecuta siempre tiene quien lo lea.
				f := libres.tomar()
				if parar.Load() {
					libres.poner(f)
					return
				}
				sig.Lock()
				k := prox
				prox++
				sig.Unlock()
				if k >= n {
					libres.poner(f)
					return
				}
				ini, fin := corte(k)
				if fin {
					// No queda contenido: este trozo marca el final (y los siguientes también).
					libres.poner(f)
					close(hechos[k])
					continue
				}
				para, _ := corte(k + 1)
				marcaIP(k, "cortado")
				if depInterPar {
					src.hasta(para + margenTrozo)
					marcaIP(k, "llegado")
				}
				leer(ini, para, f)
				marcaIP(k, "leido")
				tr[k] = f
				close(hechos[k])
			}
		}()
	}
	// Cada trozo se ejecuta en cuanto se ha validado, mientras los demás se siguen leyendo. Con la
	// interpretación por trozos (ver interpar.go), aquí solo se lleva el estado y cada trozo se interpreta
	// en otro hilo.
	var ip *interPar
	if !sinInterPar && !tiempos && it.prof == 0 && it.destPadre == nil && it.oculto == 0 {
		it.pintarFondo() // los trozos se pintan desde otros hilos: el fondo, antes
		ip = it.nuevoInterPar(n)
		defer ip.cerrar() // por si se sale con un pánico: que no queden hilos esperando
	}
	var ops [64]operando
	m := 0
	pos := 0
	for k := 0; ; k++ {
		if k == n {
			// Más trozos de los previstos: el resto, por el camino normal.
			if ip != nil {
				ip.terminar(k)
			}
			it.ejecutarDesde(src.todo(), pos, &ops, m)
			return
		}
		<-hechos[k]
		if k == 0 {
			marcaIP(-2, "trozo0")
		}
		t := tr[k]
		if t == nil {
			if ip != nil {
				ip.terminar(k)
			}
			break // final del contenido
		}
		orig := t
		tr[k] = nil
		// El búfer vuelve a los lectores cuando ya nadie lo usa.
		usos := atomic.Int32{}
		usos.Store(1)
		suelta := func() {
			if usos.Add(-1) == 0 {
				clear(orig.raros)
				libres.poner(orig)
			}
		}
		if t.ini != pos {
			// El corte no era un límite de ficha: se vuelve a leer desde donde paró el anterior.
			t2 := &fichas{}
			leer(pos, t.para, t2)
			t = t2
		}
		b := src.hasta(t.fin)
		if t.bi {
			// Imagen en línea: desde el comienzo de este trozo se sigue por el camino normal, con los
			// operandos pendientes.
			if ip != nil {
				ip.terminar(k)
			}
			it.ejecutarDesde(src.todo(), t.ini, &ops, m)
			return
		}
		if ip != nil {
			usos.Add(2) // el trabajador y el ensamblador
			ip.trozo(k, t, b, &ops, m, suelta)
		}
		m = it.ejecutarFichas(t, b, &ops, m)
		if ip != nil {
			if it.recorteCortado {
				// Desde este trozo, en secuencia (ver cortar).
				ops, m = ip.cortar()
				ip = nil
				m = it.ejecutarFichas(t, b, &ops, m)
			} else {
				ip.recorrido()
			}
		}
		pos = t.fin
		suelta()
	}
	it.vaciarPend()
	it.vaciarColaPropia()
	if tiempos {
		var ks []string
		for k := range opTiempo {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool { return opTiempo[ks[i]] > opTiempo[ks[j]] })
		for _, k := range ks[:min(12, len(ks))] {
			fmt.Fprintf(os.Stderr, "  op %-4s %9d veces %v\n", k, opCuenta[k], opTiempo[k])
		}
	}
}

// ejecutarFichas ejecuta las fichas de t (leídas de b) con m operandos ya pendientes en ops, y devuelve
// cuántos quedan pendientes al acabar.
//
// Va de operador en operador. Lo normal es que los operandos de uno sean solo números: entonces se leen
// directamente de t.nums (los de trazado ni se copian, ver trazadoRapido). Si no, se recorren sus fichas
// una a una (ver fichasOperandos), igual que leyendo en secuencia.
func (it *Interprete) ejecutarFichas(t *fichas, b []byte, ops *[64]operando, m int) int {
	if it.valenVivas(t) {
		return it.ejecutarVivas(t, b, ops, m)
	}
	nums := t.nums
	ni, xi := 0, 0
	rapido := !tiempos && !sinTrazadoRapido
	for _, o := range t.ops {
		c := o.cod
		cod := uint8(c)
		nn := int(c >> 16)
		var op []byte
		if cod != 0 {
			op = nombreOp[cod]
		} else {
			op = opDe(b, t.ini, o)
		}
		if m == 0 && (c>>8)&255 == 0 && nn <= len(ops) {
			// Solo números, sin nada pendiente.
			ne := ni + nn
			if rapido && cod <= codMaxTrazado && cod != 0 {
				it.trazadoCod(cod, nums[ni:ne])
				ni = ne
				continue
			}
			if rapido && soloNums[cod] != 0 && it.oculto == 0 && espiaOperador == nil {
				it.operadorNums(soloNums[cod], nums[ni:ne])
				ni = ne
				continue
			}
			for k, x := range nums[ni:ne] {
				ops[k] = operando{t: tNum, n: x}
			}
			m = nn
			ni = ne
		} else {
			var hecho bool
			m, ni, xi, hecho = it.fichasOperandos(t, b, int(o.n), int(o.x), ni, xi, ops, m, op)
			if hecho {
				continue
			}
		}
		if tiempos {
			t0 := time.Now()
			it.operador(op, ops[:m])
			opTiempo[string(op)] += time.Since(t0)
			opCuenta[string(op)]++
		} else {
			it.operador(op, ops[:m])
		}
		m = 0
	}
	// Operandos al final del trozo, sin operador todavía.
	m, _, _, _ = it.fichasOperandos(t, b, len(nums), len(t.otros), ni, xi, ops, m, nil)
	return m
}

// Códigos de operador (ver codigoOp): los de construcción de trazados primero, hasta codMaxTrazado.
var nombresOp = []string{"", "m", "l", "c", "v", "y", "h", "re",
	"b", "B", "b*", "B*", "BDC", "BMC", "BT", "BX", "cm", "CS", "cs", "d", "d0", "d1", "Do", "DP", "EMC", "ET",
	"EX", "f", "F", "f*", "G", "g", "gs", "i", "j", "J", "K", "k", "M", "MP", "n", "q", "Q", "RG", "rg", "ri",
	"s", "S", "SC", "sc", "SCN", "scn", "sh", "T*", "Tc", "Td", "TD", "Tf", "Tj", "TJ", "TL", "Tm", "Tr", "Ts",
	"Tw", "Tz", "w", "W", "W*", "'", "\""}

const codMaxTrazado = 7

// Operadores frecuentes que, si solo llevan números, se hacen sin copiarlos a operandos (ver operadorNums).
const (
	numG = iota + 1
	numRG
	numK
	numSC
	numF
	numBT
	numTd
	numTm
	numTrazo = 16 // el color es el de trazo
)

var soloNums = func() (t [256]uint8) {
	for n, v := range map[string]uint8{"g": numG, "rg": numRG, "k": numK, "sc": numSC, "scn": numSC, "G": numG | numTrazo,
		"RG": numRG | numTrazo, "K": numK | numTrazo, "SC": numSC | numTrazo, "SCN": numSC | numTrazo, "f": numF, "F": numF,
		"BT": numBT, "Td": numTd, "Tm": numTm} {
		t[codigoTrazado(n)] = v
	}
	return
}()

// operadorNums hace lo mismo que operador con los números v, los últimos los suyos. Ninguno de estos necesita que esté
// hecho lo pendiente (ver opSinPintura).
func (it *Interprete) operadorNums(op uint8, v []float64) {
	col := &it.gs.Relleno
	if op&numTrazo != 0 {
		col = &it.gs.Trazo
	}
	n := len(v)
	if it.colorFijo && op&^numTrazo <= numSC {
		return
	}
	switch op &^ numTrazo {
	case numG:
		if n >= 1 {
			col.fijar(it.dispositivo(1), v[n-1:])
		}
	case numRG:
		if n >= 3 {
			col.fijar(it.dispositivo(3), v[n-3:])
		}
	case numK:
		if n >= 4 {
			col.fijar(it.dispositivo(4), v[n-4:])
		}
	case numSC:
		if col.Esp != nil {
			if k := col.Esp.N(); k > 0 && n >= k {
				it.fijarColor(col, v[n-k:])
			}
		}
	case numF:
		it.rellenar(false)
		it.finTrazado()
	case numBT:
		it.pintarGuardadas()
		ta := &it.txt
		ta.tm, ta.tlm = Identidad, Identidad
		ta.dentro = true
		ta.bloque++
		ta.recorte = nil
	case numTd:
		if n >= 2 {
			ta := &it.txt
			ta.tlm = Matriz{1, 0, 0, 1, v[n-2], v[n-1]}.Mul(ta.tlm)
			ta.tm = ta.tlm
		}
	case numTm:
		if n >= 6 {
			ta := &it.txt
			ta.tlm = Matriz(v[n-6:])
			ta.tm = ta.tlm
		}
	}
}

var (
	nombreOp [256][]byte
	codOp1   [128]uint8
	codOp2   [128][128]uint8
	codOp3   = map[string]uint8{}
)

func init() {
	for k, n := range nombresOp {
		if k == 0 {
			continue
		}
		nombreOp[k] = []byte(n)
		switch len(n) {
		case 1:
			codOp1[n[0]] = uint8(k)
		case 2:
			codOp2[n[0]][n[1]] = uint8(k)
		default:
			codOp3[n] = uint8(k)
		}
	}
}

// codigoOp da el código de un operador conocido (0 si no lo es).
func codigoOp(op []byte) uint8 {
	switch len(op) {
	case 1:
		if op[0] < 128 {
			return codOp1[op[0]]
		}
	case 2:
		if op[0] < 128 && op[1] < 128 {
			return codOp2[op[0]][op[1]]
		}
	case 3:
		return codOp3[string(op)]
	}
	return 0
}

// trazadoCod es trazadoRapido con el código del operador.
func (it *Interprete) trazadoCod(cod uint8, v []float64) {
	n := len(v)
	switch cod {
	case 1:
		if n >= 2 {
			it.tr.Mover(v[n-2], v[n-1])
		}
	case 2:
		if n >= 2 {
			it.tr.Linea(v[n-2], v[n-1])
		}
	case 3:
		if n >= 6 {
			it.tr.Curva(v[n-6], v[n-5], v[n-4], v[n-3], v[n-2], v[n-1])
		}
	case 4:
		if n >= 4 {
			x, y, _ := it.tr.Actual()
			it.tr.Curva(x, y, v[n-4], v[n-3], v[n-2], v[n-1])
		}
	case 5:
		if n >= 4 {
			it.tr.Curva(v[n-4], v[n-3], v[n-2], v[n-1], v[n-2], v[n-1])
		}
	case 6:
		it.tr.Cerrar()
	case 7:
		if n >= 4 {
			it.tr.Rect(v[n-4], v[n-3], v[n-2], v[n-1])
		}
	}
}

// fichasOperandos pasa a ops, en su orden, los números t.nums[ni:ne] y los otros operandos t.otros[xi:xe],
// que son los operandos de op (nil: no hay operador, el trozo se acaba). Con op, si es un operador de
// trazado que puede leer sus números sin copiarlos, lo ejecuta y devuelve rapido. Los números seguidos sin
// otros operandos delante se quedan sin copiar (pn) hasta que hace falta: así, con más de 64 operandos,
// quedan los mismos que leyendo en secuencia.
func (it *Interprete) fichasOperandos(t *fichas, b []byte, ne, xe, ni, xi int, ops *[64]operando, m int, op []byte) (int, int, int, bool) {
	nums := t.nums
	pn := 0
	volcar := func() {
		for _, x := range nums[ni-pn : ni-pn+min(pn, len(ops)-m)] {
			ops[m] = operando{t: tNum, n: x}
			m++
		}
		pn = 0
	}
	// Los números hasta hasta: si no hay nada delante, pendientes; si no, los que quepan.
	numeros := func(hasta int) {
		if hasta <= ni {
			return
		}
		if m == 0 {
			pn += hasta - ni
		} else {
			for _, x := range nums[ni:min(hasta, ni+len(ops)-m)] {
				ops[m] = operando{t: tNum, n: x}
				m++
			}
		}
		ni = hasta
	}
	for ; xi < xe; xi++ {
		numeros(int(t.otros[xi].n))
		if pn > 0 {
			volcar()
		}
		if m < len(ops) {
			ops[m] = t.operandoOtro(b, xi)
			m++
		}
	}
	numeros(ne)
	if op != nil && m == 0 && pn <= len(ops) && !tiempos && !sinTrazadoRapido && it.trazadoRapido(op, nums[ni-pn:ni]) {
		return 0, ni, xi, true
	}
	if pn > 0 {
		volcar()
	}
	return m, ni, xi, false
}

var opTiempo = map[string]time.Duration{}
var opCuenta = map[string]int{}

// sinTrazadoRapido desactiva la vía rápida de los operadores de trazado (para comparar).
var sinTrazadoRapido = os.Getenv("GOPDF_SINTRAZADORAPIDO") != ""

// trazadoRapido ejecuta los operadores de construcción de trazados cuando sus operandos son solo los
// números v (los últimos son los suyos, como en operador). Devuelve false si op no es uno de ellos.
func (it *Interprete) trazadoRapido(op []byte, v []float64) bool {
	n := len(v)
	switch len(op) {
	case 1:
		switch op[0] {
		case 'l':
			if n >= 2 {
				it.tr.Linea(v[n-2], v[n-1])
			}
		case 'm':
			if n >= 2 {
				it.tr.Mover(v[n-2], v[n-1])
			}
		case 'h':
			it.tr.Cerrar()
		case 'c':
			if n >= 6 {
				it.tr.Curva(v[n-6], v[n-5], v[n-4], v[n-3], v[n-2], v[n-1])
			}
		case 'v':
			if n >= 4 {
				x, y, _ := it.tr.Actual()
				it.tr.Curva(x, y, v[n-4], v[n-3], v[n-2], v[n-1])
			}
		case 'y':
			if n >= 4 {
				it.tr.Curva(v[n-4], v[n-3], v[n-2], v[n-1], v[n-2], v[n-1])
			}
		default:
			return false
		}
		return true
	case 2:
		if op[0] == 'r' && op[1] == 'e' {
			if n >= 4 {
				it.tr.Rect(v[n-4], v[n-3], v[n-2], v[n-1])
			}
			return true
		}
	}
	return false
}
