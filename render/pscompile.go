package render

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
)

// Compilador de funciones PostScript de tipo 4.
//
// El programa se ejecuta de forma simbólica: la pila guarda nodos de un grafo SSA, los if/ifelse se
// convierten en selecciones y los operandos de copy, index y roll tienen que ser constantes. El programa
// se corta en tramos (detrás de cada if/ifelse de primer nivel y detrás de cada operación que deja la
// pila a la altura con la que empezó el tramo). Cada tramo se normaliza (operandos de las operaciones
// conmutativas ordenados, x c sub = x -c add, a b gt = b a lt...) y sus constantes se sacan como
// parámetros: así los tramos que hacen lo mismo comparten plantilla aunque estén escritos de otra forma.
//
// Las secuencias de plantillas que se repiten se ejecutan como bucles. Si además repiten las mismas
// constantes, cada píxel detecta cuándo su estado entra en un ciclo (Brent, con igualdad exacta de bits)
// y salta al final; los contadores (casillas que solo se suman a sí mismas) se extrapolan.
//
// Todo se evalúa por lotes: cada instrucción recorre todos los píxeles de una fila.

const (
	tpReal uint8 = iota
	tpInt
	tpBool
)

const (
	opEntrada psOp = 200 + iota
	opConst
	opSel
	opDifundir // copia un parámetro en todos los píxeles
)

type nodoPS struct {
	op      psOp
	tp      uint8
	a, b, c int32
	k       float64
	h       uint64
}

type claveNodo struct {
	op      psOp
	tp      uint8
	a, b, c int32
}

type constructorPS struct {
	nodos []nodoPS
	cse   map[claveNodo]int32
	pila  []int32
	fallo bool
	// Búferes de plantilla, reutilizados de un tramo a otro.
	reg       []int32
	instr     []instrPS
	operandos []uint8
	salidas   []int32
	tiposOut  []uint8
	aux       []int32 // pilas guardadas de los if
	tmp       []int32
	params    []float64 // parámetros de la plantilla en curso
	trozo     []float64 // memoria de la que se cortan los parámetros de cada instancia
}

// guardarParams copia los parámetros de una instancia a un trozo grande de memoria.
func (c *constructorPS) guardarParams(p []float64) []float64 {
	n := len(p)
	if n == 0 {
		return nil
	}
	if cap(c.trozo)-len(c.trozo) < n {
		c.trozo = make([]float64, 0, max(4096, n))
	}
	ini := len(c.trozo)
	c.trozo = append(c.trozo, p...)
	return c.trozo[ini : ini+n : ini+n]
}

func mezclaH(h, v uint64) uint64 {
	h ^= v + 0x9e3779b97f4a7c15 + (h << 6) + (h >> 2)
	return h * 0xff51afd7ed558ccd
}

func (c *constructorPS) reiniciar(tipos []uint8) {
	c.nodos = c.nodos[:0]
	clear(c.cse)
	c.pila = c.pila[:0]
	for i, t := range tipos {
		c.nodos = append(c.nodos, nodoPS{op: opEntrada, tp: t, a: -1, b: -1, c: -1, k: float64(i),
			h: mezclaH(mezclaH(uint64(opEntrada), uint64(i)), uint64(t))})
		c.pila = append(c.pila, int32(i))
	}
}

func (c *constructorPS) constante(v float64, tp uint8) int32 {
	c.nodos = append(c.nodos, nodoPS{op: opConst, tp: tp, a: -1, b: -1, c: -1, k: v, h: mezclaH(uint64(opConst), uint64(tp))})
	return int32(len(c.nodos) - 1)
}

func (c *constructorPS) hashDe(i int32) uint64 {
	if i < 0 {
		return 0
	}
	return c.nodos[i].h
}

func (c *constructorPS) nuevo(op psOp, tp uint8, a, b, cc int32) int32 {
	k := claveNodo{op, tp, a, b, cc}
	if id, ok := c.cse[k]; ok {
		return id
	}
	h := mezclaH(uint64(op)*131+uint64(tp), c.hashDe(a))
	h = mezclaH(h, c.hashDe(b))
	h = mezclaH(h, c.hashDe(cc))
	c.nodos = append(c.nodos, nodoPS{op: op, tp: tp, a: a, b: b, c: cc, h: h})
	id := int32(len(c.nodos) - 1)
	c.cse[k] = id
	return id
}

func (c *constructorPS) esConst(i int32) bool { return c.nodos[i].op == opConst }

func (c *constructorPS) sacar() int32 {
	if len(c.pila) == 0 {
		c.fallar()
		return -1
	}
	v := c.pila[len(c.pila)-1]
	c.pila = c.pila[:len(c.pila)-1]
	return v
}

func (c *constructorPS) sacarEntero() int {
	v := c.sacar()
	if v < 0 || !c.esConst(v) {
		c.fallar()
		return 0
	}
	return int(c.nodos[v].k)
}

func conmutativa(op psOp) bool {
	switch op {
	case psAdd, psMul, psEq, psNe, psAnd, psOr, psXor:
		return true
	}
	return false
}

// tipoResultado da el tipo estático del resultado, o falso si la combinación no se puede compilar.
func tipoResultado(op psOp, ta, tb uint8) (uint8, bool) {
	num := func(t uint8) bool { return t == tpInt || t == tpReal }
	switch op {
	case psAdd, psSub, psMul:
		if !num(ta) || !num(tb) {
			return 0, false
		}
		if ta == tpInt && tb == tpInt {
			return tpInt, true
		}
		return tpReal, true
	case psDiv, psAtan, psExp:
		return tpReal, num(ta) && num(tb)
	case psIdiv, psMod, psBitshift:
		return tpInt, ta == tpInt && tb == tpInt
	case psNeg, psAbs, psCeiling, psFloor, psRound, psTruncate:
		return ta, num(ta)
	case psSqrt, psSin, psCos, psLn, psLog, psCvr:
		return tpReal, num(ta)
	case psCvi:
		return tpInt, num(ta)
	case psEq, psNe:
		return tpBool, (num(ta) && num(tb)) || (ta == tpBool && tb == tpBool)
	case psGt, psGe, psLt, psLe:
		return tpBool, num(ta) && num(tb)
	case psAnd, psOr, psXor:
		if ta == tpBool && tb == tpBool {
			return tpBool, true
		}
		return tpInt, ta == tpInt && tb == tpInt
	case psNot:
		return ta, ta == tpBool || ta == tpInt
	}
	return 0, false
}

