package pdf

import (
	"bytes"
	"compress/flate"
	"math/rand"
	"testing"
)

// unBloque comprime con códigos fijos ceros (n copias de 258 a distancia 1, 13 bits cada una) en un solo bloque.
func unBloque(n int) []byte {
	bits := []byte("110" + "00110000")
	bits = append(bits, bytes.Repeat([]byte("1100010100000"), n)...)
	bits = append(bits, "0000000"...)
	b := make([]byte, (len(bits)+7)/8)
	for i, c := range bits {
		b[i/8] |= (c - '0') << (i % 8)
	}
	return b
}

// Un solo bloque que da muchísimo: se entrega a trozos, sin juntarlo.
func TestUnBloqueEnorme(t *testing.T) {
	const n = 1 << 18
	z := unBloque(n)
	total, mayor := int64(0), 0
	k, err := inflarSecuencial(z, 0, func(off int64, b []byte) {
		if off != total {
			t.Fatalf("salto en %d", total)
		}
		total += int64(len(b))
		mayor = max(mayor, len(b))
	})
	if err != nil || k != 258*n+1 || total != k {
		t.Fatal(k, total, err)
	}
	if mayor > 9<<20 {
		t.Errorf("%d MB de una vez", mayor>>20)
	}
	if b := inflarHasta(z, 30000); len(b) != 30000 || cap(b) > 1<<20 {
		t.Error("inflarHasta", len(b), cap(b))
	}
	if b, err := inflarRapido(z, 5000); len(b) != 5000 || err != nil {
		t.Error("inflarRapido", len(b), err)
	}
}

// Parar a medias de un bloque y seguir da lo mismo que no parar, con cualquier contenido y tipo de tabla.
func TestSeguirBloque(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for _, letras := range []int{2, 10, 60, 256} {
		orig := make([]byte, 0, 12<<20)
		for len(orig) < 12<<20 {
			if p := len(orig); p > 40000 && r.Intn(3) > 0 {
				d, n := 1+r.Intn(32000), 3+r.Intn(400)
				orig = append(orig, orig[p-d:p-d+min(n, d)]...)
			} else {
				for range 1 + r.Intn(9) {
					orig = append(orig, byte(r.Intn(letras)))
				}
			}
		}
		var z bytes.Buffer
		w, _ := flate.NewWriter(&z, 6)
		w.Write(orig)
		w.Close()
		for _, tope := range []int{3000, 1 << 16, 5 << 20} {
			for _, ancho := range []bool{false, true} {
				if ancho {
					probarSeguir[uint16](t, z.Bytes(), orig, tope)
				} else {
					probarSeguir[byte](t, z.Bytes(), orig, tope)
				}
			}
		}
	}
}

func probarSeguir[T uint16 | byte](t *testing.T, z, orig []byte, tope int) {
	t.Helper()
	f := &inflador{}
	f.empezar(z, 0)
	out := make([]T, 0, 1000)
	paradas := 0
	for final := false; !final; {
		tipo, ult, err := f.cabecera()
		if err != nil {
			t.Fatal(err)
		}
		final = ult
		f.tope = len(out) + tope
		out, err = bloque(f, tipo, out, 0, true)
		for err == errMucho {
			paradas++
			f.tope = len(out) + tope
			out = out[:len(out):len(out)] // sin sitio: que vuelva a mirar el tope enseguida
			out, err = cuerpo(f, out, true)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(out) != len(orig) {
		t.Fatalf("salen %d de %d", len(out), len(orig))
	}
	for i, v := range out {
		if byte(v) != orig[i] {
			t.Fatalf("distinto en %d", i)
		}
	}
	if paradas == 0 && tope == 3000 {
		t.Error("no se para nunca")
	}
}
