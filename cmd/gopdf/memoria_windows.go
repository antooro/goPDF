package main

import (
	"syscall"
	"unsafe"
)

// memoriaTotal da los octetos del aparato, o 0 si no se sabe.
func memoriaTotal() int64 {
	var s struct { // MEMORYSTATUSEX
		tam, carga uint32
		total      uint64
		_          [6]uint64
	}
	s.tam = uint32(unsafe.Sizeof(s))
	f := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if f.Find() != nil {
		return 0
	}
	if r, _, _ := f.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return 0
	}
	return int64(s.total)
}
