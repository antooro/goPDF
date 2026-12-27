package render

import "testing"

func TestSimbolosDeDentro(t *testing.T) {
	for _, c := range []struct {
		familia string
		codigo  int
		nombre  string
	}{{"symbol", 'a', "alpha"}, {"symbol", 0xa5, "infinity"}, {"symbol", 0xb0, "degree"}, {"dingbats", '4', "a20"}, {"dingbats", 'l', "a71"}} {
		p := simbolosDeDentro(c.familia)
		if p == nil {
			t.Fatal("no se lee", c.familia)
		}
		if g := p.codif[c.codigo]; g != c.nombre || p.glifoNombre(g) == 0 {
			t.Errorf("%s %#x: %q, y tendría que ser %q", c.familia, c.codigo, g, c.nombre)
		}
		n := 0
		for _, g := range p.codif {
			if g != "" && g != ".notdef" && p.glifoNombre(g) == 0 {
				t.Errorf("%s: falta %q", c.familia, g)
			} else if g != "" && g != ".notdef" {
				n++
			}
		}
		if n < 180 {
			t.Errorf("%s: solo %d signos", c.familia, n)
		}
	}
	if simbolosDeDentro("arial") != nil {
		t.Error("arial no es de símbolos")
	}
}
