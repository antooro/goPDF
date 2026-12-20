//go:build arm64 && (darwin || linux)

package render

// Generador de código ARM64 para los tramos de las funciones PostScript (ver psjit_arm64.go).
//
// El cuerpo de un tramo (las plantillas de un periodo, encadenadas) se traduce a microoperaciones
// vectoriales en forma SSA: cada valor es un vector de dos float64 (dos píxeles a la vez, NEON .2D).
// Después se reparten los registros V0-V31 con un barrido lineal y se emite el bucle completo:
// grupos de U vectores (2U píxeles) que recorren todas las repeticiones del periodo con el estado en
// registros, más la detección de ciclos de Brent cuando el tramo es constante.

import (
	"math"
	"math/bits"
)

// ---------------------------------------------------------------- ensamblador

const (
	vFADD   = 0x4E60D400
	vFSUB   = 0x4EE0D400
	vFMUL   = 0x6E60DC00
	vFDIV   = 0x6E60FC00
	vFMLA   = 0x4E60CC00 // d = d + n*m (una sola redondeo)
	vFMLS   = 0x4EE0CC00 // d = d - n*m
	vFCMEQ  = 0x4E60E400
	vFCMGE  = 0x6E60E400
	vFCMGT  = 0x6EE0E400
	vFACGE  = 0x6E60EC00
	vFCMEQ0 = 0x4EE0D800
	vFCMGE0 = 0x6EE0C800
	vFCMGT0 = 0x4EE0C800
	vFCMLT0 = 0x4EE0E800
	vFNEG   = 0x6EE0F800
	vFABS   = 0x4EE0F800
	vFSQRT  = 0x6EE1F800
	vFRINTZ = 0x4EE19800
	vFRINTM = 0x4E619800
	vFRINTN = 0x4E618800
	vFRINTP = 0x4EE18800
	vFCVTZS = 0x4EE1B800
	vFCVTZU = 0x6EE1B800
	vSCVTF  = 0x4E61D800
	vUCVTF  = 0x6E61D800
	vAND    = 0x4E201C00
	vBIC    = 0x4E601C00
	vORR    = 0x4EA01C00
	vEOR    = 0x6E201C00
	vBSL    = 0x6E601C00
	vBIT    = 0x6EA01C00
	vBIF    = 0x6EE01C00
	vNOT    = 0x6E205800
	vADD    = 0x4EE08400
	vSUB    = 0x6EE08400
	vCMEQ   = 0x6EE08C00
	vCMGT   = 0x4EE03400
	vCMHI   = 0x6EE03400
	vSSHL   = 0x4EE04400
)

// Condiciones de B.cond.
const (
	cEQ = 0
	cNE = 1
	cHS = 2
	cLO = 3
	cLE = 13
	cGT = 12
)

// Registros generales. R0 lleva el contexto; R18 y R26-R30 no se tocan.
const (
	xCtx     = 0
	xCarril  = 1 // desplazamiento en bytes del grupo de carriles actual (con ciclos: del siguiente par)
	xFinC    = 2
	xRep     = 3 // repetición actual (sin ciclos)
	xReps    = 4
	xPar     = 5 // parámetros de la repetición actual
	xPaso    = 6
	xParBase = 7
	xCuenta  = 8  // con ciclos: repeticiones hasta el próximo suceso de alguna copia
	xActivos = 9  // con ciclos: copias con píxeles
	xAltos   = 10 // con ciclos: carriles con parada pendiente
	xT1      = 11
	xT2      = 12
	xMarca   = 13 // con ciclos: hay carriles que retirar en la copia
	xT3      = 14
	xScr     = 15 // memoria de trabajo (tortuga, estado, máscaras, paradas)
	xEnt     = 16 // tabla de punteros de entrada
	xSal     = 17 // tabla de punteros de salida
	xZR      = 31
)

// Con ciclos, cada copia lleva su propio contador de repeticiones.
var xRepCopia = [8]int{19, 20, 21, 22, 23, 24, 25, 3}

type arreglo struct {
	pos, etiq int
	largo     bool // B (imm26); si no, imm19 en los bits 5-23 (B.cond, CBZ, LDR literal)
}

type ensamblador struct {
	c     []uint32
	pos   []int
	fix   []arreglo
	pool  map[[2]uint64]int
	orden [][2]uint64
}

func (a *ensamblador) w(x uint32) { a.c = append(a.c, x) }

func (a *ensamblador) nueva() int {
	a.pos = append(a.pos, -1)
	return len(a.pos) - 1
}

func (a *ensamblador) fijar(e int) { a.pos[e] = len(a.c) }

func (a *ensamblador) salto(base uint32, e int, largo bool) {
	a.fix = append(a.fix, arreglo{len(a.c), e, largo})
	a.w(base)
}

func (a *ensamblador) b(e int)               { a.salto(0x14000000, e, true) }
func (a *ensamblador) bc(cond uint32, e int) { a.salto(0x54000000|cond, e, false) }
func (a *ensamblador) cbz(r int, e int)      { a.salto(0xB4000000|uint32(r), e, false) }
func (a *ensamblador) cbnz(r int, e int)     { a.salto(0xB5000000|uint32(r), e, false) }

