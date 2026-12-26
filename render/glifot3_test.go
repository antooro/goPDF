package render

import "testing"

func TestContornoT3(t *testing.T) {
	bien := func(s string, ops int) {
		t.Helper()
		if tr := leerContornoT3([]byte(s)); tr == nil || len(tr.Ops) != ops {
			t.Errorf("%q: sale %v", s, tr)
		}
	}
	bien("500 0 0 0 10 10 d1\n1 2 m 3 4 l 5 6 7 8 9 10 c h f", 4)
	bien("500 0 0 0 10 10 d1 q 2 0 0 2 1 1 cm 1 2 m 3 4 l 5 5 l f Q", 3)
	if tr := leerContornoT3([]byte("9 0 0 0 1 1 d1 q 2 0 0 3 1 1 cm 1 2 m 3 4 l 5 5 l f Q")); tr.P[0] != 3 || tr.P[1] != 7 {
		t.Errorf("sin aplicar cm: %v", tr.P)
	}
	for _, s := range []string{
		"", "1 0 d0 1 2 m 3 4 l 5 5 l f", // con sus colores
		"9 0 0 0 1 1 d1 1 0 0 rg 1 2 m 3 4 l f",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l f 1 2 m 3 4 l f",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l f*",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l S",
		"9 0 0 0 1 1 d1 1 2 m 3 l f",
		"9 0 0 0 1 1 d1 q 2 0 0 2 0 0 cm Q 1 2 m 3 4 l f",
		"9 0 0 0 1 1 d1 1 2 m 3 4 l f /X Do",
		"9 0 0 0 1 1 d1 BI /W 1 ID x EI",
		"9 0 0 0 1 1 d1 % nota\n 1 2 m 3 4 l f",
	} {
		if leerContornoT3([]byte(s)) != nil {
			t.Errorf("%q no es solo un contorno", s)
		}
	}
}
