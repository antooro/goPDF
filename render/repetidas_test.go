package render

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"gopdf/pdf"
)

// El índice de los rangos de códigos dice lo mismo que mirarlos uno a uno.
func TestIndiceEspacios(t *testing.T) {
	g := rand.New(rand.NewSource(4))
	for range 200 {
		var l []espacioCod
		for range 1 + g.Intn(30) {
			e := espacioCod{n: 1 + g.Intn(4)}
			for range e.n {
				a, b := uint32(g.Intn(6)), uint32(g.Intn(6))
				e.lo, e.hi = e.lo<<8|min(a, b), e.hi<<8|max(a, b)
			}
			if g.Intn(2) == 0 {
				e.hi = e.lo
			}
			l = append(l, e)
		}
		ix := indexarEspacios(l)
		for range 300 {
			n, v, si := 1+g.Intn(4), uint32(0), false
			for range n {
				v = v<<8 | uint32(g.Intn(6))
			}
			for _, e := range l {
				d := e.n == n
				for k := range n {
					x := v >> (8 * k) & 255
					d = d && x >= e.lo>>(8*k)&255 && x <= e.hi>>(8*k)&255
				}
				si = si || d
			}
			if ix.tiene(n, v) != si {
				t.Fatalf("%d octetos, %x: %v", n, v, !si)
			}
		}
	}
}

// Máscaras dentro de máscaras, cada una elegida varias veces: el trabajo no se multiplica en cada nivel. Y elegida con otra
// transformación, la máscara es otra.
func TestMascaraRepetida(t *testing.T) {
	const niveles = 20
	grupo := "/BBox [0 0 100 100] /Group << /S /Transparency /CS /DeviceGray >> "
	objs := []string{"5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
		form("/BBox [0 0 100 100] /Resources << /ExtGState << /A << /SMask << /S /Luminosity /G 7 0 R >> >> >> >>",
			"1 0 0 rg q /A gs 0 0 40 100 re f Q q 1 0 0 1 50 0 cm /A gs 0 0 40 100 re f Q")}
	for k := range niveles {
		if k == niveles-1 {
			objs = append(objs, form(grupo, "1 g 10 10 20 80 re f"))
			break
		}
		objs = append(objs, form(grupo+fmt.Sprintf("/Resources << /ExtGState << /A << /SMask << /S /Luminosity /G %d 0 R >> >> >> >>", 8+k),
			"1 g /A gs 0 0 100 50 re f /A gs 0 50 100 50 re f"))
	}
	d := pdfAnotaciones(t, objs[0], objs[1:]...)
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	fin := make(chan []byte, 1)
	go func() { fin <- DibujarPagina(d, p, 100, 100, NuevasCaches()) }()
	select {
	case b := <-fin:
		for x, rojo := range map[int]bool{5: false, 20: true, 35: false, 55: false, 70: true, 85: false} {
			if o := b[3*(30*100+x):]; (o[1] < 40) != rojo {
				t.Errorf("columna %d: %v", x, o[:3])
			}
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no acaba")
	}
}

// Un contenido con varios filtros da lo mismo que con uno.
func TestVariosFiltros(t *testing.T) {
	z := func(b []byte) []byte {
		var o bytes.Buffer
		w := zlib.NewWriter(&o)
		w.Write(b)
		w.Close()
		return o.Bytes()
	}
	g := rand.New(rand.NewSource(1))
	var s strings.Builder
	for s.Len() < 3<<20 {
		fmt.Fprintf(&s, "%d %d m%s", g.Intn(900), g.Intn(900), strings.Repeat(" ", g.Intn(70)))
	}
	todo := []byte(s.String())
	hex := func(b []byte) []byte { return []byte(fmt.Sprintf("%x>", b)) }
	fl, ah := pdf.Name("FlateDecode"), pdf.Name("ASCIIHexDecode")
	for _, c := range []struct {
		f   pdf.Array
		raw []byte
	}{{pdf.Array{fl}, z(todo)}, {pdf.Array{fl, fl}, z(z(todo))}, {pdf.Array{ah, fl}, hex(z(todo))}, {pdf.Array{ah, fl, fl}, hex(z(z(todo)))}, {pdf.Array{fl, ah}, z(hex(todo))}} {
		s := &pdf.Stream{Dict: pdf.Dict{"Filter": c.f}, Raw: c.raw}
		b, err := pdf.Decodificar(s, &pdf.Doc{})
		if err != nil || !bytes.Equal(b, todo) {
			t.Errorf("%v: %d octetos, %v", c.f, len(b), err)
		}
		f := (&pdf.Doc{}).ContenidoFlujo(&pdf.Pagina{Dict: pdf.Dict{"Contents": s}})
		if f != nil && !bytes.Equal(f.Todo(), todo) {
			t.Errorf("%v: el flujo da otra cosa", c.f)
		}
	}
}

func TestSaltarIguales(t *testing.T) {
	g := rand.New(rand.NewSource(2))
	for range 2000 {
		b := bytes.Repeat([]byte{" \n\x00x"[g.Intn(4)]}, g.Intn(200))
		b = append(b, "q  Q"...)
		i := g.Intn(len(b) + 1)
		j := saltarIguales(b, i, len(b))
		if j < i || j > len(b) || len(bytes.Trim(b[i:j], " \n\x00")) > 0 {
			t.Fatalf("%q: de %d a %d", b, i, j)
		}
	}
}
