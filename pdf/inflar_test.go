package pdf

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"math"
	"math/rand"
	"slices"
	"sync"
	"testing"
)

func datosPrueba(n int) []byte {
	r := rand.New(rand.NewSource(1))
	b := make([]byte, n)
	for i := range b {
		switch {
		case (i/7000)%3 == 0:
			b[i] = byte(r.Intn(4) + 100 + (i/3)%50)
		case (i/7000)%3 == 1:
			b[i] = b[max(0, i-30000)]
		default:
			b[i] = byte(r.Intn(256))
		}
	}
	return b
}

func TestInflarParalelo(t *testing.T) {
	for _, nivel := range []int{1, 6, 9} {
		orig := datosPrueba(60 << 20)
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, nivel)
		w.Write(orig)
		w.Close()
		sal := make([]byte, len(orig))
		var mu sync.Mutex
		total, err := InflarParalelo(z.Bytes(), func(off int64, b []byte) {
			mu.Lock()
			copy(sal[off:], b)
			mu.Unlock()
		})
		if err != nil {
			t.Fatal(nivel, err)
		}
		if total != int64(len(orig)) || sha256.Sum256(sal) != sha256.Sum256(orig) {
			for i := range orig {
				if sal[i] != orig[i] {
					t.Fatalf("nivel %d: total %d/%d, primera diferencia en %d", nivel, total, len(orig), i)
				}
			}
			t.Fatalf("nivel %d: total %d/%d", nivel, total, len(orig))
		}
		t.Logf("nivel %d: %d -> %d bien", nivel, z.Len(), total)
	}
}

// Literales con pocos símbolos frecuentes (códigos cortos: varios literales por recarga) mezclados con
// copias lejanas que mantienen las marcas de la ventana desconocida en cada trozo: así los caminos rápidos
// de literales se ejercitan también en el modo con marcas (uint16).
func TestInflarDoblesConMarcas(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	orig := make([]byte, 48<<20)
	for i := range orig {
		switch {
		case i >= 20000 && r.Intn(5) == 0:
			// Copia lejana: arrastra lo que hubiera (marcas incluidas) de 20.000 bytes atrás.
			orig[i] = orig[i-20000+r.Intn(3)]
		default:
			// Geométrica: unos pocos bytes se llevan casi todo.
			k := 0
			for k < 40 && r.Intn(3) != 0 {
				k++
			}
			orig[i] = byte(30 + 5*k)
		}
	}
	for _, nivel := range []int{1, 6} {
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, nivel)
		w.Write(orig)
		w.Close()
		sal := make([]byte, len(orig))
		var mu sync.Mutex
		total, err := InflarParalelo(z.Bytes(), func(off int64, b []byte) {
			mu.Lock()
			copy(sal[off:], b)
			mu.Unlock()
		})
		if err != nil {
			t.Fatal(nivel, err)
		}
		if total != int64(len(orig)) || !bytes.Equal(sal, orig) {
			t.Fatalf("nivel %d: la salida no coincide (total %d/%d)", nivel, total, len(orig))
		}
	}
}

// Un flujo diminuto que se infla mucho sale entero, sin guardar dos copias, y también con el búfer a medio llenar.
func TestInflarMuyComprimido(t *testing.T) {
	antes := maxSobrante
	defer func() { maxSobrante = antes }()
	for _, tope := range []int{antes, 1 << 20} {
		maxSobrante = tope
		for _, mb := range []int{1, 90} {
			quiero := bytes.Repeat([]byte("0 0 m 10 10 l S\n"), mb<<16)
			for i := 0; i < len(quiero); i += 100003 {
				quiero[i] = byte('0' + i%10)
			}
			var z bytes.Buffer
			zw, _ := zlib.NewWriterLevel(&z, 9)
			zw.Write(quiero)
			zw.Close()
			b, err := InflarRapido(z.Bytes())
			if err != nil || !bytes.Equal(b, quiero) {
				t.Fatalf("tope %d, %d MB: InflarRapido da %d bytes de %d (%v)", tope, mb, len(b), len(quiero), err)
			}
			raw := z.Bytes()
			for _, est := range []int{1, 5 << 20, len(quiero) + 1} {
				f := &Flujo{b: make([]byte, est), hechos: map[int]int{}}
				f.cond.L = &f.mu
				n, ok := f.inflarEn(enCero(), raw)
				if !ok || !bytes.Equal(f.b[:n], quiero) || f.listo != n {
					t.Fatalf("tope %d, %d MB, est %d: el flujo da %d bytes de %d", tope, mb, est, n, len(quiero))
				}
			}
			// Cortado: error, no datos de menos dados por buenos.
			if _, err := inflarParalelo(raw[:len(raw)/2], nil, func(int64, []byte) {}, nil); err == nil {
				t.Fatal("un flujo cortado no da error")
			}
		}
	}
}

