package render

import (
	"syscall"
	"unsafe"
)

// memoriaPartida da n octetos seguidos a cero, fuera del montón de Go, o nil si no se puede. Hay que devolverla con
// soltarPartida o quedársela.
//
// La primera vez que se toca cada página de memoria, macOS coge un cerrojo del bloque que se pidió. Si es uno grande y lo
// llenan diez hilos, hacen cola: tardan más que uno solo. Hecho de muchos bloques pegados, cada hilo va por el suyo.
func memoriaPartida(n int) []byte {
	const trozo = 1 << 20
	const datos, propia = syscall.PROT_READ | syscall.PROT_WRITE, syscall.MAP_ANON | syscall.MAP_PRIVATE
	total := (n + trozo - 1) &^ (trozo - 1)
	p, _, e := syscall.Syscall6(syscall.SYS_MMAP, 0, uintptr(total), datos, propia, ^uintptr(0), 0)
	if e != 0 {
		return nil
	}
	for i := trozo; i < total; i += trozo {
		// Si falla, ese trozo sigue siendo del primer bloque.
		syscall.Syscall6(syscall.SYS_MMAP, p+uintptr(i), trozo, datos, propia|syscall.MAP_FIXED, ^uintptr(0), 0)
	}
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), total)[:n]
}

func soltarPartida(b []byte) {
	if b = b[:cap(b)]; len(b) > 0 {
		syscall.Syscall(syscall.SYS_MUNMAP, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0)
	}
}
