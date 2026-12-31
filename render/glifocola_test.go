package render

import (
	"slices"
	"testing"
)

// TestElemGlifo: una letra guardada sin aplanar deja los mismos píxeles que sus segmentos ya hechos, también si cruza
// varias franjas o se sale del lienzo.
func TestElemGlifo(t *testing.T) {
	tr := &Trazado{}
	tr.Mover(0, 0)
	tr.Curva(0.2, 1.1, 0.8, 1.1, 1, 0)
	tr.Linea(0.7, 0)
	tr.Curva(0.6, 0.7, 0.4, 0.7, 0.3, 0)
	tr.Cerrar()
	const w, h = 120, 90
	for _, m := range []Matriz{{20, 0, 0, -20, 10.3, 30.7}, {40, 0, 0, -40, 50.1, 60.2}, {15, 9, 9, -15, 100.5, 85.4}, {30, 0, 0, -30, -9.5, 12.25}} {
		pinta := func(glifo bool) []float32 {
			l := &Lienzo{R: IRect{0, 0, w, h}, P: make([]float32, 4*w*h)}
			l.Llenar(1, 1, 1)
			if glifo {
				caja := tr.Caja(m).Pixeles()
				caja.X1++
				if !l.encolarGlifo(tr, m, caja, l.R, Solida{0.2, 0.1, 0.4}, 0.8, nil) {
					t.Fatal("no se ha encolado", m)
				}
			} else {
				ps, _ := tr.aplanarOps(tr.Ops, tr.P, m, tolGlifo(m), nil, nil)
				ls := (&Lineas{}).Reiniciar()
				LineasRelleno(ps, ls)
				if !l.encolarLineasT(ls, l.R, modoNoNulo, Solida{0.2, 0.1, 0.4}, 0.8, false, nil, nil) {
					t.Fatal("no se han encolado los segmentos", m)
				}
			}
			l.vaciarCola()
			return l.P
		}
		a, b := pinta(true), pinta(false)
		if !slices.Equal(a, b) {
			t.Error("distinta de sus segmentos:", m)
		}
		if !slices.ContainsFunc(a, func(v float32) bool { return v != 1 }) {
			t.Error("no ha pintado nada:", m)
		}
	}
}
