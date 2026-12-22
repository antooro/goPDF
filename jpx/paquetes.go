package jpx

import (
	"errors"
	"math/bits"
	"sort"
)

// Paquetes (ISO 15444-1, anexo B): qué trozos de qué bloques trae cada uno.

type segmento struct {
	pasos, max int
	n          int // bytes
}

type bloque struct {
	x0, y0, x1, y1 int32 // en la banda
	incluido       bool
	ceros          int32 // planos de bits vacíos
	lblock         int32
	segs           []segmento
	trozos         [][]byte
}

type distrito struct { // «precinct» en una banda
	bw, bh  int
	bloques []bloque
	inc     arbol
	cer     arbol
}

type banda struct {
	tipo           int
	x0, y0, x1, y1 int
	planos         int
	delta          float32
	dist           []distrito
}

type resolucion struct {
	x0, y0, x1, y1 int
	ppx, ppy       uint
	pw, ph         int
	bandas         []banda
	capa           []int32 // por distrito, la siguiente capa que toca leer
}

// arbol de etiquetas (B.10.2).
type arbol struct {
	nodos []nodo
}

type nodo struct {
	padre       int32
	valor, bajo int32
}

func (a *arbol) hacer(w, h int) {
	type nivel struct{ w, h, ini int }
	var ns []nivel
	total := 0
	for {
		ns = append(ns, nivel{w, h, total})
		total += w * h
		if w <= 1 && h <= 1 {
			break
		}
		w, h = (w+1)/2, (h+1)/2
	}
	a.nodos = make([]nodo, total)
	for k, n := range ns {
		for y := 0; y < n.h; y++ {
			for x := 0; x < n.w; x++ {
				p := int32(-1)
				if k+1 < len(ns) {
					p = int32(ns[k+1].ini + y/2*ns[k+1].w + x/2)
				}
				a.nodos[n.ini+y*n.w+x] = nodo{padre: p, valor: 1 << 30}
			}
		}
	}
}

// menor dice si el valor de la hoja es menor que tope, leyendo los bits que hagan falta.
func (a *arbol) menor(r *lectorCab, hoja int, tope int32) bool {
	var pila [32]int32
	n := 0
	for i := int32(hoja); i >= 0; i = a.nodos[i].padre {
		pila[n] = i
		n++
	}
	bajo := int32(0)
	for n--; ; n-- {
		q := &a.nodos[pila[n]]
		bajo = max(bajo, q.bajo)
		for bajo < tope && bajo < q.valor {
			if r.bit() != 0 {
				q.valor = bajo
			} else {
				bajo++
			}
		}
		q.bajo = bajo
		if n == 0 {
			return q.valor < tope
		}
	}
}

// lectorCab lee los bits de una cabecera de paquete; detrás de un 0xFF solo van siete.
type lectorCab struct {
	d   []byte
	p   int
	b   byte
	ct  uint
	fin bool
}

func (r *lectorCab) bit() int {
	if r.ct == 0 {
		r.ct = 8
		if r.b == 0xFF {
			r.ct = 7
		}
		if r.p >= len(r.d) {
			r.fin = true
			r.b = 0
			return 0
		}
		r.b = r.d[r.p]
		r.p++
	}
	r.ct--
	return int(r.b >> r.ct & 1)
}

func (r *lectorCab) bits(n int) int {
	v := 0
	for ; n > 0; n-- {
		v = v<<1 | r.bit()
	}
	return v
}

func (r *lectorCab) pasos() int {
	if r.bit() == 0 {
		return 1
	}
	if r.bit() == 0 {
		return 2
	}
	if v := r.bits(2); v < 3 {
		return 3 + v
	}
	if v := r.bits(5); v < 31 {
		return 6 + v
	}
	return 37 + r.bits(7)
}

var errFin = errors.New("jpx: datos cortados")

