package render

import (
	"image"
	"math"
	"math/rand"
	"testing"
)

// Reducir en paralelo da la media exacta de cada píxel de salida, con cualquier reparto.
func TestReducirBytes(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	for caso := range 40 {
		n, w, h := 1+2*(caso%2), 1+r.Intn(700), 1+r.Intn(900)
		px := make([]byte, n*w*h)
		r.Read(px)
		img := &imagenDec{}
		if caso%4 < 2 {
			img.cx, img.cy = cortesBloques(w, 1+r.Intn(5)), cortesBloques(h, 1+r.Intn(5))
		} else {
			a, b := r.Float64()*0.2, 0.7+r.Float64()*0.4
			if w < 2 || h < 2 {
				continue
			}
			// Siempre de una muestra o más por salida, como en decodificar.
			nx, ny := max(1, int(float64(w)*b/(1.01+3*r.Float64()))), max(1, int(float64(h)*b/(1.01+3*r.Float64())))
			img.cx, _ = cortesExactos(w, nx, a, b/float64(nx))
			img.cy, _ = cortesExactos(h, ny, 1-a, -b/float64(ny))
		}
		ow, oh := img.cx.n(), img.cy.n()
		img.w, img.h, img.px = ow, oh, make([]float32, 4*ow*oh)
		f := &filasImagen{n: n, nueva: func() func(int, []byte) {
			return func(y int, dst []byte) { copy(dst, px[y*n*w:]) }
		}}
		f.reducir(img, w, h)
		for range 200 {
			o, q := r.Intn(ow), r.Intn(oh)
			var suma [3]float64
			var peso float64
			for y := range h {
				py := float64(min(int64(y+1)*unCorte, img.cy.e[q+1]) - max(int64(y)*unCorte, img.cy.e[q]))
				for x := 0; x < w && py > 0; x++ {
					if p := py * float64(min(int64(x+1)*unCorte, img.cx.e[o+1])-max(int64(x)*unCorte, img.cx.e[o])); p > 0 {
						peso += p
						for k := range suma {
							suma[k] += p * float64(px[n*(y*w+x)+k%n])
						}
					}
				}
			}
			s := img.px[4*(q*ow+o):][:4]
			if (peso > 0) != (s[3] == 1) {
				t.Fatalf("caso %d (%dx%d a %dx%d) en %d,%d: opacidad %v con peso %v", caso, w, h, ow, oh, o, q, s[3], peso)
			}
			for k := 0; k < 3 && peso > 0; k++ {
				if math.Abs(float64(s[k])-suma[k]/peso/255) > 1e-5 {
					t.Fatalf("caso %d (%dx%d a %dx%d) en %d,%d: %v y debe ser %v", caso, w, h, ow, oh, o, q, s[k], suma[k]/peso/255)
				}
			}
		}
	}
}

// Los JPEG en color, con cualquier submuestreo, salen igual que píxel a píxel.
func TestPixelesYCbCr(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	for _, s := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410} {
		im := image.NewYCbCr(image.Rect(0, 0, 331, 207), s)
		r.Read(im.Y)
		r.Read(im.Cb)
		r.Read(im.Cr)
		px, n, w, h := pixelesJPEG(im)
		if n != 3 || w != 331 || h != 207 {
			t.Fatal(n, w, h)
		}
		for y := range h {
			for x := range w {
				a, b, c, _ := im.At(x, y).RGBA()
				if q := [3]byte(px[3*(y*w+x):]); q != [3]byte{byte(a >> 8), byte(b >> 8), byte(c >> 8)} {
					t.Fatalf("%v en %d,%d: %v", s, x, y, q)
				}
			}
		}
	}
}
