//go:build unix

package fichero

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// Proyectar da los n octetos de f sin copiarlos, solo para leer. Se devuelven con Soltar. compartido: los cambios que
// otro programa haga en el fichero se ven.
func Proyectar(f *os.File, n int64, compartido bool) ([]byte, error) {
	if int64(int(n)) != n {
		return nil, errors.New("fichero demasiado grande para este aparato")
	}
	modo := syscall.MAP_PRIVATE
	if compartido {
		modo = syscall.MAP_SHARED
	}
	return syscall.Mmap(int(f.Fd()), 0, int(n), syscall.PROT_READ, modo)
}

// Soltar devuelve lo que dio Proyectar; después no se puede leer.
func Soltar(b []byte) { syscall.Munmap(b) }

// Avisar dice al sistema que b, que puede ser parte de un fichero proyectado, se va a leer pronto.
func Avisar(b []byte) {
	const pag = 1 << 14
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	a := p &^ (pag - 1)
	n := int(p-a) + len(b)
	avisar(a, uintptr(n))
}
