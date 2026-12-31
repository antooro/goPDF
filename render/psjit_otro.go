//go:build !(arm64 && (darwin || linux))

package render

// Sin compilador a código nativo en esta plataforma: todos los tramos se interpretan.

type tramoJIT struct{}

func prepararJIT(f *funcionPS) {}

func (j *tramoJIT) ejecutar(l *lotePS, n int) bool { return false }

type memoriaJIT struct{}
