package render

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"
)

// Interpretación de un contenido enorme por trozos, en paralelo.
//
// El contenido ya se lee por trozos en paralelo (ver lexpar.go); lo que quedaba en un solo hilo era
// interpretarlo, porque cada operador depende del estado que dejan los anteriores. Aquí se reparte así:
//
//   - La pasada de estado recorre los operadores en orden en el hilo principal, sin pintar nada y sin
//     guardar la geometría de los trazados (solo su cola: punto actual, comienzo del subtrazado, última
//     orden). Es mucho más ligera que interpretar de verdad. Al empezar cada trozo saca una instantánea
//     exacta del estado.
//   - Cada trozo se interpreta entero, desde su instantánea, en otro hilo, sobre un lienzo que graba lo
//     que se le pinta (colas de pintura y composiciones directas) en vez de pintarlo.
//   - Un hilo ensamblador repite las grabaciones en orden sobre el lienzo de verdad. Cada píxel recibe lo
//     mismo y en el mismo orden que interpretando en secuencia.
//
// Un trazado puede empezar en un trozo y pintarse en otro: cada trozo publica la parte que construyó si
// acaba con el trazado abierto, y quien necesita la geometría (para pintarlo o recortar) junta las partes
// de los trozos anteriores con la suya (ver Trazado.pre y quitarPre para lo que la parte de un trozo depende
// de lo anterior). Los trozos con recorte (W, W*) la pasada de estado los recorre con geometría, porque el
// recorte es parte del estado.
//
// Si un trozo no se puede grabar (algo que tenga que leer el lienzo, o un pánico), el ensamblador lo
// vuelve a interpretar él, en secuencia, desde la misma instantánea.

// depInterPar: GOPDF_INTERPAR=1 escribe cuándo pasa cada trozo por cada fase.
var depInterPar = os.Getenv("GOPDF_INTERPAR") != ""

var t0InterPar = time.Now()

func marcaIP(k int, fase string) {
	if depInterPar {
		fmt.Fprintf(os.Stderr, "ip %3d %-10s %7.1f ms\n", k, fase, float64(time.Since(t0InterPar).Microseconds())/1000)
	}
}

// sinInterPar desactiva la interpretación por trozos (para comparar).
var sinInterPar = os.Getenv("GOPDF_SININTERPAR") != ""

// parteTrazado: lo que un trozo añadió al trazado abierto con el que acabó.
type parteTrazado struct {
	listo     chan struct{}
	ops       []uint8
	p         []float64
	quitarPre bool
}

type grabacion struct {
	cmds []cmdGrab
}

// cmdGrab: una cola de pintura o una operación directa sobre el lienzo.
type cmdGrab struct {
	cola *colaFranjas
	f    func(d *Lienzo)
}

// instantanea: el estado del intérprete al empezar un trozo.
type instantanea struct {
	gs      Estado
	pila    []Estado
	marcas  []bool
	oculto  int
	recPend int
	txt     textoActivo
	// Trazado abierto al empezar: su cola y las partes de los trozos anteriores.
	abierto        bool
	ult            uint8
	hay            bool
	cx, cy, sx, sy float64
	prefijo        []*parteTrazado
	// Operandos que quedaron sin operador.
	ops [64]operando
	m   int
}

// trabajoTrozo: un trozo para interpretar aparte.
type trabajoTrozo struct {
	k     int
	t     *fichas
	b     []byte
	ini   *instantanea
	listo chan struct{}
	grab  *grabacion
	fallo bool
	// fundido: lo que ha gastado en patrones que se funden con el fondo. Si no es nada, el ensamblador no va a repetir el trozo.
	fundido *cuentaFundido
	// aprobado se cierra cuando la pasada de estado acaba de recorrer el trozo; antes no se ensambla. Si
	// entonces está cortado, no se ensambla nunca (ver cortar).
	aprobado chan struct{}
	cortado  bool
	// La pintura aplazada con la que acabó el trozo. Se pinta al ensamblarlo, salvo con dejarPend: entonces la
	// sigue la pasada de estado (ver cortar).
	pend       *pinturaPend
	dejarPend  bool
	conFichas  bool // el ensamblador las tiene que soltar
	pendActual bool // en el recorte con el que acabó
	// suelta: el trozo ya no le hace falta a quien llama (son tres: la pasada de estado, el trabajador y
	// el ensamblador; el último devuelve el búfer de fichas).
	suelta func()
}