func (c *constructorPS) operacion(op psOp) {
	if psAridad(op) == 1 {
		a := c.sacar()
		if c.fallo {
			return
		}
		tp, ok := tipoResultado(op, c.nodos[a].tp, 0)
		if !ok {
			c.fallar()
			return
		}
		if c.esConst(a) {
			n := c.nodos[a]
			v, _ := psAplicar(op, n.k, 0, n.tp == tpInt, false)
			c.pila = append(c.pila, c.constante(v, tp))
			return
		}
		c.pila = append(c.pila, c.unaria(op, tp, a))
		return
	}
	b := c.sacar()
	a := c.sacar()
	if c.fallo {
		return
	}
	ta, tb := c.nodos[a].tp, c.nodos[b].tp
	tp, ok := tipoResultado(op, ta, tb)
	if !ok {
		c.fallar()
		return
	}
	if c.esConst(a) && c.esConst(b) {
		v, _ := psAplicar(op, c.nodos[a].k, c.nodos[b].k, ta == tpInt, tb == tpInt)
		c.pila = append(c.pila, c.constante(v, tp))
		return
	}
	switch op {
	case psAdd:
		// x + x = 2·x, a + (-b) = a - b: exactas también en coma flotante.
		if a == b {
			b = c.constante(2, ta)
			op = psMul
		} else if c.nodos[b].op == psNeg {
			b = c.nodos[b].a
			op = psSub
		} else if c.nodos[a].op == psNeg {
			a, b = b, c.nodos[a].a
			op = psSub
		}
	case psSub:
		if c.esConst(b) {
			b = c.constante(-c.nodos[b].k, tb)
			op = psAdd
		} else if c.nodos[b].op == psNeg {
			b = c.nodos[b].a
			op = psAdd
		}
	case psGt:
		op, a, b = psLt, b, a
	case psGe:
		op, a, b = psLe, b, a
	}
	if conmutativa(op) && c.hashDe(a) > c.hashDe(b) {
		a, b = b, a
	}
	c.pila = append(c.pila, c.nuevo(op, tp, a, b, -1))
}

// seleccion crea cond ? a : b. Una condición y su contraria con las ramas cambiadas dan el mismo nodo.
func (c *constructorPS) seleccion(tp uint8, cond, a, b int32) int32 {
	switch n := c.nodos[cond]; n.op {
	case psNot:
		cond, a, b = n.a, b, a
	case psLe:
		cond, a, b = c.nuevo(psLt, tpBool, n.b, n.a, -1), b, a
	case psNe:
		cond, a, b = c.nuevo(psEq, tpBool, n.a, n.b, -1), b, a
	}
	return c.nuevo(opSel, tp, cond, a, b)
}

// unaria crea una operación de un operando en su forma canónica: distintas maneras de escribir lo mismo tienen que
// dar el mismo grafo, porque las repeticiones se buscan comparándolo. -(a - b) solo se distingue de b - a en el
// signo del cero, y no (a < b) de b <= a en los NaN, que en PostScript no existen (son un error).
func (c *constructorPS) unaria(op psOp, tp uint8, a int32) int32 {
	n := c.nodos[a]
	switch {
	case op == psNeg && n.op == psNeg, op == psNot && n.op == psNot:
		return n.a
	case op == psNeg && n.op == psSub:
		return c.nuevo(psSub, tp, n.b, n.a, -1)
	case op == psNot && n.op == psLt:
		return c.nuevo(psLe, tp, n.b, n.a, -1)
	case op == psNot && n.op == psLe:
		return c.nuevo(psLt, tp, n.b, n.a, -1)
	case op == psNot && n.op == psEq:
		return c.nuevo(psNe, tp, n.a, n.b, -1)
	case op == psNot && n.op == psNe:
		return c.nuevo(psEq, tp, n.a, n.b, -1)
	}
	return c.nuevo(op, tp, a, -1, -1)
}

// paso ejecuta un elemento que no es un bloque.
func (c *constructorPS) paso(it *psItem) {
	switch it.op {
	case psNum:
		tp := tpReal
		if it.entero {
			tp = tpInt
		}
		c.pila = append(c.pila, c.constante(it.num, tp))
	case psTrue:
		c.pila = append(c.pila, c.constante(1, tpBool))
	case psFalse:
		c.pila = append(c.pila, c.constante(0, tpBool))
	case psDup:
		if len(c.pila) == 0 {
			c.fallar()
			return
		}
		c.pila = append(c.pila, c.pila[len(c.pila)-1])
	case psPop:
		c.sacar()
	case psExch:
		n := len(c.pila)
		if n < 2 {
			c.fallar()
			return
		}
		c.pila[n-1], c.pila[n-2] = c.pila[n-2], c.pila[n-1]
	case psCopy:
		n := c.sacarEntero()
		if c.fallo || n < 0 || n > len(c.pila) {
			c.fallar()
			return
		}
		c.pila = append(c.pila, c.pila[len(c.pila)-n:]...)
	case psIndex:
		n := c.sacarEntero()
		if c.fallo || n < 0 || n >= len(c.pila) {
			c.fallar()
			return
		}
		c.pila = append(c.pila, c.pila[len(c.pila)-1-n])
	case psRoll:
		j := c.sacarEntero()
		n := c.sacarEntero()
		if c.fallo || n < 0 || n > len(c.pila) {
			c.fallar()
			return
		}
		if n == 0 {
			return
		}
		s := c.pila[len(c.pila)-n:]
		j = ((j % n) + n) % n
		c.tmp = append(c.tmp[:0], s...)
		for t := 0; t < n; t++ {
			s[(t+j)%n] = c.tmp[t]
		}
	case psBloque, psIf, psIfelse:
		c.fallar() // bloques sueltos: no se compilan
	default:
		c.operacion(it.op)
	}
	if len(c.pila) > 1000 {
		c.fallar()
	}
}

