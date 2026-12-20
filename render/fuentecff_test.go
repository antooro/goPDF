package render

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// tablaOTF devuelve una tabla de un fichero OpenType.
func tablaOTF(b []byte, etiqueta string) []byte {
	if len(b) < 12 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(b[4:]))
	for k := 0; k < n && 12+16*k+16 <= len(b); k++ {
		r := b[12+16*k:]
		if string(r[:4]) == etiqueta {
			off, l := int(binary.BigEndian.Uint32(r[8:])), int(binary.BigEndian.Uint32(r[12:]))
			if off+l <= len(b) {
				return b[off : off+l]
			}
		}
	}
	return nil
}

// El lector CFF propio saca los mismos contornos que sfnt con las fuentes OpenType/CFF del sistema
// (subrutinas, hintmask, flex, anchos...). Sin esas fuentes no se prueba nada.
func TestCFFContraSfnt(t *testing.T) {
	fs, _ := filepath.Glob("/System/Library/Fonts/Supplemental/*.otf")
	if len(fs) == 0 {
		t.Skip("sin fuentes OpenType/CFF en el sistema")
	}
	probadas, glifos := 0, 0
	for _, ruta := range fs {
		b, err := os.ReadFile(ruta)
		if err != nil {
			continue
		}
		cff := tablaOTF(b, "CFF ")
		sf, err := sfnt.Parse(b)
		if cff == nil || err != nil {
			continue
		}
		p, err := leerCFF(cff)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(ruta), err)
			continue
		}
		probadas++
		upem := float64(sf.UnitsPerEm())
		var buf sfnt.Buffer
		malos := 0
		for g := 0; g < len(p.cs) && g < 3000; g++ {
			segs, err := sf.LoadGlyph(&buf, sfnt.GlyphIndex(g), fixed.Int26_6(sf.UnitsPerEm())<<6, nil)
			if err != nil {
				continue
			}
			// Caja de los puntos de sfnt, en em.
			x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, s := range segs {
				for _, a := range s.Args[:map[sfnt.SegmentOp]int{sfnt.SegmentOpMoveTo: 1, sfnt.SegmentOpLineTo: 1, sfnt.SegmentOpQuadTo: 2, sfnt.SegmentOpCubeTo: 3}[s.Op]] {
					x, y := float64(a.X)/64/upem, -float64(a.Y)/64/upem
					x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				}
			}
			tr, _ := p.contorno(g)
			u0, v0, u1, v1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for k := 0; k+1 < len(tr.P); k += 2 {
				u0, v0, u1, v1 = min(u0, tr.P[k]), min(v0, tr.P[k+1]), max(u1, tr.P[k]), max(v1, tr.P[k+1])
			}
			if len(segs) == 0 && len(tr.P) == 0 {
				continue
			}
			glifos++
			const tol = 0.002
			if math.Abs(x0-u0) > tol || math.Abs(y0-v0) > tol || math.Abs(x1-u1) > tol || math.Abs(y1-v1) > tol {
				if malos < 3 {
					t.Errorf("%s glifo %d: caja sfnt [%.3f %.3f %.3f %.3f], propia [%.3f %.3f %.3f %.3f]",
						filepath.Base(ruta), g, x0, y0, x1, y1, u0, v0, u1, v1)
				}
				malos++
			}
		}
		if malos > 0 {
			t.Errorf("%s: %d glifos distintos", filepath.Base(ruta), malos)
		}
	}
	t.Logf("%d fuentes, %d glifos comparados", probadas, glifos)
	if glifos < 1000 {
		t.Errorf("muy pocos glifos comparados")
	}
}