type interPar struct {
	it     *Interprete // el de la pasada de estado
	real   *Lienzo
	partes []*parteTrazado
	desde  int // trozo donde empezó el trazado abierto
	// reinicios de la pasada de estado (trazados acabados) al empezar el trozo anterior.
	reinicios int
	trabajos  chan *trabajoTrozo
	orden     chan *trabajoTrozo
	fin       chan struct{}
	wg        sync.WaitGroup
	cerrado   bool
	ultimo    *trabajoTrozo // el último repartido, aún sin aprobar
	previo    *trabajoTrozo // el de antes, si tampoco lo está
}

// nuevoInterPar prepara la interpretación por trozos de como mucho n trozos.
func (it *Interprete) nuevoInterPar(n int) *interPar {
	ip := &interPar{it: it, real: it.dest, partes: make([]*parteTrazado, n),
		trabajos: make(chan *trabajoTrozo, n), orden: make(chan *trabajoTrozo, n), fin: make(chan struct{})}
	for k := range ip.partes {
		ip.partes[k] = &parteTrazado{listo: make(chan struct{})}
	}
	for range runtime.NumCPU() {
		ip.wg.Add(1)
		go func() {
			defer ip.wg.Done()
			var mem memoriaTrozo
			for tb := range ip.trabajos {
				ip.interpretar(tb, &mem)
			}
		}()
	}
	go ip.ensamblar()
	it.soloEstado = true
	it.tr = Trazado{ligero: true}
	return ip
}

// trozo saca la instantánea del trozo k (que la pasada de estado está a punto de recorrer), se lo da a un
// trabajador y prepara la pasada de estado para recorrerlo.
func (ip *interPar) trozo(k int, t *fichas, b []byte, ops *[64]operando, m int, suelta func()) {
	it := ip.it
	abierto := !it.tr.Vacio() || it.prefijo != nil
	if !abierto {
		ip.desde = k
	} else if it.reinicios != ip.reinicios {
		ip.desde = k - 1 // el trazado se acabó en el trozo anterior y empezó otro
	}
	ip.reinicios = it.reinicios
	if r := it.gs.Rec; r != nil && !r.compartido {
		it.gs.recCortado = true
	}
	s := &instantanea{gs: it.gs, oculto: it.oculto, recPend: it.recPend, txt: it.txt, abierto: abierto,
		ult: it.tr.ultima(), hay: it.tr.hay, cx: it.tr.cx, cy: it.tr.cy, sx: it.tr.sx, sy: it.tr.sy, m: m}
	s.pila = append([]Estado(nil), it.pila...)
	s.marcas = append([]bool(nil), it.marcas...)
	if r := it.txt.recorte; r != nil {
		s.txt.recorte = &Trazado{Ops: append([]uint8(nil), r.Ops...), P: append([]float64(nil), r.P...), hay: r.hay}
	}
	copy(s.ops[:m], ops[:m])
	if abierto {
		s.prefijo = ip.partes[ip.desde:k]
	}
	// Los recortes pasan a ser de varios hilos: nadie los vuelve a cambiar.
	compartirRecorte(s.gs.Rec)
	for i := range s.pila {
		compartirRecorte(s.pila[i].Rec)
	}
	marcaIP(k, "estado")
	completo := t.w || it.recPend != 0
	if completo {
		ip.previo = ip.ultimo // hasta saber si hay que cortar (ver recorrido)
	} else {
		ip.aprobar()
	}
	tb := &trabajoTrozo{k: k, t: t, b: b, ini: s, listo: make(chan struct{}), aprobado: make(chan struct{}), suelta: suelta}
	ip.ultimo = tb
	ip.orden <- tb
	ip.trabajos <- tb
	// La pasada de estado sigue desde la cola del trazado; con geometría si el trozo recorta.
	nuevo := Trazado{ligero: !completo, hay: s.hay, cx: s.cx, cy: s.cy, sx: s.sx, sy: s.sy}
	it.prefijo = nil
	if abierto {
		if completo {
			nuevo.pre = s.ult + 1
			it.prefijo = s.prefijo
		} else {
			nuevo.nl, nuevo.ultL = 1, s.ult
		}
	}
	it.tr = nuevo
}

