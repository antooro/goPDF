package render

import (
	"cmp"
	"slices"
)

// filasMirar: las que se miran de una vez, varias bandas.
const filasMirar = 4 * bandaLineas

// filasLimpias busca las filas en las que la suma de áreas ya es lo que cubre la regla. Es así si todos los
// lados la cruzan de arriba abajo y ninguno comparte píxel con otro: entonces las vueltas son las mismas en todo el alto entre
// un lado y el siguiente, y en el píxel de un lado solo cambian de una en una. Casi todas las filas de lo que se pisa son así.
type filasLimpias struct {
	limpias [filasMirar]bool
	lados   [filasMirar][]ladoFila
}

// ladoFila es lo que hace en una fila un lado, que puede ser de varios tramos seguidos.
type ladoFila struct {
	lo, hi float64 // entre qué x
	x, y   float64 // dónde acaba
	alto   float64
	baja   bool
}

// maxLadosFila: con más, es más fácil que se junten y mirarlo ya cuesta.
const maxLadosFila = 64

// mirar pone limpias para las h filas desde oy; lo que cae fuera de las w columnas desde ox no cuenta.
func (f *filasLimpias) mirar(segs []float64, ox, oy float64, w, h int) {
	for k := range h {
		f.limpias[k], f.lados[k] = true, f.lados[k][:0]
	}
	total, ancho := float64(h), float64(w)
	for ; len(segs) >= 4; segs = segs[4:] {
		ax, ay, bx, by := segs[0]-ox, segs[1]-oy, segs[2]-ox, segs[3]-oy
		if ay == by || ay <= 0 && by <= 0 || ay >= total && by >= total {
			continue
		}
		baja := by > ay
		q := (bx - ax) / (by - ay)
		// De la fila en la que entra a la que sale, en el sentido en que va.
		ini, fin := min(max(ay, 0), total), min(max(by, 0), total)
		k, ult, paso := int(ini), int(fin), 1
		if baja {
			if float64(ult) == fin {
				ult--
			}
		} else {
			if paso = -1; float64(k) == ini {
				k--
			}
		}
		x, y := ax, ay
		if ini != ay {
			x, y = ax+(ini-ay)*q, ini
		}
		for ; ; k += paso {
			u, v := bx, by
			if k != ult || fin != by {
				if v = float64(k); baja {
					v++
				}
				u = ax + (v-ay)*q
			}
			f.poner(k, x, y, u, v, baja)
			if k == ult {
				break
			}
			x, y = u, v
		}
	}
	for k := range h {
		f.limpias[k] = f.limpias[k] && f.separados(k, ancho)
	}
}

func (f *filasLimpias) poner(k int, x, y, u, v float64, baja bool) {
	l := f.lados[k]
	alto := v - y
	if !baja {
		alto = -alto
	}
	if n := len(l); n > 0 {
		if e := &l[n-1]; e.baja == baja && e.x == x && e.y == y {
			e.lo, e.hi, e.x, e.y, e.alto = min(e.lo, u), max(e.hi, u), u, v, e.alto+alto
			return
		}
		if n == maxLadosFila {
			f.limpias[k] = false
			return
		}
	}
	f.lados[k] = append(l, ladoFila{min(x, u), max(x, u), u, v, alto, baja})
}

// separados dice si los lados de la fila k la cruzan enteros y ninguno toca el píxel de otro.
func (f *filasLimpias) separados(k int, ancho float64) bool {
	l := f.lados[k]
	for i := range l {
		if l[i].alto < 1-1e-9 && l[i].lo < ancho {
			return false
		}
	}
	slices.SortFunc(l, func(a, b ladoFila) int { return cmp.Compare(a.lo, b.lo) })
	hasta := -1. // el último píxel ocupado, desde el borde izquierdo
	for i := range l {
		e := &l[i]
		if e.hi < 0 { // a la izquierda del todo: cuenta igual en toda la fila
			continue
		}
		if e.lo >= ancho {
			break
		}
		if float64(int(max(e.lo, 0))) <= hasta {
			return false
		}
		hasta = float64(int(e.hi))
	}
	return true
}
