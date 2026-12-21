package pdf

import (
	"bytes"
	"image"
	"io"
	"math/rand"
	"testing"

	"golang.org/x/image/ccitt"
)

// Codificador de prueba (T.4 1D, T.4 2D mixto y T.6) para comprobar el decodificador.

type escritorBits struct {
	b []byte
	n int
}

func (w *escritorBits) poner(cod string) {
	for _, c := range cod {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		if c == '1' {
			w.b[len(w.b)-1] |= 0x80 >> (w.n % 8)
		}
		w.n++
	}
}

func (w *escritorBits) alinear() {
	for w.n%8 != 0 {
		w.poner("0")
	}
}

func codCarrera(n int, negro bool) string {
	term, rell := t4Blanco, t4RellenoBlanco
	if negro {
		term, rell = t4Negro, t4RellenoNegro
	}
	s := ""
	for n >= 2560+64 {
		s += t4RellenoExt[12]
		n -= 2560
	}
	if n >= 1792 {
		s += t4RellenoExt[(n-1792)/64]
		n = (n-1792)%64 + 0
		return s + term[n]
	}
	if n >= 64 {
		s += rell[n/64-1]
		n %= 64
	}
	return s + term[n]
}

func cambios(fila []byte) []int {
	var c []int
	prev := byte(0)
	for i, v := range fila {
		if v != prev {
			c = append(c, i)
			prev = v
		}
	}
	return c
}

func codificar1D(w *escritorBits, fila []byte) {
	x, color := 0, byte(0)
	for x < len(fila) || x == 0 && len(fila) == 0 {
		e := x
		for e < len(fila) && fila[e] == color {
			e++
		}
		w.poner(codCarrera(e-x, color == 1))
		x = e
		color ^= 1
		if x >= len(fila) {
			break
		}
	}
}

func codificar2D(w *escritorBits, fila, ref []byte) {
	ancho := len(fila)
	cf, cr := cambios(fila), cambios(ref)
	sig := func(l []int, despues int, col int, linea []byte) int {
		for _, p := range l {
			if p > despues && (col < 0 || int(linea[p]) == col) {
				return p
			}
		}
		return ancho
	}
	a0, color := -1, 0
	for a0 < ancho {
		a1 := sig(cf, a0, -1, nil)
		b1 := sig(cr, a0, 1-color, ref)
		b2 := sig(cr, b1, -1, nil)
		switch {
		case b2 < a1:
			w.poner("0001")
			a0 = b2
		case a1-b1 >= -3 && a1-b1 <= 3:
			w.poner(map[int]string{0: "1", 1: "011", 2: "000011", 3: "0000011", -1: "010", -2: "000010", -3: "0000010"}[a1-b1])
			a0 = a1
			color = 1 - color
		default:
			a2 := sig(cf, a1, -1, nil)
			ini := max(a0, 0)
			w.poner("001")
			w.poner(codCarrera(a1-ini, color == 1))
			w.poner(codCarrera(a2-a1, color == 0))
			a0 = a2
		}
	}
}

const eolBits = "000000000001"

// codificar: k < 0 T.6; k == 0 T.4 1D; k > 0 T.4 mixto. eol: EOL antes de cada fila. alinear: cada fila
// a byte (con eol, el EOL termina en byte).
func codificar(filas [][]byte, k int, eol, alinear bool) []byte {
	w := &escritorBits{}
	ref := make([]byte, len(filas[0]))
	for i, f := range filas {
		if eol {
			if alinear {
				for (w.n+12)%8 != 0 {
					w.poner("0")
				}
			}
			w.poner(eolBits)
		} else if alinear {
			w.alinear()
		}
		dosD := k < 0 || k > 0 && i%k != 0
		if k > 0 {
			if dosD {
				w.poner("0")
			} else {
				w.poner("1")
			}
		}
		if dosD {
			codificar2D(w, f, ref)
		} else {
			codificar1D(w, f)
		}
		ref = f
	}
	if k < 0 {
		w.poner(eolBits + eolBits)
	} else {
		for i := 0; i < 6; i++ {
			w.poner(eolBits)
			if k > 0 {
				w.poner("1")
			}
		}
	}
	w.alinear()
	return w.b
}

func dibujoAleatorio(r *rand.Rand, ancho, alto int) [][]byte {
	filas := make([][]byte, alto)
	prev := make([]byte, ancho)
	for y := range filas {
		f := make([]byte, ancho)
		switch r.Intn(4) {
		case 0: // parecida a la anterior, con bordes desplazados
			copy(f, prev)
			for n := r.Intn(4); n > 0; n-- {
				x := r.Intn(ancho)
				f[x] ^= 1
			}
		case 1: // carreras largas
			x, c := 0, byte(r.Intn(2))
			for x < ancho {
				l := 1 + r.Intn(3000)
				for e := x; e < min(ancho, x+l); e++ {
					f[e] = c
				}
				x += l
				c ^= 1
			}
		case 2: // ruido
			for x := range f {
				f[x] = byte(r.Intn(2))
			}
		}
		filas[y] = f
		prev = f
	}
	return filas
}

