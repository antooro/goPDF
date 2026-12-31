//go:build arm64 && (darwin || linux)

package render

// Compilación a código nativo (ARM64) de los tramos de las funciones PostScript de tipo 4.
//
// Cada tramo (un periodo de plantillas repetido reps veces) se convierte en una función máquina que
// recorre los carriles de dos en dos (NEON, dos float64 por registro) y de U en U grupos, y que hace
// todas las repeticiones de cada grupo con el estado en registros. Lee y escribe los mismos búferes
// que el intérprete (l.S), así que los tramos compilados y los interpretados se mezclan sin más.
//
// Los resultados son idénticos bit a bit a los del intérprete: cada operación usa la misma instrucción
// que el código de Go (incluidas las multiplicaciones-suma que el compilador de Go fusiona en el seno y
// en el resto), y la detección de ciclos sigue exactamente a tramoCiclos. Lo que no se sabe reproducir
// (atan, exp, ln, log, senos de argumentos enormes) se queda en el intérprete: el tramo entero si es
// una operación no soportada, o la llamada entera si un carril necesita la reducción larga del seno.
//
// GOPDF_SINJIT=1 desactiva la compilación.

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

//go:noescape
func llamar(codigo uintptr, arg unsafe.Pointer) uint64

func vaciarCache(ini, fin uintptr)

// GOPDF_SINJIT=1 desactiva el código nativo: todo se interpreta.
var jitDesactivado = os.Getenv("GOPDF_SINJIT") != ""

// GOPDF_JITU fuerza el número de vectores por grupo y GOPDF_JITMEM ("1" o "seq") el estado en memoria
// (para medir y para probar todas las variantes); sin ellas se elige solo.
var jitU, _ = strconv.Atoi(os.Getenv("GOPDF_JITU"))

// GOPDF_SINF32=1 desactiva los tramos en float32 (para medir y comparar).
var jitSinF32 = os.Getenv("GOPDF_SINF32") != ""

// GOPDF_SINROTAR=1 vuelve a copiar el estado a su casa en cada repetición (ver bucleRotado).
var jitSinRotar = os.Getenv("GOPDF_SINROTAR") != ""

// GOPDF_SINI32=1 desactiva los tramos en enteros de 32 bits (para medir y comparar).
var jitSinI32 = os.Getenv("GOPDF_SINI32") != ""

// GOPDF_SINREASOCIAR=1 desactiva la reasociación de sumas en float32.
var jitSinReasociar = os.Getenv("GOPDF_SINREASOCIAR") != ""

// jitSinPerezoso: sin restos perezosos (para comparar).
var jitSinPerezoso = os.Getenv("GOPDF_SINPEREZOSO") != ""

type tramoJIT struct {
	codigo     uintptr
	mem        []byte
	U          int
	nEnt, nSal int
	reps       int
	params     []float64 // ranuras de cada repetición, cada una duplicada (dos carriles)
	scratch    int       // float64 de memoria de trabajo por llamada
	porLlamada int       // carriles por llamada (para no retener mucho al recolector)
	carriles   int       // múltiplo al que se redondea el número de carriles
	corregir   []int     // casillas de salida con restos perezosos: v >= kPer se corrige a v - kPer
	kPer       float64
}

// contextoJIT es lo que recibe el código generado en R0 (ver el prólogo en generar).
type contextoJIT struct {
	ent, sal unsafe.Pointer
	ini, fin uint64
	params   unsafe.Pointer
	reps     uint64
	scratch  unsafe.Pointer
}

