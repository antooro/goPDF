package render

import (
	"math"
	"slices"
)

// Fusión de plantillas parecidas.
//
// Un programa largo puede alternar sin orden fijo unos pocos pasos que solo se diferencian en de dónde sale
// algún operando (k·x + c en unos, x·x + c en otros). Cada cambio de paso corta el bucle y deja miles de tramos
// de una o dos vueltas. Si las plantillas tienen el mismo esqueleto (las mismas operaciones en el mismo orden y
// las mismas salidas), se funden en una: cada operando que cambia se elige con una selección cuya condición es
// un parámetro de la repetición. El resultado es el mismo y la secuencia entera vuelve a ser un solo tramo.
//
// Lo mismo si en un sitio unas suman y otras hacen un xor: se hacen las dos cosas y se elige. Y como x and 2^n - 1
// es x mod 2^n si x no es negativo, antes se pasan a restos las máscaras en las que eso está demostrado.

// maxElegir: selecciones que puede añadir una fusión; con más, no compensa.
const maxElegir = 4

// leeOperandos dice si la instrucción lee b y c (a la leen todas).
func leeOperandos(op psOp) (b, c bool) {
	switch op {
	case opSel:
		return true, true
	case opDifundir, opConst, opEntrada:
		return false, false
	}
	return psAridad(op) == 2, false
}

func mismoEsqueleto(p, q *plantillaPS) bool {
	if p.nIn != q.nIn || len(p.instr) != len(q.instr) || !slices.Equal(p.salidas, q.salidas) || !slices.Equal(p.tiposOut, q.tiposOut) {
		return false
	}
	for i := range p.instr {
		a, b := &p.instr[i], &q.instr[i]
		if a.d != b.d || (a.op != b.op || a.tp != b.tp) && !(barata(a) && barata(b)) {
			return false
		}
	}
	return true
}

// barata: una operación de dos operandos que sale a cuenta hacer aunque quizá no se use.
func barata(in *instrPS) bool {
	switch in.op {
	case psAdd, psSub:
		return true
	case psAnd, psOr, psXor:
		return in.tp == tpInt
	}
	return false
}

// formaFundida: la plantilla común de un grupo y cómo sacar sus parámetros de los de cada miembro.
type formaFundida struct {
	p *plantillaPS
	// de[m][q]: de qué parámetro del miembro m sale el parámetro q de la fundida; -1 si no lo usa (vale
	// cualquiera), siNo si es la condición de una selección y vale 0, siSi si vale 1.
	de [][]int32
}

const (
	noUsado = -1
	siNo    = -2
	siSi    = -3
)

// fundirGrupo construye la plantilla común de g (todas con el mismo esqueleto), o nil si no compensa.
func fundirGrupo(g []*plantillaPS) *formaFundida {
	f := &formaFundida{de: make([][]int32, len(g))}
	base := g[0]
	n := &plantillaPS{nIn: base.nIn, tiposOut: base.tiposOut}
	reg := make([]int32, base.nReg) // registro de los miembros -> registro de la fundida
	for i := 0; i < base.nIn; i++ {
		reg[i] = int32(i)
	}
	sig := int32(base.nIn)
	param := func(de []int32) int32 {
		for q := range f.de[0] {
			igual := true
			for m := range g {
				igual = igual && f.de[m][q] == de[m]
			}
			if igual {
				return -int32(q + 1)
			}
		}
		for m := range g {
			f.de[m] = append(f.de[m], de[m])
		}
		return -int32(len(f.de[0]))
	}
	elegidas := 0
	operando := func(campo func(in *instrPS) int32, i int) int32 {
		ops := make([]int32, len(g))
		for m, p := range g {
			ops[m] = campo(&p.instr[i])
		}
		// Primero los miembros que usan un parámetro; encima, una selección por cada registro distinto.
		var act int32
		hay := false
		de := make([]int32, len(g))
		for m, o := range ops {
			de[m] = noUsado
			if o < 0 {
				de[m] = -o - 1
				hay = true
			}
		}
		if hay {
			act = param(de)
		}
		var vistos []int32
		for _, o := range ops {
			if o < 0 || slices.Contains(vistos, o) {
				continue
			}
			vistos = append(vistos, o)
			if !hay {
				act, hay = reg[o], true
				continue
			}
			cond := make([]int32, len(g))
			for m := range g {
				cond[m] = siNo
				if ops[m] == o {
					cond[m] = siSi
				}
			}
			n.instr = append(n.instr, instrPS{op: opSel, d: sig, a: param(cond), b: reg[o], c: act})
			act = sig
			sig++
			elegidas++
		}
		return act
	}
	for i := range base.instr {
		in := base.instr[i]
		conB, conC := leeOperandos(in.op)
		in.a = operando(func(in *instrPS) int32 { return in.a }, i)
		if conB {
			in.b = operando(func(in *instrPS) int32 { return in.b }, i)
		}
		if conC {
			in.c = operando(func(in *instrPS) int32 { return in.c }, i)
		}
		// El intérprete solo admite un parámetro en a en opDifundir: si en unos es un parámetro y en otros un
		// registro, siempre queda una selección (un registro). Un parámetro en todos ya estaba en todos.
		d := in.d
		in.d = sig
		sig++
		n.instr = append(n.instr, in)
		act := in.d
		// Las demás operaciones que haya en este sitio, con los mismos operandos.
		hechas := []instrPS{in}
		for _, p := range g {
			o := p.instr[i]
			if slices.ContainsFunc(hechas, func(h instrPS) bool { return h.op == o.op && h.tp == o.tp }) {
				continue
			}
			cond := make([]int32, len(g))
			for m := range g {
				cond[m] = siNo
				if q := g[m].instr[i]; q.op == o.op && q.tp == o.tp {
					cond[m] = siSi
				}
			}
			otra := instrPS{op: o.op, tp: o.tp, d: sig, a: in.a, b: in.b}
			hechas = append(hechas, otra)
			n.instr = append(n.instr, otra, instrPS{op: opSel, d: sig + 1, a: param(cond), b: sig, c: act})
			act = sig + 1
			sig += 2
			elegidas++
		}
		reg[d] = act
	}
	if elegidas == 0 || elegidas > maxElegir {
		return nil
	}
	n.nReg = int(sig)
	for _, s := range base.salidas {
		n.salidas = append(n.salidas, reg[s])
	}
	// Relaciones con las entradas: no se afinan (solo sirven para buscar contadores).
	for range n.salidas {
		r := make([]uint8, n.nIn)
		for i := range r {
			r[i] = 2
		}
		n.rel = append(n.rel, r)
	}
	n.prepararPlan()
	f.p = n
	return f
}

