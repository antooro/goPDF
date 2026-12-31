package jpx

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"testing"
)

func planosDe(t *testing.T, b []byte) []Plano {
	t.Helper()
	im, err := Abrir(b)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := im.Decodificar(0)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func mismos(a, b []Plano) bool {
	for i := range a {
		if !slices.Equal(a[i].V, b[i].V) {
			return false
		}
	}
	return len(a) == len(b)
}

// Lo que dice una COC vale para su componente en lugar de lo general (A.6.2).
func TestImagenesParametrosPorComponente(t *testing.T) {
	b, _ := os.ReadFile("testdata/lrcp.j2k")
	bien := planosDe(t, b)
	i := bytes.Index(b, []byte{0xFF, 0x52})
	fin := i + 2 + int(binary.BigEndian.Uint16(b[i+2:]))
	cod := bytes.Clone(b[i:fin])
	var coc []byte
	for c := range 3 {
		coc = append(append(coc, 0xFF, 0x53, 0, 9, byte(c), 0), cod[9:]...)
	}
	cod[9], cod[10] = 1, 1 // otros niveles y otros bloques
	if !mismos(bien, planosDe(t, slices.Concat(b[:i], cod, coc, b[fin:]))) {
		t.Error("no se hace caso a las COC")
	}
}

// Los cambios de orden de una tesela sustituyen a los de la cabecera general (A.6.6).
func TestImagenesOrdenDeLaTesela(t *testing.T) {
	b, _ := os.ReadFile("testdata/lrcp.j2k")
	bien := planosDe(t, b)
	poc := func(orden byte) []byte { return []byte{0xFF, 0x5F, 0, 9, 0, 0, 0, 2, 33, 3, orden} }
	i := bytes.Index(b, []byte{0xFF, 0x90})
	sod := i + bytes.Index(b[i:], []byte{0xFF, 0x93})
	sot := bytes.Clone(b[i:sod])
	binary.BigEndian.PutUint32(sot[6:], binary.BigEndian.Uint32(sot[6:])+11)
	if !mismos(bien, planosDe(t, slices.Concat(b[:i], poc(4), sot, poc(0), b[sod:]))) {
		t.Error("manda el orden de la cabecera general")
	}
}
