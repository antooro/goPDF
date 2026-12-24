package render

import "testing"

func TestDecodificadorCMap(t *testing.T) {
	for _, c := range []struct {
		cmap, s string
		r       rune
		n       int
	}{
		{"UniJIS-UTF16-H", "\x30\x42", 'あ', 2}, {"UniGB-UCS2-V", "\x4e\x2d", '中', 2}, {"UniJIS-UTF16-H", "\xd8\x40\xdc\x0b", 0x2000B, 4},
		{"UniCNS-UTF8-H", "中", '中', 3}, {"UniKS-UTF32-H", "\x00\x00\xac\x00", '가', 4},
		{"90ms-RKSJ-H", "\x82\xa0", 'あ', 2}, {"90ms-RKSJ-V", "A", 'A', 1}, {"H", "\x24\x22", 'あ', 2}, {"EUC-H", "\xa4\xa2", 'あ', 2},
		{"GBK-EUC-H", "\xd6\xd0", '中', 2}, {"ETen-B5-H", "\xa4\xa4", '中', 2}, {"KSCms-UHC-H", "\xb0\xa1", '가', 2},
		{"90ms-RKSJ-H", "\x82", 0, 1}, {"UniJIS-UCS2-H", "\x30", 0, 1},
	} {
		f := decodificadorCMap(c.cmap)
		if f == nil {
			t.Errorf("%s: no se conoce", c.cmap)
			continue
		}
		if r, n := f([]byte(c.s)); r != c.r || n != c.n {
			t.Errorf("%s %x: sale %c (%d octetos) y debe ser %c (%d)", c.cmap, c.s, r, n, c.r, c.n)
		}
	}
	if decodificadorCMap("Identity-H") != nil {
		t.Error("Identity no lleva a caracteres")
	}
}
