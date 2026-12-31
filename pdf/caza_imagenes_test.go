package pdf

import (
	"bytes"
	"compress/lzw"
	"math/rand"
	"testing"
)

func TestImagenesFinFiltro(t *testing.T) {
	var w bytes.Buffer
	l := lzw.NewWriter(&w, lzw.MSB, 8)
	l.Write(bytes.Repeat([]byte(" EI "), 50))
	l.Close()
	for _, c := range []struct {
		f     Name
		p     Dict
		datos string
	}{
		{"LZWDecode", Dict{"EarlyChange": 0}, w.String()}, {"LZWDecode", nil, "\x80\x0B\x60\x50\x22\x0C\x0C\x85\x01"},
		{"RunLengthDecode", nil, "\x03 EI \xFEa\x80"}, {"ASCII85Decode", nil, "87cURD EI~>"}, {"ASCIIHexDecode", nil, "00 11 22>"},
	} {
		if k := FinFiltro(c.f, c.p, []byte(c.datos+"\nEI Q q 1 0 0 1 0 0 cm"), 1000); k != len(c.datos) {
			t.Errorf("%s: %d y son %d", c.f, k, len(c.datos))
		}
		if k := FinFiltro(c.f, c.p, []byte(c.datos), 1); k != -1 {
			t.Errorf("%s: pasa del tope y da %d", c.f, k)
		}
	}
}

// Los EOL pueden venir sin que se diga, o decirse y no venir, también con filas alineadas a octeto (7.4.6).
func TestImagenesCCITTEOLMalDicho(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for caso := range 200 {
		ancho, alto, k := 1+r.Intn(1700), 2+r.Intn(30), []int{0, 4}[caso%2]
		filas := dibujoAleatorio(r, ancho, alto)
		eol := caso%4 < 2
		got := decodificarCCITT(t, codificar(filas, k, eol, true), Dict{"K": k, "Columns": ancho, "EndOfLine": !eol, "EncodedByteAlign": true}, ancho, alto)
		if !bytes.Equal(got, empaquetarFilas(filas, false)) {
			t.Fatalf("caso %d (%d x %d, K %d, EOL %v): distinto", caso, ancho, alto, k, eol)
		}
	}
}

// Con EOL, una fila estropeada no arrastra a las siguientes; con /K > 0, solo a las que dependen de ella.
func TestImagenesCCITTFilaMala(t *testing.T) {
	r := rand.New(rand.NewSource(6))
	for _, k := range []int{0, 4} {
		filas := dibujoAleatorio(r, 200, 40)
		b := codificar(filas, k, true, false)
		z := &lectorCCITT{datos: b, nbits: 8 * len(b), k: k}
		for range 22 { // tras el EOL de la fila 21
			if !z.buscarEOL() {
				t.Fatal("faltan EOL")
			}
			z.finDeLinea()
		}
		if k > 0 {
			z.bit++
		}
		for i := range 9 { // ocho ceros y un uno no son nada
			b[(z.bit+i)>>3] &^= 0x80 >> ((z.bit + i) & 7)
		}
		b[(z.bit+8)>>3] |= 0x80 >> ((z.bit + 8) & 7)
		got := decodificarCCITT(t, b, Dict{"K": k, "Columns": 200, "EndOfLine": true}, 200, 40)
		bien := empaquetarFilas(filas, false)
		if !bytes.Equal(got[:21*25], bien[:21*25]) || !bytes.Equal(got[24*25:], bien[24*25:]) {
			t.Errorf("K %d: la fila mala estropea otras", k)
		}
	}
}

func TestImagenesParametrosAbreviados(t *testing.T) {
	s := &Stream{Dict: Dict{"Filter": Name("ASCIIHexDecode"), "DP": Dict{"Predictor": 15}}}
	if _, p := (*Doc)(nil).UltimoFiltro(s); p["Predictor"] != 15 {
		t.Error("no se lee /DP")
	}
}

// Si /Columns no es el ancho de la imagen, las filas que salen son de /Columns, una tras otra.
func TestImagenesCCITTOtroAncho(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	filas := make([][]byte, 6)
	for y := range filas {
		filas[y] = make([]byte, 40)
		for x := range filas[y] {
			filas[y][x] = byte(r.Intn(2))
		}
	}
	b := codificar(filas, -1, false, false)
	p := Dict{"K": -1, "Columns": 40}
	bien := decodificarCCITT(t, b, p, 40, 6)
	for _, m := range [][2]int{{80, 3}, {24, 10}, {16, 4}} {
		n := m[0] / 8 * m[1]
		if got := decodificarCCITT(t, b, p, m[0], m[1]); len(got) < n || !bytes.Equal(got[:n], bien[:n]) {
			t.Errorf("de 40 a %v: %x y debe empezar por %x", m, got, bien[:n])
		}
	}
}
