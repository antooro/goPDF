//go:build arm64 && (darwin || linux)

package render

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
)

// compilarAmbos compila el programa con y sin código nativo.
func compilarAmbos(t *testing.T, src string, dom, rng []float64) (*funcionPS, *funcionPS) {
	t.Helper()
	prog, ok := analizarPS([]byte(src))
	if !ok {
		t.Fatalf("no se analiza: %s", src)
	}
	viejo := jitDesactivado
	defer func() { jitDesactivado = viejo }()
	jitDesactivado = true
	fi := compilarPS(prog, dom, rng)
	jitDesactivado = false
	fj := compilarPS(prog, dom, rng)
	if fi == nil || fj == nil {
		return nil, nil
	}
	return fi.(*funcionPS), fj.(*funcionPS)
}

func nJIT(f *funcionPS) int {
	n := 0
	for _, t := range f.tramos {
		if t.jit != nil {
			n++
		}
	}
	return n
}

// compararLote evalúa ambos y exige igualdad de bits.
func compararLote(t *testing.T, nombre string, fi, fj *funcionPS, ins [][]float64) int {
	t.Helper()
	n := len(ins[0])
	oi := make([][]float64, fi.nOut)
	oj := make([][]float64, fi.nOut)
	for k := range oi {
		oi[k] = make([]float64, n)
		oj[k] = make([]float64, n)
	}
	fi.EvalLote(ins, oi, n)
	fj.EvalLote(ins, oj, n)
	malos := 0
	for k := range oi {
		for i := 0; i < n; i++ {
			if math.Float64bits(oi[k][i]) != math.Float64bits(oj[k][i]) {
				malos++
				if malos <= 5 {
					var e []float64
					for _, x := range ins {
						e = append(e, x[i])
					}
					t.Errorf("%.80s: entrada %v salida %d: intérprete %v (%x) nativo %v (%x)", nombre, e, k,
						oi[k][i], math.Float64bits(oi[k][i]), oj[k][i], math.Float64bits(oj[k][i]))
				}
			}
		}
	}
	return malos
}

func valoresRaros(r *rand.Rand, n int) []float64 {
	esp := []float64{0, math.Copysign(0, -1), 90, 180, 270, 360, -90, -180, -270, -360, 720, 1e-320, -1e-320,
		math.Inf(1), math.Inf(-1), math.NaN(), 1e300, -1e300, 1e20, -1e20, 5e9, 1e10, 0.5, -0.5, 1, -1, 2, -2,
		4093, -4093, 4092.9999999, 1 << 52, 3e26, 1e27, -1e27}
	v := make([]float64, n)
	for i := range v {
		switch r.Intn(6) {
		case 0:
			v[i] = esp[r.Intn(len(esp))]
		case 1:
			v[i] = (r.Float64() - 0.5) * 2000
		case 2:
			v[i] = float64(r.Intn(2000) - 1000)
		case 3:
			v[i] = (r.Float64() - 0.5) * math.Pow(10, float64(r.Intn(40)-10))
		case 4:
			v[i] = float64(r.Intn(8)) * 45
		default:
			v[i] = r.NormFloat64() * 4
		}
	}
	return v
}