// prepararJIT compila los tramos que se puedan.
func prepararJIT(f *funcionPS) {
	if jitDesactivado {
		return
	}
	rg := make([]rango, f.nIn)
	for k := range rg {
		rg[k] = rangoDe(f.dom[2*k], f.dom[2*k+1], false)
	}
	for i := 0; i < len(f.tramos); i++ {
		t := &f.tramos[i]
		if len(rg) != t.periodo[0].nIn {
			rg = make([]rango, t.periodo[0].nIn)
		}
		dentro, fuera := t.rangosTramo(rg, nil)
		if !jitSinPerezoso && t.planPerezoso(rg, fuera) == nil {
			// Si el periodo girado acaba en un punto donde el estado se puede corregir, se parte el
			// tramo en tres: el principio del periodo, el bucle girado y el final.
			if partes := t.girarPerezoso(rg); partes != nil {
				f.tramos = append(f.tramos[:i], append(partes, f.tramos[i+1:]...)...)
				t = &f.tramos[i]
				dentro, fuera = t.rangosTramo(rg, nil)
			}
		}
		t.jit = nil
		if !jitSinPerezoso {
			if pp := t.planPerezoso(rg, fuera); pp != nil {
				dP, _ := t.rangosTramo(rg, pp)
				t.jit = compilarTramoJIT(t, dP, pp)
			}
		}
		if t.jit == nil {
			t.jit = compilarTramoJIT(t, dentro, nil)
		}
		// Al salir, el estado ya está corregido: los rangos exactos.
		rg = fuera
	}
}

// ---------------------------------------------------------------- traducción de plantillas

type ranuraJ struct {
	j, q int
	inv  bool // 1/valor en vez del valor
	mas  bool // máscara: todo unos si no es 0
}

type traductor struct {
	cj      *constructorJIT
	t       *tramoPS
	pp      *planPerezoso
	np      int
	ranuras []ranuraJ
	idx     map[ranuraJ]int
	fallo   bool
}

// instancia devuelve los parámetros de la plantilla j en la repetición r.
func (tr *traductor) instancia(r, j int) []float64 {
	if tr.t.constante {
		return tr.t.params[j]
	}
	return tr.t.params[r*tr.np+j]
}

// fijo dice si el parámetro q de la plantilla j vale lo mismo en todas las repeticiones.
func (tr *traductor) fijo(j, q int) (float64, bool) {
	v := tr.instancia(0, j)[q]
	if tr.t.constante {
		return v, true
	}
	for r := 1; r < tr.t.reps; r++ {
		if math.Float64bits(tr.instancia(r, j)[q]) != math.Float64bits(v) {
			return 0, false
		}
	}
	return v, true
}

func (tr *traductor) ranura(s ranuraJ) int32 {
	k, ok := tr.idx[s]
	if !ok {
		k = len(tr.ranuras)
		tr.ranuras = append(tr.ranuras, s)
		tr.idx[s] = k
	}
	return tr.cj.param(k)
}

// valorJ es un valor de la plantilla: forma real (0/1 para los booleanos) y, si viene de una
// comparación, la máscara (invertida si inv).
type valorJ struct {
	f, m int32
	inv  bool
	rg   rango // valores posibles (ver psrangos.go)
}

func (tr *traductor) real(v *valorJ) int32 {
	if v.f < 0 {
		uno := tr.cj.kf(1)
		if v.inv {
			v.f = tr.cj.op2(vBIC, uno, v.m)
		} else {
			v.f = tr.cj.op2(vAND, v.m, uno)
		}
	}
	return v.f
}

// noCero: máscara de "distinto de 0" (o su inversa si inv).
func (tr *traductor) noCero(v *valorJ) (int32, bool) {
	if v.m >= 0 {
		return v.m, v.inv
	}
	return tr.cj.op1(vFCMEQ0, tr.real(v)), true
}

func (tr *traductor) noCeroNormal(v *valorJ) int32 {
	m, inv := tr.noCero(v)
	if inv {
		return tr.cj.op1(vNOT, m)
	}
	return m
}

