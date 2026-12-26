package render

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"

	"gopdf/pdf"
)

// Un escaneo en CCITT que se lee mientras se pinta sale igual que leído de antemano, también cortado o roto.
func TestCCITTLlegando(t *testing.T) {
	defer func(a, b int) { minFilasBits, minBitsLlegando = a, b }(minFilasBits, minBitsLlegando)
	minFilasBits = 1
	g := rand.New(rand.NewSource(3))
	const w, h = 1600, 1200
	// Órdenes sueltas de T.6: verticales, de paso y horizontales.
	ordenes := []string{"1", "1", "1", "1", "011", "010", "000011", "000010", "0001", "001" + "1011" + "011", "001" + "10011" + "11"}
	for caso := range 6 {
		var b strings.Builder
		for b.Len() < 1<<17 {
			b.WriteString(ordenes[g.Intn(len(ordenes))])
		}
		bits := b.String()
		datos := make([]byte, len(bits)/8)
		for i := range datos {
			for _, c := range bits[8*i : 8*i+8] {
				datos[i] = datos[i]<<1 | byte(c-'0')
			}
		}
		switch caso {
		case 3:
			datos = datos[:700]
		case 4:
			g.Read(datos[500:])
		case 5:
			datos = nil
		}
		dibujar := func(min int) []byte {
			minBitsLlegando = min
			img := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 1 /ColorSpace /DeviceGray /Filter /CCITTFaxDecode "+
				"/DecodeParms << /K -1 /Columns %d /Rows %d >> /Length %d >>\nstream\n%s\nendstream", w, h, w, h, len(datos), datos)
			f := form("/BBox [0 0 100 100] /Resources << /XObject << /I 7 0 R >> >>", "0.2 0.7 0.9 rg 0 0 100 100 re f 90 0 0 91 5 4 cm /I Do")
			d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f, img)
			p, err := d.Pagina(1)
			if err != nil {
				t.Fatal(err)
			}
			return DibujarPagina(d, p, 300, 300, NuevasCaches())
		}
		if !bytes.Equal(dibujar(1<<30), dibujar(1)) {
			t.Errorf("caso %d: distinto", caso)
		}
	}
}

// Quien espera una fila no se queda esperando si la lectura falla a medias.
func TestLlegandoFalla(t *testing.T) {
	for _, r := range []io.Reader{
		io.MultiReader(bytes.NewReader(bytes.Repeat([]byte{9}, 500)), lectorRoto{errors.New("roto")}),
		io.MultiReader(bytes.NewReader(bytes.Repeat([]byte{9}, 500)), lectorRoto{}),
	} {
		b, l := leerBitsLlegando(&pdf.Doc{}, r, 10, 100)
		l.esperar(99)
		if len(b) != 1000 || b[319] != 9 || b[999] != 0 {
			t.Error("mal leído", len(b), b[319], b[999])
		}
	}
}

type lectorRoto struct{ err error }

func (l lectorRoto) Read([]byte) (int, error) {
	if l.err == nil {
		panic("roto")
	}
	return 0, l.err
}
