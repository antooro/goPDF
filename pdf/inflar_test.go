package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"math/rand"
	"sync"
	"testing"
)

func datosPrueba(n int) []byte {
	r := rand.New(rand.NewSource(1))
	b := make([]byte, n)
	for i := range b {
		switch {
		case (i/7000)%3 == 0:
			b[i] = byte(r.Intn(4) + 100 + (i/3)%50)
		case (i/7000)%3 == 1:
			b[i] = b[max(0, i-30000)]
		default:
			b[i] = byte(r.Intn(256))
		}
	}
	return b
}

func TestInflarParalelo(t *testing.T) {
	for _, nivel := range []int{1, 6, 9} {
		orig := datosPrueba(60 << 20)
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, nivel)
		w.Write(orig)
		w.Close()
		sal := make([]byte, len(orig))
		var mu sync.Mutex
		total, err := InflarParalelo(z.Bytes(), func(off int64, b []byte) {
			mu.Lock()
			copy(sal[off:], b)
			mu.Unlock()
		})
		if err != nil {
			t.Fatal(nivel, err)
		}
		if total != int64(len(orig)) || sha256.Sum256(sal) != sha256.Sum256(orig) {
			for i := range orig {
				if sal[i] != orig[i] {
					t.Fatalf("nivel %d: total %d/%d, primera diferencia en %d", nivel, total, len(orig), i)
				}
			}
			t.Fatalf("nivel %d: total %d/%d", nivel, total, len(orig))
		}
		t.Logf("nivel %d: %d -> %d bien", nivel, z.Len(), total)
	}
}

// Literales con pocos símbolos frecuentes (códigos cortos: varios literales por recarga) mezclados con
// copias lejanas que mantienen las marcas de la ventana desconocida en cada trozo: así los caminos rápidos
// de literales se ejercitan también en el modo con marcas (uint16).
func TestInflarDoblesConMarcas(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	orig := make([]byte, 48<<20)
	for i := range orig {
		switch {
		case i >= 20000 && r.Intn(5) == 0:
			// Copia lejana: arrastra lo que hubiera (marcas incluidas) de 20.000 bytes atrás.
			orig[i] = orig[i-20000+r.Intn(3)]
		default:
			// Geométrica: unos pocos bytes se llevan casi todo.
			k := 0
			for k < 40 && r.Intn(3) != 0 {
				k++
			}
			orig[i] = byte(30 + 5*k)
		}
	}
	for _, nivel := range []int{1, 6} {
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, nivel)
		w.Write(orig)
		w.Close()
		sal := make([]byte, len(orig))
		var mu sync.Mutex
		total, err := InflarParalelo(z.Bytes(), func(off int64, b []byte) {
			mu.Lock()
			copy(sal[off:], b)
			mu.Unlock()
		})
		if err != nil {
			t.Fatal(nivel, err)
		}
		if total != int64(len(orig)) || !bytes.Equal(sal, orig) {
			t.Fatalf("nivel %d: la salida no coincide (total %d/%d)", nivel, total, len(orig))
		}
	}
}