// paquete lee un paquete de los distritos k de la resolución. cab es de donde salen las cabeceras (nil: de los datos).
func (tl *tesela) paquete(rs *resolucion, k, capa, estilo int) error {
	d := tl.datos
	if len(d) == 0 {
		return errFin
	}
	if len(d) >= 6 && d[0] == 0xFF && d[1] == 0x91 {
		d = d[6:]
	}
	aparte := tl.cabeceras != nil
	r := lectorCab{d: d}
	if aparte {
		r.d = tl.cabeceras
	}
	type trozo struct {
		b    *bloque
		s, n int
	}
	var trozos []trozo
	if r.bit() != 0 {
		for i := range rs.bandas {
			ds := &rs.bandas[i].dist[k]
			for j := range ds.bloques {
				b := &ds.bloques[j]
				if !b.incluido {
					if !ds.inc.menor(&r, j, int32(capa+1)) {
						continue
					}
				} else if r.bit() == 0 {
					continue
				}
				if r.fin {
					return errFin
				}
				if !b.incluido {
					z := int32(1)
					for !ds.cer.menor(&r, j, z) {
						if z++; z > 80 || r.fin {
							return errFin
						}
					}
					b.incluido, b.ceros, b.lblock = true, z-1, 3
				}
				np := r.pasos()
				for r.bit() != 0 {
					if b.lblock++; b.lblock > 32 {
						return errFin
					}
				}
				for np > 0 {
					if n := len(b.segs); n == 0 || b.segs[n-1].pasos == b.segs[n-1].max {
						b.segs = append(b.segs, segmento{max: maxPasos(b.segs, estilo)})
					}
					s := &b.segs[len(b.segs)-1]
					q := min(np, s.max-s.pasos)
					n := r.bits(int(b.lblock) + bits.Len(uint(q)) - 1)
					if r.fin {
						return errFin
					}
					s.pasos += q
					np -= q
					trozos = append(trozos, trozo{b, len(b.segs) - 1, n})
				}
			}
		}
	}
	if r.fin {
		return errFin
	}
	if r.b == 0xFF && r.p < len(r.d) { // relleno detrás de un 0xFF final
		r.p++
	}
	resto := r.d[r.p:]
	if len(resto) >= 2 && resto[0] == 0xFF && resto[1] == 0x92 {
		resto = resto[2:]
	}
	if aparte {
		tl.cabeceras = resto
	} else {
		d = resto
	}
	for _, t := range trozos {
		n := min(t.n, len(d))
		t.b.trozos = append(t.b.trozos, d[:n:n])
		t.b.segs[t.s].n += n
		if d = d[n:]; n < t.n {
			tl.datos = nil
			return errFin
		}
	}
	tl.datos = d
	return nil
}

// maxPasos: cuántos pasos caben en el segmento que sigue a segs.
func maxPasos(segs []segmento, estilo int) int {
	switch {
	case estilo&estTermina != 0:
		return 1
	case estilo&estPerezoso == 0:
		return 1 << 20
	case len(segs) == 0:
		return 10
	case segs[len(segs)-1].max == 2:
		return 1
	}
	return 2
}

type progresion struct {
	r0, c0, capas, r1, c1, orden int
}

// leerPaquetes recorre los paquetes de la tesela en su orden (B.12).
func (tl *tesela) leerPaquetes() {
	for _, p := range tl.progs {
		if tl.recorrer(p) != nil {
			return
		}
	}
}

func (tl *tesela) recorrer(p progresion) error {
	type pos struct {
		r, c, k int
		x, y    int64
	}
	var ps []pos
	for c := p.c0; c < min(p.c1, len(tl.comp)); c++ {
		tc := &tl.comp[c]
		nl := len(tc.res) - 1
		for r := p.r0; r < min(p.r1, nl+1); r++ {
			rs := &tc.res[r]
			if tl.vistas += rs.pw * rs.ph; tl.vistas > maxVistas {
				return errMal
			}
			for k := 0; k < rs.pw*rs.ph; k++ {
				q := pos{r: r, c: c, k: k}
				if p.orden >= 2 {
					q.x = max(int64(tl.x0), int64(rs.x0>>rs.ppx+k%rs.pw)<<rs.ppx<<uint(nl-r)*int64(tc.dx))
					q.y = max(int64(tl.y0), int64(rs.y0>>rs.ppy+k/rs.pw)<<rs.ppy<<uint(nl-r)*int64(tc.dy))
				}
				ps = append(ps, q)
			}
		}
	}
	yx := func(a, b *pos) (bool, bool) {
		if a.y != b.y {
			return a.y < b.y, true
		}
		return a.x < b.x, a.x != b.x
	}
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := &ps[i], &ps[j]
		if p.orden <= 2 && a.r != b.r {
			return a.r < b.r
		}
		if p.orden == 4 && a.c != b.c {
			return a.c < b.c
		}
		if p.orden >= 2 {
			if m, ok := yx(a, b); ok {
				return m
			}
		}
		if a.c != b.c {
			return a.c < b.c
		}
		if a.r != b.r {
			return a.r < b.r
		}
		return a.k < b.k
	})
	uno := func(q *pos, l int) error {
		rs := &tl.comp[q.c].res[q.r]
		if int(rs.capa[q.k]) != l {
			return nil
		}
		rs.capa[q.k]++
		return tl.paquete(rs, q.k, l, tl.comp[q.c].par.estilo)
	}
	capas := min(p.capas, tl.capas)
	switch p.orden {
	case 0: // capa, resolución, componente, posición
		for l := 0; l < capas; l++ {
			for i := range ps {
				if err := uno(&ps[i], l); err != nil {
					return err
				}
			}
		}
	case 1: // resolución, capa, componente, posición
		for i := 0; i < len(ps); {
			j := i
			for j < len(ps) && ps[j].r == ps[i].r {
				j++
			}
			for l := 0; l < capas; l++ {
				for k := i; k < j; k++ {
					if err := uno(&ps[k], l); err != nil {
						return err
					}
				}
			}
			i = j
		}
	default:
		for i := range ps {
			for l := 0; l < capas; l++ {
				if err := uno(&ps[i], l); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
