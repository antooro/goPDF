package jpx

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// foto es la imagen de la que salen todos los ficheros de testdata (hechos con opj_compress).
func foto(t testing.TB) (w, h int, px []byte) {
	b, err := os.ReadFile("testdata/foto.ppm")
	if err != nil {
		t.Fatal(err)
	}
	return 83, 61, b[len(b)-3*83*61:]
}

func ficheros(t testing.TB) []string {
	fs, _ := filepath.Glob("testdata/*.j*2*")
	if len(fs) < 13 {
		t.Fatal("faltan ficheros de prueba")
	}
	return fs
}

func TestDecodificar(t *testing.T) {
	w, h, px := foto(t)
	for _, f := range ficheros(t) {
		b, _ := os.ReadFile(f)
		im, err := Abrir(b)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		ps, err := im.Decodificar(0)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		mayor, suma := 0, 0
		for c, p := range ps {
			if p.W != w || p.H != h || p.Bits != 8 {
				t.Fatalf("%s: %dx%d de %d bits", f, p.W, p.H, p.Bits)
			}
			for i, v := range p.V {
				d := int(v) - int(px[3*i+c])
				d = max(d, -d)
				mayor, suma = max(mayor, d), suma+d
			}
		}
		media := float64(suma) / float64(len(ps)*w*h)
		if bytes.Contains([]byte(f), []byte("irrev")) {
			if media > 6 {
				t.Errorf("%s: diferencia media %.2f", f, media)
			}
		} else if mayor != 0 {
			t.Errorf("%s: sin pérdidas, y difiere hasta %d (media %.2f)", f, mayor, media)
		}
	}
}

// Saltarse niveles da la mitad de tamaño y una imagen parecida a la promediada.
func TestReducir(t *testing.T) {
	w, h, px := foto(t)
	for _, f := range []string{"testdata/lrcp.j2k", "testdata/irrev.j2k", "testdata/rlcp.j2k"} {
		b, _ := os.ReadFile(f)
		im, _ := Abrir(b)
		ps, err := im.Decodificar(1)
		if err != nil || ps[0].W != (w+1)/2 || ps[0].H != (h+1)/2 {
			t.Fatalf("%s: %v %dx%d", f, err, ps[0].W, ps[0].H)
		}
		suma, n := 0.0, 0
		for y := 1; y < 19; y++ { // la zona sin ruido ni bordes duros
			for x := 1; x < 9; x++ {
				m := 0
				for _, d := range [4]int{0, 1, w, w + 1} {
					m += int(px[3*(2*y*w+2*x+d)])
				}
				d := float64(ps[0].V[y*ps[0].W+x]) - float64(m)/4
				suma, n = suma+max(d, -d), n+1
			}
		}
		if suma/float64(n) > 8 {
			t.Errorf("%s: a media resolución, diferencia media %.1f", f, suma/float64(n))
		}
	}
}

// Ficheros cortados o con octetos cambiados: nunca se cuelga ni se cae.
func TestRotos(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	veces := 120
	if testing.Short() {
		veces = 20
	}
	for _, f := range ficheros(t) {
		b, _ := os.ReadFile(f)
		for k := 0; k < veces; k++ {
			q := bytes.Clone(b)
			for n := 1 + r.Intn(4); n > 0; n-- {
				i := r.Intn(len(q))
				if k%2 == 0 {
					i = r.Intn(min(len(q), 220)) // las cabeceras
				}
				q[i] = byte(r.Intn(256))
			}
			if k%5 == 0 {
				q = q[:r.Intn(len(q))]
			}
			ini := time.Now()
			if im, err := Abrir(q); err == nil && im.Cabe(3) && im.W*im.H < 1<<22 {
				im.Decodificar(r.Intn(3))
			}
			if d := time.Since(ini); d > 5*time.Second {
				t.Errorf("%s, cambio %d: %v", f, k, d)
			}
		}
	}
}

func BenchmarkDecodificar(b *testing.B) {
	d, _ := os.ReadFile("testdata/lrcp.j2k")
	for b.Loop() {
		im, _ := Abrir(d)
		im.Decodificar(0)
	}
}
