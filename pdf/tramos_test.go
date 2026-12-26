package pdf

import (
	"bytes"
	"compress/zlib"
	"io"
	"math"
	"math/rand"
	"slices"
	"testing"
)

// La tabla de tramos da lo mismo que compress/flate con alfabetos de todos los tamaños, copias de todos los largos y
// distancias cortas (que se pisan) y largas, en bytes y con marcas, y sin aceptar datos cortados.
func TestTramos(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for caso := range 60 {
		alfabeto := []int{1, 2, 5, 12, 60, 256}[caso%6]
		distMax := []int{3, 15, 40, 3000, 32768}[caso%5]
		orig := make([]byte, 0, 400<<10)
		for len(orig) < 300<<10 {
			for range r.Intn(1 + caso%7) {
				orig = append(orig, byte(r.Intn(alfabeto)))
			}
			if len(orig) == 0 {
				orig = append(orig, 0)
			}
			d := 1 + r.Intn(min(distMax, len(orig)))
			n := 3 + r.Intn([]int{4, 14, 256}[r.Intn(3)])
			for range n {
				orig = append(orig, orig[len(orig)-d])
			}
		}
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, 1+caso%9)
		w.Write(orig)
		w.Close()
		datos := slices.Clone(z.Bytes())
		for _, primero := range []bool{true, false} {
			o := &salidaTrozo{}
			if _, err := descomprimirTrozo(datos, 16, -1, primero, o, math.MaxInt); err != nil {
				t.Fatalf("caso %d: %v", caso, err)
			}
			sal := make([]byte, len(o.pre), o.largo())
			resolver(o.pre, sal, new([ventana]byte))
			if sal = append(sal, o.post[o.salto:]...); !bytes.Equal(sal, orig) {
				t.Fatalf("caso %d (primero %v): la salida no coincide", caso, primero)
			}
		}
		// Un octeto cambiado: lo mismo que flate mientras flate siga dando datos.
		for range 5 {
			roto := slices.Clone(datos)
			roto[2+r.Intn(len(roto)-6)] ^= byte(1 + r.Intn(255))
			zr, err := zlib.NewReader(bytes.NewReader(roto))
			if err != nil {
				continue
			}
			quiero, errF := io.ReadAll(zr)
			o := &salidaTrozo{}
			_, err = descomprimirTrozo(roto, 16, -1, true, o, math.MaxInt)
			if sal := o.post[o.salto:]; (errF == nil || errF == zlib.ErrChecksum) && (err != nil || !bytes.Equal(sal, quiero)) {
				t.Fatalf("caso %d roto: %d octetos y %v; flate da %d y %v", caso, len(sal), err, len(quiero), errF)
			}
		}
	}
}
