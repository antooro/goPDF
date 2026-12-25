package render

import (
	"fmt"
	"math/rand"
	"testing"

	"gopdf/pdf"
)

// Lo que se recorre tal cual da lo mismo que leído como objetos, y lo dudoso va por el camino de siempre.
func TestListaCruda(t *testing.T) {
	for _, s := range []string{"[1 2] 0 d", "[(a\\)b)]", "[(a(b)c)]", "[(a) 1 0 R]", "[(a)--3]", "[(a)+3]", "[(a) .]", "[(a) 1.2.3]",
		"[(a) <41>]", "[(a)", "[(a", "[(a) 1", "[(a) /B]", "[(a) 1-2]", "[]", "[", "[(a)1234567890123456]", "[(a\rb)]"} {
		if j := listaCruda([]byte(s), 0); j != 0 {
			t.Errorf("%q: da %d y debía dejarlo", s, j)
		}
	}
	r := rand.New(rand.NewSource(3))
	piezas := []string{"(Hola)", "()", "(a%b[c])", " ", "\n", "-12", "3.50", ".5", "-.25", "7.", "0", "-0.0012", "120.123456"}
	for range 5000 {
		s := "[(x)"
		for range r.Intn(9) {
			if p := piezas[r.Intn(len(piezas))]; p[0] == '(' {
				s += p
			} else {
				s += " " + p + " "
			}
		}
		b := []byte(s + "] TJ")
		j := listaCruda(b, 0)
		o, k := pdf.ObjetoDirecto(b, 0)
		if j != k {
			t.Fatalf("%q: acaba en %d, no en %d", b, j, k)
		}
		var bien, da string
		for _, x := range o.(pdf.Array) {
			if c, ok := x.(pdf.String); ok {
				bien += fmt.Sprintf("(%s)", string(c))
			} else {
				f, _ := pdf.Num(x)
				bien += fmt.Sprintf("|%v|", f+0)
			}
		}
		for i := 1; i < j-1; {
			switch c := b[i]; {
			case c == '(':
				a := i + 1
				for i++; b[i] != ')'; i++ {
				}
				da += fmt.Sprintf("(%s)", b[a:i])
				i++
			case pdf.EsBlanco(c):
				i++
			default:
				var f float64
				f, i = leerNumeroRapido(b, i)
				da += fmt.Sprintf("|%v|", f+0)
			}
		}
		if da != bien {
			t.Fatalf("%q: da %s, no %s", b, da, bien)
		}
	}
}
