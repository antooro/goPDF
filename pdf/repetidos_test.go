package pdf

import (
	"fmt"
	"sync"
	"testing"
)

// Los objetos salen iguales pedidos una vez o muchas, desde varios hilos, con números que caen en el mismo hueco, y se
// olvidan con el resto de la caché.
func TestRepetidos(t *testing.T) {
	d := &Doc{xref: make([]entrada, 2000), cache: map[int]any{}}
	poner := func(v int) {
		for n := 1; n < 2000; n++ {
			d.cache[n] = fmt.Sprint(n * v)
		}
	}
	for v := 1; v <= 2; v++ {
		d.olvidar()
		poner(v)
		var wg sync.WaitGroup
		for h := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range 20000 {
					n := 1 + (i*(2*h+1))%1999
					if o := d.Obj(n); o != fmt.Sprint(n*v) {
						t.Errorf("objeto %d: %v", n, o)
						return
					}
				}
			}()
		}
		wg.Wait()
	}
}
