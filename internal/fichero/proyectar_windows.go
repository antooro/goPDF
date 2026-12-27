package fichero

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// Las que se han proyectado de verdad: las demás son memoria corriente y las recoge Go.
var proyectadas sync.Map

// Proyectar da los n octetos de f sin copiarlos, solo para leer. Se devuelven con Soltar. Mientras, Windows no deja
// borrar ni recortar el fichero. Si no se puede proyectar (hay unidades de red que no dejan), los lee.
func Proyectar(f *os.File, n int64, compartido bool) ([]byte, error) {
	if n <= 0 {
		return nil, errVacio
	}
	if int64(int(n)) != n {
		return copiar(f, n)
	}
	h, err := syscall.CreateFileMapping(syscall.Handle(f.Fd()), nil, syscall.PAGE_READONLY, 0, 0, nil)
	if err != nil {
		return copiar(f, n)
	}
	// La vista mantiene viva la proyección aunque se cierre su asa.
	defer syscall.CloseHandle(h)
	p, err := syscall.MapViewOfFile(h, syscall.FILE_MAP_READ, 0, 0, uintptr(n))
	if err != nil {
		return copiar(f, n)
	}
	proyectadas.Store(p, true)
	// p no es memoria de Go: se lee como puntero sin pasar por una conversión que el recolector pudiera malinterpretar.
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), int(n)), nil
}

// Soltar devuelve lo que dio Proyectar; después no se puede leer.
func Soltar(b []byte) {
	p := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
	if _, si := proyectadas.LoadAndDelete(p); si {
		syscall.UnmapViewOfFile(p)
	}
}

// Avisar no hace nada: Windows ya adelanta la lectura.
func Avisar(b []byte) {}
