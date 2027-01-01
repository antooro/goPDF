package render

import (
	"math/rand"
	"testing"
)

// Mezclar recordando el píxel de al lado da lo mismo, bit a bit, que mezclar siempre.
func TestMezclarRepetido(t *testing.T) {
	azar := rand.New(rand.NewSource(6))
	for modo := FNormal; modo <= FLuminosity; modo++ {
		var r repetido
		var p [4]float32
		var cs [3]float32
		as := float32(0.5)
		for range 3000 {
			switch azar.Intn(6) { // casi siempre igual que el anterior, o cambia una sola cosa
			case 0:
				p[3] = azar.Float32()
				for k := range 3 {
					p[k] = azar.Float32() * p[3]
				}
			case 1:
				cs[azar.Intn(3)] = azar.Float32()
			case 2:
				as = azar.Float32()
			}
			a, b := p, p
			mezclar(a[:], cs, as, modo)
			r.mezclar(b[:], cs, as, modo)
			if a != b {
				t.Fatalf("modo %v: %v y no %v", modo, b, a)
			}
		}
	}
}
