package render

import (
	"math/rand"
	"testing"
)

// Los rangos de un CMap pueden pisarse: en cada código manda el último definido, y el resto del rango pisado sigue valiendo.
func TestSinSolapes(t *testing.T) {
	c := &cmap{rangos: sinSolapes([]rangoCID{{1, 0x20, 0x7e, 3, false}, {1, 0x58, 0x58, 500, false}})}
	for v, bien := range map[uint32]int{0x20: 3, 0x57: 0x3a, 0x58: 500, 0x59: 0x3c, 0x7e: 0x61} {
		if g, ok := c.buscar(1, v); !ok || g != bien {
			t.Errorf("código %x: %d, debe ser %d", v, g, bien)
		}
	}
	az := rand.New(rand.NewSource(1))
	for vuelta := range 300 {
		var r []rangoCID
		for range az.Intn(12) {
			lo := uint32(az.Intn(60))
			r = append(r, rangoCID{1 + az.Intn(2), lo, lo + uint32(az.Intn(30)) - uint32(az.Intn(2)), az.Intn(1000), false})
		}
		c := &cmap{rangos: sinSolapes(r)}
		for n := 1; n <= 2; n++ {
			for v := range uint32(100) {
				g, ok := 0, false
				for _, e := range r {
					if e.n == n && e.lo <= v && v <= e.hi {
						g, ok = e.cid+int(v-e.lo), true
					}
				}
				if g2, ok2 := c.buscar(n, v); g != g2 || ok != ok2 {
					t.Fatalf("vuelta %d, código %d de %d octetos: %d %v, debe ser %d %v; %v", vuelta, v, n, g2, ok2, g, ok, r)
				}
			}
		}
	}
	// El tope del espacio de códigos no se desborda.
	c = &cmap{rangos: sinSolapes([]rangoCID{{4, 0, 0xFFFFFFFF, 0, false}, {4, 0xFFFFFFFF, 0xFFFFFFFF, 7, false}})}
	if g, _ := c.buscar(4, 0xFFFFFFFF); g != 7 {
		t.Errorf("último código: %d, debe ser 7", g)
	}
}
