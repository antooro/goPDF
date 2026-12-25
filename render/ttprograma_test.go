package render

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

// fuenteTT hace unas tablas con un glifo cuadrado de lado 100 y el programa dado, a 1000 unidades.
func fuenteTT(fpgm, prep, prog []byte, copias int) tablasTT {
	be := binary.BigEndian
	z := zonaTT{act: []vecTT{{0, 0}, {6400, 0}, {6400, 6400}, {0, 6400}}, curva: []bool{true, true, true, true}, fin: []int{3}}
	g := escribirTT(nil, &z, 0)
	g = append(append(append([]byte{}, g[:12]...), byte(len(prog)>>8), byte(len(prog))), append(append([]byte{}, prog...), g[14:]...)...)
	for len(g)%4 != 0 {
		g = append(g, 0)
	}
	head, maxp, hhea := make([]byte, 54), make([]byte, 32), make([]byte, 36)
	be.PutUint16(head[18:], 1000)
	be.PutUint16(head[50:], 1)
	be.PutUint16(maxp[4:], uint16(copias))
	be.PutUint16(maxp[16:], 8)
	be.PutUint16(hhea[34:], 1)
	loca, glyf := make([]byte, 4), []byte(nil)
	for range copias {
		glyf = append(glyf, g...)
		loca = be.AppendUint32(loca, uint32(len(glyf)))
	}
	return tablasTT{"head": head, "maxp": maxp, "hhea": hhea, "hmtx": {3, 0xE8, 0, 0}, "loca": loca, "glyf": glyf, "fpgm": fpgm, "prep": prep, "cvt ": {1, 0xF4}}
}

func TestProgramaTT(t *testing.T) {
	// La función 0 lleva un punto, en vertical, a la posición 0 de cvt (500). Con los puntos 2 y 3 sube el contorno entero.
	fpgm := []byte{0xB0, 0, 0x2C, 0x00, 0xB0, 0, 0x3E, 0x2D}
	prog := []byte{0xB3, 3, 0, 2, 0, 0x2B, 0x2B, 0x30}
	largo := append(fpgm, bytes.Repeat([]byte{0x18}, minMontadora)...)
	h := fuenteTT(largo, []byte{0x18}, prog, 3).montar()
	if h == nil {
		t.Fatal("no la reconoce")
	}
	z, _, err := puntosTT(h.datosGlifo(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	for i, q := range []vecTT{{0, 400}, {100, 400}, {100, 500}, {0, 500}} {
		if z.act[i] != (vecTT{64 * q.x, 64 * q.y}) {
			t.Errorf("punto %d: %v", i, z.act[i])
		}
	}
	if fuenteTT(fpgm, nil, prog, 3).montar() != nil {
		t.Error("una fuente normal")
	}
}

// Programas al azar: ni se cuelgan ni se salen de sitio.
func TestProgramaTTAzar(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	alea := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			if b[i] = byte(r.Intn(256)); r.Intn(3) == 0 {
				b[i] = 0xB0
			}
		}
		return b
	}
	fpgm := []byte{0xB0, 0, 0x2C, 0x00, 0xB0, 0, 0x3E, 0x2D}
	m := abrirMaquinaTT(fuenteTT(fpgm, nil, nil, 1))
	for range 40000 {
		c := m.copia()
		c.pasos = 2000
		z := zonaTT{act: make([]vecTT, 8), ori: make([]vecTT, 8), toca: make([]uint8, 8), curva: make([]bool, 8), fin: []int{1, 3}}
		for i := range z.act {
			z.ori[i] = vecTT{float64(r.Intn(6400)), float64(r.Intn(6400))}
			z.act[i] = z.ori[i]
		}
		c.gl, c.e = z, c.prep
		for range 12 {
			c.mete(r.Intn(12) - 2)
		}
		c.ejecutar(alea(24), 0)
	}
	for range 40 {
		fuenteTT(append(alea(20), make([]byte, minMontadora)...), alea(20), alea(30), 5).montar()
	}
}
