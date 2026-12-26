package pdf

import (
	"bytes"
	"compress/zlib"
	"math/rand"
	"testing"
)

func TestInflarMediana(t *testing.T) {
	az := rand.New(rand.NewSource(7))
	for _, p := range []struct{ n, vals, repite int }{{900_000, 200, 5}, {700_000, 30, 40}, {3_000_000, 250, 300}, {400_000, 256, 0}} {
		orig := make([]byte, p.n)
		for i := 0; i < len(orig); {
			if p.repite > 0 && i > 5000 && az.Intn(4) == 0 {
				i += copy(orig[i:min(len(orig), i+3+az.Intn(p.repite))], orig[i-1-az.Intn(4900):])
				continue
			}
			orig[i] = byte(az.Intn(p.vals))
			i++
		}
		var b bytes.Buffer
		z := zlib.NewWriter(&b)
		z.Write(orig)
		z.Close()
		comp := b.Bytes()
		out := inflarMediana(comp, len(orig))
		if out == nil {
			t.Logf("%d: sin repartir (%d)", p.n, len(comp))
		} else if !bytes.Equal(out, orig) {
			t.Errorf("%d: distinto", p.n)
		}
		for _, n := range []int{len(orig), len(orig) - 12345, len(orig) / 3} {
			if !bytes.Equal(inflarHasta(comp, n), orig[:n]) {
				t.Errorf("%d de %d: distinto", n, p.n)
			}
		}
		if b, err := inflarRapido(comp, 1<<30); err != nil || !bytes.Equal(b, orig) {
			t.Errorf("%d, sin saber cuánto da: distinto (%v)", p.n, err)
		}
		if inflarHasta(comp, len(orig)+1) != nil {
			t.Error("da más de lo que hay")
		}
		// Roto: como en un hilo.
		for range 10 {
			c := bytes.Clone(comp)
			c[100+az.Intn(len(c)-100)] ^= 1 << az.Intn(8)
			o := salidaTrozo{post: make([]byte, 0, p.n+1024)}
			_, err := descomprimirTrozo(c, 16, -1, true, &o, 2*p.n+1<<20)
			if m := inflarMediana(c, p.n); m != nil && (err != nil || !bytes.Equal(m, o.post[:p.n])) {
				t.Errorf("%d: roto y distinto (%v)", p.n, err)
			}
		}
	}
	// Una bomba no pasa de lo que haría un hilo.
	bomba := func() []byte {
		var b bytes.Buffer
		z, _ := zlib.NewWriterLevel(&b, 9)
		z.Write(make([]byte, 200<<20))
		z.Close()
		return b.Bytes()
	}()
	if out := inflarMediana(bomba, 10_000_000); out != nil && len(out) != 10_000_000 {
		t.Error("bomba")
	}
}
