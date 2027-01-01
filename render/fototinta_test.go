package render

import (
	"testing"

	"gopdf/pdf"
)

// Una foto CMYK en una página en tintas se descomprime una sola vez para las dos partes.
func TestFotoUnaVezPorParte(t *testing.T) {
	d, c := &pdf.Doc{}, NuevasCaches()
	c.nuevaPagina()
	dic := pdf.Dict{"ColorSpace": pdf.Name("DeviceCMYK")}
	s := &pdf.Stream{Dict: dic}
	veces := 0
	var soltar []func()
	for k := range 2 {
		r := IRect{0, 0, 4, 4}
		it := nuevoInterprete(d, NuevoLienzo(r), Identidad, nil, nil, c, r)
		it.parte = &parteTinta{t: tintaCMYK, k: k}
		m, f := it.fotoDe(s, dic, rejilla{}, nil, func() *imagenJPEG { veces++; return &imagenJPEG{} })
		if m == nil {
			t.Fatal("sin foto")
		}
		soltar = append(soltar, f)
	}
	if veces != 1 {
		t.Fatal("descompresiones:", veces)
	}
	for _, f := range soltar {
		f()
	}
	if len(c.fotosTinta) != 0 {
		t.Fatal("nadie la suelta")
	}
}
