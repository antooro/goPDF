package render

import (
	"math/rand"
	"testing"
)

func TestSumarCanales(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	b := make([]byte, 5000)
	for _, lleno := range []bool{false, true} {
		for i := range b {
			b[i] = byte(r.Intn(256))
			if lleno {
				b[i] = 255
			}
		}
		for k := 0; k < 700; k++ {
			ini := r.Intn(40)
			p := b[ini : ini+k]
			if k > 690 {
				p = b
			}
			for _, n := range []int{1, 3} {
				for c0 := 0; c0 < n; c0++ {
					acc, quiero := [3]uint32{7, 8, 9}, [3]uint32{7, 8, 9}
					sumarCanales(p, c0, n, acc[:n])
					for i, v := range p {
						quiero[(c0+i)%n] += uint32(v)
					}
					if acc != quiero {
						t.Fatalf("%d octetos, %d canales desde %d: %v, quiero %v", len(p), n, c0, acc, quiero)
					}
				}
			}
		}
	}
}