// fundirInstancias devuelve la secuencia con las plantillas parecidas fundidas y las plantillas nuevas, o nil si no
// hay nada que fundir.
//
// Con porDivisor, los pasos que sacan restos por números distintos son plantillas distintas (el código nativo es mucho
// más rápido si el divisor es fijo en todo el tramo).
func fundirInstancias(inst []instanciaPS, porDivisor bool) ([]instanciaPS, []*plantillaPS) {
	type clave struct {
		p   *plantillaPS
		div uint64
	}
	var formas []*plantillaPS
	var divs []uint64
	num := map[clave]int{}
	cual := make([]int, len(inst)) // la forma de cada instancia
	partida := false               // una misma plantilla con varios divisores
	divisores := map[*plantillaPS][]int32{}
	for i, x := range inst {
		k := clave{p: x.p}
		if porDivisor {
			qs, ok := divisores[x.p]
			if !ok {
				for _, in := range x.p.instr {
					if in.op == psMod && in.b < 0 {
						qs = append(qs, -in.b-1)
					}
				}
				divisores[x.p] = qs
			}
			for _, q := range qs {
				k.div = mezclaH(k.div, math.Float64bits(x.params[q]))
			}
		}
		n, ok := num[k]
		if !ok {
			if len(formas) >= 64 {
				return nil, nil
			}
			n = len(formas)
			num[k] = n
			p := x.p
			if slices.Contains(formas, p) {
				c := *p
				p, partida = &c, true
			}
			formas, divs = append(formas, p), append(divs, k.div)
		}
		cual[i] = n
	}
	type sitio struct {
		f *formaFundida
		m int
	}
	destino := make([]sitio, len(formas))
	hecho := make([]bool, len(formas))
	var nuevas []*plantillaPS
	for i, p := range formas {
		if hecho[i] {
			continue
		}
		g, idx := []*plantillaPS{p}, []int{i}
		for k := i + 1; k < len(formas); k++ {
			if !hecho[k] && divs[i] == divs[k] && mismoEsqueleto(p, formas[k]) {
				g, idx = append(g, formas[k]), append(idx, k)
				hecho[k] = true
			}
		}
		if len(g) < 2 {
			continue
		}
		if f := fundirGrupo(g); f != nil {
			nuevas = append(nuevas, f.p)
			for m, k := range idx {
				destino[k] = sitio{f, m}
			}
		}
	}
	if nuevas == nil && !partida {
		return nil, nil
	}
	// Los parámetros que una repetición no usa llevan el último valor visto: así no ensanchan sus rangos.
	ult := map[*plantillaPS][]float64{}
	primero := func(f *formaFundida) []float64 {
		u := make([]float64, len(f.de[0]))
		falta := len(u)
		puesto := make([]bool, len(u))
		for i, x := range inst {
			d := destino[cual[i]]
			if d.f != f {
				continue
			}
			for q, o := range f.de[d.m] {
				if !puesto[q] && o != noUsado {
					puesto[q] = true
					falta--
					if o >= 0 {
						u[q] = x.params[o]
					}
				}
			}
			if falta == 0 {
				break
			}
		}
		return u
	}
	out := make([]instanciaPS, len(inst))
	var trozo []float64
	for i, x := range inst {
		d := destino[cual[i]]
		if d.f == nil {
			out[i] = instanciaPS{formas[cual[i]], x.params}
			continue
		}
		u, ok := ult[d.f.p]
		if !ok {
			u = primero(d.f)
			ult[d.f.p] = u
		}
		for q, o := range d.f.de[d.m] {
			switch {
			case o >= 0:
				u[q] = x.params[o]
			case o == siSi:
				u[q] = 1
			case o == siNo:
				u[q] = 0
			}
		}
		if len(trozo) < len(u) {
			trozo = make([]float64, max(1<<14, len(u)))
		}
		copy(trozo, u)
		out[i] = instanciaPS{d.f.p, trozo[:len(u):len(u)]}
		trozo = trozo[len(u):]
	}
	return out, nuevas
}