func (tr *traductor) plantilla(p *plantillaPS, ent []valorJ, j int) []valorJ {
	cj := tr.cj
	R := make([]valorJ, p.nReg)
	copy(R, ent)
	var prm valorJ
	opnd := func(o int32) *valorJ {
		if o >= 0 {
			return &R[o]
		}
		q := int(-o - 1)
		if k, ok := tr.fijo(j, q); ok {
			prm = valorJ{f: cj.kf(k), m: -1, rg: rangoDe(k, k, k == math.Trunc(k))}
		} else {
			prm = valorJ{f: tr.ranura(ranuraJ{j: j, q: q}), m: -1, rg: tr.t.rangoParametro(j, q)}
		}
		cj.rgv[prm.f] = prm.rg
		if cj.i32 && !cabeI32(prm.rg) {
			tr.fallo = true
		}
		return &prm
	}
	f := func(o int32) int32 { return tr.real(opnd(o)) }
	conocido := func(o int32) (float64, bool) {
		if o >= 0 {
			return 0, false
		}
		return tr.fijo(j, int(-o-1))
	}
	// todosNoCero: el parámetro o no vale 0 en ninguna repetición.
	todosNoCero := func(o int32) bool {
		q := int(-o - 1)
		for r := 0; r < tr.t.reps; r++ {
			if tr.instancia(r, j)[q] == 0 {
				return false
			}
			if tr.t.constante {
				break
			}
		}
		return true
	}
	ent64 := func(o int32) int32 { return cj.op1(vFCVTZS, f(o)) }
	for idx, in := range p.instr {
		r := valorJ{f: -1, m: -1}
		perezoso := tr.pp != nil && tr.pp.perez[j][idx]
		// Rango del resultado, con los rangos de los operandos (antes de que opnd reutilice prm).
		var rb, rc rango
		var ra rango
		elegir := false // selección con la condición en un parámetro que cambia de una repetición a otra
		if in.op == opSel && in.a < 0 {
			_, fija := conocido(in.a)
			elegir = !fija
		}
		if !elegir {
			ra = opnd(in.a).rg
		}
		switch in.op {
		case psAdd, psSub, psMul, psMod, psAnd, psOr, psXor:
			rb = opnd(in.b).rg
		case opSel:
			rb, rc = opnd(in.b).rg, opnd(in.c).rg
		}
		rgRes := rangoOperacion(in.op, in.tp, ra, rb, rc)
		if perezoso {
			rgRes = rangoDe(0, 2*tr.pp.k-1, true)
		}
		if cj.i32 {
			if !cabeI32(rgRes) || tr.fallo {
				tr.fallo = true
				return nil
			}
			switch in.op {
			case psCvi, psTruncate, psFloor, psCeiling, psRound, psCvr:
				// Con enteros, redondear no cambia nada.
				r = *opnd(in.a)
				r.rg = rgRes
				R[in.d] = r
				continue
			}
		} else if cj.f32 && (!cabeF32(rgRes) || in.op == psRound) {
			tr.fallo = true
			return nil
		}
		switch in.op {
		case opDifundir:
			r.f = cj.copia(f(in.a))
		case psAdd:
			r.f = cj.op2(vFADD, f(in.a), f(in.b))
		case psSub:
			r.f = cj.op2(vFSUB, f(in.a), f(in.b))
		case psMul:
			r.f = cj.op2(vFMUL, f(in.a), f(in.b))
		case psDiv:
			a, b := f(in.a), f(in.b)
			q := cj.op2(vFDIV, a, b)
			if k, ok := conocido(in.b); !ok || k == 0 {
				q = cj.op2(vBIC, q, cj.op1(vFCMEQ0, b)) // x/0 = 0
			}
			r.f = q
		case psMod:
			if perezoso {
				k, ok := conocido(in.b)
				if a := R[in.a].rg; !cj.i32 || !ok || k != tr.pp.k || !a.ok || !a.ent || a.lo < 0 || a.hi >= 1<<31 {
					tr.fallo = true
					return nil
				}
				if R[in.a].rg.hi < k {
					r.f = f(in.a)
				} else {
					r.f = cj.restoPerezosoI32(f(in.a), k)
				}
			} else if k, ok := conocido(in.b); ok && in.a >= 0 && R[in.a].rg.ok && R[in.a].rg.ent && R[in.a].rg.lo >= 0 &&
				R[in.a].rg.hi < 1<<52 && k >= 1 && k == math.Trunc(k) && k < 1<<52 &&
				(cj.i32 && R[in.a].rg.hi < 1<<31 && k < 1<<31 ||
					!cj.i32 && (!cj.f32 || R[in.a].rg.hi < 1<<24 && R[in.a].rg.hi/k < 1<<22 && k < 1<<24)) {
				// Dividendo entero y nunca negativo, divisor entero positivo y fijo.
				x := R[in.a].f
				if R[in.a].rg.hi < k {
					r.f = x
				} else if n := uint64(k); cj.i32 && n&(n-1) == 0 {
					r.f = cj.op2(vAND, x, cj.kf(k-1))
				} else {
					r.f = cj.restoNatural(x, k, R[in.a].rg.hi)
				}
			} else if cj.f32 {
				tr.fallo = true
				return nil
			} else if in.a >= 0 && in.b < 0 && todosNoCero(in.b) {
				x := f(in.a)
				if k, ok := conocido(in.b); ok {
					r.f = cj.restoRapido(x, cj.kf(k), cj.kf(1/k), cj.kf(math.Abs(k)), cj.kf(-math.Abs(k)))
				} else {
					q := int(-in.b - 1)
					k := tr.ranura(ranuraJ{j: j, q: q})
					inv := tr.ranura(ranuraJ{j: j, q: q, inv: true})
					m := cj.op1(vFABS, k)
					r.f = cj.restoRapido(x, k, inv, m, cj.op1(vFNEG, m))
				}
			} else {
				r.f = cj.op1(vSCVTF, cj.emitir(mModE, 0, ent64(in.a), ent64(in.b), -1))
			}
		case psIdiv:
			r.f = cj.op1(vSCVTF, cj.emitir(mDivE, 0, ent64(in.a), ent64(in.b), -1))
		case psLt:
			r.m = cj.op2(vFCMGT, f(in.b), f(in.a))
		case psLe:
			r.m = cj.op2(vFCMGE, f(in.b), f(in.a))
		case psEq:
			r.m = cj.op2(vFCMEQ, f(in.a), f(in.b))
		case psNe:
			r.m = cj.op2(vFCMEQ, f(in.a), f(in.b))
			r.inv = true
		case opSel:
			var m int32
			var inv bool
			if elegir {
				m = tr.ranura(ranuraJ{j: j, q: int(-in.a - 1), mas: true})
			} else {
				m, inv = tr.noCero(opnd(in.a))
			}
			a, b := f(in.b), f(in.c)
			if inv {
				a, b = b, a
			}
			r.f = cj.sel(m, a, b)
		case psSin:
			r.f = cj.senoGradosJ(f(in.a))
		case psCos:
			r.f = cj.senoGradosJ(cj.op2(vFADD, f(in.a), cj.kf(90)))
		case psSqrt:
			a := f(in.a)
			r.f = cj.op2(vAND, cj.op1(vFSQRT, a), cj.op1(vFCMGE0, a))
		case psNeg:
			r.f = cj.op1(vFNEG, f(in.a))
		case psAbs:
			r.f = cj.op1(vFABS, f(in.a))
		case psCvi, psTruncate:
			r.f = cj.op1(vFRINTZ, f(in.a))
		case psFloor:
			r.f = cj.op1(vFRINTM, f(in.a))
		case psCeiling:
			r.f = cj.op1(vFRINTP, f(in.a))
		case psRound:
			r.f = cj.op1(vFRINTM, cj.op2(vFADD, f(in.a), cj.kf(0.5)))
		case psCvr:
			r = *opnd(in.a)
		case psNot:
			if in.tp == tpBool {
				m, inv := tr.noCero(opnd(in.a))
				r.m, r.inv = m, !inv
			} else {
				r.f = cj.op1(vSCVTF, cj.op1(vNOT, ent64(in.a)))
			}
		case psAnd, psOr, psXor:
			enc := map[psOp]uint32{psAnd: vAND, psOr: vORR, psXor: vEOR}[in.op]
			if in.tp == tpBool {
				r.m = cj.op2(enc, tr.noCeroNormal(opnd(in.a)), tr.noCeroNormal(opnd(in.b)))
			} else if cj.i32 {
				r.f = cj.op2(enc, f(in.a), f(in.b))
			} else {
				r.f = cj.op1(vSCVTF, cj.op2(enc, ent64(in.a), ent64(in.b)))
			}
		case psBitshift:
			s := ent64(in.b)
			k64, km64 := cj.konst(64), cj.konst(uint64(0xFFFFFFFFFFFFFFC0))
			s = cj.sel(cj.op2(vCMGT, s, k64), k64, s)
			s = cj.sel(cj.op2(vCMGT, km64, s), km64, s)
			// 32 bits, sin signo al desplazarlos; el resultado, con él.
			x := cj.op2(vSSHL, cj.op2(vAND, ent64(in.a), cj.konst(math.MaxUint32)), s)
			x = cj.op2(vSSHL, cj.op2(vSSHL, x, cj.konst(32)), cj.konst(uint64(0xFFFFFFFFFFFFFFE0)))
			r.f = cj.op1(vSCVTF, x)
		default:
			tr.fallo = true
			return nil
		}
		r.rg = rgRes
		if r.f >= 0 && r.m < 0 && (in.op == psAdd || in.op == psMul) {
			cj.rgv[r.f] = rgRes
		}
		R[in.d] = r
	}
	out := make([]valorJ, len(p.salidas))
	for i, s := range p.salidas {
		out[i] = R[s]
	}
	return out
}