func empaquetarFilas(filas [][]byte, negro1 bool) []byte {
	var out []byte
	for _, f := range filas {
		b := make([]byte, (len(f)+7)/8)
		for x := len(f); x < 8*len(b) && !negro1; x++ {
			b[x>>3] |= 0x80 >> (x & 7) // relleno en blanco, como el decodificador
		}
		for x, v := range f {
			bit := v == 0
			if negro1 {
				bit = v == 1
			}
			if bit {
				b[x>>3] |= 0x80 >> (x & 7)
			}
		}
		out = append(out, b...)
	}
	return out
}

func decodificarCCITT(t *testing.T, datos []byte, p Dict, ancho, alto int) []byte {
	t.Helper()
	r, err := NuevoLectorCCITT(bytes.NewReader(datos), p, nil, ancho, alto)
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCCITTIdaYVuelta(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for caso := 0; caso < 300; caso++ {
		ancho := 1 + r.Intn(64)
		if caso%5 == 0 {
			ancho = 1 + r.Intn(6000) // relleno y relleno extendido
		}
		alto := 1 + r.Intn(40)
		filas := dibujoAleatorio(r, ancho, alto)
		k := []int{-1, 0, 1, 2, 4}[caso%5]
		eol := caso%3 == 0
		alinear := caso%7 < 2
		negro1 := caso%2 == 1
		datos := codificar(filas, k, eol, alinear)
		p := Dict{"K": k, "Columns": ancho, "Rows": alto, "EndOfLine": eol, "EncodedByteAlign": alinear,
			"BlackIs1": negro1}
		// Sin alto (hasta el fin de bloque) y con alto.
		for _, h := range []int{0, alto} {
			got := decodificarCCITT(t, datos, p, ancho, h)
			want := empaquetarFilas(filas, negro1)
			if !bytes.Equal(got, want) {
				t.Fatalf("caso %d (ancho %d alto %d K %d eol %v alinear %v h %d): distinto", caso, ancho, alto, k, eol, alinear, h)
			}
		}
		// Datos truncados: no falla y da alto filas.
		got := decodificarCCITT(t, datos[:len(datos)/2], p, ancho, alto)
		if len(got) != alto*((ancho+7)/8) {
			t.Fatalf("caso %d truncado: %d bytes", caso, len(got))
		}
	}
}

// Contra el decodificador de golang.org/x/image (independiente): G4 y G3 1D con EOL.
func TestCCITTContraXImage(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	for caso := 0; caso < 200; caso++ {
		ancho := 1 + r.Intn(3000)
		alto := 1 + r.Intn(30)
		filas := dibujoAleatorio(r, ancho, alto)
		k, sf := -1, ccitt.Group4
		if caso%2 == 1 {
			k, sf = 0, ccitt.Group3
		}
		datos := codificar(filas, k, k == 0, false)
		dst := image.NewGray(image.Rect(0, 0, ancho, alto))
		if err := ccitt.DecodeIntoGray(dst, bytes.NewReader(datos), ccitt.MSB, sf, nil); err != nil {
			t.Fatalf("caso %d: x/image: %v", caso, err)
		}
		for y, f := range filas {
			for x, v := range f {
				if (dst.Pix[y*dst.Stride+x] == 0) != (v == 1) {
					t.Fatalf("caso %d: el codificador de prueba no cuadra con x/image en (%d,%d)", caso, x, y)
				}
			}
		}
		got := decodificarCCITT(t, datos, Dict{"K": k, "Columns": ancho, "EndOfLine": k == 0}, ancho, alto)
		if !bytes.Equal(got, empaquetarFilas(filas, false)) {
			t.Fatalf("caso %d: distinto de x/image", caso)
		}
	}
}

func TestCCITTHostil(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for caso := 0; caso < 2000; caso++ {
		datos := make([]byte, r.Intn(200))
		r.Read(datos)
		p := Dict{"K": r.Intn(5) - 2, "Columns": 1 + r.Intn(500), "EndOfLine": r.Intn(2) == 0,
			"EncodedByteAlign": r.Intn(2) == 0}
		rd, err := NuevoLectorCCITT(bytes.NewReader(datos), p, nil, 0, r.Intn(50))
		if err != nil {
			continue
		}
		io.Copy(io.Discard, rd)
	}
	if _, err := NuevoLectorCCITT(bytes.NewReader(nil), Dict{"Columns": 1 << 24}, nil, 1, 1); err == nil {
		t.Fatal("columnas desmesuradas sin error")
	}
}
