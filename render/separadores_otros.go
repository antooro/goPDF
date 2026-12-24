//go:build !arm64

package render

func marcarSeparadores(b []byte, out []uint64) { marcarResto(b, out) }
