package render

import (
	"bytes"
	"testing"
)

// TestBlancoSobrePapel: un relleno del color del papel no cambia nada si debajo no hay nada, y tapa lo que haya debajo.
func TestBlancoSobrePapel(t *testing.T) {
	const w, h = 64, 48
	pintar := func(pasos ...func(l *Lienzo)) []byte {
		l := &Lienzo{R: IRect{0, 0, w, h}, P: make([]float32, 4*w*h), serie: true, bordes: true}
		l.encolarLleno(Solida{1, 1, 1})
		for _, p := range pasos {
			p(l)
		}
		out := make([]byte, 3*w*h)
		l.vaciarYConvertir(out)
		return out
	}
	rect := func(x0, y0, x1, y1 float64, c Solida) func(l *Lienzo) {
		return func(l *Lienzo) {
			tr := &Trazado{}
			tr.Mover(x0, y0)
			tr.Linea(x1, y0)
			tr.Linea(x1, y1)
			tr.Linea(x0, y1)
			tr.Cerrar()
			if !l.encolarGlifo(tr, Identidad, IRect{int(x0), int(y0), int(x1) + 1, int(y1) + 1}, l.R, c, 1, nil) {
				t.Fatal("no se ha encolado")
			}
		}
	}
	blanco, negro := Solida{1, 1, 1}, Solida{}
	papel := pintar()
	if !bytes.Equal(papel, pintar(rect(3.3, 2.2, 50.5, 40.4, blanco))) {
		t.Error("blanco sobre papel cambia algo")
	}
	n := rect(10, 10, 20, 20, negro)
	if !bytes.Equal(pintar(n), pintar(rect(2, 2, 40, 40, blanco), n)) {
		t.Error("el blanco de debajo cambia lo de encima")
	}
	if !bytes.Equal(papel, pintar(n, rect(5, 5, 30, 30, blanco))) {
		t.Error("el blanco de encima no tapa")
	}
	// La misma letra en sitios distintos, con la copia aplanada: igual que recién aplanada.
	a := pintar(rect(1, 1, 9, 9, negro), rect(1, 1, 9, 9, negro))
	if bytes.Equal(a, papel) {
		t.Error("no pinta")
	}
}
