package render

import (
	"bytes"
	"math"
	"slices"
	"strconv"

	"gopdf/pdf"
)

// Funciones PostScript de tipo 4 (7.10.5): un lenguaje de pila sin bucles, con if e ifelse.

type psOp uint8

const (
	psNum psOp = iota
	psBloque
	psAbs
	psAdd
	psAtan
	psCeiling
	psCos
	psCvi
	psCvr
	psDiv
	psExp
	psFloor
	psIdiv
	psLn
	psLog
	psMod
	psMul
	psNeg
	psRound
	psSin
	psSqrt
	psSub
	psTruncate
	psAnd
	psBitshift
	psEq
	psFalse
	psGe
	psGt
	psLe
	psLt
	psNe
	psNot
	psOr
	psTrue
	psXor
	psIf
	psIfelse
	psCopy
	psDup
	psExch
	psIndex
	psPop
	psRoll
)

var psNombres = map[string]psOp{
	"abs": psAbs, "add": psAdd, "atan": psAtan, "ceiling": psCeiling, "cos": psCos, "cvi": psCvi,
	"cvr": psCvr, "div": psDiv, "exp": psExp, "floor": psFloor, "idiv": psIdiv, "ln": psLn, "log": psLog,
	"mod": psMod, "mul": psMul, "neg": psNeg, "round": psRound, "sin": psSin, "sqrt": psSqrt, "sub": psSub,
	"truncate": psTruncate, "and": psAnd, "bitshift": psBitshift, "eq": psEq, "false": psFalse, "ge": psGe,
	"gt": psGt, "le": psLe, "lt": psLt, "ne": psNe, "not": psNot, "or": psOr, "true": psTrue, "xor": psXor,
	"if": psIf, "ifelse": psIfelse, "copy": psCopy, "dup": psDup, "exch": psExch, "index": psIndex,
	"pop": psPop, "roll": psRoll,
}

// psItem es un elemento del programa: un número, un operador o un bloque { ... }.
type psItem struct {
	op     psOp
	entero bool
	num    float64
	bloque []psItem
}

// claveNombre empaqueta un nombre de hasta 8 bytes en un entero.
func claveNombre(w []byte) uint64 {
	var k uint64
	for i, c := range w {
		k |= uint64(c) << (8 * i)
	}
	return k
}

// tablaNombres: los operadores por clave empaquetada, con direccionamiento abierto.
var tablaNombres = func() (t [256]struct {
	k  uint64
	op psOp
}) {
	for n, op := range psNombres {
		k := claveNombre([]byte(n))
		h := (k * 0x9E3779B97F4A7C15) >> 56
		for t[h].k != 0 {
			h = (h + 1) & 255
		}
		t[h].k, t[h].op = k, op
	}
	return
}()

// opDeNombre busca un operador por su nombre.
func opDeNombre(w []byte) (psOp, bool) {
	if len(w) == 0 || len(w) > 8 {
		return 0, false
	}
	k := claveNombre(w)
	for h := (k * 0x9E3779B97F4A7C15) >> 56; tablaNombres[h].k != 0; h = (h + 1) & 255 {
		if tablaNombres[h].k == k {
			return tablaNombres[h].op, true
		}
	}
	return 0, false
}

var potencias10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14,
	1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22}

// numeroSimple lee los números de la forma [+-]dígitos[.dígitos] con 15 cifras significativas como
// mucho y 22 decimales como mucho: la mantisa y la potencia de 10 son exactas, así que la división da
// lo mismo que strconv.ParseFloat (redondeo correcto). El resto de formas no las acepta.
func numeroSimple(w []byte) (v float64, entero, ok bool) {
	i := 0
	neg := false
	if i < len(w) && (w[i] == '-' || w[i] == '+') {
		neg = w[i] == '-'
		i++
	}
	var m uint64
	nd, sig, frac := 0, 0, -1
	for ; i < len(w); i++ {
		c := w[i]
		switch {
		case c >= '0' && c <= '9':
			m = m*10 + uint64(c-'0')
			nd++
			if m != 0 {
				sig++
			}
			if frac >= 0 {
				frac++
			}
		case c == '.' && frac < 0:
			frac = 0
		default:
			return 0, false, false
		}
	}
	if nd == 0 || sig > 15 || frac > 22 {
		return 0, false, false
	}
	v = float64(m)
	if frac > 0 {
		v /= potencias10[frac]
	}
	if neg {
		v = -v
	}
	return v, frac < 0, true
}