// Operaciones vectoriales.
func (a *ensamblador) v3(enc uint32, d, n, m int) {
	a.w(enc | uint32(m)<<16 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) v2(enc uint32, d, n int) { a.w(enc | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) vmov(d, n int) {
	if d != n {
		a.v3(vORR, d, n, n)
	}
}

// Cargas y almacenamientos.
func (a *ensamblador) ldrQ(t, n, imm int) {
	a.w(0x3DC00000 | uint32(imm/16)<<10 | uint32(n)<<5 | uint32(t))
}
func (a *ensamblador) strQ(t, n, imm int) {
	a.w(0x3D800000 | uint32(imm/16)<<10 | uint32(n)<<5 | uint32(t))
}
func (a *ensamblador) ldrX(t, n, imm int) {
	a.w(0xF9400000 | uint32(imm/8)<<10 | uint32(n)<<5 | uint32(t))
}
func (a *ensamblador) strX(t, n, imm int) {
	a.w(0xF9000000 | uint32(imm/8)<<10 | uint32(n)<<5 | uint32(t))
}
func (a *ensamblador) addX(d, n, m int) { a.w(0x8B000000 | uint32(m)<<16 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) subX(d, n, m int) { a.w(0xCB000000 | uint32(m)<<16 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) addI(d, n, imm int) {
	a.w(0x91000000 | uint32(imm)<<10 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) subI(d, n, imm int) {
	a.w(0xD1000000 | uint32(imm)<<10 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) cmpX(n, m int)    { a.w(0xEB000000 | uint32(m)<<16 | uint32(n)<<5 | 31) }
func (a *ensamblador) cmpI(n, imm int)  { a.w(0xF1000000 | uint32(imm)<<10 | uint32(n)<<5 | 31) }
func (a *ensamblador) movX(d, m int)    { a.w(0xAA000000 | uint32(m)<<16 | 31<<5 | uint32(d)) }
func (a *ensamblador) sdiv(d, n, m int) { a.w(0x9AC00C00 | uint32(m)<<16 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) msub(d, n, m, s int) {
	a.w(0x9B008000 | uint32(m)<<16 | uint32(s)<<10 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) lsl1(d, n int) { a.w(0xD37FF800 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) umov(d, n, l int) {
	a.w(0x4E003C00 | uint32(l<<4|8)<<16 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) ins(d, l, n int) {
	a.w(0x4E001C00 | uint32(l<<4|8)<<16 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) dupD(d, n int)   { a.w(0x4E080400 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) scvtfD(d, n int) { a.w(0x9E620000 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) addpD(d, n int)  { a.w(0x5EF1B800 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) fmovXD(d, n int) { a.w(0x9E660000 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) csel(d, n, m int, cond uint32) {
	a.w(0x9A800000 | uint32(m)<<16 | cond<<12 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) lslv(d, n, m int) { a.w(0x9AC02000 | uint32(m)<<16 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) subsI(d, n, imm int) {
	a.w(0xF1000000 | uint32(imm)<<10 | uint32(n)<<5 | uint32(d))
}
func (a *ensamblador) clz(d, n int)     { a.w(0xDAC01000 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) lsrv(d, n, m int) { a.w(0x9AC02400 | uint32(m)<<16 | uint32(n)<<5 | uint32(d)) }
func (a *ensamblador) tst(n, m int)     { a.w(0xEA000000 | uint32(m)<<16 | uint32(n)<<5 | 31) }
func (a *ensamblador) andX(d, n, m int) { a.w(0x8A000000 | uint32(m)<<16 | uint32(n)<<5 | uint32(d)) }

// cselZero: d = (cond) ? 0 : n.
func (a *ensamblador) cselZero(d, n int, cond uint32) {
	a.w(0x9A800000 | uint32(n)<<16 | cond<<12 | 31<<5 | uint32(d))
}

func (a *ensamblador) movImm(d int, v uint64) {
	a.w(0xD2800000 | uint32(v&0xFFFF)<<5 | uint32(d))
	for hw := 1; hw < 4; hw++ {
		if p := (v >> (16 * hw)) & 0xFFFF; p != 0 {
			a.w(0xF2800000 | uint32(hw)<<21 | uint32(p)<<5 | uint32(d))
		}
	}
}

// ldrLit carga en el registro vectorial t la constante (lo, hi) del almacén del final del código.
func (a *ensamblador) ldrLit(t int, lo, hi uint64) {
	k := [2]uint64{lo, hi}
	e, ok := a.pool[k]
	if !ok {
		e = a.nueva()
		a.pool[k] = e
		a.orden = append(a.orden, k)
	}
	a.salto(0x9C000000|uint32(t), e, false)
}

// cerrar coloca el almacén de constantes y resuelve los saltos.
func (a *ensamblador) cerrar() bool {
	for len(a.c)%4 != 0 {
		a.w(0xD503201F) // nop
	}
	for _, k := range a.orden {
		a.fijar(a.pool[k])
		a.w(uint32(k[0]))
		a.w(uint32(k[0] >> 32))
		a.w(uint32(k[1]))
		a.w(uint32(k[1] >> 32))
	}
	for _, f := range a.fix {
		p := a.pos[f.etiq]
		if p < 0 {
			return false
		}
		off := p - f.pos
		if f.largo {
			a.c[f.pos] |= uint32(off) & 0x3FFFFFF
		} else {
			if off >= 1<<18 || off < -(1<<18) {
				return false
			}
			a.c[f.pos] |= (uint32(off) & 0x7FFFF) << 5
		}
	}
	return true
}

// ---------------------------------------------------------------- microoperaciones

const (
	mUn      = iota // d = enc(a)
	mBin            // d = enc(a, b)
	mAcc            // d = a ± b*c (FMLA/FMLS sobre una copia de a)
	mSel            // d = a ? b : c (bit a bit)
	mDivE           // d = a / b, enteros de 64 bits por carril (0 si b == 0)
	mModE           // d = a % b, ídem
	mRescate        // acumula la máscara a: algún carril necesita el camino de Go
)

type mop struct {
	k       uint8
	enc     uint32
	d       int32
	a, b, c int32
}

const (
	vNormal = iota
	vEntrada
	vConst
	vParam
)

type valJ struct {
	t uint8
	k uint64 // bits de la constante, ranura del parámetro o casilla de la entrada
}

type constructorJIT struct {
	ops     []mop
	vals    []valJ
	consts  map[uint64]int32
	params  map[int]int32
	rescate bool
	rgv     map[int32]rango // rangos de los valores de la plantilla (en f32, para reasociar)
	// f32: el cuerpo trabaja con cuatro float32 por registro (.4S) en vez de dos float64. Solo cuando el
	// análisis de rangos demuestra que todos los valores son enteros de menos de 2^24 en valor absoluto
	// (exactos en float32) y con las operaciones de bitsF32; el resultado es idéntico bit a bit.
	f32 bool
	// i32 (siempre con f32): el cuerpo trabaja con cuatro enteros de 32 bits por registro. Solo cuando todo
	// valor es entero de menos de 2^31 en valor absoluto; las sumas y productos de enteros son exactos, y
	// el resto por una constante se hace con una multiplicación alta (sin corrección). Las entradas y
	// salidas pasan por float32 (caben en 2^24), así que el resultado es idéntico bit a bit.
	i32      bool
	falloI32 bool
}

// Operaciones enteras sin equivalente en coma flotante (solo en i32).
const (
	iSQDMULH = 0x4EA0B400 // d = (2·n·m) >> 32, con saturación
	iUSHR    = 0x6F000400 // d = n >> s (lógico); el desplazamiento va en el código (ver ushrI32)
)

func ushrI32(s int) uint32 { return iUSHR | uint32(64-s)<<16 }

// opI32 da la operación .4S entera que hace con enteros lo mismo que enc con enteros exactos en coma
// flotante (y las enteras propias, tal cual).
func opI32(enc uint32) (uint32, bool) {
	switch enc {
	case vAND, vBIC, vORR, vEOR, vBSL, vBIT, vBIF, vNOT, iSQDMULH:
		return enc, true
	case vFADD:
		return 0x4EA08400, true // ADD
	case vFSUB:
		return 0x6EA08400, true // SUB
	case vFMUL:
		return 0x4EA09C00, true // MUL
	case vFMLA:
		return 0x4EA09400, true // MLA
	case vFMLS:
		return 0x6EA09400, true // MLS
	case vFCMEQ:
		return 0x6EA08C00, true // CMEQ
	case vFCMGE:
		return 0x4EA03C00, true // CMGE
	case vFCMGT:
		return 0x4EA03400, true // CMGT
	case vFCMEQ0:
		return 0x4EA09800, true
	case vFCMGE0:
		return 0x6EA08800, true
	case vFCMGT0:
		return 0x4EA08800, true
	case vFCMLT0:
		return 0x4EA0A800, true
	case vFNEG:
		return 0x6EA0B800, true // NEG
	case vFABS:
		return 0x4EA0B800, true // ABS
	}
	if enc&^(0x7F<<16) == iUSHR {
		return enc, true
	}
	return enc, false
}

// bitsI32 convierte una constante (float64, entera) en cuatro int32 iguales.
func bitsI32(k uint64) uint64 {
	b := uint64(uint32(int32(math.Float64frombits(k))))
	return b | b<<32
}

// cabeI32: el rango es de enteros de menos de 2^31 en valor absoluto.
func cabeI32(r rango) bool {
	return r.ok && r.ent && r.lo > -(1<<31) && r.hi < 1<<31
}

// opF32 dice si la operación vectorial tiene versión .4S (quitando el bit 22) que da lo mismo con
// enteros exactos. Las lógicas no dependen del tamaño (y en ellas el bit 22 es parte del código).
func opF32(enc uint32) (uint32, bool) {
	switch enc {
	case vAND, vBIC, vORR, vEOR, vBSL, vBIT, vBIF, vNOT:
		return enc, true
	case vFADD, vFSUB, vFMUL, vFMLA, vFMLS, vFCMEQ, vFCMGE, vFCMGT, vFCMEQ0, vFCMGE0, vFCMGT0, vFCMLT0,
		vFNEG, vFABS, vFRINTZ, vFRINTM, vFRINTN, vFRINTP:
		return enc &^ (1 << 22), true
	}
	return enc, false
}

// bitsF32 convierte una constante float64 en cuatro float32 (para ldrLit, dos mitades iguales).
func bitsF32(k uint64) uint64 {
	b := uint64(math.Float32bits(float32(math.Float64frombits(k))))
	return b | b<<32
}

func (cj *constructorJIT) nuevo(t uint8, k uint64) int32 {
	cj.vals = append(cj.vals, valJ{t, k})
	return int32(len(cj.vals) - 1)
}

func (cj *constructorJIT) konst(bits uint64) int32 {
	if v, ok := cj.consts[bits]; ok {
		return v
	}
	v := cj.nuevo(vConst, bits)
	cj.consts[bits] = v
	return v
}

func (cj *constructorJIT) kf(x float64) int32 { return cj.konst(math.Float64bits(x)) }

func (cj *constructorJIT) param(ranura int) int32 {
	if v, ok := cj.params[ranura]; ok {
		return v
	}
	v := cj.nuevo(vParam, uint64(ranura))
	cj.params[ranura] = v
	return v
}

func (cj *constructorJIT) emitir(k uint8, enc uint32, a, b, c int32) int32 {
	d := cj.nuevo(vNormal, 0)
	cj.ops = append(cj.ops, mop{k: k, enc: enc, d: d, a: a, b: b, c: c})
	return d
}

func (cj *constructorJIT) op1(enc uint32, a int32) int32    { return cj.emitir(mUn, enc, a, -1, -1) }
func (cj *constructorJIT) op2(enc uint32, a, b int32) int32 { return cj.emitir(mBin, enc, a, b, -1) }

// acc: a + b*c (FMLA) o a - b*c (FMLS), con b en el papel de Rn y c en el de Rm.
func (cj *constructorJIT) acc(enc uint32, a, b, c int32) int32 { return cj.emitir(mAcc, enc, a, b, c) }
func (cj *constructorJIT) sel(m, a, b int32) int32             { return cj.emitir(mSel, 0, m, a, b) }
func (cj *constructorJIT) copia(a int32) int32                 { return cj.op2(vORR, a, a) }

func (cj *constructorJIT) marcarRescate(m int32) {
	cj.rescate = true
	cj.ops = append(cj.ops, mop{k: mRescate, d: -1, a: m, b: -1, c: -1})
}

// Constantes de math.sin (math/sin.go).
const (
	pi4A = 7.85398125648498535156e-1
	pi4B = 3.77489470793079817668e-8
	pi4C = 2.69515142907905952645e-15
)

var senoCoef = [...]float64{
	1.58962301576546568060e-10,
	-2.50507477628578072866e-8,
	2.75573136213857245213e-6,
	-1.98412698295895385996e-4,
	8.33333333332211858878e-3,
	-1.66666666666666307295e-1,
}

var cosenoCoef = [...]float64{
	-1.13585365213876817300e-11,
	2.08757008419747316778e-9,
	-2.75573141792967388112e-7,
	2.48015872888517045348e-5,
	-1.38888888888730564116e-3,
	4.16666666666665929218e-2,
}

// senoJ reproduce math.sin (la versión en Go de arm64, con las mismas fusiones multiplicación-suma que
// hace el compilador) para x en [0, 2π] o diminuto (o NaN, que el que llama sustituye): no hace falta la
// reducción larga de trigReduce, ni el signo de x (con x negativo y diminuto, z = x y el resultado es x,
// igual que en Go), ni el caso x = 0 (lo trata el que llama).
func (cj *constructorJIT) senoJ(x int32) int32 {
	j := cj.op1(vFCVTZU, cj.op2(vFMUL, x, cj.kf(4/math.Pi)))
	j = cj.op2(vADD, j, cj.op2(vAND, j, cj.konst(1)))
	y := cj.op1(vUCVTF, j)
	j = cj.op2(vAND, j, cj.konst(7))
	z := cj.acc(vFMLS, x, y, cj.kf(pi4A))
	z = cj.acc(vFMLS, z, y, cj.kf(pi4B))
	z = cj.acc(vFMLS, z, y, cj.kf(pi4C))
	g3 := cj.op2(vCMHI, j, cj.konst(3))
	j = cj.op2(vSUB, j, cj.op2(vAND, g3, cj.konst(4)))
	zz := cj.op2(vFMUL, z, z)
	// Coseno (j = 1, 2) y seno comparten la forma A + B·P(zz): se eligen los coeficientes por carril y
	// se evalúa un solo polinomio, con las mismas operaciones que cada uno por separado.
	esC := cj.op2(vORR, cj.op2(vCMEQ, j, cj.konst(1)), cj.op2(vCMEQ, j, cj.konst(2)))
	coef := func(i int) int32 { return cj.sel(esC, cj.kf(cosenoCoef[i]), cj.kf(senoCoef[i])) }
	p := cj.acc(vFMLA, coef(1), zz, coef(0))
	for i := 2; i < 6; i++ {
		p = cj.acc(vFMLA, coef(i), zz, p)
	}
	A := cj.sel(esC, cj.acc(vFMLS, cj.kf(1), zz, cj.kf(0.5)), z)
	B := cj.op2(vFMUL, zz, cj.sel(esC, zz, z))
	r := cj.acc(vFMLA, A, B, p)
	// Con x >= 0 el signo solo depende de j > 3; cambiarlo es invertir el bit de signo.
	return cj.op2(vEOR, r, cj.op2(vAND, g3, cj.konst(1<<63)))
}

// senoGradosJ reproduce sinRapido. Para |a| < 2^51 el cociente a/360 no llega a redondearse hasta el
// entero siguiente, así que f = floor(a/360) es exacto y r = a - 360·f queda en [0, 360] (360 solo
// cuando a es negativo y muy pequeño y la resta redondea hacia arriba; y si a/360 se queda en -0, r = a,
// negativo y subnormal): el seno se calcula con x en [0, 2π] o en x diminuto. Los carriles finitos más grandes se marcan y la llamada entera se repite con el intérprete.
//
// Casos exactos: si r es múltiplo de 90 (r = 90·t, que se comprueba con una resta fusionada exacta),
// sinRapido devuelve 0, 1, 0, -1 o 0 (r = 360 pasa a 0). El seno calculado está a una ínfima distancia
// de esos valores, así que basta redondearlo al entero y sumarle +0 (que convierte -0 en +0).
func (cj *constructorJIT) senoGradosJ(a int32) int32 {
	finito := cj.op2(vFACGE, cj.kf(math.MaxFloat64), a)
	cj.marcarRescate(cj.op2(vAND, finito, cj.op2(vFACGE, a, cj.kf(1<<51))))
	f := cj.op1(vFRINTM, cj.op2(vFDIV, a, cj.kf(360)))
	r := cj.acc(vFMLS, a, cj.kf(360), f) // a - 360*f, fusionado como en Go
	x := cj.op2(vFMUL, r, cj.kf(math.Pi/180))
	s := cj.senoJ(x)
	t := cj.op1(vFRINTN, cj.op2(vFMUL, r, cj.kf(1.0/90)))
	exacto := cj.op1(vFCMEQ0, cj.acc(vFMLS, r, cj.kf(90), t))
	s = cj.sel(exacto, cj.op2(vFADD, cj.op1(vFRINTN, s), cj.kf(0)), s)
	// math.Sin(±0) = ±0. Con r = +0 ya lo da el caso exacto; con a negativo y diminuto, a/360 se queda
	// en -0, r = a y x puede ser -0.
	s = cj.sel(cj.op1(vFCMEQ0, x), x, s)
	return cj.sel(finito, s, cj.konst(0x7FF8000000000001)) // math.NaN()
}

// restoRapido reproduce el camino rápido de psMod del intérprete (divisor constante distinto de 0).
// inv = 1/k, m = |k|, nm = -|k|.
func (cj *constructorJIT) restoRapido(x, k, inv, m, nm int32) int32 {
	t := cj.op1(vFRINTZ, cj.op2(vFMUL, x, inv))
	r := cj.acc(vFMLS, x, t, k)
	pos := cj.op1(vFCMGE0, x)
	suma := cj.sel(pos, cj.op1(vFCMLT0, r), cj.op2(vFCMGE, nm, r))
	resta := cj.sel(pos, cj.op2(vFCMGE, r, m), cj.op1(vFCMGT0, r))
	r = cj.sel(suma, cj.op2(vFADD, r, m), r)
	return cj.sel(resta, cj.op2(vFSUB, r, m), r)
}

// restoNatural: x mod k con x entero, 0 <= x < 2^52, y k entero positivo fijo. Con inv el primer double
// >= 1/k, trunc(x·inv) es el cociente o uno más (nunca menos: el redondeo es monótono y el cociente es
// representable), y x - t·k (fusionado, exacto) queda en [-k, k): basta una corrección.
//
// En float32 (x < 2^24, x/k < 2^22, k < 2^24) vale lo mismo: inv es el primer float32 >= 1/k, el exceso
// de x·inv sobre x/k es menor que (x/k)·2^-23 < 0,5, así que t no pasa de cociente + 1, y x - t·k es
// un entero de menos de 2^24 (exacto).
func (cj *constructorJIT) restoNatural(x int32, k float64, hi float64) int32 {
	if cj.i32 {
		return cj.restoNaturalI32(x, k, hi)
	}
	inv := 1 / k
	if cj.f32 {
		i32 := float32(inv)
		if float64(i32)*k < 1 { // exacto: dos factores de 24 bits
			i32 = math.Nextafter32(i32, float32(math.Inf(1)))
		}
		inv = float64(i32)
	} else if math.FMA(k, inv, -1) < 0 {
		inv = math.Nextafter(inv, math.Inf(1))
	}
	kk := cj.kf(k)
	t := cj.op1(vFRINTZ, cj.op2(vFMUL, x, cj.kf(inv)))
	r := cj.acc(vFMLS, x, t, kk)
	// La suma y la comparación en paralelo: la cadena de dependencias es más corta que con AND y suma.
	return cj.sel(cj.op1(vFCMLT0, r), cj.op2(vFADD, r, kk), r)
}

// restoNaturalI32: x mod k con 0 <= x <= hi < 2^31 y k entero fijo, sin corrección: el cociente es
// (x·M) >> (31+s) con M = ceil(2^(31+s)/k) < 2^31 (SQDMULH da (2·x·M) >> 32 = (x·M) >> 31). Con
// e = M·k - 2^(31+s), el cociente sale exacto si hi·e < 2^(31+s): x/k + x·e/(k·2^(31+s)) no llega al
// entero siguiente. Si no hay M así, falla (y se traduce en float32).
func (cj *constructorJIT) restoNaturalI32(x int32, k float64, hi float64) int32 {
	kk := uint64(k)
	for s := 30; s >= 0; s-- {
		n := uint(31 + s)
		m := (uint64(1)<<n + kk - 1) / kk
		if m >= 1<<31 {
			continue
		}
		e := m*kk - uint64(1)<<n
		if hi*float64(e) >= math.Ldexp(1, int(n)) {
			continue
		}
		q := cj.op2(iSQDMULH, x, cj.kf(float64(m)))
		if s > 0 {
			q = cj.op1(ushrI32(s), q)
		}
		return cj.acc(vFMLS, x, q, cj.kf(k))
	}
	cj.falloI32 = true
	return x
}

// restoPerezosoI32: un representante de x mod k en [0, 2k), con 0 <= x < 2^31 y 2 <= k fijo. Con
// M = floor(2^31/k), SQDMULH da q = floor(x·M / 2^31) <= x/k, y x/k - x·M/2^31 < x/2^31 < 1: q es el
// cociente o uno menos, así que x - q·k queda en [0, 2k). Sin el desplazamiento de restoNaturalI32.
func (cj *constructorJIT) restoPerezosoI32(x int32, k float64) int32 {
	m := math.Floor(math.Ldexp(1, 31) / k)
	q := cj.op2(iSQDMULH, x, cj.kf(m))
	return cj.acc(vFMLS, x, q, cj.kf(k))
}

// latenciaJ: ciclos aproximados de una microoperación (para ordenar sumas).
func latenciaJ(op *mop) int {
	switch op.enc {
	case vFMUL, vFMLA, vFMLS, vFDIV, vFSQRT:
		return 4
	case vFADD, vFSUB, vFRINTZ, vFRINTM, vFRINTN, vFRINTP:
		return 3
	}
	return 2
}

// reasociarF32 reordena las sumas de enteros exactos (solo en f32, donde todo valor de la plantilla es
// un entero de menos de 2^24) para acortar la cadena de dependencias: los sumandos que están antes
// listos se suman primero y el último, si es un producto que no se usa en otro sitio, se funde en un
// FMLA. Con enteros y la suma de los valores absolutos máximos por debajo de 2^24, toda suma parcial es
// exacta: el resultado no cambia. Cada valor que sale conserva su número.
func (cj *constructorJIT) reasociarF32(salidas []int32) {
	n := len(cj.ops)
	usos := make([]int, len(cj.vals))
	def := make([]int, len(cj.vals)) // op que define cada valor, o -1
	for i := range def {
		def[i] = -1
	}
	listo := make([]int, len(cj.vals))
	for i := range cj.ops {
		op := &cj.ops[i]
		d := 0
		for _, s := range [3]int32{op.a, op.b, op.c} {
			if s >= 0 {
				usos[s]++
				d = max(d, listo[s])
			}
		}
		def[op.d] = i
		listo[op.d] = d + latenciaJ(op)
	}
	for _, v := range salidas {
		usos[v]++
	}
	conRango := func(v int32) bool { r, ok := cj.rgv[v]; return ok && (cabeF32(r) || cj.i32 && cabeI32(r)) }
	suma := func(v int32) bool {
		i := def[v]
		return i >= 0 && cj.ops[i].k == mBin && cj.ops[i].enc == vFADD && conRango(v)
	}
	type raiz struct {
		terminos []int32
		fm       int // op del producto que se funde, o -1
	}
	raices := map[int]raiz{}
	muerto := make([]bool, n)
	for i := n - 1; i >= 0; i-- {
		op := cj.ops[i]
		if muerto[i] || !suma(op.d) {
			continue
		}
		terminos := []int32{op.a, op.b}
		var internos []int
		for k := 0; k < len(terminos) && len(terminos) < 8; k++ {
			t := terminos[k]
			if suma(t) && usos[t] == 1 {
				internos = append(internos, def[t])
				in := cj.ops[def[t]]
				terminos = append(terminos[:k], append([]int32{in.a, in.b}, terminos[k+1:]...)...)
				k--
			}
		}
		tot, ok := 0.0, true
		for _, t := range terminos {
			r := cj.rgv[t]
			ok = ok && conRango(t)
			tot += math.Max(math.Abs(r.lo), math.Abs(r.hi))
		}
		if !ok || tot >= 1<<24 && !cj.i32 { // con enteros de 32 bits, la suma es asociativa siempre
			continue
		}
		for a := 1; a < len(terminos); a++ {
			for b := a; b > 0 && listo[terminos[b]] < listo[terminos[b-1]]; b-- {
				terminos[b], terminos[b-1] = terminos[b-1], terminos[b]
			}
		}
		fm := -1
		if ult := terminos[len(terminos)-1]; def[ult] >= 0 && usos[ult] == 1 && conRango(ult) &&
			cj.ops[def[ult]].k == mBin && cj.ops[def[ult]].enc == vFMUL {
			fm = def[ult]
		}
		if fm < 0 && len(internos) == 0 {
			continue
		}
		for _, k := range internos {
			muerto[k] = true
		}
		if fm >= 0 {
			muerto[fm] = true
		}
		raices[i] = raiz{terminos, fm}
	}
	if len(raices) == 0 {
		return
	}
	out := make([]mop, 0, n)
	for i, op := range cj.ops {
		if muerto[i] {
			continue
		}
		r, ok := raices[i]
		if !ok {
			out = append(out, op)
			continue
		}
		t := r.terminos
		hasta := len(t)
		if r.fm >= 0 {
			hasta--
		}
		acc := t[0]
		for k := 1; k < hasta; k++ {
			d := op.d
			if k < hasta-1 || r.fm >= 0 {
				d = cj.nuevo(vNormal, 0)
			}
			out = append(out, mop{k: mBin, enc: vFADD, d: d, a: acc, b: t[k], c: -1})
			acc = d
		}
		if r.fm >= 0 {
			p := cj.ops[r.fm]
			out = append(out, mop{k: mAcc, enc: vFMLA, d: op.d, a: acc, b: p.a, c: p.b})
		}
	}
	cj.ops = out
}

// ---------------------------------------------------------------- reparto de registros y emisión

const (
	modoUno    = iota // una sola pasada (reps == 1)
	modoBucle         // repeticiones sin detección de ciclos
	modoCiclos        // repeticiones con detección de ciclos (Brent) por carril
)

type genJIT struct {
	a        ensamblador
	cj       *constructorJIT
	U        int
	modo     int
	mem      bool // el estado vive en la memoria de trabajo, no en registros
	seq      bool // las copias se emiten una detrás de otra (menos registros vivos)
	D, Dsal  int
	entradas []int32 // valor de cada casilla al empezar el cuerpo
	salidas  []int32 // valor de cada casilla al acabarlo
	vigilar  []int   // casillas que hay que comparar (sin las que no cambian nunca)
	contad   []int
	paso     int // bytes de parámetros por repetición

	ultimo []int32
	izado  map[int32]int
	libres uint32
	reg    [][]int8
	casa   [][]int
	resc   int
	base   uint32 // registros libres al empezar el cuerpo
	fallo  bool
	// preParam: cargar cada parámetro de la repetición una vez para todas las copias (si luego faltan
	// registros, se vuelve a generar sin esto).
	preParam bool
	// sinMover: el cuerpo deja las salidas donde caen (ver bucleRotado).
	sinMover bool
}

func (g *genJIT) pedir() int {
	if g.libres == 0 {
		g.fallo = true
		return 0
	}
	for r := 0; r < 32; r++ {
		if g.libres&(1<<r) != 0 {
			g.libres &^= 1 << r
			return r
		}
	}
	return 0
}

func (g *genJIT) soltar(r int) { g.libres |= 1 << r }

// Memoria de trabajo: tortuga, estado (si mem) y, por copia, carriles retirados, carriles inactivos
// (retirados o con parada pendiente), repetición de parada de cada carril y desplazamiento del par.
func (g *genJIT) offTort(u, k int) int   { return (u*g.D + k) * 16 }
func (g *genJIT) offEstado(u, k int) int { return g.U*g.D*16 + (u*g.D+k)*16 }
func (g *genJIT) offCopia(u int) int     { return 2*g.U*g.D*16 + u*64 }
func (g *genJIT) offHecho(u int) int     { return g.offCopia(u) }
func (g *genJIT) offInact(u int) int     { return g.offCopia(u) + 16 }
func (g *genJIT) offAlto(u, l int) int   { return g.offCopia(u) + 32 + 8*l }
func (g *genJIT) offPar(u int) int       { return g.offCopia(u) + 48 }
func (g *genJIT) offSuceso(u int) int    { return g.offCopia(u) + 56 }
func (g *genJIT) tamScratch() int        { return (2*g.U*g.D*16 + g.U*64) / 8 }

// estado devuelve un registro con la casilla k de la copia u (en memoria: la carga en t).
func (g *genJIT) estado(u, k, t int) int {
	if !g.mem {
		return g.casa[u][k]
	}
	g.a.ldrQ(t, xScr, g.offEstado(u, k))
	return t
}

// guardarEstado escribe r en la casilla k de la copia u si el estado vive en memoria.
func (g *genJIT) guardarEstado(u, k, r int) {
	if g.mem {
		g.a.strQ(r, xScr, g.offEstado(u, k))
	}
}

// fuente pone el valor v de la copia u en un registro; temp dice si es un registro temporal.
func (g *genJIT) fuente(v int32, u int) (int, bool) {
	if r, ok := g.izado[v]; ok {
		return r, false
	}
	val := g.cj.vals[v]
	switch val.t {
	case vConst:
		r := g.pedir()
		g.a.ldrLit(r, g.bitsK(val.k), g.bitsK(val.k))
		return r, true
	case vParam:
		r := g.pedir()
		g.a.ldrQ(r, xPar, int(val.k)*16)
		return r, true
	case vEntrada:
		if g.mem {
			r := g.pedir()
			g.a.ldrQ(r, xScr, g.offEstado(u, int(val.k)))
			return r, true
		}
	}
	r := g.reg[u][v]
	if r < 0 {
		g.fallo = true
		return 0, false
	}
	return int(r), false
}

// bitsK: bits de una constante para cada mitad de un registro.
func (g *genJIT) bitsK(k uint64) uint64 {
	if g.cj.i32 {
		return bitsI32(k)
	}
	if g.cj.f32 {
		return bitsF32(k)
	}
	return k
}

// emitirOp emite la microoperación m de la copia u.
func (g *genJIT) emitirOp(m int, u int) {
	opOrig := &g.cj.ops[m]
	op := opOrig
	if g.cj.i32 {
		c := *opOrig
		c.enc, _ = opI32(c.enc)
		op = &c
	} else if g.cj.f32 {
		c := *opOrig
		c.enc, _ = opF32(c.enc)
		op = &c
	}
	a := &g.a
	src := [3]int32{op.a, op.b, op.c}
	var fis [3]int
	var muere [3]bool // el registro queda libre después de la operación
	for i, s := range src {
		if s < 0 {
			continue
		}
		rep := false
		for i2 := 0; i2 < i; i2++ {
			if src[i2] == s {
				fis[i] = fis[i2]
				rep = true
			}
		}
		if rep {
			continue
		}
		r, temp := g.fuente(s, u)
		fis[i] = r
		muere[i] = temp || (g.cj.vals[s].t <= vEntrada && g.ultimo[s] == int32(m))
	}
	soltarFuentes := func(salvo int) {
		for i := range src {
			if muere[i] && fis[i] != salvo {
				g.soltar(fis[i])
			}
			muere[i] = false
		}
	}
	d := -1
	switch op.k {
	case mAcc:
		if muere[0] {
			d = fis[0]
		} else {
			d = g.pedir()
			a.vmov(d, fis[0])
		}
		a.v3(op.enc, d, fis[1], fis[2])
		soltarFuentes(d)
	case mSel:
		switch {
		case muere[0]:
			d = fis[0]
			a.v3(vBSL, d, fis[1], fis[2])
		case muere[2]:
			d = fis[2]
			a.v3(vBIT, d, fis[1], fis[0])
		case muere[1]:
			d = fis[1]
			a.v3(vBIF, d, fis[2], fis[0])
		default:
			d = g.pedir()
			a.vmov(d, fis[0])
			a.v3(vBSL, d, fis[1], fis[2])
		}
		soltarFuentes(d)
	case mRescate:
		a.v3(vORR, g.resc, g.resc, fis[0])
		soltarFuentes(-1)
	case mDivE, mModE:
		// Carril a carril con registros generales; d no coincide con ninguna fuente.
		d = g.pedir()
		for l := 0; l < 2; l++ {
			a.umov(xT1, fis[0], l)
			a.umov(xT2, fis[1], l)
			a.sdiv(xT3, xT1, xT2)
			if op.k == mModE {
				a.msub(xT3, xT3, xT2, xT1)
				a.cmpI(xT2, 0)
				a.cselZero(xT3, xT3, cEQ)
			}
			a.ins(d, l, xT3)
		}
		soltarFuentes(-1)
	default:
		soltarFuentes(-1)
		d = g.pedir()
		if op.k == mUn {
			a.v2(op.enc, d, fis[0])
		} else {
			a.v3(op.enc, d, fis[0], fis[1])
		}
	}
	if op.d >= 0 {
		g.reg[u][op.d] = int8(d)
		if g.ultimo[op.d] < 0 {
			g.soltar(d)
		}
	}
}

// guardarSalidas escribe las salidas de la copia u (en la salida si es una sola pasada, en el estado
// si vive en memoria) y, si vive en memoria, suelta sus registros.
func (g *genJIT) guardarSalidas(u int) {
	a := &g.a
	n := g.D
	if g.modo == modoUno {
		n = g.Dsal
	}
	var usados uint32
	for k := 0; k < n; k++ {
		v := g.salidas[k]
		if g.modo != modoUno && v == g.entradas[k] {
			continue
		}
		r, temp := g.fuente(v, u)
		if g.modo == modoUno {
			a.ldrX(xT1, xSal, 8*k)
			a.addX(xT1, xT1, xCarril)
			a.strQ(r, xT1, 16*u)
		} else {
			a.strQ(r, xScr, g.offEstado(u, k))
		}
		if temp {
			g.soltar(r)
		} else if g.cj.vals[v].t == vNormal || g.mem {
			usados |= 1 << r
		}
	}
	if g.mem {
		g.libres |= usados
	}
}

// moverParalelo lleva cada salida de las copias us a su registro de casa.
func (g *genJIT) moverParalelo(us ...int) {
	type mov struct{ s, d int }
	var pend []mov
	// Las casas se van ocupando según se mueve: el registro para romper ciclos no puede ser una.
	for u := 0; u < g.U; u++ {
		for k := 0; k < g.D; k++ {
			g.libres &^= 1 << g.casa[u][k]
		}
	}
	for _, u := range us {
		for k := 0; k < g.D; k++ {
			s := int(g.reg[u][g.salidas[k]])
			if s < 0 {
				g.fallo = true
				return
			}
			if s != g.casa[u][k] {
				pend = append(pend, mov{s, g.casa[u][k]})
			}
		}
	}
	for len(pend) > 0 {
		hecho := false
		for i := 0; i < len(pend); i++ {
			bloq := false
			for j, p := range pend {
				if j != i && p.s == pend[i].d {
					bloq = true
					break
				}
			}
			if !bloq {
				g.a.vmov(pend[i].d, pend[i].s)
				pend = append(pend[:i], pend[i+1:]...)
				i--
				hecho = true
			}
		}
		if !hecho {
			// Ciclo: se aparta el contenido de un destino.
			t := g.pedir()
			if g.fallo {
				return
			}
			d := pend[0].d
			g.a.vmov(t, d)
			for i := range pend {
				if pend[i].s == d {
					pend[i].s = t
				}
			}
		}
	}
}

// preparar reparte los registros fijos y emite el prólogo.
func (g *genJIT) preparar(nIzar int, orden []int32) bool {
	a := &g.a
	a.pool = map[[2]uint64]int{}
	cj := g.cj
	g.libres = 0xFFFFFFFF
	g.izado = map[int32]int{}
	g.reg = make([][]int8, g.U)
	for u := range g.reg {
		g.reg[u] = make([]int8, len(cj.vals))
		for i := range g.reg[u] {
			g.reg[u][i] = -1
		}
	}
	if !g.mem {
		g.casa = make([][]int, g.U)
		for u := range g.casa {
			g.casa[u] = make([]int, g.D)
			for k := range g.casa[u] {
				g.casa[u][k] = g.pedir()
			}
		}
	}
	g.resc = -1
	if cj.rescate {
		g.resc = g.pedir()
	}
	for _, v := range orden[:nIzar] {
		g.izado[v] = g.pedir()
	}
	if g.fallo {
		return false
	}
	g.base = g.libres
	a.ldrX(xEnt, xCtx, 0)
	a.ldrX(xSal, xCtx, 8)
	a.ldrX(xCarril, xCtx, 16)
	a.ldrX(xFinC, xCtx, 24)
	a.ldrX(xParBase, xCtx, 32)
	a.ldrX(xReps, xCtx, 40)
	a.ldrX(xScr, xCtx, 48)
	a.movImm(xPaso, uint64(g.paso))
	a.movX(xPar, xParBase)
	for _, v := range orden[:nIzar] {
		a.ldrLit(g.izado[v], g.bitsK(cj.vals[v].k), g.bitsK(cj.vals[v].k))
	}
	if g.resc >= 0 {
		a.v3(vEOR, g.resc, g.resc, g.resc)
	}
	return true
}

// cuerpo emite las microoperaciones de todas las copias y deja las salidas en su sitio: en la salida
// (una pasada), en la memoria de trabajo (mem) o en los registros de casa.
func (g *genJIT) cuerpo() bool {
	cj := g.cj
	if !g.mem {
		for u := 0; u < g.U; u++ {
			for k, v := range g.entradas {
				g.reg[u][v] = int8(g.casa[u][k])
				if g.ultimo[v] < 0 {
					g.soltar(g.casa[u][k])
				}
			}
		}
	}
	if g.seq {
		if g.modo == modoUno && !g.mem {
			return false
		}
		for u := 0; u < g.U; u++ {
			for m := range cj.ops {
				g.emitirOp(m, u)
			}
			if g.mem {
				g.guardarSalidas(u)
			} else {
				// Estado en registros: las salidas de la copia van ya a su casa. Quedan libres los
				// registros de siempre y las casas de las copias siguientes cuya entrada no se usa.
				g.moverParalelo(u)
				g.libres = g.base
				for u2 := u + 1; u2 < g.U; u2++ {
					for k, v := range g.entradas {
						if g.ultimo[v] < 0 {
							g.soltar(g.casa[u2][k])
						}
					}
				}
			}
			if g.fallo {
				return false
			}
		}
	} else {
		// Los parámetros de la repetición se cargan una vez para todas las copias (si sobra algún
		// registro: hacen falta además dos temporales por copia) y se sueltan tras su último uso.
		var preParam []int32
		if g.U > 1 && g.preParam {
			for v := range cj.vals {
				if cj.vals[v].t == vParam && g.ultimo[v] >= 0 && bits.OnesCount32(g.libres) > g.U+1 {
					r := g.pedir()
					g.a.ldrQ(r, xPar, int(cj.vals[v].k)*16)
					g.izado[int32(v)] = r
					preParam = append(preParam, int32(v))
				}
			}
		}
		for m := range cj.ops {
			for u := 0; u < g.U; u++ {
				g.emitirOp(m, u)
			}
			for _, v := range preParam {
				if r, ok := g.izado[v]; ok && g.ultimo[v] == int32(m) {
					delete(g.izado, v)
					g.soltar(r)
				}
			}
			if g.fallo {
				return false
			}
		}
		for _, v := range preParam {
			if r, ok := g.izado[v]; ok {
				delete(g.izado, v)
				g.soltar(r)
			}
		}
		if g.modo == modoUno || g.mem {
			for u := 0; u < g.U; u++ {
				g.guardarSalidas(u)
			}
		} else if !g.sinMover {
			g.moverParalelo(g.todas()...)
		}
	}
	if g.fallo {
		return false
	}
	if g.modo != modoUno {
		g.libres = g.base
	}
	return true
}

func (g *genJIT) todas() []int {
	us := make([]int, g.U)
	for u := range us {
		us[u] = u
	}
	return us
}

// bucleRotado emite el bucle de repeticiones (estado en registros) sin mover las salidas a su casa en cada
// vuelta cuando caen en las casas cambiadas de sitio (una permutación, como el cambio de lado de una red
// de Feistel): el cuerpo se repite con las casas permutadas hasta que vuelven a su sitio, sin una sola
// copia de registros. Si se sale del bucle a mitad del ciclo, las copias se hacen fuera del camino caliente.
func (g *genJIT) bucleRotado(eRep int) bool {
	a := &g.a
	casa0 := g.casa
	type salidaPend struct {
		e    int
		casa [][]int
	}
	var pend []salidaPend
	avanzar := func() {
		if g.paso != 0 {
			a.addX(xPar, xPar, xPaso)
		}
		a.addI(xRep, xRep, 1)
		a.cmpX(xRep, xReps)
	}
	// moverA mueve el estado de las casas c a las de casa0.
	moverA := func(c [][]int) {
		g.casa = casa0
		for u := 0; u < g.U; u++ {
			for k := 0; k < g.D; k++ {
				g.reg[u][g.salidas[k]] = int8(c[u][k])
			}
		}
		g.libres = g.base
		g.moverParalelo(g.todas()...)
		g.libres = g.base
	}
	for i := 0; ; i++ {
		g.sinMover = true
		ok := g.cuerpo()
		g.sinMover = false
		if !ok {
			return false
		}
		// ¿Las salidas caen en las mismas casas (cada una en una distinta)?
		nueva := make([][]int, g.U)
		perm := true
		for u := 0; u < g.U; u++ {
			nueva[u] = make([]int, g.D)
			var en, sal uint32
			for k := 0; k < g.D; k++ {
				r := int(g.reg[u][g.salidas[k]])
				if r < 0 {
					return false
				}
				nueva[u][k] = r
				en |= 1 << g.casa[u][k]
				if sal&(1<<r) != 0 {
					perm = false
				}
				sal |= 1 << r
			}
			perm = perm && en == sal
		}
		if !perm || i == 3 {
			// No es una permutación (o tarda demasiado en volver): copias a casa0 en cada vuelta.
			moverA(nueva)
			avanzar()
			a.bc(cLE, eRep)
			break
		}
		avanzar()
		vuelta := true
		for u := range nueva {
			for k := range nueva[u] {
				vuelta = vuelta && nueva[u][k] == casa0[u][k]
			}
		}
		if vuelta {
			a.bc(cLE, eRep)
			break
		}
		e := a.nueva()
		a.bc(cGT, e)
		pend = append(pend, salidaPend{e, nueva})
		g.casa = nueva
	}
	g.casa = casa0
	if len(pend) > 0 {
		fin := a.nueva()
		a.b(fin)
		for _, p := range pend {
			a.fijar(p.e)
			moverA(p.casa)
			a.b(fin)
		}
		a.fijar(fin)
	}
	g.casa = casa0
	return !g.fallo
}

// epilogo: devuelve en R0 si algún carril necesita el intérprete.
func (g *genJIT) epilogo() {
	a := &g.a
	if g.resc >= 0 {
		a.addpD(g.resc, g.resc)
		a.fmovXD(0, g.resc)
	} else {
		a.movImm(0, 0)
	}
	a.w(0xD65F03C0) // ret
}

// generar emite la función completa. Devuelve falso si no hay registros suficientes.
func (g *genJIT) generar(nIzar int, orden []int32) bool {
	if g.modo == modoCiclos {
		return g.generarCiclos(nIzar, orden)
	}
	a := &g.a
	U, D := g.U, g.D
	if !g.preparar(nIzar, orden) {
		return false
	}
	eGrupo, eFin := a.nueva(), a.nueva()
	a.fijar(eGrupo)
	a.cmpX(xCarril, xFinC)
	a.bc(cHS, eFin)
	t := g.pedir()
	t2 := -1
	if g.cj.f32 {
		t2 = g.pedir()
	}
	for k := 0; k < D; k++ {
		a.ldrX(xT1, xEnt, 8*k)
		a.addX(xT1, xT1, xCarril)
		for u := 0; u < U; u++ {
			r := t
			if !g.mem {
				r = g.casa[u][k]
			}
			if g.cj.f32 {
				// Cuatro float64 (exactos en float32) a un registro .4S.
				a.ldrQ(t2, xT1, 32*u)
				a.v2(0x0E616800, r, t2) // FCVTN r.2S, t2.2D
				a.ldrQ(t2, xT1, 32*u+16)
				a.v2(0x4E616800, r, t2) // FCVTN2 r.4S, t2.2D
				if g.cj.i32 {
					a.v2(0x4EA1B800, r, r) // FCVTZS r.4S (enteros exactos)
				}
			} else {
				a.ldrQ(r, xT1, 16*u)
			}
			g.guardarEstado(u, k, r)
		}
	}
	g.soltar(t)
	if t2 >= 0 {
		g.soltar(t2)
	}
	if g.modo == modoBucle {
		a.movX(xPar, xParBase)
		a.movImm(xRep, 1)
	}
	eRep := a.nueva()
	a.fijar(eRep)
	if g.modo == modoBucle && !g.mem && !g.seq && !jitSinRotar {
		if !g.bucleRotado(eRep) {
			return false
		}
	} else {
		if !g.cuerpo() {
			return false
		}
		if g.modo == modoBucle {
			if g.paso != 0 {
				a.addX(xPar, xPar, xPaso)
			}
			a.addI(xRep, xRep, 1)
			a.cmpX(xRep, xReps)
			a.bc(cLE, eRep)
		}
	}
	if g.modo == modoBucle {
		e := g.pedir()
		e2, e3 := -1, -1
		if g.cj.f32 {
			e2 = g.pedir()
		}
		if g.cj.i32 {
			e3 = g.pedir()
		}
		for k := 0; k < D; k++ {
			a.ldrX(xT1, xSal, 8*k)
			a.addX(xT1, xT1, xCarril)
			for u := 0; u < U; u++ {
				r := g.estado(u, k, e)
				if g.cj.i32 {
					a.v2(0x4E21D800, e3, r) // SCVTF e3.4S, r.4S
					r = e3
				}
				if g.cj.f32 {
					a.v2(0x0E617800, e2, r) // FCVTL e2.2D, r.2S
					a.strQ(e2, xT1, 32*u)
					a.v2(0x4E617800, e2, r) // FCVTL2 e2.2D, r.4S
					a.strQ(e2, xT1, 32*u+16)
				} else {
					a.strQ(r, xT1, 16*u)
				}
			}
		}
		g.soltar(e)
		if e2 >= 0 {
			g.soltar(e2)
		}
		if e3 >= 0 {
			g.soltar(e3)
		}
	}
	if g.cj.f32 {
		a.addI(xCarril, xCarril, 32*U)
	} else {
		a.addI(xCarril, xCarril, 16*U)
	}
	a.b(eGrupo)
	a.fijar(eFin)
	g.epilogo()
	if g.fallo {
		return false
	}
	return a.cerrar()
}

// ---------------------------------------------------------------- tramos con detección de ciclos

// Cada copia (dos carriles) avanza por su cuenta: cuando sus dos carriles terminan, carga el par de
// píxeles siguiente. Por carril se reproduce tramoCiclos: la ventana de Brent (lam, pot) solo depende
// de la repetición, porque todos los carriles de tramoCiclos empiezan juntos (la tortuga salta en las
// repeticiones 2^k - 1, y lam = rep - 2^⌊log2 rep⌋ + 1).

// generarCiclos emite la función de un tramo con detección de ciclos.
//
// Casi todas las repeticiones no tienen nada que contabilizar: ningún carril activo coincide con su
// tortuga y ninguna copia llega a un suceso (ventana de Brent, parada pendiente o última repetición).
// Como las repeticiones de todas las copias avanzan juntas, basta una cuenta atrás común hasta el
// próximo suceso y una comparación con la tortuga por copia; la contabilidad completa solo se hace en
// las copias que la necesitan.
func (g *genJIT) generarCiclos(nIzar int, orden []int32) bool {
	a := &g.a
	U := g.U
	if U > len(xRepCopia) || !g.preparar(nIzar, orden) {
		return false
	}
	eFin, eBucle, eLento := a.nueva(), a.nueva(), a.nueva()
	a.movImm(xActivos, 0)
	a.movImm(xAltos, 0)
	for u := 0; u < U; u++ {
		eSig := a.nueva()
		g.rellenar(u, eSig, eFin, true)
		a.fijar(eSig)
		g.calcularSuceso(u)
	}
	a.cbz(xActivos, eFin)
	g.calcularCuenta()
	a.fijar(eBucle)
	if !g.cuerpo() {
		return false
	}
	for u := 0; u < U; u++ {
		a.addI(xRepCopia[u], xRepCopia[u], 1)
	}
	acc := g.pedir()
	for u := 0; u < U; u++ {
		eq := g.coincidencias(u)
		if u == 0 {
			a.vmov(acc, eq)
		} else {
			a.v3(vORR, acc, acc, eq)
		}
		g.soltar(eq)
	}
	a.addpD(acc, acc)
	a.fmovXD(xT1, acc)
	g.soltar(acc)
	a.cbnz(xT1, eLento)
	a.subsI(xCuenta, xCuenta, 1)
	a.bc(cNE, eBucle)
	a.fijar(eLento)
	for u := 0; u < U; u++ {
		eHacer, eSig := a.nueva(), a.nueva()
		a.ldrX(xT2, xScr, g.offSuceso(u))
		a.cmpX(xRepCopia[u], xT2)
		a.bc(cEQ, eHacer)
		eq := g.coincidencias(u)
		a.addpD(eq, eq)
		a.fmovXD(xT1, eq)
		g.soltar(eq)
		a.cbz(xT1, eSig)
		a.fijar(eHacer)
		g.contabilidad(u, eFin)
		g.calcularSuceso(u)
		a.fijar(eSig)
		if g.fallo {
			return false
		}
	}
	g.calcularCuenta()
	a.b(eBucle)
	a.fijar(eFin)
	g.epilogo()
	if g.fallo {
		return false
	}
	return a.cerrar()
}

// coincidencias devuelve un registro con los carriles activos de la copia u cuyo estado es igual
// (bit a bit) al de la tortuga.
func (g *genJIT) coincidencias(u int) int {
	a := &g.a
	eq, t, e := g.pedir(), g.pedir(), g.pedir()
	if len(g.vigilar) == 0 {
		a.v3(vEOR, eq, eq, eq)
		a.v2(vNOT, eq, eq)
	}
	for i, s := range g.vigilar {
		a.ldrQ(t, xScr, g.offTort(u, s))
		r := g.estado(u, s, e)
		if i == 0 {
			a.v3(vCMEQ, eq, r, t)
		} else {
			a.v3(vCMEQ, t, r, t)
			a.v3(vAND, eq, eq, t)
		}
	}
	a.ldrQ(t, xScr, g.offInact(u))
	a.v3(vBIC, eq, eq, t)
	g.soltar(t)
	g.soltar(e)
	return eq
}

// calcularSuceso guarda la próxima repetición de la copia u en la que hay algo que contabilizar: la
// siguiente ventana de Brent (rep + 1 potencia de 2), la última repetición o una parada pendiente.
func (g *genJIT) calcularSuceso(u int) {
	a := &g.a
	rep := xRepCopia[u]
	a.addI(xT1, rep, 1)
	a.clz(xT1, xT1)
	a.movImm(xT2, 64)
	a.subX(xT2, xT2, xT1)
	a.movImm(xT1, 1)
	a.lslv(xT1, xT1, xT2)
	a.subI(xT1, xT1, 1)
	// La última repetición, salvo en las copias paradas (rep enorme).
	a.cmpX(rep, xReps)
	a.csel(xT2, xReps, xT1, cLO)
	a.cmpX(xT2, xT1)
	a.csel(xT1, xT2, xT1, cLO)
	for l := 0; l < 2; l++ {
		eNo := a.nueva()
		a.ldrX(xT2, xScr, g.offAlto(u, l))
		a.cbz(xT2, eNo)
		a.cmpX(xT2, xT1)
		a.csel(xT1, xT2, xT1, cLO)
		a.fijar(eNo)
	}
	a.strX(xT1, xScr, g.offSuceso(u))
}

// calcularCuenta pone en xCuenta las repeticiones que faltan hasta el primer suceso de alguna copia.
func (g *genJIT) calcularCuenta() {
	a := &g.a
	for u := 0; u < g.U; u++ {
		a.ldrX(xT1, xScr, g.offSuceso(u))
		a.subX(xT1, xT1, xRepCopia[u])
		if u == 0 {
			a.movX(xCuenta, xT1)
		} else {
			a.cmpX(xT1, xCuenta)
			a.csel(xCuenta, xT1, xCuenta, cLO)
		}
	}
}

// rellenar carga en la copia u el par siguiente (si queda) y sigue en eSig; si no queda, la copia se
// queda parada y, si era la última activa, se sale por eFin.
func (g *genJIT) rellenar(u, eSig, eFin int, inicial bool) {
	a := &g.a
	rep := xRepCopia[u]
	eParada := a.nueva()
	a.cmpX(xCarril, xFinC)
	a.bc(cHS, eParada)
	a.strX(xCarril, xScr, g.offPar(u))
	t := g.pedir()
	for k := 0; k < g.D; k++ {
		a.ldrX(xT1, xEnt, 8*k)
		a.addX(xT1, xT1, xCarril)
		r := t
		if !g.mem {
			r = g.casa[u][k]
		}
		a.ldrQ(r, xT1, 0)
		g.guardarEstado(u, k, r)
		a.strQ(r, xScr, g.offTort(u, k))
	}
	a.v3(vEOR, t, t, t)
	a.strQ(t, xScr, g.offHecho(u))
	a.strQ(t, xScr, g.offInact(u))
	a.strX(xZR, xScr, g.offAlto(u, 0))
	a.strX(xZR, xScr, g.offAlto(u, 1))
	a.movImm(rep, 0)
	a.addI(xCarril, xCarril, 16)
	if inicial {
		a.addI(xActivos, xActivos, 1)
	}
	a.b(eSig)
	a.fijar(eParada)
	// Copia parada: todos sus carriles retirados e inactivos, y una repetición que nunca llega al
	// final ni a una ventana de Brent.
	a.v3(vEOR, t, t, t)
	a.v2(vNOT, t, t)
	a.strQ(t, xScr, g.offHecho(u))
	a.strQ(t, xScr, g.offInact(u))
	a.strX(xZR, xScr, g.offAlto(u, 0))
	a.strX(xZR, xScr, g.offAlto(u, 1))
	a.movImm(rep, 1<<62)
	g.soltar(t)
	if !inicial {
		a.subI(xActivos, xActivos, 1)
		a.cbz(xActivos, eFin)
	}
	a.b(eSig)
}

// retirar guarda en la salida los carriles de la máscara mask de la copia u.
func (g *genJIT) retirar(u, mask int) {
	a := &g.a
	t, e := g.pedir(), g.pedir()
	a.ldrX(xT2, xScr, g.offPar(u))
	for k := 0; k < g.D; k++ {
		a.ldrX(xT1, xSal, 8*k)
		a.addX(xT1, xT1, xT2)
		a.ldrQ(t, xT1, 0)
		a.v3(vBIT, t, g.estado(u, k, e), mask)
		a.strQ(t, xT1, 0)
	}
	for _, off := range []int{g.offHecho(u), g.offInact(u)} {
		a.ldrQ(t, xScr, off)
		a.v3(vORR, t, t, mask)
		a.strQ(t, xScr, off)
	}
	g.soltar(t)
	g.soltar(e)
}

// contabilidad emite, detrás de cada repetición de la copia u, lo que hace tramoCiclos con cada
// carril: paradas pendientes, comparación exacta con la tortuga, extrapolación de los contadores,
// fin de las repeticiones y salto de la tortuga.
func (g *genJIT) contabilidad(u, eFin int) {
	a := &g.a
	rep := xRepCopia[u]
	eSig := a.nueva()
	R := g.pedir() // carriles que se retiran en esta repetición
	a.v3(vEOR, R, R, R)
	a.movImm(xMarca, 0)

	// Paradas pendientes que llegan.
	eSinAltos := a.nueva()
	a.cbz(xAltos, eSinAltos)
	for l := 0; l < 2; l++ {
		eNo := a.nueva()
		a.ldrX(xT2, xScr, g.offAlto(u, l))
		a.cmpX(xT2, rep)
		a.bc(cNE, eNo)
		mk := g.pedir()
		lo, hi := uint64(0), uint64(0)
		if l == 0 {
			lo = ^uint64(0)
		} else {
			hi = ^uint64(0)
		}
		a.ldrLit(mk, lo, hi)
		a.v3(vORR, R, R, mk)
		g.soltar(mk)
		a.strX(xZR, xScr, g.offAlto(u, l))
		a.subI(xAltos, xAltos, 1)
		a.movImm(xMarca, 1)
		a.fijar(eNo)
	}
	a.fijar(eSinAltos)

	// ¿Algún carril activo ha vuelto al estado de la tortuga?
	eq, t, e := g.pedir(), g.pedir(), g.pedir()
	if len(g.vigilar) == 0 {
		a.v3(vEOR, eq, eq, eq)
		a.v2(vNOT, eq, eq)
	}
	for i, s := range g.vigilar {
		a.ldrQ(t, xScr, g.offTort(u, s))
		r := g.estado(u, s, e)
		if i == 0 {
			a.v3(vCMEQ, eq, r, t)
		} else {
			a.v3(vCMEQ, t, r, t)
			a.v3(vAND, eq, eq, t)
		}
	}
	a.ldrQ(t, xScr, g.offInact(u))
	a.v3(vBIC, eq, eq, t)
	a.addpD(t, eq)
	a.fmovXD(xT1, t)
	g.soltar(t)
	g.soltar(e)
	eSinCiclo := a.nueva()
	a.cbz(xT1, eSinCiclo)
	{
		// lam = rep - 2^⌊log2 rep⌋ + 1; resto = reps - rep; ciclos = resto / lam; izq = resto % lam.
		a.clz(xT1, rep)
		a.movImm(xT2, 1<<63)
		a.lsrv(xT2, xT2, xT1)
		a.subX(xT2, rep, xT2)
		a.addI(xT2, xT2, 1)
		a.subX(xT1, xReps, rep)
		a.sdiv(xT3, xT1, xT2)
		a.msub(xT1, xT3, xT2, xT1)
		if len(g.contad) > 0 {
			fc, t1, t2, e := g.pedir(), g.pedir(), g.pedir(), g.pedir()
			a.scvtfD(fc, xT3)
			a.dupD(fc, fc)
			for _, s := range g.contad {
				c := g.estado(u, s, e)
				a.ldrQ(t1, xScr, g.offTort(u, s))
				a.v3(vFSUB, t1, c, t1)
				a.vmov(t2, c)
				a.v3(vFMLA, t2, t1, fc) // S + (S - tort)*ciclos, fusionado como en Go
				a.v3(vBIT, c, t2, eq)
				g.guardarEstado(u, s, c)
			}
			g.soltar(fc)
			g.soltar(t1)
			g.soltar(t2)
			g.soltar(e)
		}
		eAlto := a.nueva()
		a.cbnz(xT1, eAlto)
		a.v3(vORR, R, R, eq)
		a.movImm(xMarca, 1)
		a.b(eSinCiclo)
		a.fijar(eAlto)
		a.addX(xT1, rep, xT1)
		for l := 0; l < 2; l++ {
			eNo := a.nueva()
			a.umov(xT2, eq, l)
			a.cbz(xT2, eNo)
			a.strX(xT1, xScr, g.offAlto(u, l))
			a.addI(xAltos, xAltos, 1)
			a.fijar(eNo)
		}
		t := g.pedir()
		a.ldrQ(t, xScr, g.offInact(u))
		a.v3(vORR, t, t, eq)
		a.strQ(t, xScr, g.offInact(u))
		g.soltar(t)
	}
	a.fijar(eSinCiclo)
	g.soltar(eq)

	// Última repetición: se retiran todos los que queden.
	eNoFin := a.nueva()
	a.cmpX(rep, xReps)
	a.bc(cNE, eNoFin)
	h := g.pedir()
	a.ldrQ(h, xScr, g.offHecho(u))
	a.v2(vNOT, h, h)
	a.v3(vORR, R, R, h)
	g.soltar(h)
	a.movImm(xMarca, 1)
	a.fijar(eNoFin)

	// Retirada y, si la copia ha terminado, relleno.
	eTort := a.nueva()
	a.cbz(xMarca, eTort)
	g.retirar(u, R)
	h = g.pedir()
	a.ldrQ(h, xScr, g.offHecho(u))
	a.umov(xT1, h, 0)
	a.umov(xT2, h, 1)
	g.soltar(h)
	a.andX(xT1, xT1, xT2)
	a.cbz(xT1, eTort)
	g.soltar(R)
	g.rellenar(u, eSig, eFin, false)
	R = -1

	// Ventana de Brent: la tortuga salta a la liebre cuando rep + 1 es potencia de 2.
	a.fijar(eTort)
	if R >= 0 {
		g.soltar(R)
	}
	a.addI(xT1, rep, 1)
	a.tst(rep, xT1)
	a.bc(cNE, eSig)
	e = g.pedir()
	for k := 0; k < g.D; k++ {
		a.strQ(g.estado(u, k, e), xScr, g.offTort(u, k))
	}
	g.soltar(e)
	a.fijar(eSig)
}
