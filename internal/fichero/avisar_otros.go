//go:build unix && !(darwin || linux || freebsd || netbsd || dragonfly)

package fichero

func avisar(a, n uintptr) {}