// cabeF32: el rango es de enteros exactos en float32 (|v| < 2^24).
func cabeF32(r rango) bool {
	return r.ok && r.ent && r.lo > -(1<<24) && r.hi < 1<<24
}

// ---------------------------------------------------------------- compilación de un tramo

func compilarTramoJIT(t *tramoPS, rg []rango, pp *planPerezoso) *tramoJIT {
	D := t.periodo[0].nIn
	ult := t.periodo[len(t.periodo)-1]
	Dsal := len(ult.salidas)
	if D == 0 || D > 48 || Dsal == 0 || Dsal > 48 || (t.reps > 1 && Dsal != D) {
		return nil
	}
	modo := modoBucle
	if t.reps == 1 {
		modo = modoUno
	} else if t.constante && len(t.vigilar) > 0 {
		modo = modoCiclos
	}
	// En float32 si todo cabe (ver constructorJIT.f32); si algo no, se traduce otra vez en float64.
	f32 := modo == modoBucle && len(rg) == D && !jitSinF32
	for _, r := range rg {
		f32 = f32 && cabeF32(r)
	}
	i32 := f32 && !jitSinI32
	// Los restos perezosos solo existen en enteros de 32 bits y en el bucle sin ciclos.
	if pp != nil && (!i32 || modo != modoBucle) {
		return nil
	}
	var tr *traductor
	var cj *constructorJIT
	var cur []valorJ
	var entradas []int32
	for intento := 0; ; intento++ {
		tr = &traductor{t: t, pp: pp, np: len(t.periodo), idx: map[ranuraJ]int{}}
		cj = &constructorJIT{consts: map[uint64]int32{}, params: map[int]int32{}, f32: f32, i32: i32, rgv: map[int32]rango{}}
		tr.cj = cj
		cur = make([]valorJ, D)
		entradas = make([]int32, D)
		for k := range cur {
			entradas[k] = cj.nuevo(vEntrada, uint64(k))
			cur[k] = valorJ{f: entradas[k], m: -1}
			if k < len(rg) {
				cur[k].rg = rg[k]
				cj.rgv[entradas[k]] = rg[k]
			}
		}
		for j, p := range t.periodo {
			if p.nIn != len(cur) {
				return nil
			}
			cur = tr.plantilla(p, cur, j)
			if tr.fallo {
				break
			}
		}
		if i32 && !tr.fallo {
			tr.fallo = cj.falloI32
			for _, op := range cj.ops {
				if _, ok := opI32(op.enc); !ok && op.k != mSel || op.k == mDivE || op.k == mModE || op.k == mRescate {
					tr.fallo = true
				}
			}
			for _, v := range cj.vals {
				if v.t == vConst {
					x := math.Float64frombits(v.k)
					if x != math.Trunc(x) || math.Abs(x) >= 1<<31 {
						tr.fallo = true
					}
				}
			}
		} else if f32 && !tr.fallo {
			for _, op := range cj.ops {
				if _, ok := opF32(op.enc); !ok && op.k != mSel || op.k == mDivE || op.k == mModE || op.k == mRescate {
					tr.fallo = true
				}
			}
		}
		if !tr.fallo {
			break
		}
		if pp != nil {
			return nil
		}
		if i32 {
			i32 = false
			continue
		}
		if !f32 {
			return nil
		}
		f32 = false
	}
	salidas := make([]int32, len(cur))
	for k := range cur {
		v := tr.real(&cur[k])
		// Constantes y entradas que cambian de casilla se copian: así cada salida es un valor calculado
		// en el cuerpo o la misma entrada en la misma casilla.
		if cj.vals[v].t >= vConst || cj.vals[v].t == vEntrada && (k >= D || v != entradas[k]) {
			v = cj.copia(v)
		}
		salidas[k] = v
	}
	if f32 && !jitSinReasociar {
		cj.reasociarF32(salidas)
	}
	if len(cj.ops) > 20000 {
		return nil
	}
	// Parámetros por repetición.
	nr := len(tr.ranuras)
	reps := 1
	if nr > 0 {
		reps = t.reps
		if t.constante {
			reps = 1
		}
	}
	if nr*reps*2 > 1<<23 || nr > 4000 {
		return nil
	}
	params := make([]float64, 2*nr*reps)
	for r := 0; r < reps; r++ {
		for s, rj := range tr.ranuras {
			v := tr.instancia(r, rj.j)[rj.q]
			if rj.mas {
				v = mascaraPS(v)
				params[2*(r*nr+s)] = v
				params[2*(r*nr+s)+1] = v
				continue
			}
			if rj.inv {
				v = 1 / v
			}
			if i32 {
				b := math.Float64frombits(bitsI32(math.Float64bits(v)))
				params[2*(r*nr+s)] = b
				params[2*(r*nr+s)+1] = b
				continue
			}
			if f32 {
				// Cuatro float32 en los mismos 16 bytes.
				b := math.Float64frombits(bitsF32(math.Float64bits(v)))
				params[2*(r*nr+s)] = b
				params[2*(r*nr+s)+1] = b
				continue
			}
			params[2*(r*nr+s)] = v
			params[2*(r*nr+s)+1] = v
		}
	}
	paso := 0
	if reps > 1 {
		paso = 16 * nr
	}
	// Último uso de cada valor.
	ultimo := make([]int32, len(cj.vals))
	for i := range ultimo {
		ultimo[i] = -1
	}
	for m, op := range cj.ops {
		for _, s := range [3]int32{op.a, op.b, op.c} {
			if s >= 0 {
				ultimo[s] = int32(m)
			}
		}
	}
	for _, v := range salidas {
		ultimo[v] = int32(len(cj.ops))
	}
	// Constantes por número de usos (las más usadas se quedan en registros si caben).
	usos := map[int32]int{}
	for _, op := range cj.ops {
		for _, s := range [3]int32{op.a, op.b, op.c} {
			if s >= 0 && cj.vals[s].t == vConst {
				usos[s]++
			}
		}
	}
	orden := make([]int32, 0, len(usos))
	for v := range usos {
		orden = append(orden, v)
	}
	for i := 1; i < len(orden); i++ {
		for k := i; k > 0 && (usos[orden[k]] > usos[orden[k-1]] || usos[orden[k]] == usos[orden[k-1]] && orden[k] < orden[k-1]); k-- {
			orden[k], orden[k-1] = orden[k-1], orden[k]
		}
	}
	type config struct {
		U        int
		mem, seq bool
		holgado  bool // solo si caben todas las constantes en registros
	}
	cfgs := []config{{4, false, false, false}, {2, false, false, false}, {4, true, true, false}, {1, false, false, false}, {2, true, true, false}, {1, true, false, false}}
	if modo == modoBucle {
		// Muchas repeticiones de un cuerpo corto: la cadena de dependencias de cada grupo de carriles
		// (unos 20-30 ciclos por vuelta) deja la NEON medio parada con 4 grupos. Con 8 se llena, aunque
		// las constantes se carguen de memoria en cada uso (las cargas van por otras unidades).
		cfgs = append([]config{{8, false, false, false}, {6, false, false, true}}, cfgs...)
	}
	if modo == modoCiclos {
		// Estado en registros con las copias seguidas: U·D registros de casa, dejando la mitad del banco
		// para los temporales y las constantes.
		u := min(4, max(2, 16/D))
		cfgs = []config{{u, false, true, false}, {4, true, true, false}, {2, false, false, false}, {2, true, true, false}, {1, false, false, false}, {1, true, false, false}}
	}
	if jitU > 0 {
		m := os.Getenv("GOPDF_JITMEM")
		cfgs = []config{{jitU, m == "1" || m == "seq", m == "seq" || m == "rseq", false}}
	}
	// Las casillas que el periodo deja como estaban siempre coinciden con la tortuga: no se comparan.
	var vigilar []int
	for _, k := range t.vigilar {
		if salidas[k] != entradas[k] {
			vigilar = append(vigilar, k)
		}
	}
	var g *genJIT
	nIzarElegido := 0
	for _, c := range cfgs {
		for nIzar := len(orden); nIzar >= 0; nIzar-- {
			ok := false
			for _, pre := range []bool{true, false} {
				g = &genJIT{cj: cj, U: c.U, mem: c.mem, seq: c.seq, modo: modo, D: D, Dsal: Dsal, entradas: entradas, salidas: salidas,
					vigilar: vigilar, contad: t.contadores, paso: paso, ultimo: ultimo, preParam: pre}
				if ok = g.generar(nIzar, orden); ok {
					break
				}
			}
			if ok {
				nIzarElegido = nIzar
				break
			}
			g = nil
			if c.holgado {
				break
			}
			if nIzar > 8 {
				nIzar = nIzar*3/4 + 1
			}
		}
		if g != nil {
			break
		}
	}
	if g == nil {
		return nil
	}
	if os.Getenv("GOPDF_VERPS") != "" {
		println("jit: izadas", nIzarElegido, "de", len(orden))
	}
	j := &tramoJIT{U: g.U, nEnt: D, nSal: Dsal, reps: t.reps, params: params, scratch: g.tamScratch()}
	if pp != nil {
		j.corregir, j.kPer = pp.corregir, pp.k
	}
	if err := j.cargar(g.a.c); err != nil {
		return nil
	}
	carr := 2 * g.U
	if f32 {
		carr = 4 * g.U
	}
	coste := (len(cj.ops)/g.U + 4) * t.reps
	j.porLlamada = max(carr, (1<<23)/max(coste, 1)/carr*carr)
	if modo == modoCiclos {
		// Con ciclos, cada copia carga el par siguiente en cuanto acaba: trocear la fila dejaría copias
		// paradas al final de cada trozo esperando a la más lenta. El coste real suele ser mucho menor
		// que reps por carril, así que la fila va entera.
		j.porLlamada = 1 << 30
	}
	j.carriles = carr
	if modo == modoCiclos {
		j.carriles = 2 // cada copia carga los carriles de dos en dos
	}
	if os.Getenv("GOPDF_VERPS") != "" {
		println("jit: tramo reps", t.reps, "perezoso", pp != nil, "modo", modo, "f32", f32, "i32", i32, "U", g.U, "mem", g.mem, "seq", g.seq, "microops", len(cj.ops), "instr", len(g.a.c), "ranuras", nr)
	}
	return j
}