// Programas de fuente estropeados al azar: ni pánicos ni bucles.
func TestProgramasFuenteHostiles(t *testing.T) {
	var semillas [][]byte
	if b, err := os.ReadFile("/System/Library/Fonts/Supplemental/STIXGeneral.otf"); err == nil {
		if c := tablaOTF(b, "CFF "); c != nil {
			semillas = append(semillas, c)
		}
	}
	semillas = append(semillas, type1Prueba())
	r := uint64(12345)
	azar := func(n int) int {
		r ^= r << 13
		r ^= r >> 7
		r ^= r << 17
		return int(r % uint64(n))
	}
	for _, sem := range semillas {
		for k := 0; k < 3000; k++ {
			b := append([]byte(nil), sem...)
			for m := 0; m < 1+azar(8); m++ {
				switch azar(3) {
				case 0:
					b[azar(len(b))] = byte(azar(256))
				case 1:
					b = b[:azar(len(b))+1]
				default:
					i := azar(len(b))
					b[i] ^= 0x80
				}
			}
			var p *programaFuente
			var err error
			if b[0] == 1 {
				p, err = leerCFF(b)
			} else {
				p, err = leerType1(b)
			}
			if err != nil {
				continue
			}
			for g := 0; g < len(p.cs) && g < 64; g++ {
				p.contorno(azar(len(p.cs)))
			}
		}
	}
}

// type1Prueba: una fuente Type 1 mínima con .notdef y 'box', cifrada como las de verdad.
func type1Prueba() []byte {
	num := func(v int) []byte {
		switch {
		case v >= -107 && v <= 107:
			return []byte{byte(v + 139)}
		case v >= 108 && v <= 1131:
			v -= 108
			return []byte{byte(247 + v>>8), byte(v)}
		case v <= -108 && v >= -1131:
			v = -v - 108
			return []byte{byte(251 + v>>8), byte(v)}
		}
		return []byte{255, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
	}
	cifrar := func(d []byte, r uint16) []byte {
		out := make([]byte, len(d))
		for i, c := range d {
			x := c ^ byte(r>>8)
			out[i] = x
			r = (uint16(x)+r)*52845 + 22719
		}
		return out
	}
	cat := func(p ...[]byte) []byte {
		var o []byte
		for _, x := range p {
			o = append(o, x...)
		}
		return o
	}
	sal := []byte{0, 0, 0, 0}
	box := cifrar(cat(sal, num(-200), num(1000), []byte{13}, num(0), num(-300), []byte{21}, num(1400), num(0), []byte{5},
		num(0), num(1500), []byte{5}, num(-1400), num(0), []byte{5}, []byte{9, 14}), 4330)
	nd := cifrar(cat(sal, num(0), num(1000), []byte{13, 14}), 4330)
	subr := cifrar(cat(sal, []byte{11}), 4330)
	cuerpo := cat([]byte("dup /Private 8 dict dup begin\n/RD {string currentfile exch readstring pop} executeonly def\n/lenIV 4 def\n/Subrs 1 array\ndup 0 "),
		[]byte(strconv.Itoa(len(subr))), []byte(" RD "), subr, []byte(" NP\nND\n2 index /CharStrings 2 dict dup begin\n/.notdef "),
		[]byte(strconv.Itoa(len(nd))), []byte(" RD "), nd, []byte(" ND\n/box "), []byte(strconv.Itoa(len(box))), []byte(" RD "), box,
		[]byte(" ND\nend end\nreadonly put\nput\n"))
	claro := []byte("%!PS-AdobeFont-1.0: Caja\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/Encoding 256 array\ndup 65 /box put\nreadonly def\ncurrentfile eexec\n")
	return cat(claro, cifrar(cat([]byte{0x80, 0, 0, 0}, cuerpo), 55665), []byte("\ncleartomark\n"))
}

func TestType1Minima(t *testing.T) {
	p, err := leerType1(type1Prueba())
	if err != nil {
		t.Fatal(err)
	}
	g := p.glifoNombre(p.codif[65])
	if g == 0 {
		t.Fatalf("sin glifo para el código 65: %v", p.nombres)
	}
	tr, w := p.contorno(g)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for k := 0; k+1 < len(tr.P); k += 2 {
		x0, y0, x1, y1 = min(x0, tr.P[k]), min(y0, tr.P[k+1]), max(x1, tr.P[k]), max(y1, tr.P[k+1])
	}
	if math.Abs(x0+0.2) > 1e-9 || math.Abs(y0+0.3) > 1e-9 || math.Abs(x1-1.2) > 1e-9 || math.Abs(y1-1.2) > 1e-9 || w != 1000 {
		t.Errorf("caja [%g %g %g %g] ancho %g", x0, y0, x1, y1, w)
	}
}
