package render

import (
	"bytes"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"gopdf/pdf"
)

// Ejecutar solo los operadores vivos de cada trozo deja el mismo estado que ejecutarlos todos.
func TestVivas(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	d, err := pdf.Abrir(pdfPrueba(t, []byte("0 0 m")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Cerrar()
	recursos := pdf.Dict{
		"Font":       pdf.Dict{"A": pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type1"), "BaseFont": pdf.Name("Courier")}},
		"ColorSpace": pdf.Dict{"P": pdf.Array{pdf.Name("Pattern"), pdf.Name("DeviceRGB")}},
		"ExtGState":  pdf.Dict{"E": pdf.Dict{"LW": 3.5, "CA": 0.5}},
	}
	num := func() string { return fmt.Sprint(float64(r.Intn(2000))/16 - 40) }
	nums := func(n int) (s string) {
		if r.Intn(25) == 0 {
			n += r.Intn(3) - 1 // de más o de menos
		}
		for range n {
			s += num() + " "
		}
		return
	}
	uno := func(l ...string) string { return l[r.Intn(len(l))] }
	raro := []string{"W n", "/OC BMC", "EMC", "7 Tr", "0 Tr", "W* f"}
	gen := func(conRaros bool) string {
		if conRaros && r.Intn(300) == 0 {
			return uno(raro...)
		}
		switch r.Intn(30) {
		case 0, 1:
			return nums(2) + uno("m", "l", "l")
		case 2:
			return nums(4) + uno("v", "y", "re", "re")
		case 3:
			return nums(6) + "c"
		case 4:
			return uno("h", "f", "S", "n", "B*", "s", "b")
		case 5:
			return nums(3) + uno("rg", "RG")
		case 6:
			return nums(1) + uno("g", "G", "w", "J", "Tc", "Tw", "TL", "Ts", "Tz")
		case 7:
			return nums(4) + uno("k", "K")
		case 8:
			return uno("/DeviceRGB", "/DeviceGray", "/P", "/DeviceCMYK", "", "/Device#52GB") + " " + uno("cs", "CS")
		case 9:
			return nums(1+r.Intn(4)) + uno("sc", "scn", "SC", "SCN")
		case 10, 11:
			return uno("q", "Q", "q", "Q", "/E gs")
		case 12:
			return nums(6) + "cm"
		case 13, 14, 15:
			return uno("BT", "ET")
		case 16, 17:
			return uno("/A ", "/A ", "/No#41 ", "/A 3 ", "") + nums(1) + "Tf"
		case 18, 19:
			return nums(6) + "Tm"
		case 20, 21:
			return nums(2) + uno("Td", "TD")
		case 22:
			return "T*"
		case 23, 24, 25:
			return uno("(hola)", "(a b)", "<4142>", "(e\\051)", "") + " Tj"
		case 26:
			return "[(ab) " + num() + " (c d)] TJ"
		case 27:
			return "(x y) '"
		case 28:
			return nums(2) + "(z w) \""
		}
		return uno("/X Do", "1 i", "/Nada sh", "xx", "[3 1] 0 d", "[] 0 d")
	}
	podados, saltados, total := 0, 0, 0
	reserva := NuevasCaches().fuente(d, nil).ancho('i')
	for caso := range 400 {
		conRaros := caso%2 == 1
		nuevo := func() *Interprete {
			l := NuevoLienzo(IRect{0, 0, 50, 50})
			it := nuevoInterprete(d, l, Identidad, nil, recursos, NuevasCaches(), l.R)
			it.soloEstado = true
			it.fondo = nil
			it.tr = Trazado{ligero: true}
			return it
		}
		a, b := nuevo(), nuevo()
		var opsA, opsB [64]operando
		mA, mB := 0, 0
		cola := ""
		for range 12 {
			var c bytes.Buffer
			c.WriteString(cola)
			for range r.Intn(60) {
				c.WriteString(gen(conRaros))
				c.WriteString(uno(" ", "\n"))
			}
			// A veces el trozo acaba con operandos sueltos, que son del primero del siguiente.
			cola = ""
			if r.Intn(2) == 0 {
				c.WriteString(uno(nums(3), "/A 5 ", "(s) ", nums(6)))
			}
			var f fichas
			leerFichas(c.Bytes(), 0, c.Len(), &f)
			if a.valenVivas(&f) {
				podados++
				saltados += len(f.ops) - len(f.vivas)
			}
			total += len(f.ops)
			ra, rb := a.reinicios, b.reinicios
			mA = a.ejecutarFichas(&f, c.Bytes(), &opsA, mA)
			f.podado = false
			mB = b.ejecutarFichas(&f, c.Bytes(), &opsB, mB)
			ver := func(it *Interprete) string {
				s := fmt.Sprintf("%v|%v|%v|%v|%v|%v", it.txt.tm, it.txt.tlm, it.txt.dentro, it.recPend, it.oculto, len(it.pila))
				for _, g := range append([]Estado{it.gs}, it.pila...) {
					// Sin fuente vale la de reserva: la pone el primero que muestra texto.
					fu := reserva
					if g.Texto.Fuente != nil {
						fu = g.Texto.Fuente.ancho('i')
					}
					g.Texto.Fuente = nil
					rec := "-"
					if g.Rec != nil {
						rec = fmt.Sprint(g.Rec.R)
					}
					g.Rec = nil
					s += fmt.Sprintf("\n%v %s %+v", fu, rec, g)
				}
				s += fmt.Sprintf("\n%v %v %v %v", it.tr.hay, it.tr.cx, it.tr.cy, it.tr.Vacio())
				if it.tr.hay {
					s += fmt.Sprintf(" %v %v %v", it.tr.sx, it.tr.sy, it.tr.ultima())
				}
				return s
			}
			va, vb := ver(a), ver(b)
			if va != vb || (ra != a.reinicios) != (rb != b.reinicios) || mA != mB || !reflect.DeepEqual(opsA[:mA], opsB[:mB]) {
				t.Fatalf("caso %d: con poda\n%s\nsin poda\n%s\noperandos %d %d\ncontenido:\n%s", caso, va, vb, mA, mB, c.Bytes())
			}
		}
	}
	t.Logf("%d trozos podados, %d de %d operadores saltados", podados, saltados, total)
	if podados < 1000 || saltados*4 < total {
		t.Errorf("casi no se poda nada: %d trozos, %d de %d operadores", podados, saltados, total)
	}
}
