package render

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
)

// variante elige una de varias escrituras equivalentes.
func variante(r *rand.Rand, v ...string) string { return v[r.Intn(len(v))] }

// programaMezcla genera un programa largo que alterna sin orden pasos parecidos, cada uno escrito de una forma
// distinta, y dice en cuántos tramos como mucho debería quedar el grueso.
func programaMezcla(r *rand.Rand, clase, reps int) string {
	var b strings.Builder
	b.WriteString("{ ")
	switch clase {
	case 0: // aritmética modular: y, x -> x, (k·x | x·x | x·y) + c + y mod p
		p := []int{97, 3163, 1009, 181}[r.Intn(4)]
		b.WriteString("cvi exch cvi exch ")
		for i := 0; i < reps; i++ {
			switch r.Intn(3) {
			case 0:
				fmt.Fprintf(&b, "dup %d mul ", r.Intn(p))
			case 1:
				b.WriteString(variante(r, "dup dup mul ", "dup 0 index mul ", "1 copy dup mul "))
			case 2:
				b.WriteString("2 copy mul ")
			}
			fmt.Fprintf(&b, "%d %s %s add %d mod ", r.Intn(p), variante(r, "add", "exch add", "neg sub"), variante(r, "3 -1 roll", "3 2 roll"), p)
		}
	case 1: // iteración cuadrática con condición (a, b fijos)
		b.WriteString("0 0 0 ") // cx cy n x y
		for i := 0; i < reps; i++ {
			b.WriteString("2 copy dup mul exch dup mul add ")
			cuerpo := variante(r, "2 copy mul 2 mul ", "2 copy mul dup add ", "2 copy mul 2 exch mul ") +
				"3 1 roll " + variante(r, "dup mul exch dup mul exch sub ", "dup mul exch dup mul sub neg ") +
				"4 index add exch 3 index add 3 -1 roll " + variante(r, "1 add ", "-1 sub ", "1 exch add ") + "3 1 roll "
			switch r.Intn(4) {
			case 0:
				fmt.Fprintf(&b, "4 lt { %s} if ", cuerpo)
			case 1:
				fmt.Fprintf(&b, "4 ge not { %s} if ", cuerpo)
			case 2:
				fmt.Fprintf(&b, "4 exch gt { %s} if ", cuerpo)
			case 3:
				fmt.Fprintf(&b, "4 ge { } { %s} ifelse ", cuerpo)
			}
		}
		b.WriteString("pop 4 2 roll pop pop exch 1000 mul ")
	case 3: // restos por p y luego en binario: suma o xor, resto o máscara
		p := []int{97, 3163, 1009, 181}[r.Intn(4)]
		b.WriteString("cvi exch cvi exch ")
		for i := 0; i < reps; i++ {
			fmt.Fprintf(&b, "%s %d add 3 -1 roll ", variante(r, "dup dup mul", fmt.Sprintf("dup %d mul", 2+r.Intn(p))), r.Intn(p))
			if i < reps/2 {
				fmt.Fprintf(&b, "add %d mod ", p)
			} else {
				fmt.Fprintf(&b, "%s %s ", variante(r, "add", "xor", "exch xor"), variante(r, "4096 mod", "4095 and", "4095 exch and"))
			}
		}
	case 4: // lo mismo con operandos que pueden ser negativos: máscara y resto no son lo mismo
		b.WriteString("cvi exch cvi exch ")
		for i := 0; i < reps; i++ {
			fmt.Fprintf(&b, "dup %d mul %d sub 3 -1 roll %s %s ", 2+r.Intn(50), r.Intn(9000), variante(r, "add", "xor", "or", "sub", "and"), variante(r, "256 mod", "255 and"))
		}
	case 2: // reales: el operando sale de sitios distintos
		for i := 0; i < reps; i++ {
			fmt.Fprintf(&b, "2 copy %s %.3f add sin exch pop exch %.2f mul cos exch ", variante(r, "mul", "dup mul exch pop", "pop 3 mul"), r.Float64()*9, 1+r.Float64()*50)
		}
	}
	b.WriteString("}")
	return b.String()
}

func TestFundirPlantillas(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	dom := []float64{-2, 2, -2, 2}
	rng := []float64{-1e9, 1e9, -1e9, 1e9}
	fundidos := 0
	for it := 0; it < 400; it++ {
		clase := it % 5
		d := dom
		if clase == 0 || clase == 3 {
			d = []float64{0, 90, 0, 90}
		}
		src := programaMezcla(r, clase, 60+r.Intn(200))
		prog, ok := analizarPS([]byte(src))
		if !ok {
			t.Fatalf("no se analiza: %.200s", src)
		}
		ip := &interpretePS{prog: prog, dom: d, rng: rng, nOut: 2}
		fc := compilarPS(prog, d, rng)
		if fc == nil {
			t.Fatalf("no compila (%s): %.300s", razonFalloPS, src)
		}
		f := fc.(*funcionPS)
		if len(f.tramos) <= 12 {
			fundidos++
		} else if clase < 2 || clase == 3 {
			t.Errorf("clase %d: %d tramos: %.300s", clase, len(f.tramos), src)
		}
		sinJIT := &funcionPS{nIn: f.nIn, nOut: f.nOut, dom: f.dom, rng: f.rng, maxReg: f.maxReg, maxEstado: f.maxEstado}
		sinJIT.tramos = append([]tramoPS(nil), f.tramos...)
		for i := range sinJIT.tramos {
			sinJIT.tramos[i].jit = nil
		}
		n := 1 + r.Intn(130)
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := 0; i < n; i++ {
			for k := range ins {
				ins[k][i] = d[0] + r.Float64()*(d[1]-d[0])
			}
		}
		for _, g := range []struct {
			nombre string
			f      *funcionPS
		}{{"nativo", f}, {"interpretado", sinJIT}} {
			outs := [][]float64{make([]float64, n), make([]float64, n)}
			g.f.EvalLote(ins, outs, n)
			for i := 0; i < n; i++ {
				var o [2]float64
				ip.Eval([]float64{ins[0][i], ins[1][i]}, o[:])
				for k := range o {
					if math.Abs(o[k]-outs[k][i]) > 1e-9*math.Max(1, math.Abs(o[k])) {
						t.Fatalf("clase %d %s, punto (%v, %v) salida %d: %v, se esperaba %v\n%.600s", clase, g.nombre, ins[0][i], ins[1][i], k, outs[k][i], o[k], src)
					}
				}
			}
		}
	}
	if fundidos < 240 {
		t.Errorf("solo %d programas quedan en pocos tramos", fundidos)
	}
	t.Logf("%d de 400 en pocos tramos", fundidos)
}
