package render

import (
	"encoding/binary"
	"math"
	"testing"
)

// perfilRGB hace un perfil de matriz y curvas con las primarias de sRGB y la gamma g.
func perfilRGB(g float64) []byte {
	be := binary.BigEndian
	b := make([]byte, 132)
	copy(b[16:], "RGB XYZ ")
	copy(b[36:], "acsp")
	be.PutUint32(b[128:], 6)
	dir := len(b)
	b = append(b, make([]byte, 6*12)...)
	poner := func(i int, nombre string, dato []byte) {
		e := b[dir+12*i:]
		copy(e, nombre)
		be.PutUint32(e[4:], uint32(len(b)))
		be.PutUint32(e[8:], uint32(len(dato)))
		b = append(b, dato...)
	}
	prim := [3][3]float64{{0.4360747, 0.2225045, 0.0139322}, {0.3850649, 0.7168786, 0.0971045}, {0.1430804, 0.0606169, 0.7141733}}
	for i, c := range []string{"r", "g", "b"} {
		x := append([]byte("XYZ "), make([]byte, 16)...)
		for j, v := range prim[i] {
			be.PutUint32(x[8+4*j:], uint32(int32(math.Round(v*65536))))
		}
		poner(2*i, c+"XYZ", x)
		t := append([]byte("curv"), make([]byte, 10)...)
		be.PutUint32(t[8:], 1)
		be.PutUint16(t[12:], uint16(math.Round(g*256)))
		poner(2*i+1, c+"TRC", t)
	}
	return b
}

func TestICC(t *testing.T) {
	e := leerICC(perfilRGB(1.8), 3)
	if e == nil {
		t.Fatal("no se lee")
	}
	if _, ok := e.simple().(*esICC); !ok {
		t.Error("una gamma de 1,8 no es sRGB")
	}
	for _, v := range []float64{0, 0.2, 0.5, 0.8, 1} {
		r, g, b := e.RGB([]float64{v, v, v})
		q := float64(gammaSRGB(math.Pow(v, 461.0/256)))
		for _, x := range []float32{r, g, b} {
			if math.Abs(float64(x)-q) > 0.004 {
				t.Errorf("%v: sale %v y debe ser %v", v, x, q)
			}
		}
	}
	if leerICC(perfilRGB(1.8), 4) != nil {
		t.Error("un perfil RGB no vale para cuatro componentes")
	}
	// Ningún perfil roto debe romper nada.
	b := perfilRGB(2.2)
	for i := 128; i < len(b); i++ {
		for _, v := range []byte{0, 0x7F, 0xFF} {
			c := append([]byte(nil), b...)
			c[i] = v
			if e := leerICC(c, 3); e != nil {
				e.RGB([]float64{0.3, 0.6, 0.9})
			}
		}
		if e := leerICC(b[:i+5], 3); e != nil {
			e.RGB([]float64{0.3, 0.6, 0.9})
		}
	}
}

// Una tabla CMYK de dos nodos por lado, en Lab: la tinta oscurece por igual.
func TestICCTabla(t *testing.T) {
	be := binary.BigEndian
	m := make([]byte, 48)
	copy(m, "mft1")
	m[8], m[9], m[10] = 4, 3, 2
	for range 4 {
		for i := range 256 {
			m = append(m, byte(i))
		}
	}
	for k := range 16 {
		l := byte(255)
		if k != 0 {
			l = 0
		}
		m = append(m, l, 128, 128)
	}
	for range 3 {
		for i := range 256 {
			m = append(m, byte(i))
		}
	}
	b := make([]byte, 144)
	copy(b[16:], "CMYKLab ")
	copy(b[36:], "acsp")
	be.PutUint32(b[128:], 1)
	copy(b[132:], "A2B0")
	be.PutUint32(b[136:], 144)
	be.PutUint32(b[140:], uint32(len(m)))
	b = append(b, m...)
	e := leerICC(b, 4)
	if e == nil {
		t.Fatal("no se lee")
	}
	for _, c := range []struct {
		v []float64
		q float32
	}{{[]float64{0, 0, 0, 0}, 1}, {[]float64{1, 0, 0, 0}, 0}, {[]float64{0, 1, 0, 1}, 0}, {[]float64{0, 0, 0, 0.5}, 0.466}} {
		if r, g, bl := e.RGB(c.v); absF(r-c.q) > 0.01 || absF(g-c.q) > 0.01 || absF(bl-c.q) > 0.01 {
			t.Errorf("%v: sale %v %v %v y debe ser %v", c.v, r, g, bl, c.q)
		}
	}
	for i := range len(b) {
		if e := leerICC(b[:max(i, 133)], 4); e != nil {
			t.Fatal("un perfil cortado no vale")
		}
	}
}

// En un perfil de luces con tablas el negro es el de no poner ninguna, diga lo que diga la tabla inversa.
func TestICCNegroRGB(t *testing.T) {
	tabla := func(ne, ns int, nodo func(k int) []byte) []byte {
		m := make([]byte, 48)
		copy(m, "mft1")
		m[8], m[9], m[10] = byte(ne), byte(ns), 2
		rampa := func(n int) {
			for i := range 256 * n {
				m = append(m, byte(i))
			}
		}
		rampa(ne)
		for k := range 8 {
			m = append(m, nodo(k)...)
		}
		rampa(ns)
		return m
	}
	directa := tabla(3, 3, func(k int) []byte {
		if k == 0 {
			return []byte{0, 128, 128}
		}
		return []byte{255, 128, 128}
	})
	inversa := tabla(3, 3, func(int) []byte { return []byte{60, 60, 60} }) // da un gris para el negro
	b := make([]byte, 156)
	copy(b[16:], "RGB Lab ")
	copy(b[36:], "acsp")
	be := binary.BigEndian
	be.PutUint32(b[128:], 2)
	copy(b[132:], "A2B0")
	be.PutUint32(b[136:], 156)
	be.PutUint32(b[140:], uint32(len(directa)))
	copy(b[144:], "B2A0")
	be.PutUint32(b[148:], uint32(156+len(directa)))
	be.PutUint32(b[152:], uint32(len(inversa)))
	e := leerICC(append(append(b, directa...), inversa...), 3)
	if e == nil {
		t.Fatal("no se lee")
	}
	if r, _, _ := e.RGB([]float64{0.25, 0, 0}); absF(r-0.25) > 0.02 {
		t.Errorf("un gris oscuro sale %v", r)
	}
}
