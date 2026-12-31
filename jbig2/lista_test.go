package jbig2

import (
	"math/rand"
	"testing"
)

// Una lista de símbolos hecha de otras da lo mismo que copiarlos todos.
func TestListaSimbolos(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	nueva := func(n int) (*lista, []*mapa) {
		ms := make([]*mapa, n)
		for i := range ms {
			ms[i] = &mapa{w: i}
		}
		return unaLista(ms), ms
	}
	for range 20 {
		var ls []*lista
		var todos []*mapa
		for range 6 {
			l, ms := nueva(r.Intn(30000))
			ls, todos = append(ls, l), append(todos, ms...)
		}
		l := juntar(ls)
		l, todos = juntar([]*lista{l, l}), append(todos, todos...)
		a := r.Intn(len(todos))
		b := a + r.Intn(len(todos)-a)
		c := l.trozo(a, b)
		if l.n != len(todos) || c.n != b-a {
			t.Fatal(l.n, len(todos), c.n, b-a)
		}
		for range 500 {
			if i := r.Intn(len(todos)); l.en(i) != todos[i] {
				t.Fatal("en", i)
			}
			if c.n > 0 {
				if i := r.Intn(c.n); c.en(i) != todos[a+i] {
					t.Fatal("trozo", i)
				}
			}
		}
	}
	// Duplicar treinta veces no cuesta memoria.
	l, ms := nueva(1)
	for range 30 {
		l = juntar([]*lista{l, l})
	}
	if l.n != 1<<30 || l.en(1<<29+7) != ms[0] {
		t.Fatal(l.n)
	}
}
