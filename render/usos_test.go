package render

import (
	"testing"

	"gopdf/pdf"
)

// Al ver que en unos recursos no hay modos de fusión queda dicho de todo lo que cuelga de ellos; si los hay, de lo demás no.
func TestUsosDeDentro(t *testing.T) {
	cadena := func(fondo pdf.Dict) []pdf.Dict {
		rs := []pdf.Dict{fondo}
		for range 5 {
			rs = append(rs, pdf.Dict{"Pattern": pdf.Dict{"P": &pdf.Stream{Dict: pdf.Dict{"Resources": rs[len(rs)-1]}}}})
		}
		return rs
	}
	for _, con := range []bool{false, true} {
		fondo := pdf.Dict{"ExtGState": pdf.Dict{"G": pdf.Dict{"ca": 0.5}}}
		if con {
			fondo = pdf.Dict{"ExtGState": pdf.Dict{"G": pdf.Dict{"BM": pdf.Name("Multiply")}}}
		}
		rs := cadena(fondo)
		it := &Interprete{doc: &pdf.Doc{}, c: NuevasCaches()}
		it.usaFusion(rs[5])
		if n := len(it.c.usos); !con && n != 6 || con && n != 1 {
			t.Errorf("con %v: apuntados %d", con, n)
		}
		for i, r := range rs {
			if it.usaFusion(r) != con {
				t.Errorf("con %v, nivel %d", con, i)
			}
		}
	}
}
