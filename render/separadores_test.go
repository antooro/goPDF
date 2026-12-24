package render

import (
	"bytes"
	"math"
	"math/rand"
	"reflect"
	"testing"

	"gopdf/pdf"
)

// El mapa marca exactamente lo que no es EsRegular, con cualquier largo.
func TestMarcarSeparadores(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for caso := range 300 {
		b := make([]byte, r.Intn(2*letrasMapa))
		if caso == 0 {
			b = make([]byte, letrasMapa)
		}
		for i := range b {
			b[i] = byte(r.Intn(256))
			if caso == 0 {
				b[i] = byte(i)
			}
		}
		var s mapaSep
		base := r.Intn(len(b) + 1)
		if caso == 0 {
			base = 0
		}
		s.poner(b, base)
		for i := range letrasMapa {
			quiere := base+i >= len(b) || !pdf.EsRegular(b[base+i])
			if tiene := s.m[i/64]>>(i%64)&1 == 1; tiene != quiere {
				t.Fatalf("caso %d, octeto %d: %v", caso, i, tiene)
			}
		}
	}
}

// Leyendo por mapas salen exactamente las mismas fichas que de una en una.
func TestLeerSeguidas(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	cifras := func(n int) string {
		s := make([]byte, n)
		for k := range s {
			s[k] = byte('0' + r.Intn(10))
		}
		return string(s)
	}
	ops := []string{"m", "l", "c", "h", "re", "f", "f*", "W", "W*", "n", "BT", "ET", "Tf", "Tj", "scn", "S", "'", "\"", "xx", "true", "null", "Q", "q", "é", "T\x80", "m2", "1m", "l-3"}
	raros := []string{"/N", "/A#42", "(a b)", "(a\\)b)", "(sin (cerrar) bien)", "<48 65>", "<< /A 1 >>", "[1 (a) 2]", "% nota 1 2 m\n", "]", ">", "{", "}", "1-2", "1.2.3", "--4", "+5", "-.5", "7.", ".", "-", "+", "1e5", "0x3", "12:3", "1/2"}
	seps := []string{" ", " ", " ", " ", "\n", "\r\n", "  ", "\t", "\x00", "\f", ""}
	for caso := range 3000 {
		var b bytes.Buffer
		for range r.Intn(3000) {
			switch x := r.Intn(40); {
			case x < 24:
				b.WriteString([]string{"", "", "", "-", "+"}[r.Intn(5)])
				switch r.Intn(6) {
				case 0:
					b.WriteString(cifras(1 + r.Intn(10)))
				case 1:
					b.WriteString(cifras(r.Intn(20)) + "." + cifras(r.Intn(20)))
				default:
					b.WriteString(cifras(1+r.Intn(8)) + "." + cifras(1+r.Intn(9)))
				}
			case x < 36:
				b.WriteString(ops[r.Intn(len(ops))])
			case x < 39:
				b.WriteString(raros[r.Intn(len(raros))])
			default:
				b.WriteByte(byte(r.Intn(256)))
			}
			b.WriteString(seps[r.Intn(len(seps))])
			if caso%50 == 0 && r.Intn(300) == 0 {
				b.WriteString(cifras(letrasMapa + r.Intn(3000))) // una ficha más larga que un mapa
			}
		}
		c := b.Bytes()
		ini := r.Intn(len(c) + 1)
		para := min(len(c), ini+r.Intn(len(c)+1))
		if caso%3 == 0 {
			ini, para = 0, len(c)
		}
		var x, y fichas
		leerFichas(c, ini, para, &x)
		sinMapaSep = true
		leerFichas(c, ini, para, &y)
		sinMapaSep = false
		bits := func(l []float64) []uint64 {
			o := make([]uint64, len(l))
			for i, v := range l {
				o[i] = math.Float64bits(v)
			}
			return o
		}
		if !reflect.DeepEqual(bits(x.nums), bits(y.nums)) {
			t.Fatalf("caso %d: los números no son los mismos", caso)
		}
		if len(x.ops) != len(y.ops) || len(x.ops) > 0 && !reflect.DeepEqual(x.ops, y.ops) || len(x.otros) != len(y.otros) || len(x.otros) > 0 && !reflect.DeepEqual(x.otros, y.otros) {
			t.Fatalf("caso %d: los operadores no son los mismos", caso)
		}
		if x.fin != y.fin || x.bi != y.bi || x.w != y.w || x.podado != y.podado || len(x.raros) != len(y.raros) {
			t.Fatalf("caso %d: %+v y %+v", caso, x.fin, y.fin)
		}
	}
}
