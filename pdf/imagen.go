package pdf

import (
	"runtime"
	"sync/atomic"
)

// ImagenEntera descomprime los n octetos de una imagen con un solo FlateDecode, y le quita el predictor. nil si lleva
// otros filtros, si no llega a n o si tiene algo raro: entonces, con Lector.
func (d *Doc) ImagenEntera(s *Stream, n int) []byte {
	fs, ps := d.filtros(s)
	if len(fs) != 1 || fs[0] != "FlateDecode" && fs[0] != "Fl" || n <= 0 {
		return nil
	}
	if sinPredictor(d, ps[0]) {
		return inflarHasta(s.Raw, n)
	}
	num := func(k Name, def int) int {
		if v, ok := Int(d.Resolver(ps[0][k])); ok {
			return v
		}
		return def
	}
	colores, bpc, cols := num("Colors", 1), num("BitsPerComponent", 8), num("Columns", 1)
	bpp, fila := (colores*bpc+7)/8, (colores*bpc*cols+7)/8
	if num("Predictor", 1) < 10 || colores < 1 || bpc < 1 || cols < 1 || fila > n || n%fila != 0 {
		return nil
	}
	b := inflarHasta(s.Raw, n/fila*(fila+1))
	if b == nil {
		return nil
	}
	out, prev := make([]byte, n), make([]byte, fila)
	for y := 0; y*fila < n; y++ {
		o, src := out[y*fila:(y+1)*fila:(y+1)*fila], b[y*(fila+1):(y+1)*(fila+1)]
		desfiltrar(src[0], o, src[1:], prev, bpp)
		prev = o
	}
	return out
}

// inflarHasta da los n primeros octetos de un flujo; nil si no los hay o si está mal. Lo que pase de ahí no se guarda.
func inflarHasta(datos []byte, n int) []byte {
	if len(datos) <= umbralParalelo {
		if out := inflarMediana(datos, n); out != nil {
			return out
		}
		ini := int64(0)
		if len(datos) >= 2 && (uint16(datos[0])<<8|uint16(datos[1]))%31 == 0 && datos[0]&0x0F == 8 {
			ini = 16
		}
		o := salidaTrozo{post: make([]byte, 0, n+1024)}
		if _, err := descomprimirTrozo(datos, ini, -1, true, &o, 2*n+1<<20); err != nil && err != errMucho || len(o.post) < n {
			return nil
		}
		return o.post[:n:n]
	}
	out := make([]byte, n)
	total, err := inflarParalelo(datos, func(off int64, k int) []byte {
		if off+int64(k) <= int64(n) {
			return out[off : off+int64(k)]
		}
		return nil
	}, func(off int64, b []byte) {
		if off >= int64(n) || len(b) == 0 || &out[off] == &b[0] {
			return
		}
		copy(out[off:], b)
	}, nil)
	if err != nil || total < int64(n) {
		return nil
	}
	return out
}

const (
	minMediana      = 96 << 10 // octetos comprimidos
	minTrozoMediana = 32 << 10
	maxRatioMediana = 40 // con más, casi todo son copias largas y un hilo va muy deprisa
)

// medianas: las que se están repartiendo. Con varias a la vez, cada hilo ya tiene la suya.
var medianas atomic.Int32

// inflarMediana reparte un flujo que en un hilo tardaría unos milisegundos, y del que quien llama espera n octetos. Nil si
// no compensa o si algo no va bien: entonces, en un hilo.
func inflarMediana(datos []byte, n int) []byte {
	if n/maxRatioMediana > len(datos) {
		return nil
	}
	out, total := repartirMediana(datos, n)
	if total < int64(n) {
		return nil
	}
	return out
}

// repartirMediana descomprime en out, de n octetos, lo que quepa, y dice cuánto da en total; -1 si no se ha hecho.
func repartirMediana(datos []byte, n int) ([]byte, int64) {
	hilos := runtime.NumCPU()
	if len(datos) < minMediana || hilos < 4 {
		return nil, -1
	}
	defer medianas.Add(-1)
	if int(medianas.Add(1)) > max(1, hilos/4) {
		return nil, -1
	}
	trozo := max(minTrozoMediana, len(datos)/hilos+1)
	out := make([]byte, n)
	// Lo que sobre de n se descomprime y se tira: que no sea mucho.
	rp := repartoInflar{trozo: int64(trozo), tope: 1<<20 + 8*n/(len(datos)/trozo+1)}
	total, err := rp.inflar(datos, func(off int64, k int) []byte {
		if off+int64(k) <= int64(n) {
			return out[off : off+int64(k)]
		}
		return nil
	}, func(off int64, b []byte) {
		if off >= int64(n) || len(b) == 0 || &out[off] == &b[0] {
			return
		}
		copy(out[off:], b)
	}, nil)
	if err != nil {
		return nil, -1
	}
	return out, total
}