// lista ejecuta una lista de elementos (cuerpo de un if, sin cortes).
func (c *constructorPS) lista(prog []psItem) {
	for k := 0; k < len(prog) && !c.fallo; k++ {
		k += c.elemento(prog, k)
	}
}

// elemento ejecuta prog[k]; si es un bloque con su if/ifelse, los consume y devuelve cuántos extra.
func (c *constructorPS) elemento(prog []psItem, k int) int {
	it := &prog[k]
	if it.op != psBloque {
		c.paso(it)
		return 0
	}
	if k+1 < len(prog) && prog[k+1].op == psIf {
		c.condicional(it.bloque, nil, false)
		return 1
	}
	if k+2 < len(prog) && prog[k+1].op == psBloque && prog[k+2].op == psIfelse {
		c.condicional(it.bloque, prog[k+1].bloque, true)
		return 2
	}
	c.fallar()
	return 0
}

func (c *constructorPS) condicional(si, no []psItem, conNo bool) {
	cond := c.sacar()
	if c.fallo {
		return
	}
	if c.nodos[cond].tp != tpBool {
		c.fallar()
		return
	}
	if c.esConst(cond) {
		if c.nodos[cond].k != 0 {
			c.lista(si)
		} else if conNo {
			c.lista(no)
		}
		return
	}
	// Las pilas de cada rama se guardan en c.aux, que se usa como una pila (los if anidados la dejan
	// como estaba).
	marca, nb := len(c.aux), len(c.pila)
	c.aux = append(c.aux, c.pila...)
	c.lista(si)
	iniSi, nSi := len(c.aux), len(c.pila)
	c.aux = append(c.aux, c.pila...)
	c.pila = append(c.pila[:0], c.aux[marca:marca+nb]...)
	if conNo {
		c.lista(no)
	}
	defer func() { c.aux = c.aux[:marca] }()
	if c.fallo || nSi != len(c.pila) {
		c.fallar()
		return
	}
	for i := range c.pila {
		a, b := c.aux[iniSi+i], c.pila[i]
		if a == b {
			c.pila[i] = a
			continue
		}
		ta, tb := c.nodos[a].tp, c.nodos[b].tp
		tp := ta
		if ta != tb {
			// Entero en una rama y real en la otra: numéricamente es lo mismo; se trata como real, así
			// las operaciones que exigen enteros (mod, idiv...) no se compilan.
			if ta == tpBool || tb == tpBool {
				c.fallar()
				return
			}
			tp = tpReal
		}
		c.pila[i] = c.seleccion(tp, cond, a, b)
	}
}

func computacional(op psOp) bool {
	switch op {
	case psNum, psBloque, psDup, psExch, psPop, psCopy, psIndex, psRoll, psTrue, psFalse:
		return false
	}
	return true
}

// ---------------------------------------------------------------- plantillas

type instrPS struct {
	op      psOp
	tp      uint8 // tipo de los operandos (para and/or/xor/not, bool o entero)
	d       int32
	a, b, c int32 // >= 0 registro; < 0 parámetro -(p+1)
}

type plantillaPS struct {
	nIn      int
	nReg     int
	instr    []instrPS
	salidas  []int32 // registros (nunca parámetros)
	tiposOut []uint8
	rel      [][]uint8 // rel[salida][entrada]: 0 no depende, 1 entrada + algo independiente, 2 otra cosa
	// Plan de búferes, calculado una vez: qué salidas repiten un registro ya usado (hay que copiarlo) y
	// qué registros escritos no pasan al estado nuevo (se devuelven al almacén).
	copiar  []bool
	liberar []int32
}

// prepararPlan calcula el plan de búferes de la plantilla.
func (p *plantillaPS) prepararPlan() {
	escrito := make([]bool, p.nReg)
	for k := 0; k < p.nIn; k++ {
		escrito[k] = true
	}
	for _, in := range p.instr {
		escrito[in.d] = true
	}
	sale := make([]bool, p.nReg)
	p.copiar = make([]bool, len(p.salidas))
	for j, r := range p.salidas {
		p.copiar[j] = sale[r]
		sale[r] = true
	}
	p.liberar = p.liberar[:0]
	for k := 0; k < p.nReg; k++ {
		if escrito[k] && !sale[k] {
			p.liberar = append(p.liberar, int32(k))
		}
	}
}

