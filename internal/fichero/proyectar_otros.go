//go:build !unix && !windows

package fichero

import "os"

// Proyectar lee los n octetos de f: aquí no se puede proyectar un fichero.
func Proyectar(f *os.File, n int64, compartido bool) ([]byte, error) { return copiar(f, n) }

// Soltar no hace nada: la memoria la recoge Go.
func Soltar(b []byte) {}

// Avisar no hace nada.
func Avisar(b []byte) {}
