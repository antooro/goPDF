package render

import (
	"math/rand"
	"testing"
)

// Con cualquier tinta, lo mismo que píxel a píxel, salvo el redondeo.
func TestConvertirTintas(t *testing.T) {
	az := rand.New(rand.NewSource(3))
	for _, dec := range [][2][]float64{{{0, 0, 0, 0}, {1, 1, 1, 1}}, {{1, 1, 1, 1}, {0, 0, 0, 0}}, {{0, .2, 1, 0}, {.5, 1, 0, 2}}} {
		conv := convertirTintas(esCMYK{}, dec[0], dec[1])
		const n = 200003
		cmyk, rgb := make([]byte, 4*n), make([]byte, 3*n+2)
		az.Read(cmyk)
		copy(cmyk, []byte{0, 0, 0, 0, 255, 255, 255, 255, 0, 0, 0, 255, 255, 0, 0, 0})
		rgb[3*n], rgb[3*n+1] = 77, 78
		conv(rgb[:3*n], cmyk)
		if rgb[3*n] != 77 || rgb[3*n+1] != 78 {
			t.Fatal("escribe de más")
		}
		distintos := 0
		for i := range n {
			c := make([]float64, 4)
			for j := range c {
				c[j] = dec[0][j] + float64(cmyk[4*i+j])*(dec[1][j]-dec[0][j])/255
			}
			r, g, b := esCMYK{}.RGB(c)
			for k, v := range [3]float32{r, g, b} {
				if d := int(aByte(v)) - int(rgb[3*i+k]); d != 0 {
					if distintos++; d < -1 || d > 1 {
						t.Fatalf("%v: canal %d, %d en vez de %d", cmyk[4*i:4*i+4], k, rgb[3*i+k], aByte(v))
					}
				}
			}
		}
		if distintos > 3*n/50 {
			t.Errorf("%d de %d distintos en 1", distintos, 3*n)
		}
		t.Log(distintos, 3*n)
	}
}

func BenchmarkConvertirTintas(b *testing.B) {
	cmyk, rgb := make([]byte, 4<<16), make([]byte, 3<<16)
	rand.New(rand.NewSource(1)).Read(cmyk)
	conv := convertirTintas(esCMYK{}, make([]float64, 4), []float64{1, 1, 1, 1})
	b.SetBytes(1 << 16)
	for b.Loop() {
		conv(rgb, cmyk)
	}
}