func compartirRecorte(rc *Recorte) {
	if rc == nil || rc.multihilo {
		return // ya lo es: no se vuelve a escribir (otros hilos lo están leyendo)
	}
	rc.tramos() // aplica las intersecciones pendientes: después ya no cambia
	rc.compartido = true
	rc.multihilo = true
}

// desdeInstantanea crea un intérprete con el estado s que pinta en dest.
func (ip *interPar) desdeInstantanea(s *instantanea, dest *Lienzo) *Interprete {
	it := ip.it
	h := &Interprete{doc: it.doc, dest: dest, recursos: it.recursos, padre: it.padre, c: it.c, prof: it.prof, activos: it.activos, trabajo: it.trabajo, vistos: it.vistos, pisados: it.pisados, fundido: it.fundido, pagina: it.pagina, borde: it.borde,
		baseFija: it.baseFija, sobre: it.sobre, destPadre: it.destPadre, enBandas: it.enBandas, alDoble: it.alDoble, soloForma: it.soloForma, soloAlfa: it.soloAlfa, puntos: it.puntos, enTrozos: true, parte: it.parte, comunes: it.comunes, sinTrans: it.sinTrans,
		colorFijo: it.colorFijo, enGlifo: it.enGlifo, enTiras: it.enTiras, enCopia: it.enCopia, unaSola: it.unaSola}
	h.gs = s.gs
	h.pila = append([]Estado(nil), s.pila...)
	h.marcas = append([]bool(nil), s.marcas...)
	h.oculto, h.recPend, h.txt = s.oculto, s.recPend, s.txt
	if r := s.txt.recorte; r != nil {
		h.txt.recorte = &Trazado{Ops: append([]uint8(nil), r.Ops...), P: append([]float64(nil), r.P...), hay: r.hay}
	}
	h.tr = Trazado{hay: s.hay, cx: s.cx, cy: s.cy, sx: s.sx, sy: s.sy}
	if s.abierto {
		h.tr.pre = s.ult + 1
		h.prefijo = s.prefijo
	}
	return h
}

// memoriaTrozo: lo que un trabajador reutiliza de un trozo al siguiente.
type memoriaTrozo struct {
	tr     Trazado
	lineas Lineas
}