// cargar copia el código a memoria ejecutable.
func (j *tramoJIT) cargar(c []uint32) error {
	pag := syscall.Getpagesize()
	tam := (len(c)*4 + pag - 1) / pag * pag
	mem, err := syscall.Mmap(-1, 0, tam, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return err
	}
	for i, x := range c {
		mem[4*i] = byte(x)
		mem[4*i+1] = byte(x >> 8)
		mem[4*i+2] = byte(x >> 16)
		mem[4*i+3] = byte(x >> 24)
	}
	if err := syscall.Mprotect(mem, syscall.PROT_READ|syscall.PROT_EXEC); err != nil {
		syscall.Munmap(mem)
		return err
	}
	ini := uintptr(unsafe.Pointer(&mem[0]))
	vaciarCache(ini, ini+uintptr(len(c)*4))
	j.mem = mem
	j.codigo = ini
	runtime.SetFinalizer(j, func(j *tramoJIT) { syscall.Munmap(j.mem) })
	return nil
}

// ejecutar aplica el tramo a los n carriles de l.S. Devuelve falso si hay que interpretarlo (el
// estado no se ha tocado).
func (j *tramoJIT) ejecutar(l *lotePS, n int) bool {
	if len(l.S) != j.nEnt {
		return false
	}
	g := j.carriles
	nPad := (n + g - 1) / g * g
	if nPad > l.L {
		return false
	}
	m := &l.jit
	ent := trozoDe(&m.ent, max(j.nEnt, 1))
	for k, b := range l.S {
		b = b[:nPad]
		for i := n; i < nPad; i++ {
			b[i] = b[n-1]
		}
		ent[k] = unsafe.Pointer(&b[0])
	}
	outs := trozoDe(&m.outs, j.nSal)
	sal := trozoDe(&m.sal, max(j.nSal, 1))
	for k := range outs {
		outs[k] = l.pedir()[:nPad]
		sal[k] = unsafe.Pointer(&outs[k][0])
	}
	scr := trozoDe(&m.scr, j.scratch+2)
	clear(scr)
	ctx := &m.ctx
	*ctx = contextoJIT{ent: unsafe.Pointer(&ent[0]), sal: unsafe.Pointer(&sal[0]), scratch: unsafe.Pointer(&scr[0])}
	if len(j.params) > 0 {
		ctx.params = unsafe.Pointer(&j.params[0])
	}
	ctx.reps = uint64(j.reps)
	ok := true
	for ini := 0; ini < nPad && ok; ini += j.porLlamada {
		ctx.ini = uint64(ini) * 8
		ctx.fin = uint64(min(ini+j.porLlamada, nPad)) * 8
		ok = llamar(j.codigo, unsafe.Pointer(ctx)) == 0
	}
	runtime.KeepAlive(ent)
	runtime.KeepAlive(sal)
	runtime.KeepAlive(scr)
	runtime.KeepAlive(j)
	if !ok {
		for _, b := range outs {
			l.soltar(b)
		}
		return false
	}
	for _, k := range j.corregir {
		b := outs[k][:n]
		for i, v := range b {
			if v >= j.kPer {
				b[i] = v - j.kPer
			}
		}
	}
	for _, b := range l.S {
		l.soltar(b)
	}
	l.S = l.S[:0]
	for _, b := range outs {
		l.S = append(l.S, b[:n])
	}
	return true
}

// memoriaJIT: la de ejecutar, que va con el lote para no pedirla en cada llamada: una malla de color hace una por píxel.
type memoriaJIT struct {
	ent, sal []unsafe.Pointer
	outs     [][]float64
	scr      []float64
	ctx      contextoJIT
}

func trozoDe[T any](s *[]T, n int) []T {
	if cap(*s) < n {
		*s = make([]T, n)
	}
	return (*s)[:n]
}
