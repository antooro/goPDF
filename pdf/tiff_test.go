package pdf

import (
	"bytes"
	"io"
	"testing"
)

// El predictor 2 de TIFF suma muestras, no octetos: con 1, 2, 4 y 16 bits también.
func TestPredictorTIFF(t *testing.T) {
	for _, c := range []struct {
		bpc, colores, cols int
		dif, bien          []byte
	}{
		{8, 1, 4, []byte{1, 1, 1, 255}, []byte{1, 2, 3, 2}},
		{8, 3, 2, []byte{1, 2, 3, 1, 1, 1}, []byte{1, 2, 3, 2, 3, 4}},
		{16, 1, 3, []byte{0, 255, 0, 1, 255, 255}, []byte{0, 255, 1, 0, 0, 255}},
		{4, 1, 4, []byte{0x11, 0x1f}, []byte{0x12, 0x32}},
		{4, 3, 2, []byte{0x12, 0x31, 0x11}, []byte{0x12, 0x32, 0x34}},
		{2, 1, 4, []byte{0b01_01_01_01}, []byte{0b01_10_11_00}},
		{1, 1, 8, []byte{0b10010001}, []byte{0b11100001}},
	} {
		p := Dict{"Predictor": 2, "BitsPerComponent": c.bpc, "Colors": c.colores, "Columns": c.cols}
		b, err := io.ReadAll(conPredictor(bytes.NewReader(c.dif), p, nil))
		if err != nil || !bytes.Equal(b, c.bien) {
			t.Errorf("%d bits, %d colores: %x (%v), debe ser %x", c.bpc, c.colores, b, err, c.bien)
		}
	}
}