// plantilla lineariza el grafo del tramo actual. Devuelve la plantilla, sus parámetros y su huella. Si
// ya hay una plantilla con la misma huella en conocidas, devuelve esa sin construir otra.
func (c *constructorPS) plantilla(nIn int, conocidas map[uint64]*plantillaPS) (*plantillaPS, []float64, uint64) {
	// Primero se lineariza en los búferes del constructor, que se reutilizan de un tramo a otro.
	if cap(c.reg) < len(c.nodos) {
		c.reg = make([]int32, len(c.nodos)*2)
	}
	reg := c.reg[:len(c.nodos)]
	const sinVisitar = math.MinInt32
	for i := range reg {
		reg[i] = sinVisitar
	}
	for i := 0; i < nIn; i++ {
		reg[i] = int32(i)
	}
	instr := c.instr[:0]
	operandos := c.operandos[:0] // por instrucción: bit 0 tiene b, bit 1 tiene c
	params := c.params[:0]
	var visitar func(id int32) int32
	visitar = func(id int32) int32 {
		if r := reg[id]; r != sinVisitar {
			return r
		}
		n := c.nodos[id]
		if n.op == opConst {
			params = append(params, n.k)
			r := -int32(len(params))
			reg[id] = r
			return r
		}
		a, b, cc := int32(0), int32(0), int32(0)
		if n.a >= 0 {
			a = visitar(n.a)
		}
		if n.b >= 0 {
			b = visitar(n.b)
		}
		if n.c >= 0 {
			cc = visitar(n.c)
		}
		// El tipo de los operandos solo importa en las operaciones lógicas.
		tpOp := uint8(0)
		switch n.op {
		case psNot, psAnd, psOr, psXor:
			tpOp = c.nodos[n.a].tp
		}
		if conmutativa(n.op) && a < 0 && b >= 0 {
			a, b = b, a
		}
		if conmutativa(n.op) && a >= 0 && b > a {
			a, b = b, a // por número de registro: igual en las plantillas que solo cambian en otro operando
		}
		d := int32(nIn + len(instr))
		instr = append(instr, instrPS{op: n.op, tp: tpOp, d: d, a: a, b: b, c: cc})
		var o uint8
		if n.b >= 0 {
			o |= 1
		}
		if n.c >= 0 {
			o |= 2
		}
		operandos = append(operandos, o)
		reg[id] = d
		return d
	}
	salidas := c.salidas[:0]
	tiposOut := c.tiposOut[:0]
	for _, id := range c.pila {
		r := visitar(id)
		if r < 0 {
			d := int32(nIn + len(instr))
			instr = append(instr, instrPS{op: opDifundir, d: d, a: r})
			operandos = append(operandos, 0)
			r = d
		}
		salidas = append(salidas, r)
		tiposOut = append(tiposOut, c.nodos[id].tp)
	}
	c.instr, c.operandos, c.salidas, c.tiposOut, c.params = instr, operandos, salidas, tiposOut, params
	// Huella.
	h := mezclaH(uint64(nIn), uint64(len(params)))
	for i := 0; i < nIn; i++ {
		h = mezclaH(h, uint64(c.nodos[i].tp))
	}
	for _, in := range instr {
		h = mezclaH(h, uint64(in.op)<<8|uint64(in.tp))
		h = mezclaH(h, uint64(uint32(in.a))<<32|uint64(uint32(in.b)))
		h = mezclaH(h, uint64(uint32(in.c)))
	}
	for i, s := range salidas {
		h = mezclaH(h, uint64(s)<<8|uint64(tiposOut[i]))
	}
	params = c.guardarParams(params)
	if q, ok := conocidas[h]; ok {
		return q, params, h
	}
	p := &plantillaPS{nIn: nIn, nReg: nIn + len(instr)}
	p.instr = append([]instrPS(nil), instr...)
	p.salidas = append([]int32(nil), salidas...)
	p.tiposOut = append([]uint8(nil), tiposOut...)
	// Relación de cada registro con las entradas.
	rels := make([][]uint8, nIn, p.nReg)
	for i := 0; i < nIn; i++ {
		r := make([]uint8, nIn)
		r[i] = 1
		rels[i] = r
	}
	cero := make([]uint8, nIn)
	relDe := func(o int32) []uint8 {
		if o < 0 {
			return cero
		}
		return rels[o]
	}
	for k, in := range p.instr {
		r := make([]uint8, nIn)
		if in.op != opDifundir {
			ra, rb, rc := relDe(in.a), cero, cero
			if operandos[k]&1 != 0 {
				rb = relDe(in.b)
			}
			if operandos[k]&2 != 0 {
				rc = relDe(in.c)
			}
			for s := 0; s < nIn; s++ {
				switch in.op {
				case psAdd:
					r[s] = sumaRel(ra[s], rb[s])
				case psSub:
					if rb[s] != 0 {
						r[s] = 2
					} else {
						r[s] = ra[s]
					}
				case opSel:
					if ra[s] != 0 {
						r[s] = 2
					} else if rb[s] == rc[s] {
						r[s] = rb[s]
					} else {
						r[s] = 2
					}
				default:
					if ra[s] != 0 || rb[s] != 0 || rc[s] != 0 {
						r[s] = 2
					}
				}
			}
		}
		rels = append(rels, r)
	}
	for _, r := range p.salidas {
		p.rel = append(p.rel, rels[r])
	}
	p.prepararPlan()
	return p, params, h
}

func igualesTipos(a, b []uint8) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// igualesItems dice si dos trozos de programa son idénticos (bloques incluidos).
func igualesItems(a, b []psItem) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	for i := range a {
		x, y := &a[i], &b[i]
		if x.op != y.op || x.entero != y.entero || math.Float64bits(x.num) != math.Float64bits(y.num) ||
			!igualesItems(x.bloque, y.bloque) {
			return false
		}
	}
	return true
}

func sumaRel(a, b uint8) uint8 {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	}
	return 2
}

// ---------------------------------------------------------------- tramos

type instanciaPS struct {
	p      *plantillaPS
	params []float64
}

type tramoPS struct {
	periodo    []*plantillaPS
	reps       int
	params     [][]float64 // reps*len(periodo) instancias; si constante, solo las del primer periodo
	constante  bool
	contadores []int
	vigilar    []int
	nEstado    int
	jit        *tramoJIT // código nativo del tramo (nil: se interpreta)
}

type funcionPS struct {
	nIn, nOut int
	dom, rng  []float64
	tramos    []tramoPS
	maxReg    int
	maxEstado int
	lotes     sync.Pool
	unos      sync.Pool
}

// GOPDF_SINFUNDIR=1 desactiva la fusión de plantillas (para medir y comparar).
var sinFundirPS = os.Getenv("GOPDF_SINFUNDIR") != ""

