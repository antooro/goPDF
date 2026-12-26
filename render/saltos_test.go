package render

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

// pdfAzar junta un documento de una página de 300 x 300 con ese contenido.
func pdfAzar(contenido string) []byte {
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
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Contents 4 0 R /Resources 10 0 R >>")
	flujo("", contenido)
	flujo("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 90 90] /XStep 90.3 /YStep 90.7 /Resources << /XObject << /I2 9 0 R >> >>",
		"0.2 0.5 0.9 rg 1 1 40 40 re f q 50 0 0 50 30 30 cm /I2 Do Q")
	flujo("/Type /XObject /Subtype /Form /BBox [0 0 20 20] /Group << /S /Transparency >> /Resources << >>", "0 0.6 0.2 rg 2 2 m 18 4 l 9 18 l f 0.1 g 6 6 5 5 re f")
	flujo("/Type /XObject /Subtype /Form /BBox [0 0 60 60] /Matrix [1 0.1 0 1 0 0] /Resources 10 0 R", strings.Repeat("0.5 0 0 rg 2 2 m 58 4 l 9 48 l f q 20 0 0 20 5 5 cm /I1 Do Q BT /F1 9 Tf 3 30 Td (dentro) Tj ET\n", 4))
	foto := make([]byte, 3*64*64)
	for i := range foto {
		foto[i] = byte('0' + (i*7+i/192*13)%70)
	}
	flujo("/Type /XObject /Subtype /Image /Width 64 /Height 64 /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 9 0 R", string(foto))
	flujo("/Type /XObject /Subtype /Image /Width 64 /Height 64 /BitsPerComponent 8 /ColorSpace /DeviceGray", string(foto[:64*64]))
	obj("<< /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> /F3 11 0 R >> /Pattern << /P1 5 0 R >> /XObject << /G1 6 0 R /X1 7 0 R /I1 8 0 R /I2 9 0 R >> " +
		"/ExtGState << /E1 << /ca 0.5 /CA 0.4 >> /E2 << /ca 1 /CA 1 >> >> >>")
	// Una fuente Type 3 con un mapa de bits, trazados, un grosor heredado, una Q de más y otra fuente dentro.
	obj("<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1 1] /FontMatrix [0.1 0 0 0.1 0 0] /FirstChar 97 /LastChar 102 /Widths [8 8 8 8 8 8] " +
		"/Encoding << /Differences [97 /a /b /c /d /e /f] >> /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> /XObject << /I1 8 0 R >> >> " +
		"/CharProcs << /a 12 0 R /b 13 0 R /c 14 0 R /d 15 0 R /e 16 0 R /f 17 0 R >> >>")
	flujo("", "8 0 0 0 7 9 d1 q 7 0 0 9 0 -2 cm BI /W 4 /H 4 /BPC 1 /IM true ID 0q9Q EI Q")
	flujo("", "8 0 d0 0.8 0.1 0.4 rg 0 -3 m 7 0 l 4 14 l f 1 1 2 2 re S")
	flujo("", "8 0 0 0 7 7 d1 0 0 m 7 7 l S 1 w 0 7 m 7 0 l S q")
	flujo("", "8 0 d0 q 7 0 0 7 0 0 cm /I1 Do Q Q 0 0 3 3 re f")
	flujo("", "8 0 0 0 7 7 d1 BT /F1 9 Tf (g) Tj ET")
	flujo("", "8 0 0 0 7 7 d1")
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(pos)+1)
	for _, p := range pos {
		fmt.Fprintf(&b, "%010d 00000 n \n", p)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(pos)+1, xref)
	return b.Bytes()
}

// contenidoAlAzar mezcla de todo, también lo que está mal: q y Q de más, texto fuera de su sitio, trazados sin acabar.
func contenidoAlAzar(r *rand.Rand) string {
	var b strings.Builder
	x := func() int { return r.Intn(320) - 10 }
	for range 60 + r.Intn(200) {
		switch r.Intn(28) {
		case 0, 1:
			b.WriteString("q\n")
		case 2, 3:
			b.WriteString("Q\n")
		case 4:
			fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f %d %d cm\n", 0.7+r.Float64()/2, r.Float64()/5, -r.Float64()/5, 0.7+r.Float64()/2, r.Intn(30)-10, r.Intn(30)-10)
		case 5, 6, 7:
			fmt.Fprintf(&b, "%d %d m %d %d l %d %d %d %d %d %d c %s\n", x(), x(), x(), x(), x(), x(), x(), x(), x(), x(), []string{"f", "S", "B*", "b", "n", "s", "f*"}[r.Intn(7)])
		case 8, 9:
			fmt.Fprintf(&b, "%d %d %d %d re %s\n", x(), x(), r.Intn(60), r.Intn(60), []string{"f", "S", "B", "W n", "W* f", ""}[r.Intn(6)])
		case 10:
			fmt.Fprintf(&b, "%.2f %.2f %.2f %s\n", r.Float64(), r.Float64(), r.Float64(), []string{"rg", "RG"}[r.Intn(2)])
		case 11:
			fmt.Fprintf(&b, "%.1f w %d J %d j\n", r.Float64()*8, r.Intn(3), r.Intn(3))
		case 12, 13, 14:
			fmt.Fprintf(&b, "BT /F1 %d Tf %d %d Td (uno \\) dos) Tj 5 -9 Td [(tres) -300 (cua)] TJ ET\n", 4+r.Intn(20), x(), x())
		case 15:
			b.WriteString("(suelto) Tj 12 TL T* (otra) ' 1 2 (mas) \" (y) '\n")
		case 16:
			fmt.Fprintf(&b, "BT %d Tr 1 0 0 1 %d %d Tm (modo) Tj\n", r.Intn(8), x(), x())
		case 17:
			fmt.Fprintf(&b, "q %d 5 -4 %d %d %d cm /I%d Do Q\n", 10+r.Intn(90), 10+r.Intn(90), x(), x(), 1+r.Intn(2))
		case 18:
			fmt.Fprintf(&b, "q 1 0 0 1 %d %d cm /G1 Do Q\n", x(), x())
		case 19:
			fmt.Fprintf(&b, "q 1 0 0 1 %d %d cm /X1 Do\nQ ", x(), x())
		case 20:
			fmt.Fprintf(&b, "/E%d gs\n", 1+r.Intn(2))
		case 21:
			fmt.Fprintf(&b, "q %d 0 0 %d %d %d cm BI /W 4 /H 4 /BPC 8 /CS /G ID 0q9Qa Q%%(mno/ EI Q\n", 9+r.Intn(40), 9+r.Intn(40), x(), x())
		case 22:
			b.WriteString([]string{"/Span BMC\n", "EMC\n", "ET\n", "BT\n"}[r.Intn(4)])
		case 23:
			fmt.Fprintf(&b, "q /Pattern cs /P1 scn %d %d 80 70 re f Q\n", x(), x())
		case 24:
			b.WriteString("% un comentario con (q y Q\n")
		case 25:
			fmt.Fprintf(&b, "%d %d m %d %d l\n", x(), x(), x(), x())
		case 26, 27:
			fmt.Fprintf(&b, "BT /F3 %d Tf %.2f %.2f Td (abcdef cab) Tj 3 -14 Td [(fed) -300 (ab)] TJ ET\n", 4+r.Intn(20), float64(x())+r.Float64(), float64(x())+r.Float64())
		}
	}
	return b.String()
}

