//go:build !linux && !windows

package main

import "runtime"

func memoriaTotal() int64 {
	if runtime.GOARCH == "wasm" {
		return 4 << 30 // no puede direccionar más
	}
	return 0
}
