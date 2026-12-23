package pdf

import (
	"bytes"
	"io"
	"math/rand"
	"sync"
	"testing"
)

// filtrarLento: el filtro al derecho, como en la especificación.
func filtrarLento(img []byte, fila, bpp int, tipo func(y int) byte) []byte {
	var out []byte
	en := func(y, i int) int {
		if y < 0 || i < 0 {
			return 0
		}
		return int(img[y*fila+i])
	}
	for y := 0; y*fila < len(img); y++ {
		t := tipo(y)
		out = append(out, t)
		for i := range fila {
			a, b, c := en(y, i-bpp), en(y-1, i), en(y-1, i-bpp)
			if i < bpp {
				a, c = 0, 0
			}
			p := 0
			switch t {
			case 1:
				p = a
			case 2:
				p = b
			case 3:
				p = (a + b) / 2
			case 4:
				ab := func(x int) int { return max(x, -x) }
				q := a + b - c
				pa, pb, pc := ab(q-a), ab(q-b), ab(q-c)
				if pa <= pb && pa <= pc {
					p = a
				} else if pb <= pc {
					p = b
				} else {
					p = c
				}
			}
			out = append(out, byte(en(y, i)-p))
		}
	}
	return out
}

func TestDesfiltroPNG(t *testing.T) {
	defer func(v int) { maxEsperaPNG = v }(maxEsperaPNG)
	r := rand.New(rand.NewSource(5))
	for caso := range 400 {
		bpp := 1 + r.Intn(5)
		fila, alto := 1+r.Intn(70), 1+r.Intn(60)
		img := make([]byte, fila*alto)
		r.Read(img)
		// Mezclas de filtros: todos, solo los que dependen de la fila de arriba, uno solo.
		tipo := func(int) byte { return byte(r.Intn(5)) }
		switch caso % 4 {
		case 1:
			tipo = func(int) byte { return byte(2 + r.Intn(3)) }
		case 2:
			tipo = func(int) byte { return byte(caso / 4 % 5) }
		}
		dat := filtrarLento(img, fila, bpp, tipo)
		sec, _ := io.ReadAll(conPredictor(bytes.NewReader(dat), Dict{"Predictor": 15, "Colors": bpp, "BitsPerComponent": 8,
			"Columns": fila / bpp}, nil))
		if fila%bpp == 0 && !bytes.Equal(sec, img) {
			t.Fatalf("caso %d: el lector secuencial no da la imagen", caso)
		}
		// En orden de llegada casi al azar: varios hilos, cada uno con trozos crecientes, como InflarParalelo.
		maxEsperaPNG = []int{1 << 30, 0, 3 * (fila + 1)}[caso%3]
		sal, veces := make([]byte, len(img)), make([]int, alto)
		var mu sync.Mutex
		d := NuevoDesfiltroPNG(fila, bpp, alto, func(y int, b []byte) {
			mu.Lock()
			copy(sal[y*fila:], b)
			veces[y]++
			mu.Unlock()
		})
		dat = append(dat, 1, 2, 3) // lo que sobre no cuenta
		var wg sync.WaitGroup
		for ini := 0; ini < len(dat); {
			fin := min(len(dat), ini+1+r.Intn(6*fila+6))
			corte := ini + r.Intn(fin-ini+1)
			wg.Add(1)
			go func(a, b, c int) {
				defer wg.Done()
				d.Poner(int64(a), bytes.Clone(dat[a:b]))
				d.Poner(int64(b), bytes.Clone(dat[b:c]))
			}(ini, corte, fin)
			ini = fin
		}
		wg.Wait()
		if !d.Completo() || !bytes.Equal(sal, img) {
			t.Fatalf("caso %d (bpp %d, %dx%d): imagen distinta", caso, bpp, fila, alto)
		}
		for y, v := range veces {
			if v != 1 {
				t.Fatalf("caso %d: la fila %d sale %d veces", caso, y, v)
			}
		}
		if len(d.filas) > 0 || d.pend != 0 {
			t.Fatalf("caso %d: quedan %d filas a medias", caso, len(d.filas))
		}
	}
}