func TestJITUnarias(t *testing.T) {
	dom := []float64{-math.MaxFloat64, math.MaxFloat64, -math.MaxFloat64, math.MaxFloat64}
	rng := []float64{-math.MaxFloat64, math.MaxFloat64}
	r := rand.New(rand.NewSource(7))
	progs := []string{"{ pop sin }", "{ pop cos }", "{ pop 16000 mul sin }", "{ pop cvi 7 mod }", "{ pop cvi -3 mod }",
		"{ pop cvi 4093 mod }", "{ cvi exch cvi exch mod }", "{ cvi exch cvi exch idiv }", "{ exch cvi exch cvi idiv }", "{ exch cvi exch cvi mod }",
		"{ div }", "{ pop 0 div }", "{ pop 3 div }", "{ pop sqrt }", "{ pop round }", "{ pop floor }", "{ pop ceiling }",
		"{ pop truncate }", "{ pop abs }", "{ pop neg }", "{ pop cvi }", "{ lt }", "{ le }", "{ eq }", "{ ne }", "{ gt }",
		"{ ge }", "{ cvi exch cvi and }", "{ cvi exch cvi or }", "{ cvi exch cvi xor }", "{ pop cvi not }",
		"{ cvi exch cvi bitshift }", "{ 2 copy lt 3 1 roll gt and }", "{ 2 copy lt 3 1 roll gt or not }",
		"{ 2 copy lt { add } { sub } ifelse }", "{ 2 copy gt { pop } { exch pop } ifelse 1 add }",
		"{ pop cvi 0 mod }", "{ pop cvi 0 idiv }", "{ cvi 3 exch mod }", "{ pop dup 0 lt { neg } if sqrt }"}
	for _, src := range progs {
		fi, fj := compilarAmbos(t, src, dom, rng)
		if fi == nil {
			t.Errorf("%s: no compila", src)
			continue
		}
		if nJIT(fj) == 0 {
			t.Errorf("%s: sin tramos nativos", src)
			continue
		}
		for it := 0; it < 4; it++ {
			n := 1 + r.Intn(3000)
			ins := [][]float64{valoresRaros(r, n), valoresRaros(r, n)}
			if compararLote(t, src, fi, fj, ins) > 0 {
				break
			}
		}
	}
}

// TestJITSenoDenso recorre muchos ángulos para el seno.
func TestJITSenoDenso(t *testing.T) {
	dom := []float64{-math.MaxFloat64, math.MaxFloat64}
	rng := []float64{-2, 2}
	for _, prog := range []string{"{ sin }", "{ cos }"} {
		fi, fj := compilarAmbos(t, prog, dom, rng)
		r := rand.New(rand.NewSource(3))
		n := 200000
		// Un lote sin argumentos enormes (todo se calcula en el código nativo) y otro con bits al azar
		// (algún carril pide el intérprete).
		x := make([]float64, n)
		for i := range x {
			switch i % 6 {
			case 0:
				x[i] = (r.Float64() - 0.5) * 1440
			case 1:
				x[i] = (r.Float64() - 0.5) * 1e7
			case 2:
				x[i] = float64(i/6) * 0.25
			case 3:
				// Cerca de múltiplos de 90.
				x[i] = 90 * float64(r.Int63n(1<<40)-1<<39)
				for d := r.Intn(5) - 2; d != 0; d -= sgn(d) {
					x[i] = math.Nextafter(x[i], float64(d)*math.Inf(1))
				}
			case 4:
				x[i] = (r.Float64()*2 - 1) * math.Ldexp(1, r.Intn(51))
			default:
				x[i] = []float64{0, math.Copysign(0, -1), 1e-300, -1e-300, 1<<51 - 1024, -(1<<51 - 1024), 360, -360, 180, 270, -90, math.NaN(), -1e-20, -1e-14, -5e-14, -1e-300, 1e-14, 359.99999999999994, -359.99999999999994, -5.4e-323, -1e-322, 5e-324}[i/6%22]
			}
		}
		if nJIT(fj) == 0 && jitU == 0 {
			t.Fatalf("%s: sin tramos nativos", prog)
		}
		compararLote(t, prog, fi, fj, [][]float64{x})
		y := make([]float64, n)
		for i := range y {
			y[i] = math.Float64frombits(r.Uint64())
		}
		compararLote(t, prog, fi, fj, [][]float64{y})
	}
}

func sgn(d int) int {
	if d < 0 {
		return -1
	}
	return 1
}

