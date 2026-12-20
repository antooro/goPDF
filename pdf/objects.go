// Package pdf lee la estructura de un fichero PDF: objetos, tabla xref, object streams, filtros y árbol de
// páginas. No dibuja nada: eso es cosa del paquete render.
package pdf

import "fmt"

// Tipos de objeto PDF. Un objeto es un valor de Go de uno de estos tipos:
//
//	nil (null), bool, int, float64, Name, String, Array, Dict, Ref, *Stream
type (
	Name   string
	String string
	Array  []any
	Dict   map[Name]any
	Ref    struct{ N, G int }
)

// Stream es un diccionario con datos. Raw apunta a los bytes tal cual están en el fichero (sin filtros).
type Stream struct {
	Dict Dict
	Raw  []byte
	Ref  Ref // objeto que lo contiene, si es indirecto (para cachés)
}

func (r Ref) String() string { return fmt.Sprintf("%d %d R", r.N, r.G) }

// Num convierte un número PDF (entero o real) a float64.
func Num(o any) (float64, bool) {
	switch v := o.(type) {
	case int:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

// Int convierte un número PDF a entero (los reales se truncan).
func Int(o any) (int, bool) {
	switch v := o.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	}
	return 0, false
}
