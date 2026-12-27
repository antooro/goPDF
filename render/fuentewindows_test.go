package render

import "testing"

func TestNombresDeWindows(t *testing.T) {
	for fichero, fuente := range map[string]string{"arialbd": "Arial-BoldMT", "ariali": "Arial-ItalicMT", "arialbi": "Arial-BoldItalicMT", "times": "TimesNewRomanPSMT",
		"timesbd": "TimesNewRomanPS-BoldMT", "courbi": "CourierNewPS-BoldItalicMT", "georgiaz": "Georgia-BoldItalic", "verdanab": "Verdana-Bold",
		"calibriz": "Calibri-BoldItalic", "tahomabd": "Tahoma-Bold", "trebuc": "TrebuchetMS", "trebucbd": "TrebuchetMS-Bold", "arialnbi": "ArialNarrow-BoldItalic"} {
		if g := deWindows[fichero]; g != nombreLlano(fuente) {
			t.Errorf("%s: %q, y se pide como %q", fichero, g, nombreLlano(fuente))
		}
	}
}