// interpretar interpreta un trozo en un lienzo que graba y publica su parte del trazado.
func (ip *interPar) interpretar(tb *trabajoTrozo, mem *memoriaTrozo) {
	marcaIP(tb.k, "trabajo")
	defer marcaIP(tb.k, "fintrabajo")
	defer close(tb.listo)
	defer tb.suelta()
	grab := &Lienzo{R: ip.real.R, grab: &grabacion{}, ko: ip.real.ko}
	h := ip.desdeInstantanea(tb.ini, grab)
	h.fundido = &cuentaFundido{tope: ip.it.fundido.tope, antes: ip.it.fundido}
	tb.fundido = h.fundido
	h.tr.Ops, h.tr.P = mem.tr.Ops[:0], mem.tr.P[:0]
	h.tr.bufP, h.tr.bufOut, h.tr.bufPPar = mem.tr.bufP, mem.tr.bufOut, mem.tr.bufPPar
	h.lineas = mem.lineas
	defer func() {
		// La memoria vuelve al trabajador, salvo la del trazado si es la parte publicada.
		if ip.partes[tb.k].ops == nil {
			mem.tr.Ops, mem.tr.P = h.tr.Ops, h.tr.P
		} else {
			// El trozo siguiente hará seguramente otra parte parecida: de una vez, sin ir creciendo.
			no, np := len(h.tr.Ops), len(h.tr.P)
			mem.tr.Ops, mem.tr.P = make([]uint8, 0, no+no/4), make([]float64, 0, np+np/4)
		}
		mem.tr.bufP, mem.tr.bufOut, mem.tr.bufPPar = h.tr.bufP, h.tr.bufOut, h.tr.bufPPar
		mem.lineas = h.lineas
	}()
	if ejecutarProtegido(h, tb) {
		grab.sellar()
		if q := grab.q; q != nil {
			// sellar se ha llevado una copia (ver compacta) o no había nada: el búfer, para el trozo siguiente.
			grab.q = nil
			devolverCola(q)
		}
		tb.grab = grab.grab
		if tb.fundido.n.Load() == 0 {
			tb.suelta() // el ensamblador ya no necesita las fichas
		} else {
			tb.conFichas = true
		}
	} else {
		// No se pudo grabar: lo hará el ensamblador. La parte del trazado hace falta ya (otros trozos
		// pueden estar esperándola): se recorre otra vez sin pintar, con la geometría.
		tb.fallo, tb.conFichas = true, true
		h = ip.desdeInstantanea(tb.ini, &Lienzo{R: ip.real.R, grab: &grabacion{}, ko: ip.real.ko})
		h.soloEstado = true
		if !ejecutarProtegido(h, tb) {
			h.tr.Reset()
		}
	}
	p := ip.partes[tb.k]
	if !h.tr.Vacio() || h.prefijo != nil {
		p.ops, p.p, p.quitarPre = h.tr.Ops, h.tr.P, h.tr.quitarPre
		if p.ops == nil {
			p.ops = []uint8{} // publicada aunque vacía (ver el defer de arriba)
		}
	}
	close(p.listo)
}

// ejecutarProtegido ejecuta el trozo con h; falso si revienta.
func ejecutarProtegido(h *Interprete, tb *trabajoTrozo) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if os.Getenv("GOPDF_PANICO") != "" {
				panic(r)
			}
			ok = false
		}
	}()
	ops := tb.ini.ops
	h.ejecutarFichas(tb.t, tb.b, &ops, tb.ini.m)
	tb.guardarPend(h)
	return true
}

// ensamblar repite en el lienzo de verdad, en orden, lo que grabó cada trozo.
func (ip *interPar) ensamblar() {
	defer close(ip.fin)
	var panico any
	d := ip.real
	for tb := range ip.orden {
		// Mientras espera al trozo, en cuanto el lienzo acaba de pintar algo se le da lo pendiente.
		for esperando := true; esperando; {
			var vuelo chan struct{}
			if panico == nil && d.pendiente() {
				vuelo = d.vuelo
			}
			listo := tb.listo
			if listo == nil {
				listo = tb.aprobado
			}
			select {
			case <-listo:
				if listo == tb.listo {
					tb.listo = nil // ahora falta que esté aprobado
				} else {
					esperando = false
				}
			case <-vuelo:
				d.relanzar()
			}
		}
		marcaIP(tb.k, "ensamblar")
		if tb.cortado {
			// Ni este ni los siguientes (no los hay: la pasada de estado no reparte más).
			if tb.conFichas {
				tb.suelta()
			}
			continue
		}
		if panico == nil {
			func() {
				defer func() {
					if r := recover(); r != nil {
						panico = r
					}
				}()
				ip.repetir(tb)
			}()
		}
		if tb.conFichas {
			tb.suelta()
		}
	}
	if panico != nil {
		ip.real.panicVuelo = panico // se relanza en el hilo del intérprete (ver esperarVuelo)
	}
}

func (ip *interPar) repetir(tb *trabajoTrozo) {
	d := ip.real
	if n := tb.fundido.n.Load(); !tb.fallo && n > 0 {
		if total := &ip.it.fundido.n; float64(total.Load()+n) > ip.it.fundido.tope {
			tb.fallo = true // con lo de los trozos anteriores no caben todos
		} else {
			total.Add(n)
		}
	}
	if tb.fallo {
		h := ip.desdeInstantanea(tb.ini, d)
		ops := tb.ini.ops
		h.ejecutarFichas(tb.t, tb.b, &ops, tb.ini.m)
		tb.guardarPend(h)
	} else {
		for _, c := range tb.grab.cmds {
			if c.cola != nil {
				d.adoptarCola(c.cola)
			} else {
				d.directo(c.f)
			}
		}
	}
	if tb.pend != nil && !tb.dejarPend {
		h := &Interprete{dest: d, pend: tb.pend}
		h.vaciarPend()
	}
}

