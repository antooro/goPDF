package render

import (
	"fmt"
	"testing"
)

// Una página que se mezcla en CMYK, con máscaras que comparten sus dos partes, sale igual por bandas que entera.
func TestTintaPorBandas(t *testing.T) {
	c := "/G gs 0.2 0.9 0 0.1 k 20 20 300 300 re f /M gs /X Do 0 0 0.8 0.3 k 50 60 200 250 re f /N gs /X Do 0.7 0 0.1 0 k 90 10 60 380 re f"
	pintar := func() []byte {
		return paginaDe(t, "/MediaBox [0 0 400 400] /Group << /S /Transparency /CS /DeviceCMYK >> /Resources << /XObject << /X 5 0 R >> "+
			"/ExtGState << /G << /ca 0.5 >> /M << /ca 0.8 /SMask << /S /Luminosity /G 6 0 R >> >> /N << /SMask /None /BM /Multiply >> >> >>", c, 1000, 1000,
			"<< /Type /XObject /Subtype /Form /BBox [0 0 400 400] /Group << /S /Transparency >> /Resources << >> /Length 60 >> stream\n0 0.5 1 0 k 100 100 250 250 re f 1 0 0 rg 0 0 150 150 re f \nendstream",
			"<< /Type /XObject /Subtype /Form /BBox [0 0 400 400] /Group << /S /Transparency /CS /DeviceGray >> /Resources << >> /Length 60 >> stream\n0.7 g 0 0 400 400 re f 0.2 g 120 120 100 200 re f            \nendstream")
	}
	bandas := pintar()
	defer func(v bool) { sinBandas = v }(sinBandas)
	sinBandas = true
	entera := pintar()
	peor, donde := 0, 0
	for i, v := range entera {
		if d := max(int(v)-int(bandas[i]), int(bandas[i])-int(v)); d > peor {
			peor, donde = d, i
		}
	}
	if peor > 1 {
		t.Fatalf("en (%d, %d) cambia %d", donde/3%1000, donde/3000, peor)
	}
	// Y con los colores que tocan: en CMYK, la mitad de una tinta no es la mitad de su color.
	if px := fmt.Sprint(bandas[3*(900*1000+500) : 3*(900*1000+500)+3]); px == "[255 255 255]" {
		t.Fatal("no se ha pintado")
	}
}