func compilarPS(prog []psItem, dom, rng []float64) Funcion {
	nIn := len(dom) / 2
	nOut := len(rng) / 2
	if nIn == 0 || nOut == 0 {
		return nil
	}
	c := &constructorPS{cse: map[claveNodo]int32{}}
	tipos := make([]uint8, nIn)
	c.reiniciar(tipos)
	plantillas := map[uint64]*plantillaPS{}
	var inst []instanciaPS
	inicio := nIn
	// Un tramo solo depende de sus elementos y de los tipos con que empieza: si repite los de un tramo
	// anterior, se reutiliza su plantilla y sus parámetros sin volver a ejecutarlo. Los tramos vistos se
	// buscan por una huella de sus tipos y sus primeros elementos.
	type tramoVisto struct {
		ini, fin int
		tipos    []uint8
		p        *plantillaPS
		params   []float64
	}
	var vistos []tramoVisto
	porHuella := map[uint64][]int32{}
	huellaTramo := func(k int) uint64 {
		h := mezclaH(uint64(len(tipos)), 0)
		for _, t := range tipos {
			h = mezclaH(h, uint64(t))
		}
		for _, it := range prog[k:min(k+8, len(prog))] {
			h = mezclaH(h, uint64(it.op)<<8|uint64(len(it.bloque))<<16)
			h = mezclaH(h, math.Float64bits(it.num))
		}
		return h
	}
	segIni, hIni := 0, uint64(0)
	memo := true
	nBusca, aciertos, revisado := 0, 0, false
	tiposIni := append([]uint8(nil), tipos...)
	cerrar := func() {
		p, params, h := c.plantilla(len(tipos), plantillas)
		plantillas[h] = p
		inst = append(inst, instanciaPS{p, params})
		tipos = append(tipos[:0], p.tiposOut...)
		c.reiniciar(tipos)
		inicio = len(tipos)
	}
	for k := 0; k < len(prog); k++ {
		if k == segIni && memo {
			if !revisado && nBusca >= 2048 {
				revisado = true
				memo = aciertos >= nBusca/4 // si los tramos casi no se repiten, no compensa
			}
			for memo {
				nBusca++
				hIni = huellaTramo(k)
				hecho := false
				for _, iv := range porHuella[hIni] {
					v := &vistos[iv]
					L := v.fin - v.ini
					if k+L >= len(prog) || !igualesTipos(v.tipos, tipos) || !igualesItems(prog[k:k+L], prog[v.ini:v.fin]) {
						continue
					}
					inst = append(inst, instanciaPS{v.p, v.params})
					tipos = append(tipos[:0], v.p.tiposOut...)
					c.reiniciar(tipos)
					inicio = len(tipos)
					k += L
					segIni = k
					tiposIni = append(tiposIni[:0], tipos...)
					hecho = true
					aciertos++
					break
				}
				if !hecho {
					break
				}
			}
		}
		op := prog[k].op
		extra := c.elemento(prog, k)
		if c.fallo {
			return nil
		}
		k += extra
		if k == len(prog)-1 {
			break
		}
		if op == psBloque || (computacional(op) && len(c.pila) <= inicio) {
			cerrar()
			if memo && len(vistos) < 1024 && len(porHuella[hIni]) < 16 {
				p := inst[len(inst)-1]
				porHuella[hIni] = append(porHuella[hIni], int32(len(vistos)))
				vistos = append(vistos, tramoVisto{segIni, k + 1, append([]uint8(nil), tiposIni...), p.p, p.params})
			}
			segIni = k + 1
			tiposIni = append(tiposIni[:0], tipos...)
		}
	}
	cerrar()
	if len(tipos) < nOut {
		return nil
	}
	f := &funcionPS{nIn: nIn, nOut: nOut, dom: dom, rng: rng}
	f.tramos = agruparTramos(inst)
	if len(f.tramos) > 16 && !sinFundirPS {
		inst = mascarasARestos(inst, dom)
		for _, porDivisor := range []bool{false, true} {
			fund, _ := fundirInstancias(inst, porDivisor)
			if fund == nil {
				continue
			}
			// Separar por divisores compensa mientras no trocee.
			if t := agruparTramos(fund); len(t) < len(f.tramos)/2 || porDivisor && len(t) <= len(f.tramos)+8 && len(t) <= 32 {
				f.tramos = t
			}
		}
		f.tramos = partirExtremos(f.tramos)
		for i := range f.tramos {
			f.tramos[i].simplificar()
		}
	}
	for _, t := range f.tramos {
		for _, p := range t.periodo {
			f.maxReg = max(f.maxReg, p.nReg)
		}
	}
	for _, t := range f.tramos {
		f.maxEstado = max(f.maxEstado, t.nEstado)
	}
	f.maxEstado = max(f.maxEstado, nIn, f.maxReg)
	prepararJIT(f)
	if os.Getenv("GOPDF_VERPS") != "" {
		f.volcar()
	}
	return f
}

// volcar escribe los tramos y plantillas en la salida de errores (para depurar).
func (f *funcionPS) volcar() {
	for i, t := range f.tramos {
		fmt.Fprintf(os.Stderr, "tramo %d: reps %d constante %v estado %d vigilar %v contadores %v periodo %d\n",
			i, t.reps, t.constante, t.nEstado, t.vigilar, t.contadores, len(t.periodo))
		if len(t.periodo) > 4 || t.reps < 2 && len(t.periodo[0].instr) > 40 {
			continue
		}
		for j, p := range t.periodo {
			fmt.Fprintf(os.Stderr, "  plantilla %d: nIn %d nReg %d salidas %v params %v\n", j, p.nIn, p.nReg, p.salidas, t.params[j])
			for _, in := range p.instr {
				fmt.Fprintf(os.Stderr, "    r%d = op%d tp%d %d %d %d\n", in.d, in.op, in.tp, in.a, in.b, in.c)
			}
		}
	}
}

