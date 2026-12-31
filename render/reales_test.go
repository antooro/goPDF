package render

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"

	"gopdf/pdf"
)

func TestCMYKTintas(t *testing.T) {
	// Color (sRGB) de cada combinación de tintas al 100% en offset sobre papel estucado; el índice es C M Y K en binario.
	tintasLlenas := [16][3]float32{
		{255, 255, 255}, {35, 31, 32}, {255, 242, 0}, {28, 26, 0},
		{236, 0, 140}, {36, 0, 0}, {237, 28, 36}, {34, 0, 0},
		{0, 174, 239}, {0, 15, 36}, {0, 166, 80}, {0, 19, 0},
		{46, 49, 146}, {0, 0, 2}, {54, 54, 57}, {0, 0, 0},
	}
	for i, q := range tintasLlenas {
		c := []float64{float64(i >> 3 & 1), float64(i >> 2 & 1), float64(i >> 1 & 1), float64(i & 1)}
		r, g, b := esCMYK{}.RGB(c)
		if math.Abs(float64(r*255-q[0]))+math.Abs(float64(g*255-q[1]))+math.Abs(float64(b*255-q[2])) > 9 {
			t.Errorf("%v: %v %v %v, y es %v", c, r*255, g*255, b*255, q)
		}
	}
	// Más tinta nunca aclara el papel solo con negro.
	ant := float32(2)
	for k := 0.0; k <= 1; k += 0.1 {
		r, _, _ := esCMYK{}.RGB([]float64{0, 0, 0, k})
		if r >= ant {
			t.Fatalf("k=%v no oscurece", k)
		}
		ant = r
	}
}

func TestLeerJPEGConBasura(t *testing.T) {
	im := image.NewGray(image.Rect(0, 0, 64, 64))
	for i := range im.Pix {
		im.Pix[i] = 200
	}
	im.Set(3, 3, color.Gray{Y: 10})
	var bu bytes.Buffer
	jpeg.Encode(&bu, im, nil)
	b := bu.Bytes()
	cuerpo := b[:len(b)-2] // sin la marca de fin
	for _, cola := range [][]byte{nil, {0xFF, 0x02, 1, 2, 3}, {0xFF, 0x4F, 0, 1}, []byte("SEFH\x00\x01")} {
		x, err := leerFoto(append(bytes.Clone(cuerpo), cola...), 64, nil)
		if err != nil {
			t.Errorf("cola %x: %v", cola, err)
			continue
		}
		if v := x.pixeles()[40*64+40]; v < 190 || v > 210 {
			t.Errorf("cola %x: píxel %d", cola, v)
		}
	}
	if _, err := leerFoto(append([]byte("\n"), b...), 64, nil); err != nil {
		t.Errorf("con un salto de línea delante: %v", err)
	}
	if _, err := leerFoto([]byte("no es un JPEG"), 64, nil); err == nil {
		t.Error("acepta cualquier cosa")
	}
}

func TestOrdenarGlifos(t *testing.T) {
	glyf := []byte("aaaabbbbccccdddd")
	l := func(v ...uint32) []byte {
		var b []byte
		for _, x := range v {
			b = binary.BigEndian.AppendUint32(b, x)
		}
		return b
	}
	g, lo := ordenarGlifos(glyf, l(12, 12, 4, 0, 8, 16))
	var q []string
	for i := 0; i+8 <= len(lo); i += 4 {
		q = append(q, string(g[binary.BigEndian.Uint32(lo[i:]):binary.BigEndian.Uint32(lo[i+4:])]))
	}
	for i, x := range []string{"", "dddd", "bbbb", "aaaa", "cccc"} {
		if q[i] != x {
			t.Errorf("glifo %d: %q, y es %q", i, q[i], x)
		}
	}
	if g, _ := ordenarGlifos(glyf, l(0, 4, 8, 12, 16)); &g[0] != &glyf[0] {
		t.Error("copia una fuente que ya estaba en orden")
	}
}

func TestLeerAUnicode(t *testing.T) {
	s := &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte("1 begincodespacerange <0000> <FFFF> endcodespacerange\n" +
		"2 beginbfchar <0003> <0041> <0004> <D83DDE00> endbfchar\n" +
		"2 beginbfrange <0010> <0012> <0061> <0020> <0021> [<0078> <0079>] endbfrange")}
	m := leerAUnicode(&pdf.Doc{}, s, &cmap{identico: true})
	for c, r := range map[int]rune{3: 'A', 4: 0x1F600, 0x10: 'a', 0x12: 'c', 0x20: 'x', 0x21: 'y'} {
		if m[c] != r {
			t.Errorf("%#x: %q, y es %q", c, m[c], r)
		}
	}
	if len(m) != 7 {
		t.Errorf("%d códigos: %v", len(m), m)
	}
}

func TestGlifoNumerado(t *testing.T) {
	for n, g := range map[string]int{"g12": 12, "glyph7": 7, "cid99": 99, "g": 0, "germandbls": 0, "g100": 0, "A": 0} {
		if v := glifoNumerado(n, 100); v != g {
			t.Errorf("%s: %d, y es %d", n, v, g)
		}
	}
}
