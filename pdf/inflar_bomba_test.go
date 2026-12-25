package pdf

import (
	"bytes"
	"compress/zlib"
	"math/rand"
	"sync"
	"testing"
)

// Un flujo que empieza normal y luego se comprime muchísimo pasa a inflarse en serie, y sale lo mismo.
func TestInflarParaleloMucho(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	dato := make([]byte, 6<<20)
	for i := range dato {
		dato[i] = "0123456789 .\nlmre"[r.Intn(17)]
	}
	var orig []byte
	orig = append(orig, dato...)
	orig = append(orig, bytes.Repeat(dato[:1000], 200<<10)...) // 200 MB
	orig = append(orig, dato[:1<<20]...)
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(orig)
	w.Close()
	if b.Len() < 2*tamTrozoInflar {
		t.Fatalf("solo %d bytes comprimidos: no va en paralelo", b.Len())
	}
	out := make([]byte, len(orig))
	var mu sync.Mutex
	dados := 0
	n, err := InflarParalelo(b.Bytes(), func(off int64, p []byte) {
		copy(out[off:], p)
		mu.Lock()
		dados += len(p)
		mu.Unlock()
	})
	if err != nil || n != int64(len(orig)) || dados != len(orig) || !bytes.Equal(out, orig) {
		t.Fatalf("n %d de %d, entregados %d, %v, iguales %v", n, len(orig), dados, err, bytes.Equal(out, orig))
	}
}
