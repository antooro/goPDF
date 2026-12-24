package render

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// De una colección sale la fuente que se pide por su nombre, y con ella los mismos glifos que suelta.
func TestLeerCara(t *testing.T) {
	be := binary.BigEndian
	col := append([]byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x02"), make([]byte, 8)...)
	sueltas := [][]byte{goregular.TTF, gobold.TTF}
	var nombres []string
	for i, f := range sueltas {
		o := len(col)
		be.PutUint32(col[12+4*i:], uint32(o))
		col = append(col, f...)
		for p := o + 12; p < o+12+16*int(be.Uint16(f[4:])); p += 16 {
			be.PutUint32(col[p+8:], be.Uint32(col[p+8:])+uint32(o))
		}
		nombres = append(nombres, nombrePS(leerTablasTT(f)["name"]))
	}
	ruta := filepath.Join(t.TempDir(), "dos.ttc")
	if err := os.WriteFile(ruta, col, 0o600); err != nil {
		t.Fatal(err)
	}
	for i, n := range nombres {
		if n == "" || nombres[0] == nombres[1] {
			t.Fatalf("nombres %q", nombres)
		}
		sale := leerTablasTT(leerCara(ruta, n))
		for k, v := range leerTablasTT(sueltas[i]) {
			if string(sale[k]) != string(v) {
				t.Errorf("%s: la tabla %s no es la suya", n, k)
			}
		}
	}
	if leerCara(ruta, "Otra") != nil || leerCara(ruta+"x", nombres[0]) != nil {
		t.Error("da una fuente que no está")
	}
	for c := 0; c < len(col); c += 997 { // cortada: nil o entera, sin pánicos
		os.WriteFile(ruta, col[:c], 0o600)
		leerCara(ruta, nombres[1])
	}
}
