package render

import (
	"strings"
	"testing"

	"gopdf/pdf"
)

// Muchos rellenos grandes en un formulario metido en otros cinco: la primera vez se pintan todos, por muchos que sean.
func TestRellenosHondos(t *testing.T) {
	const lado = 800
	n := maxTrabajo/(lado*lado/32) + 50
	caja := pdf.Array{0, 0, lado, lado}
	s := &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": caja}, Raw: []byte(strings.Repeat("0 0 800 800 re f\n", n) + "1 0 0 rg 0 0 800 800 re f")}
	for range profHonda {
		s = &pdf.Stream{Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": caja, "Resources": pdf.Dict{"XObject": pdf.Dict{"X": s}}}, Raw: []byte("/X Do")}
	}
	p := lienzoCon(lado, lado, "/X Do", pdf.Dict{"XObject": pdf.Dict{"X": s}}).P
	if p[0] != 1 || p[1] != 0 {
		t.Errorf("el último relleno no se ha pintado: %v", p[:4])
	}
}
