package render

import "testing"

func TestCabeImagen(t *testing.T) {
	if !cabeImagen(1000, 1000, 4, 16) || !cabeImagen(0, 5, 1, 1) {
		t.Error("una corriente no cabe")
	}
	if int64(^uint(0)>>1) > 1<<40 && !cabeImagen(1<<20, 1<<20, 4, 16) {
		t.Error("en 64 bits caben todas")
	}
}
