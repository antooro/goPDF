package pdf

import (
	"errors"
	"unsafe"
)

// Dos trozos a la vez en el mismo hilo. En porTramos cada tramo espera al anterior (hasta no saber cuántos bits ocupa no se
// sabe dónde empieza el siguiente), y el procesador, que podría hacer varias veces más por ciclo, pasa el rato esperando.
// Con dos trozos que no tienen nada que ver, turnándose tramo a tramo, uno llena los huecos del otro.

// flujoTramos: por dónde va un trozo (ver dostramos_arm64.s, que cuenta con este orden).
type flujoTramos struct {
	buf    uint64
	nbit   uint64
	in     unsafe.Pointer
	out    unsafe.Pointer
	base   unsafe.Pointer
	tramos *tablaTramos
	dist   *[1 << bitsDist]uint32
}

// medioTrozo es descomprimirTrozo a pasos, para llevar dos a la vez: se para cada vez que lo que sigue es para dosTramosNEON.
type medioTrozo struct {
	e      *estadoInf
	o      *salidaTrozo
	fin    int64
	tope   int
	out    []uint16 // la salida, con toda su capacidad
	n      int      // cuánto hay
	lentos int      // ver porTramos
	desde  int
	ultimo bool // el bloque que se está leyendo es el final
	final  bool
	err    error
}

func (m *medioTrozo) empezar(datos []byte, ini, fin int64, o *salidaTrozo, tope int) {
	m.e, m.o, m.fin, m.tope = poolInf.Get().(*estadoInf), o, fin, tope
	m.e.f.empezar(datos, ini)
	m.e.f.tope = tope
	o.reservar(datos, ini, fin, false)
}

func (m *medioTrozo) soltar() {
	m.e.f.l.b = nil
	poolInf.Put(m.e)
	m.e = nil
}

// bloques sigue desde el comienzo de un bloque hasta uno que vaya por tramos (true), o hasta acabar (false).
func (m *medioTrozo) bloques() bool {
	f, o := &m.e.f, m.o
	for {
		if m.fin >= 0 {
			p := f.l.bitActual()
			if p == m.fin {
				return false
			}
			if p > m.fin {
				m.err = errors.New("deflate: el trozo no acaba donde empieza el siguiente")
				return false
			}
		}
		tipo, final, err := f.cabecera()
		if err != nil {
			m.err = err
			return false
		}
		m.ultimo = final
		if tipo != 0 && f.descanso == 0 && f.copias >= minCopias && len(f.l.b)-f.l.pos > minTramos {
			f.tramos.construir((*[1 << bitsLit]uint32)(f.lit.prim))
			m.out, m.n = o.pre[:cap(o.pre)], len(o.pre)
			m.lentos, m.desde = 0, f.l.pos
			return true
		}
		if o.pre, err = bloque(f, tipo, o.pre, 0, false); err != nil {
			m.err = err
			return false
		}
		if !m.finBloque() {
			return false
		}
	}
}

// finBloque: tras cada bloque. Falso si ya no hay más que hacer.
func (m *medioTrozo) finBloque() bool {
	if m.ultimo {
		m.final = true
		if m.fin >= 0 {
			m.err = errors.New("deflate: bloque final antes de tiempo")
		}
		return false
	}
	if len(m.o.pre) > m.tope {
		m.err = errMucho
		return false
	}
	if m.o.aBytes() {
		// Sin marcas ya no hay nada que hacer a medias: hasta el final.
		m.final, m.err = m.e.f.trozo(m.o, m.fin, true, m.tope)
		return false
	}
	return true
}

// lento: lo que no ha encajado en dosTramosNEON. Falso si el trozo ha acabado.
func (m *medioTrozo) lento() bool {
	f := &m.e.f
	if len(m.out)-m.n < 4096 {
		if m.n > m.tope {
			m.err = errMucho
			return false
		}
		m.out = crecer(m.out[:m.n], 4096)
		m.out = m.out[:cap(m.out)]
	}
	var fin bool
	var err error
	if m.n < ventana {
		m.desde = f.l.pos
	} else if m.lentos++; m.lentos > maxLentos+(f.l.pos-m.desde)/maxLentos {
		f.descanso = bloquesDescanso
		m.o.pre, err = huffman(f, m.out[:m.n], false)
		fin = true
	}
	if !fin {
		m.n, fin, err = unSimbolo(f, m.out, m.n, false)
		m.o.pre = m.out[:m.n]
	}
	if err != nil {
		m.err = err
		return false
	}
	return !fin || m.finBloque() && m.bloques()
}

// vueltas: cuántas caben sin mirar los límites.
func (m *medioTrozo) vueltas() int {
	return min((len(m.e.f.l.b)-m.e.f.l.pos-16)/7, (len(m.out)-m.n-300)/261)
}

func (m *medioTrozo) aFlujo(t *flujoTramos) {
	f := &m.e.f
	base := unsafe.Pointer(unsafe.SliceData(m.out))
	*t = flujoTramos{buf: f.l.buf, nbit: uint64(f.l.nbit), in: unsafe.Pointer(&f.l.b[f.l.pos]), out: unsafe.Add(base, 2*m.n),
		base: base, tramos: &f.tramos, dist: (*[1 << bitsDist]uint32)(f.dis.prim)}
}

func (m *medioTrozo) deFlujo(t *flujoTramos) {
	l := &m.e.f.l
	l.buf, l.nbit = t.buf, uint(t.nbit)
	l.pos = int(uintptr(t.in) - uintptr(unsafe.Pointer(unsafe.SliceData(l.b))))
	m.n = int(uintptr(t.out)-uintptr(t.base)) / 2
}

// solo acaba m sin compañía, desde un bloque a medias que va por tramos.
func (m *medioTrozo) solo() {
	f := &m.e.f
	if m.o.pre, m.err = porTramos(f, m.out[:m.n], false); m.err != nil || !m.finBloque() {
		return
	}
	m.final, m.err = f.trozo(m.o, m.fin, false, m.tope)
}

// descomprimirDos descomprime a la vez dos trozos que no son el primero. Cada uno queda como lo dejaría descomprimirTrozo;
// hecho recibe cuál (0 o 1) en cuanto acaba.
func descomprimirDos(datos []byte, ini, fin [2]int64, o [2]*salidaTrozo, tope int, hecho func(k int, final bool, err error)) {
	var m [2]medioTrozo
	var viva [2]bool
	for k := range m {
		m[k].empezar(datos, ini[k], fin[k], o[k], tope)
	}
	acabar := func(k int) {
		m[k].soltar()
		hecho(k, m[k].final, m[k].err)
	}
	for k := range m {
		if viva[k] = m[k].bloques(); !viva[k] {
			acabar(k)
		}
	}
	var t [2]flujoTramos
	for viva[0] && viva[1] {
		k := 0
		if n := min(m[0].vueltas(), m[1].vueltas()); n > 0 {
			m[0].aFlujo(&t[0])
			m[1].aFlujo(&t[1])
			k = dosTramosNEON(&t[0], &t[1], n) - 1
			m[0].deFlujo(&t[0])
			m[1].deFlujo(&t[1])
			if k < 0 {
				continue
			}
		} else if m[1].vueltas() <= 0 {
			k = 1
		}
		if viva[k] = m[k].lento(); !viva[k] {
			acabar(k)
		}
	}
	for k := range m {
		if viva[k] {
			m[k].solo()
			acabar(k)
		}
	}
}
