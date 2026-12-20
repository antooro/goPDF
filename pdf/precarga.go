package pdf

import (
	"os"
	"syscall"
	"unsafe"
)

// precargar avisa al sistema de que b (que puede ser parte de un fichero proyectado) se va a leer pronto,
// para que lo traiga del disco por adelantado. Sin efecto si no es memoria proyectada o ya está en memoria.
func precargar(b []byte) {
	if len(b) < 1<<24 || sinPrecarga {
		return
	}
	const pag = 1 << 14
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	a := p &^ (pag - 1)
	n := int(p-a) + len(b)
	syscall.Syscall(syscall.SYS_MADVISE, a, uintptr(n), syscall.MADV_WILLNEED)
}

var sinPrecarga = os.Getenv("GOPDF_SINPRECARGA") != ""