// mascarasARestos cambia x and 2^n - 1 por x mod 2^n donde los rangos demuestran que x es un entero que no es negativo
// (da lo mismo, y así los dos se funden). Si no cambia nada, devuelve inst.
func mascarasARestos(inst []instanciaPS, dom []float64) []instanciaPS {
	esMascara := func(in *instrPS) bool { return in.op == psAnd && in.tp == tpInt && in.a >= 0 && in.b < 0 }
	hay := false
	conocidas := []*plantillaPS{}
	for _, x := range inst {
		if !slices.Contains(conocidas, x.p) {
			if len(conocidas) >= 64 {
				return inst
			}
			conocidas = append(conocidas, x.p)
			hay = hay || slices.ContainsFunc(x.p.instr, func(in instrPS) bool { return esMascara(&in) })
		}
	}
	if !hay {
		return inst
	}
	type cambio struct {
		p      *plantillaPS
		cuales uint64
	}
	hechas := map[cambio]*plantillaPS{}
	nueva := func(p *plantillaPS, cuales uint64) *plantillaPS {
		if q := hechas[cambio{p, cuales}]; q != nil {
			return q
		}
		q := *p
		q.instr = slices.Clone(p.instr)
		for i := range q.instr {
			if cuales>>i&1 != 0 {
				q.instr[i].op, q.instr[i].tp = psMod, 0
			}
		}
		r := &q
		for _, c := range conocidas { // quizá ya había una igual
			if c.nIn == q.nIn && slices.Equal(c.instr, q.instr) && slices.Equal(c.salidas, q.salidas) && slices.Equal(c.tiposOut, q.tiposOut) {
				r = c
				break
			}
		}
		if r == &q {
			conocidas = append(conocidas, r)
		}
		hechas[cambio{p, cuales}] = r
		return r
	}
	S := make([]rango, len(dom)/2)
	for k := range S {
		S[k] = rangoDe(dom[2*k], dom[2*k+1], false)
	}
	out := make([]instanciaPS, len(inst))
	var R []rango
	for i, x := range inst {
		out[i] = x
		if len(S) != x.p.nIn {
			S = make([]rango, x.p.nIn)
		}
		R = append(R[:0], S...)
		var cuales uint64
		params := x.params
		for k := range x.p.instr {
			in := &x.p.instr[k]
			r := func(o int32) rango {
				if o >= 0 {
					return R[o]
				}
				v := x.params[-o-1]
				return rangoDe(v, v, v == math.Trunc(v))
			}
			var b, c rango
			conB, conC := leeOperandos(in.op)
			if conB {
				b = r(in.b)
			}
			if conC {
				c = r(in.c)
			}
			a := r(in.a)
			R = append(R, rangoOperacion(in.op, in.tp, a, b, c))
			if k >= 64 || !esMascara(in) || !a.ok || !a.ent || a.lo < 0 || a.hi >= 1<<52 {
				continue
			}
			m := x.params[-in.b-1]
			if m < 1 || m >= 1<<31 || m != math.Trunc(m) || int64(m)&(int64(m)+1) != 0 || usosParametro(x.p, in.b) != 1 {
				continue
			}
			if cuales == 0 {
				params = slices.Clone(params)
			}
			params[-in.b-1] = m + 1
			cuales |= 1 << k
		}
		if cuales != 0 {
			out[i] = instanciaPS{nueva(x.p, cuales), params}
		}
		N := make([]rango, len(x.p.salidas))
		for k, s := range x.p.salidas {
			N[k] = R[s]
		}
		S = N
	}
	return out
}

