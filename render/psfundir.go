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
		if a.op != b.op || a.tp != b.tp || a.d != b.d {
			return false
		}
	}
	return true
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
		reg[in.d] = sig
		in.d = sig
		sig++
		n.instr = append(n.instr, in)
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
func fundirInstancias(inst []instanciaPS) ([]instanciaPS, []*plantillaPS) {
	var formas []*plantillaPS
	cual := map[*plantillaPS]int{}
	for _, x := range inst {
		if _, ok := cual[x.p]; !ok {
			if len(formas) >= 64 {
				return nil, nil
			}
			cual[x.p] = len(formas)
			formas = append(formas, x.p)
		}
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
			if !hecho[k] && mismoEsqueleto(p, formas[k]) {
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
	if nuevas == nil {
		return nil, nil
	}
	// Los parámetros que una repetición no usa llevan el último valor visto: así no ensanchan sus rangos.
	ult := map[*plantillaPS][]float64{}
	primero := func(f *formaFundida) []float64 {
		u := make([]float64, len(f.de[0]))
		falta := len(u)
		puesto := make([]bool, len(u))
		for _, x := range inst {
			d := destino[cual[x.p]]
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
		d := destino[cual[x.p]]
		if d.f == nil {
			out[i] = x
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

// mascaraPS: los bits de una condición como máscara (para el código nativo).
func mascaraPS(v float64) float64 {
	if v != 0 {
		return math.Float64frombits(^uint64(0))
	}
	return 0
}