// programaAleatorio genera un programa PostScript con un paso que se repite (para formar tramos
// constantes con detección de ciclos) o con constantes que cambian en cada repetición.
func programaAleatorio(r *rand.Rand, constante bool) string {
	ops := []string{"add", "sub", "mul", "div", "neg", "abs", "sqrt", "sin", "cos", "floor", "round", "truncate",
		"ceiling", "exch", "dup pop", "lt { 1 } { 0 } ifelse", "2 copy lt { exch } if pop", "mod", "cvi",
		"2 copy gt { pop } { exch pop } ifelse"}
	num := func() string {
		if r.Intn(2) == 0 {
			return fmt.Sprintf("%d", r.Intn(20)-5)
		}
		return fmt.Sprintf("%.3f", (r.Float64()-0.3)*3)
	}
	// Estado: dos números. Cada paso: x y -> y f(x, y).
	var paso strings.Builder
	paso.WriteString("2 copy ")
	for k := 0; k < 1+r.Intn(4); k++ {
		o := ops[r.Intn(len(ops))]
		switch o {
		case "add", "sub", "mul", "div", "mod", "lt { 1 } { 0 } ifelse", "2 copy lt { exch } if pop",
			"2 copy gt { pop } { exch pop } ifelse":
			if r.Intn(2) == 0 {
				paso.WriteString(num() + " " + o + " ")
			} else {
				paso.WriteString("exch " + num() + " add " + o + " ")
				paso.WriteString(num() + " add ")
			}
		case "exch":
			paso.WriteString(num() + " exch sub ")
		default:
			paso.WriteString(o + " ")
		}
	}
	paso.WriteString("exch pop exch pop ")
	if r.Intn(2) == 0 {
		paso.WriteString("1000 mod ")
	}
	paso.WriteString("exch ")
	var b strings.Builder
	b.WriteString("{ ")
	reps := 2 + r.Intn(60)
	p := paso.String()
	for i := 0; i < reps; i++ {
		if constante {
			b.WriteString(p)
		} else {
			b.WriteString(strings.ReplaceAll(p, "2 copy ", fmt.Sprintf("2 copy %d add ", r.Intn(9)-4)))
		}
	}
	b.WriteString("}")
	return b.String()
}

func TestJITAleatorio(t *testing.T) {
	dom := []float64{-1000, 1000, -1000, 1000}
	rng := []float64{-1e300, 1e300, -1e300, 1e300}
	r := rand.New(rand.NewSource(11))
	compilados, nulos, parciales := 0, 0, 0
	for it := 0; it < 2000; it++ {
		src := programaAleatorio(r, it%2 == 0)
		fi, fj := compilarAmbos(t, src, dom, rng)
		if fi == nil {
			nulos++
			continue
		}
		if nJIT(fj) > 0 {
			compilados++
		}
		if nJIT(fj) < len(fj.tramos) {
			parciales++
		}
		n := 1 + r.Intn(700)
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := 0; i < n; i++ {
			if r.Intn(3) == 0 {
				ins[0][i] = float64(r.Intn(40) - 20)
				ins[1][i] = float64(r.Intn(40) - 20)
			} else {
				ins[0][i] = (r.Float64() - 0.5) * 20
				ins[1][i] = (r.Float64() - 0.5) * 20
			}
		}
		if compararLote(t, src, fi, fj, ins) > 0 {
			t.Logf("programa: %.300s", src)
			break
		}
	}
	t.Logf("%d programas con tramos nativos, %d no compilan, %d con tramos interpretados", compilados, nulos, parciales)
}

// TestJITArena compara las funciones de los PDF de la arena.
func TestJITArena(t *testing.T) {
	for _, nombre := range []string{"oraculo", "firmamento", "enigma"} {
		b, dom, rng := funcionDe(t, nombre)
		fi, fj := compilarAmbos(t, string(b), dom, rng)
		if fi == nil {
			t.Fatalf("%s: no compila", nombre)
		}
		t.Logf("%s: %d de %d tramos nativos", nombre, nJIT(fj), len(fj.tramos))
		r := rand.New(rand.NewSource(5))
		n := 257
		if nombre == "enigma" {
			n = 37
		}
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := 0; i < n; i++ {
			ins[0][i] = dom[0] + r.Float64()*(dom[1]-dom[0])
			ins[1][i] = dom[2] + r.Float64()*(dom[3]-dom[2])
		}
		compararLote(t, nombre, fi, fj, ins)
	}
}