// Texto casi sin repeticiones (dos literales por entrada de la tabla): entero sale igual, y cortado por cualquier sitio
// da error, sin leer de más, y lo recuperado es el principio de lo que había.
func TestInflarLiteralesCortado(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	for caso := range 6 {
		orig := make([]byte, 30000)
		simbolos := []int{2, 3, 10, 14, 70, 256}[caso]
		for i := range orig {
			orig[i] = byte(r.Intn(simbolos) + 40*min(caso, 1))
		}
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, []int{zlib.HuffmanOnly, 9}[caso%2])
		w.Write(orig)
		w.Close()
		o := &salidaTrozo{}
		if _, err := descomprimirTrozo(z.Bytes(), 16, -1, true, o, math.MaxInt); err != nil || !bytes.Equal(o.post[o.salto:], orig) {
			t.Fatalf("caso %d entero: %d bytes, %v", caso, o.largo(), err)
		}
		for range 300 {
			n := 2 + r.Intn(z.Len()-7) // sin contar la suma final
			if _, err := descomprimirTrozo(slices.Clone(z.Bytes()[:n]), 16, -1, true, &salidaTrozo{}, math.MaxInt); err == nil {
				t.Fatalf("caso %d cortado en %d de %d: sin error", caso, n, z.Len())
			}
			var sal []byte
			inflarSecuencial(slices.Clone(z.Bytes()[:n]), 0, func(off int64, b []byte) {
				sal = append(sal[:off], b...)
			})
			if !bytes.HasPrefix(orig, sal) {
				t.Fatalf("caso %d cortado en %d: %d bytes que no son el principio", caso, n, len(sal))
			}
		}
	}
}

func enCero() chan int {
	c := make(chan int, 1)
	c <- 0
	return c
}

// siguienteDinamico no se salta ningún comienzo que la cabecera daría por bueno en lo que él mira.
func TestSiguienteDinamico(t *testing.T) {
	az := rand.New(rand.NewSource(5))
	hay := 0
	for range 40 {
		b := make([]byte, 1+az.Intn(4000))
		az.Read(b)
		if az.Intn(2) == 0 { // muchos ceros: longitudes a cero
			for i := range b {
				b[i] &= byte(az.Intn(256)) & byte(az.Intn(256))
			}
		}
		fin := int64(len(b)) * 8
		sig := siguienteDinamico(b, 0, fin)
		for bit := int64(0); bit < fin; bit++ {
			var l lectorBits
			l.b = b
			l.ponerEn(bit)
			vale := l.bits(3) == 4
			hlit, hdist, n := l.bits(5), l.bits(5), int(l.bits(4))+4
			var lcl [19]uint8
			for i := range n {
				lcl[i] = uint8(l.bits(3))
			}
			vale = vale && hlit < 30 && hdist < 30 && completo(lcl[:])
			if vale {
				hay++
			}
			if vale && sig != bit {
				t.Fatalf("se salta el bit %d de %d (da %d)", bit, fin, sig)
			}
			if sig == bit {
				sig = siguienteDinamico(b, bit+1, fin)
			}
		}
	}
	if hay < 20 {
		t.Fatalf("solo %d comienzos: la prueba no prueba nada", hay)
	}
}

// La tabla llenada por copias es la misma que código a código.
func TestTablaLlenar(t *testing.T) {
	az := rand.New(rand.NewSource(5))
	for range 3000 {
		// Un código completo al azar: partir hojas de una en una.
		hojas := []uint8{1, 1}
		for n := 2 + az.Intn(280); len(hojas) < n; {
			i := az.Intn(len(hojas))
			if hojas[i] >= uint8(3+az.Intn(9)) {
				if az.Intn(50) == 0 {
					break
				}
				continue
			}
			hojas[i]++
			hojas = append(hojas, hojas[i])
		}
		long := make([]uint8, 288)
		for i, p := range az.Perm(288)[:len(hojas)] {
			long[p] = hojas[i]
		}
		var a tablaH
		if err := a.construir(long, bitsLit, valLit[:]); err != nil {
			t.Fatal(err)
		}
		// Uno a uno.
		b := make([]uint32, 1<<bitsLit)
		var cod [17]uint32
		c := uint32(0)
		for l := 1; l <= 15; l++ {
			cod[l] = c
			for _, x := range long {
				if int(x) == l {
					c++
				}
			}
			c <<= 1
		}
		for s, l := range long {
			if l > 0 && l <= bitsLit {
				for i := invertir(cod[l], uint(l)); i < 1<<bitsLit; i += 1 << l {
					b[i] = valLit[s]<<8 | uint32(l)
				}
				cod[l]++
			}
		}
		for i := range b {
			if b[i] != 0 && a.prim[i] != b[i] {
				t.Fatalf("entrada %d: %x y %x", i, a.prim[i], b[i])
			}
		}
	}
}
