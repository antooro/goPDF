package render

import (
	"encoding/binary"
	"math/rand"
	"sort"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// montarTT escribe una fuente con esas tablas, cada una con desfase bytes de más delante (sin alinear).
func montarTT(t tablasTT, desfase int) []byte {
	var n []string
	for k := range t {
		n = append(n, k)
	}
	sort.Strings(n)
	be := binary.BigEndian
	out := make([]byte, 12+16*len(n))
	be.PutUint32(out, 0x10000)
	be.PutUint16(out[4:], uint16(len(n)))
	for i, k := range n {
		out = append(out, make([]byte, desfase)...)
		copy(out[12+16*i:], k)
		be.PutUint32(out[12+16*i+8:], uint32(len(out)))
		be.PutUint32(out[12+16*i+12:], uint32(len(t[k])))
		out = append(out, t[k]...)
	}
	return out
}

func contornos(t *testing.T, f *sfnt.Font) (out [][]sfnt.Segment) {
	t.Helper()
	var b sfnt.Buffer
	for g := 0; g < f.NumGlyphs(); g++ {
		s, err := f.LoadGlyph(&b, sfnt.GlyphIndex(g), fixed.Int26_6(f.UnitsPerEm())<<6, nil)
		if err != nil {
			t.Fatalf("glifo %d: %v", g, err)
		}
		out = append(out, append([]sfnt.Segment(nil), s...))
	}
	return out
}

// Una fuente recortada como en los PDF reales da los mismos contornos que entera.
func TestTrueTypeRecortada(t *testing.T) {
	entera, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	quiero := contornos(t, entera)
	base := func() tablasTT { return leerTablasTT(goregular.TTF) }
	quitar := func(q ...string) tablasTT {
		x := base()
		for _, k := range q {
			delete(x, k)
		}
		return x
	}
	largas := base()
	for k, b := range largas {
		largas[k] = append(append([]byte(nil), b...), 0, 0)
	}
	for nombre, b := range map[string][]byte{
		"sin tablas opcionales": montarTT(quitar("cmap", "post", "name", "OS/2", "kern", "GPOS"), 0),
		"sin alinear":           montarTT(base(), 1),
		"con bytes de más":      montarTT(largas, 0),
		"sin anchos":            montarTT(quitar("hmtx", "hhea", "post"), 3),
	} {
		if _, err := sfnt.Parse(b); err == nil {
			t.Errorf("%s: sfnt ya la lee; la prueba no prueba nada", nombre)
		}
		f, _ := abrirTrueType(b, nil)
		if f == nil {
			t.Errorf("%s: no se abre", nombre)
			continue
		}
		hay := contornos(t, f)
		if len(hay) != len(quiero) {
			t.Errorf("%s: %d glifos, quiero %d", nombre, len(hay), len(quiero))
			continue
		}
		for g := range hay {
			igual := len(hay[g]) == len(quiero[g])
			for i := 0; igual && i < len(hay[g]); i++ {
				igual = hay[g][i] == quiero[g][i]
			}
			if !igual {
				t.Errorf("%s: el glifo %d cambia", nombre, g)
				break
			}
		}
	}
	// Los cmap propios dicen lo mismo que sfnt.
	c := leerCmapsTT(base()["cmap"])
	var buf sfnt.Buffer
	for r := rune(1); r < 0x3000; r++ {
		g, _ := entera.GlyphIndex(&buf, r)
		if hay := c.runa(r); g != 0 && hay != int(g) {
			t.Fatalf("U+%04X: %d, sfnt %d", r, hay, g)
		}
	}
}

// Una fuente rota al azar no puede tumbar el lector.
func TestTrueTypeRota(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	base := montarTT(leerTablasTT(goregular.TTF), 1)
	for k := 0; k < 300; k++ {
		b := append([]byte(nil), base...)
		for j := 0; j < 1+r.Intn(20); j++ {
			b[r.Intn(1+r.Intn(len(b)))] = byte(r.Intn(256))
		}
		b = b[:len(b)-r.Intn(2)*r.Intn(len(b))]
		f, c := abrirTrueType(b, nil)
		if c != nil {
			for code := 0; code < 256; code++ {
				c.simbolo(code)
				c.runa(rune(code * 7))
			}
		}
		if f == nil {
			continue
		}
		var buf sfnt.Buffer
		for g := 0; g < min(f.NumGlyphs(), 300); g++ {
			f.LoadGlyph(&buf, sfnt.GlyphIndex(g), 1000<<6, nil)
		}
	}
}

// Glifos hechos de nueve veces el siguiente, en cadena: 9^n contornos. Y uno que se contiene a sí mismo.
func TestGlifoDesmedido(t *testing.T) {
	be := binary.BigEndian
	pieza := func(d []byte, hijo int, mas bool) []byte {
		fl := uint16(2)
		if mas {
			fl |= 0x20
		}
		return append(be.AppendUint16(be.AppendUint16(d, fl), uint16(hijo)), 0, 0)
	}
	fuente := func(niveles int, ultimo []byte) tablasTT {
		var glyf []byte
		loca := be.AppendUint32(nil, 0)
		for k := 0; k <= niveles; k++ {
			g := ultimo
			if k < niveles {
				g = append([]byte{0xFF, 0xFF}, make([]byte, 8)...)
				for i := range 9 {
					g = pieza(g, k+1, i < 8)
				}
			}
			glyf = append(glyf, g...)
			loca = be.AppendUint32(loca, uint32(len(glyf)))
		}
		head := make([]byte, 54)
		head[51] = 1
		return tablasTT{"glyf": glyf, "loca": loca, "head": head}
	}
	caja := append([]byte{0, 1}, make([]byte, 8)...)
	caja = append(caja, 0, 3, 0, 0) // un contorno de cuatro puntos
	propio := pieza(append([]byte{0xFF, 0xFF}, make([]byte, 8)...), 2, false)
	for _, c := range []struct {
		niveles int
		ultimo  []byte
		es      bool
	}{{7, caja, true}, {3, caja, false}, {0, caja, false}, {2, propio, false}} {
		if v := fuente(c.niveles, c.ultimo).desmedido(0); v != c.es {
			t.Errorf("%d niveles: %v", c.niveles, v)
		}
	}
}