// trozoPS reparte las listas de los bloques en trozos grandes de memoria.
type trozoPS struct{ libre []psItem }

func (t *trozoPS) guardar(items []psItem) []psItem {
	n := len(items)
	if t.libre == nil || cap(t.libre)-len(t.libre) < n {
		t.libre = make([]psItem, 0, max(4096, n))
	}
	ini := len(t.libre)
	t.libre = append(t.libre, items...)
	return t.libre[ini : ini+n : ini+n]
}

const maxLineasPS = 4096 // líneas distintas que se recuerdan

// analizarPS lee el programa. Devuelve el cuerpo del bloque exterior.
//
// Los programas largos suelen repetir las mismas líneas: si una línea ya salió antes y solo abría y
// cerraba sus propios bloques, se copian sus elementos (los bloques se comparten) en vez de volver a
// leerla.
func analizarPS(b []byte) ([]psItem, bool) {
	// Los elementos se apilan en plano; al cerrar un bloque, sus elementos se copian a un trozo y en
	// la lista queda el bloque.
	plano := make([]psItem, 0, min(len(b)/8, 1<<14)+16)
	var inicios []int
	var trozo trozoPS
	lineas := map[string][]psItem{}
	nLineas, aciertos := 0, 0
	i := 0
	empezado := false
	finLinea := -1 // fin de la línea en curso; -1 al empezar una
	var iniLinea, planoLinea, nivelLinea, nivelMin int
	for i < len(b) {
		if finLinea < 0 {
			// Principio de línea (la clave empieza en el primer carácter que no es blanco).
			i = pdf.SaltarBlancos(b, i)
			if i >= len(b) {
				break
			}
			finLinea = bytes.IndexByte(b[i:], '\n')
			if finLinea < 0 {
				finLinea = len(b)
			} else {
				finLinea += i + 1
			}
			if empezado && lineas != nil {
				nLineas++
				if items, ok := lineas[string(b[i:finLinea])]; ok {
					aciertos++
					plano = append(plano, items...)
					i = finLinea
					finLinea = -1
					continue
				}
				if nLineas == 1024 {
					if aciertos < nLineas/2 {
						lineas = nil // las líneas casi no se repiten: no compensa
					}
					// Con lo leído hasta aquí se estima el tamaño final de la lista.
					if est := int(float64(len(plano))*float64(len(b))/float64(i)*1.1) + 16; est > cap(plano) {
						plano = slices.Grow(plano, est-len(plano))
					}
				}
			}
			iniLinea, planoLinea, nivelLinea, nivelMin = i, len(plano), len(inicios), len(inicios)
			if !empezado {
				nivelMin = -1 // la línea que abre el programa no se guarda
			}
		}
		i = pdf.SaltarBlancos(b, i)
		if i >= finLinea {
			// Fin de línea: se guarda si solo abrió y cerró sus propios bloques.
			if lineas != nil && nivelMin == nivelLinea && len(inicios) == nivelLinea && len(lineas) < maxLineasPS &&
				finLinea-iniLinea <= 256 {
				lineas[string(b[iniLinea:finLinea])] = append([]psItem{}, plano[planoLinea:]...)
			}
			finLinea = -1
			continue
		}
		c := b[i]
		switch {
		case c == '{':
			i++
			if !empezado {
				empezado = true
				continue
			}
			inicios = append(inicios, len(plano))
			continue
		case c == '}':
			i++
			if len(inicios) == 0 {
				return sinVacia(plano), true
			}
			ini := inicios[len(inicios)-1]
			inicios = inicios[:len(inicios)-1]
			nivelMin = min(nivelMin, len(inicios))
			bloque := trozo.guardar(plano[ini:])
			plano = append(plano[:ini], psItem{op: psBloque, bloque: bloque})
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
		w := b[i:j]
		i = j
		if op, ok := opDeNombre(w); ok {
			plano = append(plano, psItem{op: op})
			continue
		}
		if v, ent, ok := numeroSimple(w); ok {
			plano = append(plano, psItem{op: psNum, num: v, entero: ent})
			continue
		}
		v, err := strconv.ParseFloat(string(w), 64)
		if err != nil {
			// Número con formato raro (p. ej. radix): lo intentamos como entero.
			if n, err2 := strconv.ParseInt(string(w), 0, 64); err2 == nil {
				v = float64(n)
			} else {
				return nil, false
			}
		}
		ent := true
		for _, ch := range w {
			if ch == '.' || ch == 'e' || ch == 'E' {
				ent = false
			}
		}
		plano = append(plano, psItem{op: psNum, num: v, entero: ent})
	}
	if len(inicios) > 0 {
		// Bloques sin cerrar: como antes, solo cuenta lo que había antes del primero de ellos.
		plano = plano[:inicios[0]]
	}
	return sinVacia(plano), empezado
}

// sinVacia devuelve nil si la lista está vacía (como hacía la versión con append).
func sinVacia(l []psItem) []psItem {
	if len(l) == 0 {
		return nil
	}
	return l
}

// interpretePS ejecuta el programa con una pila dinámica. Es el camino lento y general: se usa si el
// compilador no puede con el programa. Los booleanos son 0/1 y los enteros se distinguen por una marca.
type valorPS struct {
	v   float64
	ent bool
}

type interpretePS struct {
	prog     []psItem
	dom, rng []float64
	nOut     int
}

func (f *interpretePS) NumSalidas() int { return f.nOut }

func (f *interpretePS) Eval(in, out []float64) {
	pila := make([]valorPS, 0, 100)
	for k := 0; k*2+1 < len(f.dom) && k < len(in); k++ {
		pila = append(pila, valorPS{v: recortar(in[k], f.dom[2*k], f.dom[2*k+1])})
	}
	pila = ejecutarPS(f.prog, pila, 0)
	n := f.nOut
	base := len(pila) - n
	for k := 0; k < n && k < len(out); k++ {
		v := 0.0
		if base+k >= 0 && base+k < len(pila) {
			v = pila[base+k].v
		}
		if 2*k+1 < len(f.rng) {
			v = recortar(v, f.rng[2*k], f.rng[2*k+1])
		}
		out[k] = v
	}
}

func ejecutarPS(prog []psItem, pila []valorPS, prof int) []valorPS {
	if prof > 100 {
		return pila
	}
	pop := func() valorPS {
		if len(pila) == 0 {
			return valorPS{}
		}
		v := pila[len(pila)-1]
		pila = pila[:len(pila)-1]
		return v
	}
	push := func(v float64, ent bool) {
		if len(pila) < 1000 {
			pila = append(pila, valorPS{v, ent})
		}
	}
	for k := 0; k < len(prog); k++ {
		it := &prog[k]
		switch it.op {
		case psNum:
			push(it.num, it.entero)
		case psBloque:
			// Se consume con if/ifelse.
			if k+1 < len(prog) && prog[k+1].op == psIf {
				c := pop()
				if c.v != 0 {
					pila = ejecutarPS(it.bloque, pila, prof+1)
				}
				k++
			} else if k+2 < len(prog) && prog[k+1].op == psBloque && prog[k+2].op == psIfelse {
				c := pop()
				if c.v != 0 {
					pila = ejecutarPS(it.bloque, pila, prof+1)
				} else {
					pila = ejecutarPS(prog[k+1].bloque, pila, prof+1)
				}
				k += 2
			}
		case psDup:
			if len(pila) > 0 {
				push(pila[len(pila)-1].v, pila[len(pila)-1].ent)
			}
		case psPop:
			pop()
		case psExch:
			if n := len(pila); n >= 2 {
				pila[n-1], pila[n-2] = pila[n-2], pila[n-1]
			}
		case psCopy:
			n := int(pop().v)
			if n > 0 && n <= len(pila) && len(pila)+n <= 1000 {
				pila = append(pila, pila[len(pila)-n:]...)
			}
		case psIndex:
			n := int(pop().v)
			if n >= 0 && n < len(pila) {
				v := pila[len(pila)-1-n]
				push(v.v, v.ent)
			}
		case psRoll:
			j := int(pop().v)
			n := int(pop().v)
			if n > 0 && n <= len(pila) {
				s := pila[len(pila)-n:]
				j = ((j % n) + n) % n
				tmp := append([]valorPS{}, s...)
				for t := 0; t < n; t++ {
					s[(t+j)%n] = tmp[t]
				}
			}
		case psTrue:
			push(1, false)
		case psFalse:
			push(0, false)
		default:
			ar := psAridad(it.op)
			var a, b valorPS
			if ar == 2 {
				b = pop()
				a = pop()
			} else {
				a = pop()
			}
			v, ent := psAplicar(it.op, a.v, b.v, a.ent, b.ent)
			push(v, ent)
		}
	}
	return pila
}

func psAridad(op psOp) int {
	switch op {
	case psAdd, psAtan, psDiv, psIdiv, psMod, psMul, psSub, psAnd, psBitshift, psEq, psGe, psGt, psLe,
		psLt, psNe, psOr, psXor, psExp:
		return 2
	}
	return 1
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// psAplicar evalúa un operador aritmético o lógico. ent dice si el resultado es entero (afecta a div, mod...).
func psAplicar(op psOp, a, b float64, ea, eb bool) (float64, bool) {
	switch op {
	case psAbs:
		return math.Abs(a), ea
	case psAdd:
		return a + b, ea && eb
	case psSub:
		return a - b, ea && eb
	case psMul:
		return a * b, ea && eb
	case psDiv:
		if b == 0 {
			return 0, false
		}
		return a / b, false
	case psIdiv:
		if int64(b) == 0 {
			return 0, true
		}
		return float64(int64(a) / int64(b)), true
	case psMod:
		if int64(b) == 0 {
			return 0, true
		}
		return float64(int64(a) % int64(b)), true
	case psNeg:
		return -a, ea
	case psAtan:
		r := math.Atan2(a, b) * 180 / math.Pi
		if r < 0 {
			r += 360
		}
		return r, false
	case psCeiling:
		return math.Ceil(a), ea
	case psFloor:
		return math.Floor(a), ea
	case psRound:
		return math.Floor(a + 0.5), ea
	case psTruncate:
		return math.Trunc(a), ea
	case psCos:
		return cosGrados(a), false
	case psSin:
		return sinGrados(a), false
	case psSqrt:
		if a < 0 {
			return 0, false
		}
		return math.Sqrt(a), false
	case psExp:
		return math.Pow(a, b), false
	case psLn:
		if a <= 0 {
			return 0, false
		}
		return math.Log(a), false
	case psLog:
		if a <= 0 {
			return 0, false
		}
		return math.Log10(a), false
	case psCvi:
		return math.Trunc(a), true
	case psCvr:
		return a, false
	case psEq:
		return b2f(a == b), false
	case psNe:
		return b2f(a != b), false
	case psGt:
		return b2f(a > b), false
	case psGe:
		return b2f(a >= b), false
	case psLt:
		return b2f(a < b), false
	case psLe:
		return b2f(a <= b), false
	case psNot:
		if ea {
			return float64(^int64(a)), true
		}
		return b2f(a == 0), false
	case psAnd:
		if ea && eb {
			return float64(int64(a) & int64(b)), true
		}
		return b2f(a != 0 && b != 0), false
	case psOr:
		if ea && eb {
			return float64(int64(a) | int64(b)), true
		}
		return b2f(a != 0 || b != 0), false
	case psXor:
		if ea && eb {
			return float64(int64(a) ^ int64(b)), true
		}
		return b2f((a != 0) != (b != 0)), false
	case psBitshift:
		// Los enteros son de 32 bits, y a la derecha entran ceros.
		if s, x := int64(b), uint32(int64(a)); s >= 0 {
			return float64(int32(x << uint(s))), true
		} else {
			return float64(int32(x >> uint(-s))), true
		}
	}
	return 0, false
}

// Seno y coseno en grados, con la reducción hecha en grados para que los ángulos exactos (90, 180...)
// den valores exactos, como en los intérpretes PostScript.
func sinGrados(a float64) float64 {
	r := math.Mod(a, 360)
	if r < 0 {
		r += 360
	}
	switch r {
	case 0, 180:
		return 0
	case 90:
		return 1
	case 270:
		return -1
	}
	return math.Sin(r * math.Pi / 180)
}

func cosGrados(a float64) float64 {
	r := math.Mod(a, 360)
	if r < 0 {
		r += 360
	}
	switch r {
	case 90, 270:
		return 0
	case 0:
		return 1
	case 180:
		return -1
	}
	return math.Cos(r * math.Pi / 180)
}

// CompilarPS prepara una función de tipo 4. Intenta compilarla; si no puede, usa el intérprete.
func CompilarPS(b []byte, dom, rng []float64) Funcion {
	prog, ok := analizarPS(b)
	if !ok {
		return nil
	}
	n := len(rng) / 2
	if f := compilarPS(prog, dom, rng); f != nil {
		return f
	}
	return &interpretePS{prog: prog, dom: dom, rng: rng, nOut: n}
}