// agruparTramos busca repeticiones de periodos cortos en la secuencia de instancias.
func agruparTramos(inst []instanciaPS) []tramoPS {
	var out []tramoPS
	for i := 0; i < len(inst); {
		mejorP, mejorR := 1, 1
		for p := 1; p <= 8 && i+p <= len(inst); p++ {
			r := 1
			for i+(r+1)*p <= len(inst) {
				ok := true
				for j := 0; j < p; j++ {
					if inst[i+r*p+j].p != inst[i+j].p {
						ok = false
						break
					}
				}
				if !ok {
					break
				}
				r++
			}
			if r*p > mejorR*mejorP && r >= 2 {
				mejorP, mejorR = p, r
			}
		}
		t := tramoPS{reps: mejorR}
		for j := 0; j < mejorP; j++ {
			t.periodo = append(t.periodo, inst[i+j].p)
		}
		t.nEstado = t.periodo[0].nIn
		for _, p := range t.periodo {
			t.nEstado = max(t.nEstado, p.nIn, len(p.salidas))
		}
		// ¿Constantes iguales en todas las repeticiones?
		t.constante = mejorR >= 2
		for r := 1; r < mejorR && t.constante; r++ {
			for j := 0; j < mejorP && t.constante; j++ {
				a, b := inst[i+j].params, inst[i+r*mejorP+j].params
				for q := range a {
					if math.Float64bits(a[q]) != math.Float64bits(b[q]) {
						t.constante = false
						break
					}
				}
			}
		}
		n := mejorR * mejorP
		if t.constante {
			n = mejorP
		}
		for k := 0; k < n; k++ {
			t.params = append(t.params, inst[i+k].params)
		}
		if t.constante {
			t.analizarCiclo()
		}
		out = append(out, t)
		i += mejorR * mejorP
	}
	return out
}

// analizarCiclo decide qué casillas son contadores: enteras, que solo dependen de sí mismas sumando algo
// que no depende de ningún contador, y de las que no depende ninguna otra casilla.
func (t *tramoPS) analizarCiclo() {
	p0 := t.periodo[0]
	ult := t.periodo[len(t.periodo)-1]
	n := p0.nIn
	if len(ult.salidas) != n {
		t.constante = false
		return
	}
	// Composición de relaciones a lo largo del periodo.
	rel := make([][]uint8, n)
	for i := range rel {
		rel[i] = make([]uint8, n)
		rel[i][i] = 1
	}
	for _, p := range t.periodo {
		if p.nIn != len(rel) {
			t.constante = false
			return
		}
		nuevo := make([][]uint8, len(p.salidas))
		for j := range p.salidas {
			r := make([]uint8, n)
			for m := 0; m < p.nIn; m++ {
				a := p.rel[j][m]
				if a == 0 {
					continue
				}
				for s := 0; s < n; s++ {
					b := rel[m][s]
					if b == 0 {
						continue
					}
					v := uint8(1)
					if a == 2 || b == 2 {
						v = 2
					}
					r[s] = sumaRel(r[s], v)
				}
			}
			nuevo[j] = r
		}
		rel = nuevo
	}
	cand := make([]bool, n)
	for s := 0; s < n; s++ {
		if ult.tiposOut[s] != tpInt || rel[s][s] != 1 {
			continue
		}
		ok := true
		for j := 0; j < n; j++ {
			if j != s && rel[j][s] != 0 {
				ok = false
				break
			}
		}
		cand[s] = ok
	}
	for cambio := true; cambio; {
		cambio = false
		for s := 0; s < n; s++ {
			if !cand[s] {
				continue
			}
			for q := 0; q < n; q++ {
				if q != s && cand[q] && rel[s][q] != 0 {
					cand[s] = false
					cambio = true
					break
				}
			}
		}
	}
	for s := 0; s < n; s++ {
		if cand[s] {
			t.contadores = append(t.contadores, s)
		} else {
			t.vigilar = append(t.vigilar, s)
		}
	}
}

// ---------------------------------------------------------------- ejecución por lotes

type lotePS struct {
	jit    memoriaJIT
	libres [][]float64
	R      [][]float64
	S, S2  [][]float64
	tmp    [3][]float64
	L      int
}

func (l *lotePS) pedir() []float64 {
	if n := len(l.libres); n > 0 {
		b := l.libres[n-1]
		l.libres = l.libres[:n-1]
		return b
	}
	return make([]float64, l.L)
}

func (l *lotePS) soltar(b []float64) { l.libres = append(l.libres, b[:cap(b)]) }

// ejecutar aplica la plantilla al estado l.S (n píxeles). El nuevo estado queda en l.S.
func (p *plantillaPS) ejecutar(l *lotePS, params []float64, n int) {
	R := l.R[:p.nReg]
	copy(R, l.S[:p.nIn])
	for k := range p.instr {
		in := &p.instr[k]
		d := l.pedir()[:n]
		R[in.d] = d
		ejecutarInstr(in, R, params, d, l, n)
	}
	// Nuevo estado: cada casilla con un búfer propio (las salidas repetidas, copiadas).
	usados := l.S2[:0]
	for j, s := range p.salidas {
		b := R[s][:n]
		if p.copiar[j] {
			nb := l.pedir()[:n]
			copy(nb, b)
			b = nb
		}
		usados = append(usados, b)
	}
	for _, k := range p.liberar {
		l.soltar(R[k])
	}
	l.S, l.S2 = usados, l.S[:0]
}

func opLote(o int32, R [][]float64, params []float64, tmp []float64, n int) []float64 {
	if o >= 0 {
		return R[o][:n]
	}
	k := params[-o-1]
	t := tmp[:n]
	for i := range t {
		t[i] = k
	}
	return t
}

