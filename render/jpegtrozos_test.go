package render

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand"
	"testing"
)

// fotoDePrueba: manchas suaves con grano, para que haya bloques de todas clases.
func fotoDePrueba(w, h int, az *rand.Rand, grano float64) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			g := 0.0
			if (x/200+y/150)%3 != 0 {
				g = grano * (az.Float64() - 0.5)
			}
			v := func(a, b float64) uint8 {
				return uint8(min(max(128+90*math.Sin(float64(x)/a)*math.Cos(float64(y)/b)+g, 0), 255))
			}
			im.SetRGBA(x, y, color.RGBA{v(97, 61), v(45, 133), v(211, 80), 255})
		}
	}
	return im
}

func TestJPEGPorTrozos(t *testing.T) {
	az := rand.New(rand.NewSource(5))
	repartidos := 0
	for _, p := range []struct {
		w, h, cal int
		grano     float64
	}{{1600, 1200, 75, 60}, {2001, 1503, 90, 20}, {1200, 900, 95, 200}, {900, 1700, 60, 120}} {
		var b bytes.Buffer
		var im image.Image = fotoDePrueba(p.w, p.h, az, p.grano)
		if p.cal == 60 { // de un solo componente
			g := image.NewGray(im.Bounds())
			for y := range p.h {
				for x := range p.w {
					g.Set(x, y, im.At(x, y))
				}
			}
			im = g
		}
		jpeg.Encode(&b, im, &jpeg.Options{Quality: p.cal})
		if !comparaJPEG(t, "trozos", b.Bytes()) {
			t.Error("no se lee")
		}
		// Los puntos de corte, contra lo que hay leyendo desde el principio.
		l := &lectorJPEG{b: b.Bytes()}
		espiaArranques = func(s *pasadaJPEG, as []arranqueJPEG) {
			if as == nil {
				return
			}
			repartidos++
			r, ant, m := bitsJPEG{b: s.tramos[0]}, [4]int32{}, 0
			for k, a := range as {
				for ; m < a.m; m++ {
					s.saltarUnidad(&r, &ant)
				}
				if ant != a.ant || lugarJPEG(r.b, r.p, r.n) != lugarJPEG(r.b, a.r.p, a.r.n) {
					t.Fatalf("trozo %d: mal cortado", k)
				}
			}
		}
		if err := l.leer(); err != nil {
			t.Error(err)
		}
		espiaArranques = nil
		// Con datos rotos, lo mismo que image/jpeg o un error.
		for range 12 {
			c := bytes.Clone(b.Bytes())
			for range 1 + az.Intn(3) {
				c[len(c)/20+az.Intn(len(c)*19/20)] ^= 1 << az.Intn(8)
			}
			comparaJPEG(t, "rota", c)
		}
	}
	if repartidos == 0 {
		t.Skip("aquí no se reparte (pocos hilos)")
	}
	t.Log(repartidos, "repartidas")
}
