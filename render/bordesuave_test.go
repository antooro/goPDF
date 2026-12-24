package render

import "testing"

func TestBordeSuave(t *testing.T) {
	lienzo := IRect{0, 0, 100, 100}
	// Llega al filo por la izquierda y por abajo; por los otros lados, no. La y va del revés.
	exacta := Matriz{60.4, 0, 0, -70.3, 0.2, 99.6}
	aj := ajustarPixeles(exacta)
	r := Rect{0, 0, 1, 1}.Transformar(bordeSuave(exacta, aj, IRect{0, 29, 61, 100}, lienzo))
	if d := (Rect{0, 29.3, 60.6, 100}); max(r.X0-d.X0, d.X0-r.X0, r.Y0-d.Y0, d.Y0-r.Y0, r.X1-d.X1, d.X1-r.X1, r.Y1-d.Y1, d.Y1-r.Y1) > 1e-9 {
		t.Errorf("borde %v, se esperaba %v", r, d)
	}
}
