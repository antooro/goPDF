package render

import "math"

// Restos perezosos.
//
// En un tramo que se repite, un resto x mod k (k fijo) cuyo valor solo se usa para sumar, multiplicar o
// sacar otra vez el resto módulo k no necesita estar en [0, k): basta un representante congruente. El
// código nativo lo deja entonces en [0, 2k), con un cociente que puede quedarse corto en uno (ver
// restoPerezosoI32): una instrucción menos por resto. Al acabar el tramo, las casillas del estado que
// pueden llevar un representante se corrigen (v >= k: v - k), lo que exige que su valor verdadero esté
// siempre en [0, k) (según el análisis de rangos) y el del representante en [0, 2k).

// planPerezoso: qué restos de cada plantilla del periodo se dejan perezosos y qué casillas se corrigen.
type planPerezoso struct {
	k        float64
	perez    [][]bool // [plantilla][instrucción]
	corregir []int
}

// planPerezoso decide los restos perezosos del tramo (nil si no hay ninguno o no se puede). ent son los
// rangos del estado al entrar y fuera los del estado al salir, con los restos exactos.
func (t *tramoPS) planPerezoso(ent, fuera []rango) *planPerezoso {
	// Con detección de ciclos se comparan estados: un representante no vale.
	if t.reps <= 1 || t.constante && len(t.vigilar) > 0 {
		return nil
	}
	np := len(t.periodo)
	fijo := func(j, q int) (float64, bool) {
		if t.constante {
			return t.params[j][q], true
		}
		v := t.params[j][q]
		for r := 1; r < t.reps; r++ {
			if math.Float64bits(t.params[r*np+j][q]) != math.Float64bits(v) {
				return 0, false
			}
		}
		return v, true
	}
	// El divisor: el más frecuente entre los fijos, enteros, de 2 a 2^15 (para que (2k)² quepa en 32 bits).
	cuenta := map[float64]int{}
	divisor := func(j int, in instrPS) (float64, bool) {
		if in.op != psMod || in.a < 0 || in.b >= 0 {
			return 0, false
		}
		k, ok := fijo(j, int(-in.b-1))
		// (Los de una potencia de dos ya son una sola instrucción.)
		return k, ok && k >= 2 && k < 1<<15 && k == math.Trunc(k) && int64(k)&(int64(k)-1) != 0
	}
	for j, p := range t.periodo {
		for _, in := range p.instr {
			if k, ok := divisor(j, in); ok {
				cuenta[k]++
			}
		}
	}
	k, n := 0.0, 0
	for d, c := range cuenta {
		if c > n || c == n && d < k {
			k, n = d, c
		}
	}
	if n == 0 {
		return nil
	}
	esModK := func(j int, in instrPS) bool { d, ok := divisor(j, in); return ok && d == k }
	salidaOK := func(i int) bool {
		if i >= len(fuera) {
			return false
		}
		r := fuera[i]
		return r.ok && r.ent && r.lo >= 0 && r.hi < k
	}
	// sc[j][r]: el registro r de la plantilla j solo se usa por su resto módulo k (punto fijo mayor:
	// se parte de todos y se quitan los que tienen un uso que no lo permite).
	sc := make([][]bool, np)
	for j, p := range t.periodo {
		sc[j] = make([]bool, p.nReg)
		for r := range sc[j] {
			sc[j][r] = true
		}
	}
	for cambio := true; cambio; {
		cambio = false
		for j, p := range t.periodo {
			quitar := func(v int32) {
				if v >= 0 && sc[j][v] {
					sc[j][v] = false
					cambio = true
				}
			}
			for _, in := range p.instr {
				switch {
				case in.op == psAdd || in.op == psMul:
					if !sc[j][in.d] {
						quitar(in.a)
						quitar(in.b)
					}
				case in.op == opSel && in.a < 0:
					// Elige entre dos valores sin mirarlos.
					if !sc[j][in.d] {
						quitar(in.b)
						quitar(in.c)
					}
				case esModK(j, in):
					// El resto de un representante es el mismo.
				default:
					// Cualquier otro uso (también los operandos que la instrucción no lee: es más prudente).
					quitar(in.a)
					quitar(in.b)
					quitar(in.c)
				}
			}
			sig := (j + 1) % np
			for i, v := range p.salidas {
				if i >= len(sc[sig]) || i >= t.periodo[sig].nIn || !sc[sig][i] || j == np-1 && !salidaOK(i) {
					quitar(v)
				}
			}
		}
	}
	pp := &planPerezoso{k: k, perez: make([][]bool, np)}
	hay := false
	for j, p := range t.periodo {
		pp.perez[j] = make([]bool, len(p.instr))
		for i, in := range p.instr {
			if esModK(j, in) && sc[j][in.d] {
				pp.perez[j][i] = true
				hay = true
			}
		}
	}
	if !hay {
		return nil
	}
	_, fueraP := t.rangosTramo(ent, pp)
	for i := range fueraP {
		if !salidaOK(i) {
			continue
		}
		// Una sola resta deja el valor en [0, k) si el representante está en [0, 2k).
		if r := fueraP[i]; !r.ok || !r.ent || r.lo < 0 || r.hi >= 2*k {
			return nil
		}
		pp.corregir = append(pp.corregir, i)
	}
	return pp
}

// girarPerezoso: si el tramo no admite restos perezosos tal como está, prueba a girar el periodo. Con
// P = A·B (A las s primeras plantillas), P^n = A·(B·A)^(n-1)·B: el bucle de en medio acaba tras A, en otro
// punto del cálculo, donde quizá todo el estado se pueda corregir. Devuelve las tres partes (o nil).
func (t *tramoPS) girarPerezoso(ent []rango) []tramoPS {
	np := len(t.periodo)
	if t.reps < 3 || np < 2 || len(t.contadores) > 0 || len(t.vigilar) > 0 {
		return nil
	}
	for s := 1; s < np; s++ {
		partes := t.girar(s)
		_, rgA := partes[0].rangosTramo(ent, nil)
		_, fuera := partes[1].rangosTramo(rgA, nil)
		if partes[1].planPerezoso(rgA, fuera) != nil {
			return partes
		}
	}
	return nil
}

// girar parte el tramo en A (las s primeras plantillas, una vez), (B·A) repetido reps-1 veces y B (una
// vez). Los parámetros de cada repetición de B·A son los de las plantillas s..s+np-1 seguidas.
func (t *tramoPS) girar(s int) []tramoPS {
	np := len(t.periodo)
	nuevo := func(periodo []*plantillaPS, reps int, constante bool, params [][]float64) tramoPS {
		n := tramoPS{periodo: periodo, reps: reps, constante: constante, params: params}
		n.nEstado = periodo[0].nIn
		for _, p := range periodo {
			n.nEstado = max(n.nEstado, p.nIn, len(p.salidas))
		}
		return n
	}
	giro := append(append([]*plantillaPS(nil), t.periodo[s:]...), t.periodo[:s]...)
	var pA, pM, pB [][]float64
	if t.constante {
		pA = t.params[:s]
		pM = append(append([][]float64(nil), t.params[s:np]...), t.params[:s]...)
		pB = t.params[s:np]
	} else {
		pA = t.params[:s]
		pM = t.params[s : s+(t.reps-1)*np]
		pB = t.params[(t.reps-1)*np+s : t.reps*np]
	}
	return []tramoPS{
		nuevo(t.periodo[:s], 1, false, pA),
		nuevo(giro, t.reps-1, t.constante, pM),
		nuevo(t.periodo[s:], 1, false, pB),
	}
}
