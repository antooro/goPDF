package render

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Varios hilos que piden lo mismo a la vez lo hacen una sola vez; y si quien lo hace falla, los demás no se quedan
// esperando.
func TestUnaVez(t *testing.T) {
	c := NuevasCaches()
	m := map[int]int{}
	var veces atomic.Int32
	pedir := func(k int, falla bool) (v int) {
		defer func() { recover() }()
		return unaVez(c, m, k, func() int {
			n := veces.Add(1)
			time.Sleep(5 * time.Millisecond)
			if falla && n == 1 {
				panic("mal")
			}
			return 10 * k
		}, func(int) {})
	}
	for _, falla := range []bool{false, true} {
		veces.Store(0)
		k, buenas := 7, atomic.Int32{}
		if falla {
			k = 8
		}
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() {
				if pedir(k, falla) == 10*k {
					buenas.Add(1)
				}
			})
		}
		wg.Wait()
		if q, b := int32(1), int32(16); !falla && (veces.Load() != q || buenas.Load() != b) {
			t.Fatalf("hecho %d veces, %d buenas", veces.Load(), buenas.Load())
		}
		if falla && (veces.Load() != 2 || buenas.Load() != 15) {
			t.Fatalf("con fallo: hecho %d veces, %d buenas", veces.Load(), buenas.Load())
		}
	}
	if len(c.haciendo) != 0 {
		t.Fatal("quedan cosas a medias")
	}
}
