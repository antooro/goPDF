package render

import (
	"testing"

	"gopdf/pdf"
)

// Un formulario al que se llega por dos caminos cuenta lo mismo por los dos: si no, dependía del orden del diccionario.
func TestNivelesFundidos(t *testing.T) {
	d := &pdf.Doc{}
	form := func(xs pdf.Dict) *pdf.Stream {
		return &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "Group": pdf.Dict{"S": pdf.Name("Transparency")},
			"Resources": pdf.Dict{"ExtGState": pdf.Dict{"M": pdf.Dict{"BM": pdf.Name("Multiply")}}, "XObject": xs}}}
	}
	a := form(nil)
	b := form(pdf.Dict{"A": a})
	c := form(pdf.Dict{"A": a, "B": b})
	for range 100 {
		if n := nivelesFundidos(d, c.Dict["Resources"].(pdf.Dict), nivelesDoble, map[*pdf.Stream]nivelesVistos{}); n != 3 {
			t.Fatal("niveles:", n)
		}
	}
}
