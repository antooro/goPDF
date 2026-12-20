package render

import (
	"math"
	"math/rand"
	"os"
	"testing"
	"time"

	"gopdf/pdf"
)

func funcionDe(t *testing.T, nombre string) ([]byte, []float64, []float64) {
	d, err := pdf.Abrir(os.Getenv("HOME") + "/Documents/pdf-arena/out/singularidad_" + nombre + ".pdf")
	if err != nil {
		t.Skip(err)
	}
	p, _ := d.Pagina(1)
	for _, o := range d.Dic(p.Recursos["Shading"]) {
		sh := d.Dic(o)
		fs := d.Str(sh["Function"])
		b, _ := pdf.Decodificar(fs, d)
		return b, d.Nums(fs.Dict["Domain"]), d.Nums(fs.Dict["Range"])
	}
	t.Fatal("sin sombreado")
	return nil, nil, nil
}

func TestCompiladoIgualInterprete(t *testing.T) {
	for _, nombre := range []string{"oraculo", "firmamento", "enigma"} {
		b, dom, rng := funcionDe(t, nombre)
		prog, _ := analizarPS(b)
		t0 := time.Now()
		fc := compilarPS(prog, dom, rng)
		if fc == nil {
			t.Fatalf("%s: no compila (%s)", nombre, razonFalloPS)
		}
		f := fc.(*funcionPS)
		np := 0
		for _, tr := range f.tramos {
			np += len(tr.periodo)
		}
		t.Logf("%s: compilado en %v, %d tramos", nombre, time.Since(t0), len(f.tramos))
		for i, tr := range f.tramos {
			if i < 6 {
				t.Logf("  tramo %d: periodo %d reps %d constante %v contadores %v instr %d", i, len(tr.periodo), tr.reps, tr.constante, tr.contadores, len(tr.periodo[0].instr))
			}
		}
		ip := &interpretePS{prog: prog, dom: dom, rng: rng, nOut: len(rng) / 2}
		r := rand.New(rand.NewSource(1))
		n := 64
		ins := [][]float64{make([]float64, n), make([]float64, n)}
		for i := 0; i < n; i++ {
			ins[0][i] = dom[0] + r.Float64()*(dom[1]-dom[0])
			ins[1][i] = dom[2] + r.Float64()*(dom[3]-dom[2])
		}
		outs := [][]float64{make([]float64, n), make([]float64, n), make([]float64, n)}
		t1 := time.Now()
		f.EvalLote(ins, outs, n)
		t.Logf("  lote de %d en %v", n, time.Since(t1))
		malos := 0
		for i := 0; i < n; i++ {
			var o [3]float64
			ip.Eval([]float64{ins[0][i], ins[1][i]}, o[:])
			for k := 0; k < 3; k++ {
				if math.Abs(o[k]-outs[k][i]) > 1e-9 {
					malos++
					if malos < 5 {
						t.Errorf("%s punto %d (%g,%g) salida %d: interprete %g compilado %g", nombre, i, ins[0][i], ins[1][i], k, o[k], outs[k][i])
					}
				}
			}
		}
	}
}
