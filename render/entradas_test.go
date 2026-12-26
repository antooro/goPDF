package render

import (
	"fmt"
	"strings"
	"testing"

	"gopdf/pdf"
)

// Una función con más o menos entradas y salidas de las que tocan no puede tirar nada: lo que falta vale 0.
func TestFuncionConOtrasEntradas(t *testing.T) {
	for _, prog := range []string{"{}", "{pop pop pop 0 0 0}", "{add add dup dup}", "{1 index 3 1 roll exch pop 0.5 mul dup dup}"} {
		for nd := 1; nd <= 10; nd++ {
			dom := strings.Repeat("0 1 ", nd)
			fs := []Funcion{CompilarPS([]byte(prog), numeros(dom), numeros("0 1 0 1 0 1"))}
			mu := &pdf.Stream{Dict: pdf.Dict{}, Raw: make([]byte, 3<<nd)}
			mu.Dict["BitsPerSample"] = 8
			tam := pdf.Array{}
			for range nd {
				tam = append(tam, 2)
			}
			mu.Dict["Size"] = tam
			fs = append(fs, leerMuestreada(&pdf.Doc{}, mu, numeros(dom), numeros("0 1 0 1 0 1")))
			for k, f := range fs {
				if f == nil {
					continue
				}
				for n := 1; n <= 4; n++ {
					e := &esSeparacion{n: n, alt: esRGB{}, f: f}
					e.RGB(make([]float64, n))
					if p, ok := f.(*funcionPS); ok {
						ins, outs := make([][]float64, n), make([][]float64, p.nOut)
						for i := range ins {
							ins[i] = make([]float64, 40)
						}
						for i := range outs {
							outs[i] = make([]float64, 40)
						}
						p.EvalLote(ins, outs, 40)
						if len(ins) != n {
							t.Fatal(k, "cambia las entradas")
						}
					}
				}
			}
		}
	}
}

func numeros(s string) (v []float64) {
	for _, x := range strings.Fields(s) {
		var f float64
		fmt.Sscan(x, &f)
		v = append(v, f)
	}
	return v
}
