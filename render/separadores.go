package render

import (
	"encoding/binary"
	"math/bits"
	"slices"
	"unsafe"

	"gopdf/pdf"
)

// Mapa de separadores: para cada trozo del contenido, un bit por octeto que dice si es un blanco o un delimitador.
//
// Leyendo octeto a octeto, cada ficha no puede empezar a leerse hasta saber dónde acaba la anterior. Con el mapa, el
// final de cada una es el siguiente bit: el procesador va leyendo varias a la vez. Es la idea de simdjson (Langdale y
// Lemire, 2019).

const letrasMapa = 4096 // octetos por mapa

type mapaSep struct {
	m    [letrasMapa / 64]uint64
	base int // octeto del primer bit; el mapa vale para [base, base+letrasMapa). Detrás de m: ver leerMapaRapido
}

// sinMapaNEON: leer siempre con leerMapa (para comparar).
var sinMapaNEON = false

// marcarResto es marcarSeparadores octeto a octeto. Lo que falta para completar el último grupo son separadores.
func marcarResto(b []byte, out []uint64) {
	for k := 0; len(b) > 0; k++ {
		n := min(64, len(b))
		v := ^uint64(0) << (n & 63)
		if n == 64 {
			v = 0
		}
		for i, c := range b[:n] {
			v |= uint64(b2u(!pdf.EsRegular(c))) << (i & 63)
		}
		out[k], b = v, b[n:]
	}
}

func b2u(v bool) uint8 {
	if v {
		return 1
	}
	return 0
}

// poner hace el mapa de b desde base. Más allá del final todo son separadores.
func (s *mapaSep) poner(b []byte, base int) {
	s.base = base
	b = b[min(base, len(b)):min(base+letrasMapa, len(b))]
	if len(b) < letrasMapa {
		for i := range s.m {
			s.m[i] = ^uint64(0)
		}
	}
	marcarSeparadores(b, s.m[:])
}

// Clases de octeto para leerSeguidas.
const (
	letraOtra = iota
	letraNumero
	letraBlanco
	letraOperador
)

var claseLetra = func() (c [256]uint8) {
	for i := range c {
		switch b := byte(i); {
		case pdf.EsBlanco(b):
			c[i] = letraBlanco
		case b >= '0' && b <= '9' || b == '+' || b == '-' || b == '.':
			c[i] = letraNumero
		case b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '\'' || b == '"':
			c[i] = letraOperador
		}
	}
	return
}()

// leerSeguidas lee desde i números y operadores conocidos de una o dos letras (casi todo un contenido grande), y se
// para en lo primero que no lo es o al llegar a para. Devuelve dónde. finN y finX, como en leerFichas.
func (s *mapaSep) leerSeguidas(b []byte, i, para int, t *fichas, finN, finX int) (int, int, int) {
	para = min(para, len(b)-32, t.ini+1<<24)
	for i < para {
		if i < s.base || i >= s.base+letrasMapa {
			s.poner(b, i)
		}
		// Sitio para todas las fichas que caben en un mapa: el bucle no llama a nada.
		t.nums = slices.Grow(t.nums, letrasMapa/2+1)
		t.ops = slices.Grow(t.ops, letrasMapa/2+1)
		var sigue, hecho bool
		if !sinMapaNEON {
			i, finN, finX, sigue, hecho = s.leerMapaRapido(b, i, para, t, finN, finX)
		}
		if !hecho {
			i, finN, finX, sigue = s.leerMapa(b, i, para, t, finN, finX)
		}
		if !sigue {
			break
		}
	}
	return i, finN, finX
}

// saltarIguales salta los blancos iguales seguidos que haya en i, de 32 en 32 y sin pasar de para: un contenido puede traer
// millones.
func saltarIguales(b []byte, i, para int) int {
	if i >= len(b) || !pdf.EsBlanco(b[i]) {
		return i
	}
	w := uint64(b[i]) * 0x0101010101010101
	for i+32 <= para {
		p := (*[32]byte)(b[i:])
		if binary.LittleEndian.Uint64(p[:])^w|binary.LittleEndian.Uint64(p[8:])^w|
			binary.LittleEndian.Uint64(p[16:])^w|binary.LittleEndian.Uint64(p[24:])^w != 0 {
			break
		}
		i += 32
	}
	return i
}

