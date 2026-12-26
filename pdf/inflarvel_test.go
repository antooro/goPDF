package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"math/rand"
	"testing"
)

// contenidoPlano: el contenido de un plano (casi todo cifras), comprimido.
func contenidoPlano(n int) []byte {
	r := rand.New(rand.NewSource(1))
	var b, z bytes.Buffer
	for b.Len() < n {
		x, y := r.Float64()*14400, r.Float64()*14400
		fmt.Fprintf(&b, "%.3f %.3f %.3f rg %.4f %.4f m", r.Float64(), r.Float64(), r.Float64(), x, y)
		for range 7 {
			fmt.Fprintf(&b, " %.4f %.4f l", x+r.Float64()*9, y+r.Float64()*9)
		}
		fmt.Fprintf(&b, " h f\nBT /F1 %.5f Tf %.4f %.4f Td (Z%d-%d) Tj ET\n", r.Float64(), x, y, r.Intn(10), r.Intn(1000))
	}
	w := zlib.NewWriter(&z)
	w.Write(b.Bytes())
	w.Close()
	return z.Bytes()
}

func BenchmarkInflarPlano(b *testing.B) {
	z := contenidoPlano(8 << 20)
	o := &salidaTrozo{}
	for _, marcas := range []bool{false, true} {
		b.Run(fmt.Sprint("marcas=", marcas), func(b *testing.B) {
			for b.Loop() {
				if _, err := descomprimirTrozo(z, 16, -1, !marcas, o, math.MaxInt); err != nil {
					b.Fatal(err)
				}
				b.SetBytes(int64(o.largo()))
			}
		})
	}
}
