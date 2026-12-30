package render

import "testing"

func TestCIDVertical(t *testing.T) {
	for _, c := range []struct {
		col    string
		r      rune
		quiero int
	}{{"Japan1", '、', 7887}, {"Japan1", '。', 7888}, {"Japan1", 'ー', 7891}, {"Japan1", '「', 7911}, {"Japan1", '漢', 0},
		{"GB1", '、', 0x0}, {"Korea1", 'A', 0}, {"", '。', 0}} {
		hay := cidVertical(c.col, c.r)
		if c.col == "GB1" { // solo que lo haya
			if hay == 0 {
				t.Errorf("%s %c: no cambia", c.col, c.r)
			}
			continue
		}
		if hay != c.quiero {
			t.Errorf("%s %c: %d, no %d", c.col, c.r, hay, c.quiero)
		}
	}
	// El CMap -V de una fuente incrustada da el CID vertical; el -H, el de siempre.
	for _, v := range []bool{true, false} {
		f := &Tipo{cm: &cmap{vertical: v}, coleccion: "Japan1"}
		if hay := f.cidDe(baseUni+'。') == 7888; hay != v {
			t.Errorf("vertical %v: cid %d", v, f.cidDe(baseUni+'。'))
		}
	}
}

// Los anchos que el PDF no da: los de la fuente que se usa, salvo en las 14 y sus equivalentes.
func TestDeLas14(t *testing.T) {
	for n, quiero := range map[string]bool{"Helvetica-Bold": true, "Arial,BoldItalic": true, "TimesNewRomanPS-ItalicMT": true, "Times-Roman": true,
		"CourierNewPSMT": true, "Verdana": false, "Georgia-Bold": false, "ArialNarrow": false, "Arial-Black": false} {
		if deLas14(n) != quiero {
			t.Errorf("%s: %v", n, !quiero)
		}
	}
}
