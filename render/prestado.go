package render

import "sync"

// Búferes de paso.
//
// Una página con fotos se decodifica a trozos, muchos a la vez, y cada trozo necesita sitio para sus sumas. Pedirlo de
// nuevo cada vez no es gratis: son bloques grandes, que en Go salen todos del mismo montón, con un cerrojo y una llamada
// al sistema por bloque, y llenan la memoria de sobras que hay que recoger varias veces por página. Aquí se prestan.

// prestados guarda los T que no se están usando.
type prestados[T any] struct{ p sync.Pool }

func (l *prestados[T]) tomar() *T {
	if v, _ := l.p.Get().(*T); v != nil {
		return v
	}
	return new(T)
}

func (l *prestados[T]) devolver(v *T) { l.p.Put(v) }

// aCeros deja *s con n elementos a cero, en su misma memoria si cabe, y lo devuelve.
func aCeros[T any](s *[]T, n int) []T {
	if cap(*s) < n {
		*s = make([]T, n)
		return *s
	}
	*s = (*s)[:n]
	clear(*s)
	return *s
}
