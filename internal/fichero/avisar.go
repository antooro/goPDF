//go:build darwin || linux || freebsd || netbsd || dragonfly

package fichero

import "syscall"

func avisar(a, n uintptr) { syscall.Syscall(syscall.SYS_MADVISE, a, n, syscall.MADV_WILLNEED) }
