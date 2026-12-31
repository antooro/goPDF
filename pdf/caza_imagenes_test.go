package pdf

import (
	"bytes"
	"compress/lzw"
	"testing"
)

func TestImagenesFinFiltro(t *testing.T) {
	var w bytes.Buffer
	l := lzw.NewWriter(&w, lzw.MSB, 8)
	l.Write(bytes.Repeat([]byte(" EI "), 50))
	l.Close()
	for _, c := range []struct {
		f     Name
		p     Dict
		datos string
	}{
		{"LZWDecode", Dict{"EarlyChange": 0}, w.String()}, {"LZWDecode", nil, "\x80\x0B\x60\x50\x22\x0C\x0C\x85\x01"},
		{"RunLengthDecode", nil, "\x03 EI \xFEa\x80"}, {"ASCII85Decode", nil, "87cURD EI~>"}, {"ASCIIHexDecode", nil, "00 11 22>"},
	} {
		if k := FinFiltro(c.f, c.p, []byte(c.datos+"\nEI Q q 1 0 0 1 0 0 cm"), 1000); k != len(c.datos) {
			t.Errorf("%s: %d y son %d", c.f, k, len(c.datos))
		}
		if k := FinFiltro(c.f, c.p, []byte(c.datos), 1); k != -1 {
			t.Errorf("%s: pasa del tope y da %d", c.f, k)
		}
	}
}