// TestJITMandelbrot: tramos con ciclos, contadores, paradas pendientes (izq > 0) y fin de repeticiones,
// con varias cantidades de iteraciones y una trampa con senos.
func TestJITMandelbrot(t *testing.T) {
	paso := "2 copy dup mul exch dup mul add 4 lt {2 copy mul 2 mul 3 1 roll dup mul exch dup mul " +
		"exch sub 4 index add exch 3 index add 3 -1 roll 1 add 3 1 roll} if\n"
	trampa := "2 copy 160 mul sin exch 160 mul sin mul 0.85 gt {exch pop 100 exch} if\n"
	r := rand.New(rand.NewSource(9))
	for _, c := range []struct {
		n, desde  int
		conTrampa bool
	}{{37, 0, false}, {300, 0, false}, {1000, 0, false}, {777, 40, true}, {2000, 100, true}} {
		var b strings.Builder
		b.WriteString("{ 0 0 0\n")
		for i := 0; i < c.n; i++ {
			b.WriteString(paso)
			if c.conTrampa && i >= c.desde {
				b.WriteString(trampa)
			}
		}
		b.WriteString("pop pop 3 1 roll pop pop }")
		dom := []float64{-2, 1, -1.5, 1.5}
		rng := []float64{-1e9, 1e9}
		fi, fj := compilarAmbos(t, b.String(), dom, rng)
		if fi == nil || nJIT(fj) == 0 {
			t.Fatalf("mandelbrot %d: sin compilar", c.n)
		}
		for it := 0; it < 3; it++ {
			n := 1 + r.Intn(1500)
			ins := [][]float64{make([]float64, n), make([]float64, n)}
			y := -1.5 + 3*r.Float64()
			for i := 0; i < n; i++ {
				ins[0][i] = -2 + 3*float64(i)/float64(n)
				ins[1][i] = y
				if it == 2 {
					ins[1][i] = -1.5 + 3*r.Float64()
				}
			}
			compararLote(t, fmt.Sprint("mandelbrot ", c.n), fi, fj, ins)
		}
	}
}

// TestJITEnterosF32: bucles de enteros (sumas, productos, restos, comparaciones) que el análisis de
// rangos manda a float32, algunos cerca de 2^24; el resultado tiene que ser el del intérprete.
func TestJITEnterosF32(t *testing.T) {
	// En cada variante: enteros de 32 bits o float32, con el bucle rotado o con copias (ver bucleRotado).
	for _, v := range []struct{ sinI32, sinRotar bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		jitSinI32, jitSinRotar = v.sinI32, v.sinRotar
		t.Run(fmt.Sprintf("sinI32=%v,sinRotar=%v", v.sinI32, v.sinRotar), probarEnterosF32)
	}
	jitSinI32, jitSinRotar = false, false
}

func probarEnterosF32(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	enF32 := 0
	for caso := 0; caso < 60; caso++ {
		p := []int{4093, 4091, 97, 2, 3, 1000, 4096}[rnd.Intn(7)]
		var b strings.Builder
		b.WriteString("{ cvi exch cvi exch\n")
		rondas := 50 + rnd.Intn(200)
		for r := 0; r < rondas; r++ {
			k := rnd.Intn(p)
			switch caso % 4 {
			case 0: // la ronda de la red de Feistel
				fmt.Fprintf(&b, "dup dup mul %d add 3 -1 roll add %d mod\n", k, p)
			case 1: // con resta y comparación
				fmt.Fprintf(&b, "dup %d add exch dup mul 3 -1 roll sub dup 0 lt { neg } if %d mod\n", k, p)
			case 2: // dos productos y una selección
				fmt.Fprintf(&b, "2 copy mul %d add %d mod 3 1 roll exch pop dup %d gt { %d sub } if\n", k, p, p/2, p/2)
			case 3: // sumas largas
				fmt.Fprintf(&b, "2 copy add %d add 2 index add exch dup mul add %d mod exch pop exch\n", k, p)
			}
		}
		fmt.Fprintf(&b, "%d div exch %d div 1 2 index sub }", p, p)
		dom := []float64{0, 1000, 0, 1000}
		fi, fj := compilarAmbos(t, b.String(), dom, []float64{0, 1, 0, 1, 0, 1})
		if fi == nil {
			continue
		}
		for _, tr := range fj.tramos {
			if tr.jit != nil && tr.jit.carriles == 4*tr.jit.U && tr.reps > 1 {
				enF32++
			}
		}
		n := 1000 + rnd.Intn(77)
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := 0; i < n; i++ {
			ins[0][i] = rnd.Float64() * 1000
			ins[1][i] = math.Floor(rnd.Float64() * 1001)
		}
		ins[0][0], ins[1][0] = 1000, 1000
		ins[0][1], ins[1][1] = 0, 0
		if m := compararLote(t, fmt.Sprintf("caso %d", caso), fi, fj, ins); m > 0 {
			t.Fatalf("caso %d: %d diferencias\n%s", caso, m, b.String()[:min(400, b.Len())])
		}
	}
	if enF32 == 0 {
		t.Fatalf("ningún tramo en float32")
	}
	t.Logf("tramos en float32: %d", enF32)
}

