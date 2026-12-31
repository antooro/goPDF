package pdf

import "testing"

// El final de unos datos en hexadecimal es el primer >, y si no hay, el de los datos; y no más allá del tope.
func TestFinHexadecimal(t *testing.T) {
	for _, c := range []struct {
		d    string
		tope int
		n    int
	}{{"48 65>resto>", 10, 6}, {"4865", 10, 4}, {">", 10, 1}, {"", 10, 0}, {"48656c6c>", 2, -1}, {"4 8        6 5 >x", 2, 16}} {
		if n := FinFiltro("ASCIIHexDecode", nil, []byte(c.d), c.tope); n != c.n {
			t.Errorf("%q: %d y no %d", c.d, n, c.n)
		}
	}
}