func ejecutarInstr(in *instrPS, R [][]float64, params []float64, d []float64, l *lotePS, n int) {
	esK := in.b < 0
	var kb float64
	if esK {
		kb = params[-in.b-1]
	}
	switch in.op {
	case opDifundir:
		k := params[-in.a-1]
		for i := range d {
			d[i] = k
		}
		return
	case psAdd:
		a := R[in.a][:n]
		if esK {
			for i := range d {
				d[i] = a[i] + kb
			}
		} else {
			b := R[in.b][:n]
			for i := range d {
				d[i] = a[i] + b[i]
			}
		}
		return
	case psMul:
		a := R[in.a][:n]
		if esK {
			for i := range d {
				d[i] = a[i] * kb
			}
		} else {
			b := R[in.b][:n]
			for i := range d {
				d[i] = a[i] * b[i]
			}
		}
		return
	case psSub:
		if in.a >= 0 && !esK {
			a, b := R[in.a][:n], R[in.b][:n]
			for i := range d {
				d[i] = a[i] - b[i]
			}
			return
		}
	case psMod:
		if in.a >= 0 && esK && kb != 0 {
			a := R[in.a][:n]
			m := math.Abs(kb)
			inv := 1 / kb
			for i := range d {
				x := a[i]
				r := x - math.Trunc(x*inv)*kb
				if x >= 0 {
					if r < 0 {
						r += m
					} else if r >= m {
						r -= m
					}
				} else {
					if r > 0 {
						r -= m
					} else if r <= -m {
						r += m
					}
				}
				d[i] = r
			}
			return
		}
	case psLt, psLe, psEq, psNe:
		a := opLote(in.a, R, params, l.tmp[0], n)
		b := opLote(in.b, R, params, l.tmp[1], n)
		switch in.op {
		case psLt:
			for i := range d {
				d[i] = b2f(a[i] < b[i])
			}
		case psLe:
			for i := range d {
				d[i] = b2f(a[i] <= b[i])
			}
		case psEq:
			for i := range d {
				d[i] = b2f(a[i] == b[i])
			}
		case psNe:
			for i := range d {
				d[i] = b2f(a[i] != b[i])
			}
		}
		return
	case opSel:
		if in.a < 0 { // condición común a todo el lote (plantillas fundidas)
			o := in.c
			if params[-in.a-1] != 0 {
				o = in.b
			}
			copy(d, opLote(o, R, params, l.tmp[0], n))
			return
		}
		c := R[in.a][:n]
		a := opLote(in.b, R, params, l.tmp[0], n)
		b := opLote(in.c, R, params, l.tmp[1], n)
		for i := range d {
			if c[i] != 0 {
				d[i] = a[i]
			} else {
				d[i] = b[i]
			}
		}
		return
	case psSin, psCos:
		a := R[in.a][:n]
		if in.op == psSin {
			for i := range d {
				d[i] = sinRapido(a[i])
			}
		} else {
			for i := range d {
				d[i] = sinRapido(a[i] + 90)
			}
		}
		return
	case psSqrt:
		a := R[in.a][:n]
		for i := range d {
			if a[i] >= 0 {
				d[i] = math.Sqrt(a[i])
			} else {
				d[i] = 0
			}
		}
		return
	case psNeg:
		a := R[in.a][:n]
		for i := range d {
			d[i] = -a[i]
		}
		return
	case psCvi, psTruncate:
		a := R[in.a][:n]
		for i := range d {
			d[i] = math.Trunc(a[i])
		}
		return
	case psCvr:
		copy(d, R[in.a][:n])
		return
	case psDiv:
		a := opLote(in.a, R, params, l.tmp[0], n)
		if esK && kb != 0 {
			for i := range d {
				d[i] = a[i] / kb
			}
			return
		}
		b := opLote(in.b, R, params, l.tmp[1], n)
		for i := range d {
			if b[i] != 0 {
				d[i] = a[i] / b[i]
			} else {
				d[i] = 0
			}
		}
		return
	}
	// Camino general.
	ar := psAridad(in.op)
	a := opLote(in.a, R, params, l.tmp[0], n)
	var b []float64
	if ar == 2 {
		b = opLote(in.b, R, params, l.tmp[1], n)
	}
	ent := in.tp == tpInt
	for i := range d {
		var bv float64
		if b != nil {
			bv = b[i]
		}
		d[i], _ = psAplicar(in.op, a[i], bv, ent, ent)
	}
}

// sinRapido: seno en grados con la reducción hecha en grados (exacto en los múltiplos de 90).
func sinRapido(a float64) float64 {
	if math.IsInf(a, 0) || math.IsNaN(a) {
		return math.NaN()
	}
	r := a - 360*math.Floor(a/360)
	if r >= 360 {
		r -= 360
	}
	switch r {
	case 0, 180:
		return 0
	case 90:
		return 1
	case 270:
		return -1
	}
	return math.Sin(r * (math.Pi / 180))
}

func (f *funcionPS) NumSalidas() int { return f.nOut }

func (f *funcionPS) lote(L int) *lotePS {
	if v := f.lotes.Get(); v != nil {
		l := v.(*lotePS)
		if l.L >= L {
			return l
		}
	}
	L = (L + 31) &^ 31 // múltiplo de 32: el código nativo trabaja con grupos de hasta 32 carriles
	l := &lotePS{L: L, R: make([][]float64, f.maxReg+1)}
	for k := range l.tmp {
		l.tmp[k] = make([]float64, L)
	}
	return l
}

// unaPS: entradas y salidas de un solo punto.
type unaPS struct{ ins, outs [][]float64 }

func (f *funcionPS) Eval(in, out []float64) {
	u, _ := f.unos.Get().(*unaPS)
	if u == nil {
		m := make([]float64, f.nIn+f.nOut)
		u = &unaPS{ins: make([][]float64, f.nIn), outs: make([][]float64, f.nOut)}
		for k := range u.ins {
			u.ins[k] = m[k : k+1 : k+1]
		}
		for k := range u.outs {
			u.outs[k] = m[f.nIn+k : f.nIn+k+1 : f.nIn+k+1]
		}
	}
	defer f.unos.Put(u)
	ins, outs := u.ins, u.outs
	for k := range ins {
		ins[k][0] = 0 // su dominio puede tener más entradas que las que le dan
		if k < len(in) {
			ins[k][0] = in[k]
		}
	}
	f.EvalLote(ins, outs, 1)
	for k := 0; k < f.nOut && k < len(out); k++ {
		out[k] = outs[k][0]
	}
}

