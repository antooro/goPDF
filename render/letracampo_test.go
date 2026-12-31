package render

import (
	"testing"

	"gopdf/pdf"
)

// La letra de reserva de los campos y las notas se lee una vez: con miles de notas en una página, leerla era casi todo.
func TestLetraDeReservaUnaVez(t *testing.T) {
	r := IRect{0, 0, 10, 10}
	d, err := pdf.AbrirDatos([]byte("%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [] /Count 0 >> endobj\ntrailer << /Root 1 0 R >>\n"))
	if err != nil {
		t.Fatal(err)
	}
	it := nuevoInterprete(d, NuevoLienzo(r), Identidad, nil, nil, NuevasCaches(), r)
	da := func(s string) *Tipo { return it.leerDA(pdf.Dict{"DA": pdf.String(s)}).f }
	a, b, c := da("/Helv 12 Tf 0 g"), da("/Otra 9 Tf 1 0 0 rg"), da("/TiRo 12 Tf 0 g")
	if a == nil || a != b {
		t.Error("la misma letra se lee dos veces")
	}
	if c == nil || c == a {
		t.Error("Times no es Helvetica")
	}
}