func (tb *trabajoTrozo) guardarPend(h *Interprete) {
	tb.pend, h.pend = h.pend, nil
	tb.pendActual = tb.pend != nil && tb.pend.rc == h.gs.Rec
	if tb.pend != nil {
		tb.pend.rc.tramos() // suma los anillos de lo que ya se ha recortado (ver opRecorte.pp)
	}
}

// terminar espera a que todo lo repartido esté pintado y deja la pasada de estado como un intérprete
// normal en el trozo k (para seguir en secuencia, o porque se acabó el contenido).
func (ip *interPar) terminar(k int) {
	if ip.cerrado {
		return
	}
	ip.cerrar()
	it := ip.it
	it.soloEstado = false
	if it.tr.ligero {
		abierto := !it.tr.Vacio()
		nuevo := Trazado{hay: it.tr.hay, cx: it.tr.cx, cy: it.tr.cy, sx: it.tr.sx, sy: it.tr.sy}
		it.prefijo = nil
		if abierto {
			// El trozo k-1 se recorrió sin geometría: su parte la publicó su trabajador.
			nuevo.pre = it.tr.ultima() + 1
			it.prefijo = ip.partes[ip.desde:k]
		}
		it.tr = nuevo
	}
	// Con geometría, it.tr ya tiene lo del último trozo y it.prefijo lo de antes.
	if r := ip.real.panicVuelo; r != nil {
		ip.real.panicVuelo = nil
		panic(r)
	}
}

// aprobar: los trozos repartidos hasta ahora se pueden ensamblar.
func (ip *interPar) aprobar() {
	ip.recorrido()
	if tb := ip.ultimo; tb != nil {
		close(tb.aprobado)
		ip.ultimo = nil
	}
}

// recorrido: la pasada de estado ha acabado de recorrer el último trozo repartido sin que haga falta cortar.
func (ip *interPar) recorrido() {
	if tb := ip.previo; tb != nil {
		close(tb.aprobado)
		ip.previo = nil
	}
}

// cortar se usa cuando la pasada de estado acaba de recorrer el último trozo repartido y en él se ha estrechado un
// recorte que venía de antes, en el mismo nivel de q (ver Estado.recCortado). En secuencia, la pintura aplazada en ese
// recorte (ver aplazarRelleno) sigue de un trozo a otro, y partirla en dos cambia los bordes. Así que ese trozo no se
// ensambla: la pasada de estado vuelve a como estaba al empezarlo, ya como intérprete normal y con la pintura que dejó
// aplazada el anterior, para recorrerlo otra vez en secuencia y seguir así. Devuelve los operandos pendientes al
// empezar el trozo.
func (ip *interPar) cortar() ([64]operando, int) {
	tb := ip.ultimo
	tb.cortado = true
	previo := ip.previo
	if previo != nil {
		previo.dejarPend = true
	}
	ip.cerrar()
	s := tb.ini
	it := ip.it
	it.soloEstado = false
	it.gs = s.gs
	it.pila = append([]Estado(nil), s.pila...)
	it.marcas = append([]bool(nil), s.marcas...)
	it.recorteCortado = false
	it.recuperarRecortes()
	if previo != nil && previo.pend != nil {
		it.pend = previo.pend
		if previo.pendActual {
			it.sinMarco() // como lo dejó el relleno que se aplazó (ver aplazarRelleno)
			it.pend.rc = it.gs.Rec
		}
	}
	it.oculto, it.recPend, it.txt = s.oculto, s.recPend, s.txt
	if r := s.txt.recorte; r != nil {
		it.txt.recorte = &Trazado{Ops: append([]uint8(nil), r.Ops...), P: append([]float64(nil), r.P...), hay: r.hay}
	}
	it.tr = Trazado{hay: s.hay, cx: s.cx, cy: s.cy, sx: s.sx, sy: s.sy}
	it.prefijo = nil
	if s.abierto {
		it.tr.pre = s.ult + 1
		it.prefijo = s.prefijo
	}
	marcaIP(tb.k, "cortar")
	if r := ip.real.panicVuelo; r != nil {
		ip.real.panicVuelo = nil
		panic(r)
	}
	return s.ops, s.m
}