// leerMapa es leerSeguidas hasta el final del mapa (y entonces dice que sigue).
//
// Un número es, casi siempre, [signo], de 1 a 7 cifras, punto y de 1 a 8 cifras; o de 1 a 8 cifras. Las cifras de
// cada lado del punto se juntan de golpe (ver cifras8). Cualquier otro se deja a quien llama.
func (s *mapaSep) leerMapa(b []byte, i, para int, t *fichas, finN, finX int) (int, int, int, bool) {
	const ceros, uno, alto = 0x3030303030303030, 0x0101010101010101, 0x8080808080808080
	base := s.base
	limite := min(para, base+letrasMapa)
	_ = b[limite+31] // ninguna lectura de 8 pasa de aquí: ver los límites de k y p
	pb := unsafe.Pointer(unsafe.SliceData(b))
	nums, ops := t.nums[:cap(t.nums)], t.ops[:cap(t.ops)]
	n, o := len(t.nums), len(t.ops)
	ini, nOtros := t.ini, len(t.otros)
	otrosOp := uint32(min(nOtros-finX, 255)) << 8 // los que lleva el primer operador; los demás, ninguno
	g := (i - base) >> 6
	m := s.m[g&(len(s.m)-1)] &^ (1<<(uint(i-base)&63) - 1) // los separadores del grupo g que quedan, desde i
	sigue := true
bucle:
	for i < limite {
		for m == 0 {
			g++
			if g == len(s.m) {
				// La ficha acaba en el mapa siguiente (salvo que empiece aquí: entonces se vuelve a hacer desde ella).
				if i == base {
					sigue = false // más de un mapa sin separadores
				} else {
					s.base = -letrasMapa - 1
				}
				break bucle
			}
			m = s.m[g&(len(s.m)-1)]
		}
		fin := base + g<<6 + bits.TrailingZeros64(m)
		c := *(*byte)(unsafe.Add(pb, i))
		switch claseLetra[c] {
		case letraNumero:
			k := i
			if c < '.' { // '+' o '-'
				k++
			}
			w := binary.LittleEndian.Uint64((*[8]byte)(unsafe.Add(pb, k))[:])
			z := w ^ '.'*uno
			p := bits.TrailingZeros64((z-uno)&^z&alto) >> 3 // cifras antes del punto; 8 si no hay en los 8 octetos
			f := fin - k - p - 1                            // y después
			var v float64
			if uint(p-1) < 7 && uint(f-1) < 8 {
				// Las cifras arriba y ceros debajo: las que faltan son ceros a la izquierda.
				d, e := uint(64-8*p)&63, uint(64-8*f)&63
				x := w<<d - ceros<<d
				y := binary.LittleEndian.Uint64((*[8]byte)(unsafe.Add(pb, k+p+1))[:])<<e - ceros<<e
				// Si algo no era cifra, su octeto pasa de 9.
				if (x|(x+0x7676767676767676)|y|(y+0x7676767676767676))&alto != 0 {
					sigue = false
					break bucle
				}
				x = (x * (10<<8 + 1)) >> 8
				y = (y * (10<<8 + 1)) >> 8
				x = ((x & 0x00FF00FF00FF00FF) * (100<<16 + 1)) >> 16
				y = ((y & 0x00FF00FF00FF00FF) * (100<<16 + 1)) >> 16
				x = ((x & 0x0000FFFF0000FFFF) * (10000<<32 + 1)) >> 32
				y = ((y & 0x0000FFFF0000FFFF) * (10000<<32 + 1)) >> 32
				v = float64(int64(x*pow10uT[f&15]+y)) / pow10f[f&15] // exacto: hasta 15 cifras
			} else {
				q := fin - k
				d := uint(64-8*q) & 63
				x := w<<d - ceros<<d
				if uint(q-1) >= 8 || (x|(x+0x7676767676767676))&alto != 0 {
					sigue = false
					break bucle
				}
				x = (x * (10<<8 + 1)) >> 8
				x = ((x & 0x00FF00FF00FF00FF) * (100<<16 + 1)) >> 16
				x = ((x & 0x0000FFFF0000FFFF) * (10000<<32 + 1)) >> 32
				v = float64(int64(x))
			}
			if c == '-' {
				v = -v
			}
			if n >= len(nums) {
				break bucle
			}
			nums[n] = v
			n++
		case letraBlanco: // fin == i
		case letraOperador:
			var cod uint8
			if fin == i+1 {
				cod = codOp1[c&127]
			} else if c2 := *(*byte)(unsafe.Add(pb, i+1)); fin == i+2 && c2 < 128 {
				cod = codOp2[c&127][c2]
			}
			if cod == 0 || c == 'W' || o >= len(ops) {
				sigue = false
				break bucle
			}
			ops[o] = fichaOp{cod: uint32(cod) | otrosOp | uint32(min(n-finN, 65535))<<16,
				pos: uint32(i-ini)<<8 | uint32(fin-i), n: int32(n), x: int32(nOtros)}
			o++
			finN, finX, otrosOp = n, nOtros, 0
		default:
			sigue = false
			break bucle
		}
		i = fin
		if *(*byte)(unsafe.Add(pb, i)) <= ' ' { // un separador hasta el espacio es un blanco: ya está leído
			i++
			m &= m - 1
		}
	}
	t.nums, t.ops = nums[:n], ops[:o]
	return i, finN, finX, sigue
}
