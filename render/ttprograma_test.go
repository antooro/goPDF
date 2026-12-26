package render

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"sync/atomic"
	"testing"
	"time"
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
	h := fuenteTT(largo, []byte{0x18}, prog, 3).montar(nil)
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
	if fuenteTT(fpgm, nil, prog, 3).montar(nil) != nil {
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
		fuenteTT(append(alea(20), make([]byte, minMontadora)...), alea(20), alea(30), 5).montar(nil)
	}
}

// Programas que no acaban: cada uno tiene que quedarse sin pasos, haga lo que haga en cada vuelta.
func TestProgramaTTSinFin(t *testing.T) {
	sinFin := func(c ...byte) []byte { // c, y un salto al principio
		d := -(len(c) + 3)
		return append(c, 0xB8, byte(d>>8), byte(d), 0x1C)
	}
	progs := map[string][]byte{
		"nada":      sinFin(),
		"shz vacía": sinFin(append([]byte{0xB0, 0, 0x13, 0xB0, 0, 0x11, 0xB0, 1}, bytes.Repeat([]byte{0x37}, 40)...)...),
		"npush":     sinFin(append(append([]byte{0x40, 255}, make([]byte, 255)...), 0x22)...),
		"iup":       sinFin(0x30),
		"flip":      sinFin(0xB0, 0, 0xB8, 0x7F, 0xFF, 0x81),
		"delta":     sinFin(0xB7, 1, 1, 1, 1, 1, 1, 1, 1, 0xB0, 4, 0x5D),
	}
	const n = 32000
	for nom, p := range progs {
		for _, gl := range []zonaTT{{}, {act: make([]vecTT, n), ori: make([]vecTT, n), toca: make([]uint8, n), curva: make([]bool, n), fin: make([]int, n)}} {
			m := abrirMaquinaTT(fuenteTT([]byte{0x18}, nil, nil, 1)).copia()
			m.gl, m.e = gl, m.prep
			hecho := make(chan error, 1)
			t0 := time.Now()
			go func() { hecho <- m.ejecutar(p, 0) }()
			select {
			case err := <-hecho:
				if err == nil {
					t.Errorf("%s: sin error", nom)
				}
				t.Log(nom, len(gl.act), time.Since(t0))
			case <-time.After(5 * time.Second):
				t.Fatalf("%s, %d puntos: no acaba", nom, len(gl.act))
			}
		}
	}
}

// Entre todas las fuentes de un documento también hay un tope.
func TestProgramaTTMuchas(t *testing.T) {
	fpgm := bytes.Repeat([]byte{0x18}, minMontadora)
	var dados atomic.Int64
	dados.Store(maxPasosDoc + 1)
	f := fuenteTT(fpgm, nil, []byte{0x18}, 3)
	if f.montar(&dados) != nil {
		t.Error("sigue sin pasos")
	}
	dados.Store(0)
	if f.montar(&dados) == nil || dados.Load() == 0 {
		t.Error("no los cuenta")
	}
}