// Con y sin saltos, siguiendo a la primera banda o no, y con las imágenes adelantadas o no, sale lo mismo.
func TestSaltosIguales(t *testing.T) {
	a, b, c, e, f := sinSaltos, sinGuia, sinAdelanto, bytesBanda, maxEstimadoBandas
	defer func() { sinSaltos, sinGuia, sinAdelanto, bytesBanda, maxEstimadoBandas = a, b, c, e, f }()
	bytesBanda = 1 << 20
	maxEstimadoBandas = time.Hour // que no se dibuje entera porque la máquina vaya lenta
	const lado = 2100
	n := 40
	if testing.Short() {
		n = 6
	}
	for semilla := range n {
		ruta := filepath.Join(t.TempDir(), "azar.pdf")
		if err := os.WriteFile(ruta, pdfAzar(contenidoAlAzar(rand.New(rand.NewSource(int64(semilla))))), 0o600); err != nil {
			t.Fatal(err)
		}
		dibujar := func() []byte {
			d, err := pdf.Abrir(ruta)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Cerrar()
			p, err := d.Pagina(1)
			if err != nil {
				t.Fatal(err)
			}
			return DibujarPagina(d, p, lado, lado, NuevasCaches())
		}
		sinSaltos, sinGuia, sinAdelanto = true, true, true
		bien := dibujar()
		for caso := range 3 {
			sinSaltos, sinGuia, sinAdelanto = false, caso == 0, caso < 2
			mal, peor := 0, 0
			for i, v := range dibujar() {
				if d := int(v) - int(bien[i]); d != 0 {
					mal++
					peor = max(peor, d, -d)
				}
			}
			if peor > 1 { // un nivel arriba o abajo ya lo pone el orden en que se reutiliza la memoria
				t.Errorf("semilla %d, caso %d: %d valores distintos, hasta %d", semilla, caso, mal, peor)
			}
		}
	}
}

// TestBandasLados: dos trozos de una foto que comparten una fila a medio píxel, y un fondo de página entera detrás de un
// dibujo suelto, salen igual por bandas de cualquier alto que en la página entera.
func TestBandasLados(t *testing.T) {
	a, b, c, e := sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas
	defer func() { sinBandas, bytesBanda, maxEstimadoBandas, minPixBandas = a, b, c, e }()
	const ancho = 1200
	maxEstimadoBandas = time.Hour
	minPixBandas = 1 << 20
	foto := func(y, h float64) string {
		return fmt.Sprintf("q 0 %.3f 300 %.3f re W n 300 0 0 %.3f 0 %.3f cm /I2 Do Q\n", y, h, h, y)
	}
	s := strings.Repeat("% relleno para que haya saltos\n", 10) +
		"1 0 0 rg 20 20 30 30 re f\n0.9 0.8 0.7 rg 0 0 300 300 re f\n" + foto(230.19, 60) + foto(150.19, 80) + foto(70.19, 80)
	ruta := filepath.Join(t.TempDir(), "lados.pdf")
	if err := os.WriteFile(ruta, pdfAzar(s), 0o600); err != nil {
		t.Fatal(err)
	}
	dibujar := func() []byte {
		d, err := pdf.Abrir(ruta)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Cerrar()
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		return DibujarPagina(d, p, ancho, ancho, NuevasCaches())
	}
	sinBandas = true
	bien := dibujar()
	sinBandas = false
	for alto := 16; alto < 80; alto++ {
		bytesBanda = 2 * 16 * ancho * alto
		for i, v := range dibujar() {
			if d := int(v) - int(bien[i]); d < -1 || d > 1 {
				t.Fatalf("bandas de %d filas: fila %d, columna %d: %d, no %d", alto, i/3/ancho, i/3%ancho, v, bien[i])
			}
		}
	}
}
