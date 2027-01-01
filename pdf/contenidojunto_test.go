package pdf

import (
	"bytes"
	"testing"
)

// Un contenido con miles de veces el mismo trozo enorme de blancos ocupa lo que dice, no lo que mide.
func TestContenidoRepetido(t *testing.T) {
	blancos := &Stream{Dict: Dict{}, Raw: bytes.Repeat([]byte{' '}, 8<<20)}
	l := Array{&Stream{Dict: Dict{}, Raw: []byte("q ")}}
	for range 5000 {
		l = append(l, blancos)
	}
	l = append(l, &Stream{Dict: Dict{}, Raw: []byte("Q")})
	d := &Doc{}
	p := &Pagina{Dict: Dict{"Contents": l}}
	b, err := d.Contenido(p)
	if err != nil || len(b) > 1<<16 || string(bytes.Join(bytes.Fields(b), []byte(" "))) != "q Q" {
		t.Errorf("%d octetos, %v", len(b), err)
	}
	if d.ContenidoFlujo(p) != nil {
		t.Error("se descomprime una vez por trozo")
	}
}
