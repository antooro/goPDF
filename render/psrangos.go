package render

import (
	"math"
	"math/bits"
)

// Análisis de rangos de las funciones PostScript de tipo 4.
//
// Para cada casilla del estado al empezar cada tramo se calcula un intervalo que contiene todos sus
// valores posibles y si son siempre enteros. Se parte del dominio de la función (las entradas se recortan
// a él) y se propaga por las plantillas; en los tramos que se repiten se busca un punto fijo (la unión
// del estado de entrada con el de salida hasta que no crece). El compilador a código nativo lo usa para
// quitar casos que no pueden darse (por ejemplo, el resto de un dividendo que nunca es negativo).

// rango: intervalo [lo, hi] de una casilla. ok = false es "cualquier valor" (incluidos NaN e infinitos).
type rango struct {
	ok     bool
	lo, hi float64
	ent    bool // siempre un entero (o un booleano 0/1)
}

var rangoTodo = rango{}

func rangoDe(lo, hi float64, ent bool) rango {
	if math.IsNaN(lo) || math.IsNaN(hi) || math.IsInf(lo, 0) || math.IsInf(hi, 0) || lo > hi {
		return rangoTodo
	}
	return rango{ok: true, lo: lo, hi: hi, ent: ent}
}

func unirRangos(a, b rango) rango {
	if !a.ok || !b.ok {
		return rangoTodo
	}
	return rango{ok: true, lo: math.Min(a.lo, b.lo), hi: math.Max(a.hi, b.hi), ent: a.ent && b.ent}
}

// rangoInstr: rango del resultado de una instrucción de plantilla.
func rangoInstr(op psOp, a, b, c rango) rango {
	bool01 := rango{ok: true, lo: 0, hi: 1, ent: true}
	switch op {
	case opDifundir, psCvr:
		return a
	case psAdd:
		if a.ok && b.ok {
			return rangoDe(a.lo+b.lo, a.hi+b.hi, a.ent && b.ent)
		}
	case psSub:
		if a.ok && b.ok {
			return rangoDe(a.lo-b.hi, a.hi-b.lo, a.ent && b.ent)
		}
	case psMul:
		if a.ok && b.ok {
			p := [4]float64{a.lo * b.lo, a.lo * b.hi, a.hi * b.lo, a.hi * b.hi}
			lo, hi := p[0], p[0]
			for _, v := range p[1:] {
				lo, hi = math.Min(lo, v), math.Max(hi, v)
			}
			return rangoDe(lo, hi, a.ent && b.ent)
		}
	case psNeg:
		if a.ok {
			return rangoDe(-a.hi, -a.lo, a.ent)
		}
	case psAbs:
		if a.ok {
			if a.lo >= 0 {
				return a
			}
			if a.hi <= 0 {
				return rangoDe(-a.hi, -a.lo, a.ent)
			}
			return rangoDe(0, math.Max(-a.lo, a.hi), a.ent)
		}
	case psCvi, psTruncate:
		if a.ok {
			return rangoDe(math.Trunc(a.lo), math.Trunc(a.hi), true)
		}
	case psFloor:
		if a.ok {
			return rangoDe(math.Floor(a.lo), math.Floor(a.hi), true)
		}
	case psCeiling:
		if a.ok {
			return rangoDe(math.Ceil(a.lo), math.Ceil(a.hi), true)
		}
	case psRound:
		if a.ok {
			return rangoDe(math.Floor(a.lo+0.5), math.Floor(a.hi+0.5), true)
		}
	case psMod:
		// El intérprete hace int64(a) % int64(b): el signo es el del dividendo y |resto| < |divisor|.
		if a.ok && b.ok && math.Abs(a.lo) < 1<<62 && math.Abs(a.hi) < 1<<62 && math.Abs(b.lo) < 1<<62 && math.Abs(b.hi) < 1<<62 {
			alo, ahi := math.Trunc(a.lo), math.Trunc(a.hi)
			m := math.Max(math.Abs(math.Trunc(b.lo)), math.Abs(math.Trunc(b.hi))) - 1
			m = math.Max(m, 0)
			lo, hi := math.Max(alo, -m), math.Min(ahi, m)
			if alo >= 0 {
				lo = 0
			}
			if ahi <= 0 {
				hi = 0
			}
			return rangoDe(math.Min(lo, 0), math.Max(hi, 0), true)
		}
		return rango{}
	case psSin, psCos:
		return rango{ok: true, lo: -1, hi: 1}
	case psSqrt:
		if a.ok {
			return rangoDe(0, math.Sqrt(math.Max(a.hi, 0)), false)
		}
	case psLt, psLe, psEq, psNe, psGt, psGe:
		return bool01
	case psNot, psAnd, psOr, psXor:
		if a.ok && a.ent && a.lo >= 0 && a.hi <= 1 && (op == psNot || b.ok && b.ent && b.lo >= 0 && b.hi <= 1) {
			if op == psNot {
				// En un entero, not es el complemento a dos; solo es 0/1 en los booleanos.
				return rango{}
			}
			return bool01
		}
	case opSel:
		return unirRangos(b, c)
	}
	return rangoTodo
}

