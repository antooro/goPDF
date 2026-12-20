package pdf

import (
	"bytes"
	"compress/zlib"
	"math/rand"
	"sync"
	"testing"
)

func comprimir(b []byte) []byte {
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, 6)
	w.Write(b)
	w.Close()
	return z.Bytes()
}

// El Flujo da los mismos bytes que Contenido, también a quien lee mientras se descomprime, y con el
// búfer inicial demasiado pequeño.
func TestFlujo(t *testing.T) {
	grande := datosPrueba(48 << 20)
	zg := comprimir(grande)
	if len(zg) <= umbralParalelo {
		t.Fatalf("el stream grande comprime a %d, no pasa del umbral", len(zg))
	}
	peq := []byte("q 1 0 0 1 0 0 cm\n0 0 1 rg\n")
	sg := &Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Raw: zg}
	sp := &Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Raw: comprimir(peq)}
	sl := &Stream{Dict: Dict{}, Raw: []byte("BT ET")}
	// Un Flate grande roto a la mitad: el camino lento da lo que pueda.
	roto := &Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Raw: append(append([]byte(nil), zg[:len(zg)/2]...), bytes.Repeat([]byte{0xff}, 1<<16)...)}
	casos := []struct {
		nombre string
		partes []*Stream
		varias bool
	}{
		{"solo", []*Stream{sg}, false},
		{"partes", []*Stream{sp, sg, sl}, true},
		{"roto", []*Stream{sp, roto, sl}, true},
	}
	for _, c := range casos {
		var quiero []byte
		for _, s := range c.partes {
			b, err := Decodificar(s, nil)
			if err != nil {
				continue
			}
			quiero = append(quiero, b...)
			if c.varias {
				quiero = append(quiero, '\n')
			}
		}
		for _, est := range []int{len(quiero) + 1000, len(quiero) / 3} {
			f := (*Doc)(nil).flujoDe(c.partes, c.varias, est)
			var wg sync.WaitGroup
			for g := 0; g < 4; g++ {
				wg.Add(1)
				go func(g int) {
					defer wg.Done()
					r := rand.New(rand.NewSource(int64(g)))
					for i := 0; i < 50; i++ {
						n := r.Intn(len(quiero) + 10)
						b := f.Hasta(n)
						if len(b) < n && len(b) != len(quiero) {
							t.Errorf("%s: Hasta(%d) devolvió %d sin haber terminado", c.nombre, n, len(b))
							return
						}
						if !bytes.Equal(b, quiero[:len(b)]) {
							t.Errorf("%s: el prefijo de %d bytes no coincide", c.nombre, len(b))
							return
						}
					}
				}(g)
			}
			got := f.Todo()
			wg.Wait()
			if !bytes.Equal(got, quiero) {
				t.Fatalf("%s (est %d): %d bytes, quería %d", c.nombre, est, len(got), len(quiero))
			}
		}
	}
}
