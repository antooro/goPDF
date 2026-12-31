package render

import "testing"

// Una imagen reducida cuya máscara viene entera: cada píxel lleva la opacidad media de su trozo, no la de un punto.
func TestMascaraMediaEnReducida(t *testing.T) {
	img := &imagenDec{w: 2, h: 1, px: make([]float32, 8), cx: cortesBloques(8, 4), cy: cortesBloques(1, 1)}
	for i := range img.px {
		img.px[i] = 1
	}
	m := &imagenDec{w: 8, h: 1, px: make([]float32, 32)}
	for x := range 6 {
		m.px[4*x+3] = 1
	}
	aplicarMascaraImagen(img, m, true, 0, 0)
	if a, b := img.px[3], img.px[7]; a != 1 || b != 0.5 {
		t.Errorf("salen %v y %v y deben ser 1 y 0,5", a, b)
	}
}