// rangoOperacion: como rangoInstr, con el tipo de los operandos de las operaciones lógicas (entero o booleano).
func rangoOperacion(op psOp, tp uint8, a, b, c rango) rango {
	switch op {
	case psNot, psAnd, psOr, psXor:
		if tp != tpBool {
			return rangoLogico(op, a, b)
		}
	}
	return rangoInstr(op, a, b, c)
}

// rangoLogico: and, or y xor de enteros que no son negativos.
func rangoLogico(op psOp, a, b rango) rango {
	natural := func(r rango) bool { return r.ok && r.ent && r.lo >= 0 && r.hi < 1<<52 }
	if op == psNot || !natural(a) || !natural(b) {
		return rangoTodo
	}
	if op == psAnd {
		return rangoDe(0, math.Min(a.hi, b.hi), true)
	}
	// Ningún bit por encima del más alto de los dos.
	return rangoDe(0, float64(uint64(1)<<bits.Len64(uint64(math.Max(a.hi, b.hi)))-1), true)
}

// rangosPlantilla propaga los rangos de las entradas por una plantilla. prm(q) da el rango del parámetro q.
// perez, si no es nil, marca los restos perezosos (ver planPerezoso): su resultado queda en [0, 2k).
func rangosPlantilla(p *plantillaPS, ent []rango, prm func(q int) rango, perez []bool, k float64) []rango {
	R := make([]rango, p.nReg)
	copy(R, ent)
	op := func(o int32) rango {
		if o >= 0 {
			return R[o]
		}
		return prm(int(-o - 1))
	}
	for i, in := range p.instr {
		if perez != nil && perez[i] {
			R[in.d] = rangoDe(0, 2*k-1, true)
			continue
		}
		var b, c rango
		a := op(in.a)
		switch in.op {
		case psAdd, psSub, psMul, psMod, psAnd, psOr, psXor:
			b = op(in.b)
		case opSel:
			b, c = op(in.b), op(in.c)
		}
		R[in.d] = rangoOperacion(in.op, in.tp, a, b, c)
	}
	out := make([]rango, len(p.salidas))
	for i, s := range p.salidas {
		out[i] = R[s]
	}
	return out
}

// rangoParametro: rango del parámetro q de la plantilla j del tramo en todas sus repeticiones.
func (t *tramoPS) rangoParametro(j, q int) rango {
	np := len(t.periodo)
	n := t.reps
	if t.constante {
		n = 1
	}
	r := rango{}
	for k := 0; k < n; k++ {
		v := t.params[k*np+j][q]
		e := v == math.Trunc(v)
		if k == 0 {
			r = rangoDe(v, v, e)
			if !r.ok {
				return rangoTodo
			}
			continue
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return rangoTodo
		}
		r.lo, r.hi, r.ent = math.Min(r.lo, v), math.Max(r.hi, v), r.ent && e
	}
	return r
}

// rangosTramo devuelve los rangos del estado al empezar cada repetición del periodo (un punto fijo si
// el tramo se repite) y los del estado al acabar el tramo. Con pp, los de la representación con restos
// perezosos (antes de la corrección final).
func (t *tramoPS) rangosTramo(ent []rango, pp *planPerezoso) (dentro, fuera []rango) {
	cache := make([]map[int]rango, len(t.periodo))
	aplicar := func(S []rango) []rango {
		for j, p := range t.periodo {
			if len(S) != p.nIn {
				S = make([]rango, p.nIn)
			}
			if cache[j] == nil {
				cache[j] = map[int]rango{}
			}
			c := cache[j]
			var perez []bool
			var k float64
			if pp != nil {
				perez, k = pp.perez[j], pp.k
			}
			S = rangosPlantilla(p, S, func(q int) rango {
				r, ok := c[q]
				if !ok {
					r = t.rangoParametro(j, q)
					c[q] = r
				}
				return r
			}, perez, k)
		}
		return S
	}
	if t.reps <= 1 {
		return ent, aplicar(ent)
	}
	S := append([]rango(nil), ent...)
	for it := 0; it < 12; it++ {
		N := aplicar(S)
		if len(N) != len(S) {
			return make([]rango, len(S)), make([]rango, len(N))
		}
		cambio := false
		for k := range S {
			u := unirRangos(S[k], N[k])
			if u != S[k] {
				cambio = true
				// A partir de unas vueltas, lo que sigue creciendo ya no se acota.
				if it >= 8 {
					u = rangoTodo
				}
				S[k] = u
			}
		}
		if !cambio {
			// Al salir ya se han dado todas las vueltas: lo de la entrada que no sobrevive a unas pocas no cuenta.
			F := S
			for range min(t.reps, 4) {
				F = aplicar(F)
			}
			return S, F
		}
	}
	return make([]rango, len(S)), make([]rango, len(S))
}
