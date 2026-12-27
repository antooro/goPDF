package render

import "testing"

// Las que trae cualquier Windows tienen que encontrarse por el nombre que les ponen los PDF.
func TestFuentesDeWindows(t *testing.T) {
	for _, n := range []string{"ArialMT", "Arial-BoldMT", "TimesNewRomanPSMT", "TimesNewRomanPS-BoldItalicMT", "CourierNewPSMT", "Georgia-Bold", "Verdana-Italic", "TrebuchetMS-Bold"} {
		if abrirSis(nombreLlano(n)) == nil {
			t.Error("no se encuentra", n)
		}
	}
}
