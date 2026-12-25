package render

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gopdf/pdf"
)

// Una página con un patrón y un grupo repetido sale en bandas siempre igual, y casi igual que entera: en bandas las
// copias se hacen con su transformación exacta.
func TestBandasConCopias(t *testing.T) {
	var cont bytes.Buffer
	cont.WriteString("/Pattern cs /P1 scn 20 20 260 260 re f\n")
	for i := range 40 {
		fmt.Fprintf(&cont, "q 1 0 0 1 %d %d cm /G1 Do Q\n", 10+(i%8)*35, 20+(i/8)*55)
	}
	var b bytes.Buffer
	var pos []int
	obj := func(s string) {
		pos = append(pos, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(pos), s)
	}
	flujo := func(dic, s string) { obj(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dic, len(s), s)) }
	b.WriteString("%PDF-1.7\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Contents 4 0 R /Resources << /Pattern << /P1 5 0 R >> /XObject << /G1 6 0 R >> >> >>")
	flujo("", cont.String())
	flujo("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 7 7] /XStep 7 /YStep 7 /Resources << >>", "0.2 0.5 0.9 rg 1 1 4 4 re f 0.9 0.3 0.1 rg 3 3 3 3 re f")
	flujo("/Type /XObject /Subtype /Form /BBox [0 0 20 20] /Group << /S /Transparency /I true >> /Resources << >>", "0 0.6 0.2 rg 2 2 m 18 4 l 9 18 l f 0.1 g 6 6 5 5 re f")
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(pos)+1)
	for _, p := range pos {
		fmt.Fprintf(&b, "%010d 00000 n \n", p)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(pos)+1, xref)

	ruta := filepath.Join(t.TempDir(), "copias.pdf")
	if err := os.WriteFile(ruta, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	const lado = 3000
	dibujar := func() []byte {
		d, err := pdf.Abrir(ruta)
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, lado, lado, NuevasCaches())
	}
	antes := sinBandas
	defer func() { sinBandas = antes }()
	sinBandas = true
	entera := dibujar()
	sinBandas = false
	bandas := dibujar()
	for range 3 {
		if !bytes.Equal(bandas, dibujar()) {
			t.Fatal("en bandas no sale siempre lo mismo")
		}
	}
	peor, distintos := 0, 0
	for i := range entera {
		if e := int(entera[i]) - int(bandas[i]); e != 0 {
			peor = max(peor, e, -e)
			distintos++
		}
	}
	if peor > 2 {
		t.Errorf("bandas y entera difieren hasta %d niveles (%d valores)", peor, distintos)
	}
}
