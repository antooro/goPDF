package render

import "testing"

// Sin fuente de la colección, los anchos del ASCII se buscan por los CID que tiene en todas: del 1 al 95.
func TestAsciiSinFuenteAsiatica(t *testing.T) {
	f := &Tipo{tipo: 1, anchoDef: 1000, anchos: map[int]float64{1: 250, 34: 677}}
	for r, w := range map[rune]float64{' ': 250, 'A': 677, '中': 1000} {
		if g := f.ancho(baseUni + int(r)); g != w {
			t.Errorf("%q: ancho %v y debe ser %v", r, g, w)
		}
	}
}
