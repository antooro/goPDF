package jbig2

import "sort"

// lista son los símbolos que da un diccionario. Un diccionario puede dar los de otros, enteros y varias veces, y con unos
// pocos encadenados salen miles de millones: a partir de maxHoja no se copian, se apunta a los del otro.
type lista struct {
	n      int
	hoja   []*mapa // si caben juntos
	partes []*lista
	fin    []int // dónde acaba cada parte
}

const (
	maxHoja     = 1 << 16
	maxSimbolos = 1<<31 - 1
)

func unaLista(ms []*mapa) *lista { return &lista{n: len(ms), hoja: ms} }

// juntar pone unas listas detrás de otras.
func juntar(ls []*lista) *lista {
	r := &lista{}
	for _, l := range ls {
		if l.n > maxSimbolos-r.n {
			panic(errMal)
		}
		if l.n > 0 {
			r.n += l.n
			r.partes, r.fin = append(r.partes, l), append(r.fin, r.n)
		}
	}
	if len(r.partes) == 1 {
		return r.partes[0]
	}
	if r.n <= maxHoja {
		r.hoja = r.volcar(make([]*mapa, 0, r.n))
		r.partes, r.fin = nil, nil
	}
	return r
}

func (l *lista) volcar(ms []*mapa) []*mapa {
	ms = append(ms, l.hoja...)
	for _, p := range l.partes {
		ms = p.volcar(ms)
	}
	return ms
}

func (l *lista) en(i int) *mapa {
	for l.partes != nil {
		k := sort.SearchInts(l.fin, i+1)
		if k > 0 {
			i -= l.fin[k-1]
		}
		l = l.partes[k]
	}
	return l.hoja[i]
}

// trozo da los que van de a a b.
func (l *lista) trozo(a, b int) *lista {
	if a == 0 && b == l.n {
		return l
	}
	if l.partes == nil {
		return unaLista(l.hoja[a:b:b])
	}
	var ls []*lista
	for k := sort.SearchInts(l.fin, a+1); k < len(l.partes); k++ {
		ini := l.fin[k] - l.partes[k].n
		if ini >= b {
			break
		}
		ls = append(ls, l.partes[k].trozo(max(a-ini, 0), min(b-ini, l.partes[k].n)))
	}
	return juntar(ls)
}
