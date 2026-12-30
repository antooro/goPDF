package render

import (
	"testing"

	"gopdf/pdf"
)

// Los CMap de Adobe, con algún código de cada forma: de uno, dos, tres y cuatro octetos, heredados y de notdef.
func TestCMapsDeAdobe(t *testing.T) {
	for _, c := range []struct {
		nombre, codigo string
		cid, n         int
	}{
		{"H", "\x30\x21", 1125, 2},
		{"90ms-RKSJ-H", "\x88\x9f", 1125, 2},
		{"90ms-RKSJ-H", "A", 264, 1},
		{"90msp-RKSJ-H", "A", 34, 1},
		{"90ms-RKSJ-H", "\x05", 231, 1}, // notdef
		{"UniJIS-UTF16-H", "\x4e\x9c", 1125, 2},
		{"UniJIS-UTF16-V", "\x4e\x9c", 1125, 2}, // de su -H
		{"UniJIS-UTF16-V", "\x30\x02", 7888, 2},
		{"UniJIS-UTF8-H", "\xe4\xba\x9c", 1125, 3},
		{"UniJIS-UTF32-H", "\x00\x00\x4e\x9c", 1125, 4},
		{"GB-EUC-H", "\xb0\xa1", 940, 2},
		{"KSC-H", "\x30\x21", 1086, 2},
		{"KSC-EUC-H", "\xb0\xa1", 1086, 2},
		{"CNS-EUC-H", "\xc4\xa1", 595, 2},
		{"CNS-EUC-H", "\x8e\xa1\xc4\xa1", 595, 4},
		{"ETen-B5-H", "\xa4\x40", 595, 2},
	} {
		m := leerCMap(&pdf.Doc{}, pdf.Name(c.nombre), 0)
		m.porCID()
		if cid, n := m.siguiente([]byte(c.codigo)); cid != c.cid || n != c.n {
			t.Errorf("%s % x: CID %d y %d octetos; tenían que ser %d y %d", c.nombre, c.codigo, cid, n, c.cid, c.n)
		}
	}
	// Todos se leen, y sin rangos fuera de orden.
	cmapAdobe("H")
	for n := range adobe.sitios {
		c := cmapAdobe(n)
		if c == nil || len(c.rangos) == 0 || len(c.espacios) == 0 {
			t.Fatalf("%s: vacío", n)
		}
		for i := 1; i < len(c.rangos); i++ {
			if a, b := c.rangos[i-1], c.rangos[i]; a.n > b.n || a.n == b.n && a.hi >= b.lo {
				t.Fatalf("%s: %v delante de %v", n, a, b)
			}
		}
	}
}

// Los códigos sin letra de un CMap propio, y partir de otro con usecmap dentro del propio CMap.
func TestCMapNotdefYUsecmap(t *testing.T) {
	m := leerCMap(&pdf.Doc{}, &pdf.Stream{Dict: pdf.Dict{}, Raw: []byte(`/H usecmap
1 begincodespacerange <0000> <1fff> endcodespacerange
1 begincidchar <0041> 7 endcidchar
2 beginnotdefrange <0000> <00ff> 5 <0200> <0201> 9 endnotdefrange
1 beginnotdefchar <0080> 6 endnotdefchar`)}, 0)
	m.porCID()
	for c, q := range map[string]int{"\x00\x41": 7, "\x00\x40": 5, "\x00\x42": 5, "\x00\x80": 6, "\x00\x81": 5, "\x02\x01": 9, "\x30\x21": 1125} {
		if cid, _ := m.siguiente([]byte(c)); cid != q {
			t.Errorf("% x: CID %d; tenía que ser %d", c, cid, q)
		}
	}
}
