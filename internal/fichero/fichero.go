// Package fichero pone un fichero entero en memoria de la forma más barata que tenga cada sistema.
package fichero

import (
	"errors"
	"io"
	"os"
)

var errVacio = errors.New("fichero vacío")

// copiar lee los n primeros octetos de f, para donde no se puede proyectar.
func copiar(f *os.File, n int64) ([]byte, error) {
	if n <= 0 {
		return nil, errVacio
	}
	if int64(int(n)) != n {
		return nil, errors.New("fichero demasiado grande para este aparato")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(io.NewSectionReader(f, 0, n), b); err != nil {
		return nil, err
	}
	return b, nil
}