func usosParametro(p *plantillaPS, o int32) int {
	n := 0
	for i := range p.instr {
		in := &p.instr[i]
		conB, conC := leeOperandos(in.op)
		if in.a == o {
			n++
		}
		if conB && in.b == o {
			n++
		}
		if conC && in.c == o {
			n++
		}
	}
	return n
}

// partirExtremos separa la primera o la última repetición de los tramos largos en los que alguna condición de una
// selección solo cambia en ella: el resto se puede simplificar.
func partirExtremos(tramos []tramoPS) []tramoPS {
	var out []tramoPS
	for _, t := range tramos {
		np := len(t.periodo)
		if t.reps < 16 || t.constante {
			out = append(out, t)
			continue
		}
		primera, ultima := false, false
		for j, p := range t.periodo {
			for _, in := range p.instr {
				if in.op != opSel || in.a >= 0 {
					continue
				}
				q := -in.a - 1
				en := func(r int) bool { return t.params[r*np+j][q] != 0 }
				medio := true // igual en las de en medio
				for r := 2; r < t.reps-1 && medio; r++ {
					medio = en(r) == en(1)
				}
				if medio {
					primera = primera || en(0) != en(1)
					ultima = ultima || en(t.reps-1) != en(1)
				}
			}
		}
		trozo := func(a, b int) {
			n := t
			n.periodo, n.reps, n.params = slices.Clone(t.periodo), b-a, t.params[a*np:b*np]
			out = append(out, n)
		}
		a, b := 0, t.reps
		if primera {
			trozo(0, 1)
			a = 1
		}
		if ultima {
			b--
		}
		trozo(a, b)
		if ultima {
			trozo(b, t.reps)
		}
	}
	return out
}

// simplificar quita de las plantillas del tramo las selecciones cuya condición es un parámetro que no cambia en ninguna
// repetición, y lo que deja de usarse.
func (t *tramoPS) simplificar() {
	np := len(t.periodo)
	fijo := func(j int, o int32) (bool, bool) {
		q := -o - 1
		v := t.params[j][q] != 0
		for k := j + np; k < len(t.params); k += np {
			if (t.params[k][q] != 0) != v {
				return false, false
			}
		}
		return v, true
	}
	for j, p := range t.periodo {
		por := make([]int32, p.nReg) // registro -> el que vale lo mismo (o un parámetro)
		for i := range por {
			por[i] = int32(i)
		}
		ver := func(o int32) int32 {
			if o < 0 {
				return o
			}
			return por[o]
		}
		var instr []instrPS
		cambia := false
		for _, in := range p.instr {
			conB, conC := leeOperandos(in.op)
			in.a = ver(in.a)
			if conB {
				in.b = ver(in.b)
			}
			if conC {
				in.c = ver(in.c)
			}
			if in.op == opSel && in.a < 0 {
				if v, ok := fijo(j, in.a); ok {
					o := in.c
					if v {
						o = in.b
					}
					cambia = true
					if o >= 0 {
						por[in.d] = o
						continue
					}
					in = instrPS{op: opDifundir, d: in.d, a: o}
				}
			}
			instr = append(instr, in)
		}
		if !cambia {
			continue
		}
		vivo := make([]bool, p.nReg)
		for _, s := range p.salidas {
			vivo[ver(s)] = true
		}
		var quedan []instrPS
		for i := len(instr) - 1; i >= 0; i-- {
			in := instr[i]
			if !vivo[in.d] {
				continue
			}
			conB, conC := leeOperandos(in.op)
			for k, o := range [3]int32{in.a, in.b, in.c} {
				if o >= 0 && (k == 0 || k == 1 && conB || k == 2 && conC) {
					vivo[o] = true
				}
			}
			quedan = append(quedan, in)
		}
		slices.Reverse(quedan)
		n := &plantillaPS{nIn: p.nIn, tiposOut: p.tiposOut, rel: p.rel}
		num := make([]int32, p.nReg)
		for i := range p.nIn {
			num[i] = int32(i)
		}
		pon := func(o int32) int32 {
			if o < 0 {
				return o
			}
			return num[o]
		}
		for i, in := range quedan {
			conB, conC := leeOperandos(in.op)
			in.a = pon(in.a)
			if conB {
				in.b = pon(in.b)
			}
			if conC {
				in.c = pon(in.c)
			}
			num[in.d] = int32(p.nIn + i)
			in.d = num[in.d]
			n.instr = append(n.instr, in)
		}
		n.nReg = p.nIn + len(quedan)
		for _, s := range p.salidas {
			n.salidas = append(n.salidas, num[ver(s)])
		}
		n.prepararPlan()
		t.periodo[j] = n
	}
}

// mascaraPS: los bits de una condición como máscara (para el código nativo).
func mascaraPS(v float64) float64 {
	if v != 0 {
		return math.Float64frombits(^uint64(0))
	}
	return 0
}
