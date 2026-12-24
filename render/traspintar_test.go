package render

import "testing"

func TestTrasPintar(t *testing.T) {
	for _, c := range []struct{ b, resto string }{
		{"1 2 l h f\n3 4 m 5 6 l S ", "3 4 m 5 6 l S "},
		{"1 2 l h\nf*  \n/P gs 0 0 m    ", "/P gs 0 0 m    "},
		{"(Z) Tj ET\nBT /F 1 Tf    ", "BT /F 1 Tf    "},
		{"0 0 m 1 1 l 2 2 l false 3 l    ", ""}, // f y ET solo como palabras enteras
		{"0 0 m 1 1 l /ETA gs 2 2 l    ", ""},
		{"0 0 m 1 1 l f", ""}, // sin nada detrás
		{"", ""},
	} {
		b := []byte(c.b)
		r := trasPintar(b, 0, len(b))
		if c.resto == "" && r != 0 || c.resto != "" && c.b[r:] != c.resto {
			t.Errorf("%q: corta en %d", c.b, r)
		}
	}
}