// recuperarRecortes cambia los recortes del estado por copias que ya no son de varios hilos, compartidas entre los
// niveles de q igual que lo estarían en secuencia.
func (it *Interprete) recuperarRecortes() {
	copias := map[*Recorte]*Recorte{}
	copia := func(rc *Recorte) *Recorte {
		if rc == nil || !rc.multihilo {
			return rc
		}
		c := copias[rc]
		if c == nil {
			c = &Recorte{R: rc.R, tr: rc.tr, marco: rc.marco, hecho: rc.hecho, dentro: rc.dentro, dueño: it, compartido: true, padre: rc, recto: rc.recto, q: rc.q, figura: rc.figura}
			if rc.tr == nil && rc.marco == nil {
				c.Cov = rc.Cov
			}
			copias[rc] = c
		}
		return c
	}
	for i := range it.pila {
		it.pila[i].Rec = copia(it.pila[i].Rec)
	}
	it.gs.Rec = copia(it.gs.Rec)
	if it.gs.recCortado {
		it.gs.Rec.compartido = false
		it.gs.recCortado = false
	}
}

// cerrar deja de repartir y espera a que acaben los trabajadores y el ensamblador.
func (ip *interPar) cerrar() {
	if ip.cerrado {
		return
	}
	ip.cerrado = true
	ip.aprobar()
	close(ip.trabajos)
	close(ip.orden)
	marcaIP(-1, "cerrar")
	<-ip.fin
	ip.wg.Wait()
	marcaIP(-1, "cerrado")
}

// materializar junta con el trazado actual las partes hechas en trozos anteriores.
func (it *Interprete) materializar() {
	if it.prefijo == nil {
		return
	}
	if it.tr.ligero {
		panic("interpar: hace falta la geometría de un trazado recorrido sin ella")
	}
	no, np := len(it.tr.Ops), len(it.tr.P)
	for _, p := range it.prefijo {
		<-p.listo
		no, np = no+len(p.ops), np+len(p.p)
	}
	// Dónde va cada parte: con quitarPre, su primer Mover sustituye al Mover con el que acaba lo anterior.
	partes := make([]*parteTrazado, 0, len(it.prefijo)+1)
	for _, p := range append(it.prefijo[:len(it.prefijo):len(it.prefijo)], &parteTrazado{ops: it.tr.Ops, p: it.tr.P, quitarPre: it.tr.quitarPre}) {
		if len(p.ops) > 0 {
			partes = append(partes, p)
		}
	}
	ops, P := make([]uint8, no), make([]float64, np)
	io, ip := make([]int, len(partes)), make([]int, len(partes))
	no, np = 0, 0
	ult := uint8(opNada)
	for k, p := range partes {
		if p.quitarPre && ult == opMover {
			no, np = no-1, np-2
		}
		io[k], ip[k] = no, np
		no, np = no+len(p.ops), np+len(p.p)
		ult = p.ops[len(p.ops)-1]
	}
	paralelo(0, len(partes), np, func(a, b int) {
		for k := a; k < b; k++ {
			p := partes[k]
			o, q := p.ops, p.p
			if k+1 < len(partes) { // sin lo que sustituye la siguiente
				o, q = o[:min(len(o), io[k+1]-io[k])], q[:min(len(q), ip[k+1]-ip[k])]
			}
			copy(ops[io[k]:], o)
			copy(P[ip[k]:], q)
		}
	})
	it.tr.Ops, it.tr.P = ops[:no], P[:np]
	it.tr.pre, it.tr.quitarPre = 0, false
	it.prefijo = nil
}
