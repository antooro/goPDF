package pdf

import (
	"bytes"
	"compress/flate"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"testing"
	"time"
)

// planoAlAzar: algo parecido al contenido de un plano, con cadenas repetidas de todos los largos de vez en cuando.
func planoAlAzar(n int, semilla int64) []byte {
	r := rand.New(rand.NewSource(semilla))
	var b bytes.Buffer
	for b.Len() < n {
		switch r.Intn(400) {
		case 0:
			b.Write(bytes.Repeat([]byte{byte(r.Intn(256))}, r.Intn(3000)))
		case 1:
			for range r.Intn(3000) {
				b.WriteByte(byte(r.Intn(256)))
			}
		default:
			fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f re f\n", r.Float64()*900, r.Float64()*900, r.Float64()*9, r.Float64()*9)
		}
	}
	return b.Bytes()
}

// Dos trozos a la vez, igual que uno tras otro.
func TestDescomprimirDos(t *testing.T) {
	var comp []byte
	if f := os.Getenv("GOPDF_PRUEBA_PDF"); f != "" {
		d, _ := Abrir(f)
		p, _ := d.Pagina(1)
		for _, x := range d.Arr(p.Dict["Contents"]) {
			if s := d.Str(x); len(s.Raw) > len(comp) {
				comp = s.Raw
			}
		}
		if s := d.Str(p.Dict["Contents"]); s != nil {
			comp = s.Raw
		}
	} else {
		for _, nivel := range []int{1, 6, 9} {
			var z bytes.Buffer
			w, _ := flate.NewWriter(&z, nivel)
			w.Write(planoAlAzar(6<<20, int64(nivel)))
			w.Close()
			comp = z.Bytes()
			probarDos(t, comp, 300<<10)
		}
		return
	}
	probarDos(t, comp, 1<<20)
}

func probarDos(t *testing.T, comp []byte, paso int64) {
	var ini []int64
	for c := paso; c < int64(len(comp)); c += paso {
		if b := buscarBloque(comp, c*8, int64(len(comp))*8-64); b >= 0 {
			ini = append(ini, b)
		}
		if len(ini) == 41 {
			break
		}
	}
	if len(ini) < 3 {
		t.Fatal("pocos bloques:", len(ini))
	}
	fin := func(k int) int64 {
		if k+1 < len(ini) {
			return ini[k+1]
		}
		return -1
	}
	var t1, t2 time.Duration
	var a, b [2]salidaTrozo
	for range 2 { // la primera vez, con la memoria sin estrenar
		t1, t2 = 0, 0
		for i := 0; i+1 < len(ini); i += 2 {
			t0 := time.Now()
			f0, e0 := descomprimirTrozo(comp, ini[i], fin(i), false, &a[0], maxPorTrozo)
			f1, e1 := descomprimirTrozo(comp, ini[i+1], fin(i+1), false, &a[1], maxPorTrozo)
			t1 += time.Since(t0)
			t0 = time.Now()
			veces := 0
			descomprimirDos(comp, [2]int64{ini[i], ini[i+1]}, [2]int64{fin(i), fin(i + 1)}, [2]*salidaTrozo{&b[0], &b[1]}, maxPorTrozo,
				func(k int, final bool, err error) {
					veces++
					if final != [2]bool{f0, f1}[k] || (err == nil) != ([2]error{e0, e1}[k] == nil) {
						t.Errorf("trozo %d: %v %v", i+k, final, err)
					}
				})
			t2 += time.Since(t0)
			if veces != 2 {
				t.Fatal("acaban", veces)
			}
			for k := range a {
				if !slices.Equal(a[k].pre, b[k].pre) || !bytes.Equal(a[k].post, b[k].post) || a[k].salto != b[k].salto {
					t.Fatalf("el trozo %d sale distinto (%d y %d)", i+k, len(a[k].pre), len(b[k].pre))
				}
			}
		}
	}
	t.Logf("uno a uno %v, a la vez %v", t1, t2)
}