// nPerezosos: tramos con restos perezosos (y su corrección al salir).
func nPerezosos(f *funcionPS) int {
	n := 0
	for _, t := range f.tramos {
		if t.jit != nil && t.jit.kPer > 0 {
			n++
		}
	}
	return n
}

// Recurrencias de restos con divisor fijo, de varias formas, repetidas con constantes distintas en cada
// vuelta: el código nativo con restos perezosos (y el periodo girado cuando hace falta) tiene que dar
// exactamente lo mismo que el intérprete.
func TestJITPerezoso(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	formas := []string{
		"dup dup mul %d add 3 2 roll add %d mod",             // (b² + c + a) mod k
		"dup dup mul %d exch add 3 2 roll add %d mod",        // ídem, en otro orden
		"0 index dup mul %d add 3 -1 roll add %d mod",        // ídem con index
		"exch %d mul 1 index add %d mod",                     // (a·c + b) mod k
		"dup %d add 3 1 roll mul %d mod exch",                // (a·b) mod k y b + c, sin reducir
		"dup dup mul 3 2 roll sub %d add %d mod",             // con resta: puede salir negativo
		"dup dup mul %d add 3 2 roll add %d mod 1 index add", // termina en una suma sin reducir
	}
	finales := []string{"", "dup mul add", "exch pop 2 copy", "2 copy add 3 1 roll"}
	modulos := []int{7, 97, 4093, 30011, 32749}
	conPerezosos := 0
	for caso := 0; caso < 400; caso++ {
		k := modulos[r.Intn(len(modulos))]
		var sb strings.Builder
		sb.WriteString("{ cvi exch cvi exch ")
		// Uno o dos tipos de vuelta alternados, muchas veces.
		f1, f2 := formas[r.Intn(len(formas))], formas[r.Intn(len(formas))]
		if r.Intn(2) == 0 {
			f2 = f1
		}
		vueltas := 3 + r.Intn(400)
		for v := 0; v < vueltas; v++ {
			f := f1
			if v%2 == 1 {
				f = f2
			}
			fmt.Fprintf(&sb, f+"\n", r.Intn(k), k)
		}
		fin := finales[r.Intn(len(finales))]
		sb.WriteString(fin)
		if fin == "exch pop 2 copy" {
			sb.WriteString(" pop pop")
		}
		if fin == "2 copy add 3 1 roll" {
			sb.WriteString(" pop")
		}
		sb.WriteString(" }")
		fi, fj := compilarAmbos(t, sb.String(), []float64{0, 1000, 0, 1000}, []float64{-1e12, 1e12, -1e12, 1e12})
		if fi == nil {
			continue
		}
		if nPerezosos(fj) > 0 {
			conPerezosos++
		}
		n := 2048
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := 0; i < n; i++ {
			ins[0][i] = float64(r.Intn(1000)) + r.Float64()
			ins[1][i] = float64(r.Intn(1000)) + r.Float64()
		}
		// Algunos extremos del dominio.
		ins[0][0], ins[1][0] = 0, 0
		ins[0][1], ins[1][1] = 1000, 1000
		ins[0][2], ins[1][2] = 999.99, 0
		if malos := compararLote(t, fmt.Sprintf("caso %d (k %d)", caso, k), fi, fj, ins); malos > 0 {
			t.Fatalf("caso %d: %d diferencias\n%s", caso, malos, sb.String()[:min(400, sb.Len())])
		}
	}
	if conPerezosos < 30 {
		t.Fatalf("solo %d casos con restos perezosos: la prueba no los ejercita", conPerezosos)
	}
	t.Logf("%d casos con restos perezosos", conPerezosos)
}