// EvalLote evalúa n puntos: ins[k][i] es la entrada k del punto i; deja las salidas en outs[k][i].
func (f *funcionPS) EvalLote(ins, outs [][]float64, n int) {
	if n == 0 {
		return
	}
	if len(ins) < f.nIn {
		ins = append(make([][]float64, 0, f.nIn), ins...)
		for ceros := make([]float64, n); len(ins) < f.nIn; {
			ins = append(ins, ceros)
		}
	}
	l := f.lote(n)
	defer f.lotes.Put(l)
	l.S = l.S[:0]
	for k := 0; k < f.nIn; k++ {
		b := l.pedir()[:n]
		lo, hi := f.dom[2*k], f.dom[2*k+1]
		for i := range b {
			b[i] = recortar(ins[k][i], lo, hi)
		}
		l.S = append(l.S, b)
	}
	for ti := range f.tramos {
		t := &f.tramos[ti]
		if t.jit != nil && t.jit.ejecutar(l, n) {
			continue
		}
		if t.constante && len(t.vigilar) > 0 {
			f.tramoCiclos(l, t, n)
			continue
		}
		np := len(t.periodo)
		for r := 0; r < t.reps; r++ {
			for j, p := range t.periodo {
				var params []float64
				if t.constante {
					params = t.params[j]
				} else {
					params = t.params[r*np+j]
				}
				p.ejecutar(l, params, n)
			}
		}
	}
	base := len(l.S) - f.nOut
	for k := 0; k < f.nOut; k++ {
		src := l.S[base+k]
		lo, hi := f.rng[2*k], f.rng[2*k+1]
		o := outs[k][:n]
		for i := range o {
			o[i] = recortar(src[i], lo, hi)
		}
	}
	for _, b := range l.S {
		l.soltar(b)
	}
	l.S = l.S[:0]
}

// tramoCiclos ejecuta un tramo de periodo constante con detección de ciclos por píxel (Brent, por
// igualdad exacta de bits). Todos los píxeles del lote empiezan a la vez, así que la longitud de la
// ventana (lam) y la potencia (pot) son comunes: solo hace falta mirar píxel a píxel si el estado vigilado
// coincide con el guardado, que es un bucle muy corto.
func (f *funcionPS) tramoCiclos(l *lotePS, t *tramoPS, n int) {
	D := len(l.S)
	fin := make([][]float64, D)
	tort := make([][]float64, D)
	for s := 0; s < D; s++ {
		fin[s] = l.pedir()[:n]
		tort[s] = l.pedir()[:n]
		copy(tort[s], l.S[s])
	}
	idx := make([]int32, n)  // píxel original de cada carril; -1 si ya terminó
	alto := make([]int32, n) // > 0: ciclo hallado, se para en esa repetición
	for i := range idx {
		idx[i] = int32(i)
	}
	act := n
	muertos := 0
	enAlto := 0
	lam, pot := 0, 1
	retirar := func(i int) {
		for s := 0; s < D; s++ {
			fin[s][idx[i]] = l.S[s][i]
		}
		idx[i] = -1
		muertos++
	}
	v0 := t.vigilar[0]
	for rep := 1; rep <= t.reps && act > muertos; rep++ {
		for j, p := range t.periodo {
			p.ejecutar(l, t.params[j], act)
		}
		if tiempos {
			cuentaPasos.Add(1)
			cuentaCarriles.Add(int64(act))
		}
		S := l.S
		lam++
		if enAlto > 0 {
			for i := 0; i < act; i++ {
				if alto[i] > 0 && idx[i] >= 0 && int32(rep) == alto[i] {
					retirar(i)
					enAlto--
				}
			}
		}
		a, b := S[v0][:act], tort[v0][:act]
		for i := range a {
			if math.Float64bits(a[i]) != math.Float64bits(b[i]) || idx[i] < 0 || alto[i] > 0 {
				continue
			}
			igual := true
			for _, s := range t.vigilar[1:] {
				if math.Float64bits(S[s][i]) != math.Float64bits(tort[s][i]) {
					igual = false
					break
				}
			}
			if !igual {
				continue
			}
			per := lam
			resto := t.reps - rep
			ciclos := resto / per
			for _, s := range t.contadores {
				S[s][i] += float64(ciclos) * (S[s][i] - tort[s][i])
			}
			if izq := resto % per; izq == 0 {
				retirar(i)
			} else {
				alto[i] = int32(rep + izq)
				enAlto++
			}
		}
		if lam == pot {
			for s := 0; s < D; s++ {
				copy(tort[s][:act], S[s][:act])
			}
			pot *= 2
			lam = 0
		}
		// Compactar cuando hay bastantes muertos.
		if muertos > 0 && (muertos*4 > act || act-muertos < 64) {
			k := 0
			for i := 0; i < act; i++ {
				if idx[i] < 0 {
					continue
				}
				if k != i {
					for s := 0; s < D; s++ {
						S[s][k] = S[s][i]
						tort[s][k] = tort[s][i]
					}
					idx[k], alto[k] = idx[i], alto[i]
				}
				k++
			}
			act = k
			muertos = 0
			for s := 0; s < D; s++ {
				S[s] = S[s][:act]
			}
		}
	}
	for i := 0; i < act; i++ {
		if idx[i] >= 0 {
			retirar(i)
		}
	}
	for s := 0; s < D; s++ {
		l.soltar(l.S[s])
		l.soltar(tort[s])
	}
	l.S = append(l.S[:0], fin...)
}

// razonFalloPS guarda dónde falló la última compilación (para depurar).
var razonFalloPS string

func (c *constructorPS) fallar() {
	if !c.fallo {
		_, _, linea, _ := runtime.Caller(1)
		razonFalloPS = "linea " + strconv.Itoa(linea)
	}
	c.fallo = true
}

var cuentaPasos, cuentaCarriles atomic.Int64
