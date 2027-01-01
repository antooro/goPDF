package render

import "math"

// minOpsRepetidas: órdenes a partir de las que se mira si un trazo repasa sus líneas.
const minOpsRepetidas = 1 << 15

// sinRepetidos da el trazado sin los subtrazados que son idénticos a uno anterior: al trazarlo cubren lo mismo, y contados
// miles de veces saturan los bordes. nil si no hay muchos.
func (t *Trazado) sinRepetidos() *Trazado {
	if len(t.Ops) < minOpsRepetidas || t.ligero || t.pre != 0 || t.Ops[0] != opMover {
		return nil
	}
	// Primero, barato: si se repite el comienzo de alguno de unos cuantos.
	const muestras = 16
	var claves [muestras]uint64
	var veces [muestras]int
	filtro, p, subs := uint64(0), 0, 0
	for i, op := range t.Ops {
		if op == opMover {
			if i > 0 && t.Ops[i-1] == opMover {
				return nil
			}
			h := huellaPunto(t.P[p], t.P[p+1])
			if subs < muestras {
				claves[subs] = h
				filtro |= 1 << (h & 63)
			}
			if subs++; filtro>>(h&63)&1 != 0 {
				for k := range min(subs, muestras) {
					if claves[k] == h {
						veces[k]++
						break
					}
				}
			}
		} else if i > 0 && t.Ops[i-1] == opCerrar {
			return nil // sigue desde donde empezó el anterior
		}
		p += numerosOps(t.Ops[i : i+1])
	}
	hay := 0
	for k := range min(subs, muestras) {
		if veces[k] > 1 {
			hay++
		}
	}
	if hay < muestras/2 {
		return nil
	}
	type sub struct{ o, p, fo, fp int }
	igual := func(a, b sub) bool {
		if a.fo-a.o != b.fo-b.o || string(t.Ops[a.o:a.fo]) != string(t.Ops[b.o:b.fo]) {
			return false
		}
		for k, v := range t.P[a.p:a.fp] {
			if v != t.P[b.p+k] {
				return false
			}
		}
		return true
	}
	vistos := map[uint64][]sub{}
	r := &Trazado{cx: t.cx, cy: t.cy, sx: t.sx, sy: t.sy, hay: t.hay}
	p = 0
	for i := 0; i < len(t.Ops); {
		j := i + 1
		for j < len(t.Ops) && t.Ops[j] != opMover {
			j++
		}
		s := sub{i, p, j, p + numerosOps(t.Ops[i:j])}
		h := uint64(j - i)
		for _, v := range t.P[s.p:s.fp] {
			h = (h ^ math.Float64bits(v)) * 0x9E3779B97F4A7C15
			h ^= h >> 29
		}
		i, p = j, s.fp
		repe := false
		for _, o := range vistos[h] {
			if repe = igual(o, s); repe {
				break
			}
		}
		if !repe {
			vistos[h] = append(vistos[h], s)
			r.Ops = append(r.Ops, t.Ops[s.o:s.fo]...)
			r.P = append(r.P, t.P[s.p:s.fp]...)
		}
	}
	return r
}
