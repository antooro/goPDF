package render

import (
	"runtime"
	"testing"
)

// Un trazo a rayas larguísimo que la matriz aplasta dentro de la página no llena la memoria de rayas.
func TestGuionesAplastados(t *testing.T) {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	lienzoCon(200, 200, "[17.7] 2 d 92 w -19 36 0.0000001 0 104 8 cm 5 1 m 0 4294967296 0 40 y S", nil)
	runtime.ReadMemStats(&b)
	if mb := (b.TotalAlloc - a.TotalAlloc) >> 20; mb > 500 {
		t.Fatal("MB pedidos:", mb)
	}
}
