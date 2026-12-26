package render

import (
	"runtime"
	"sync/atomic"
)

// Un JPEG sin marcas de reinicio, entre varios hilos.
//
// Para leer un código de Huffman hay que saber dónde acaba el anterior, así que en principio solo puede hacerlo un hilo.
// Pero estos códigos se sincronizan solos: quien empieza a leer por un sitio cualquiera se equivoca durante un rato y
// luego cae en un comienzo de unidad de los buenos, y de ahí en adelante lee lo mismo que quien venía desde el principio
// (Klein y Wiseman, «Parallel Huffman decoding», 2003).
//
// Se corta en trozos y cada hilo recorre el suyo sin guardar nada, solo apuntando dónde empieza cada unidad. Después sigue
// por el trozo siguiente hasta dar con una de las apuntadas allí: el primero venía bien, luego el segundo va bien desde ese
// punto, y así hasta el último. Contando unidades y sumando diferencias se sabe por dónde va la imagen en cada uno, y
// entonces se leen de verdad todos a la vez, como si hubiera marcas. Si en alguno no se da con el punto, no se reparte.

const (
	minTrozoJPEG  = 12 << 10 // octetos
	maxMarcasJPEG = 4096     // unidades apuntadas de cada trozo: de sobra para sincronizarse
)

// arranqueJPEG es un sitio desde el que se puede leer: qué unidad viene, y el último primer coeficiente de cada componente.
type arranqueJPEG struct {
	m   int
	r   bitsJPEG
	ant [4]int32
}

type marcaJPEG struct {
	p   int32
	n   int32
	ant [4]int32
}

// exploraJPEG es lo que recorre un hilo. En fin, m cuenta las unidades desde la primera marca.
type exploraJPEG struct {
	marcas []marcaJPEG
	fin    arranqueJPEG
	bien   bool
}

// jpegEnCurso: los que se están leyendo a la vez. Con muchos, cada hilo ya tiene el suyo.
var jpegEnCurso atomic.Int32

var espiaArranques func(*pasadaJPEG, []arranqueJPEG) // para las pruebas

// arranques busca por dónde repartir la pasada s, de un solo tramo. Nil si no se puede.
func (l *lectorJPEG) arranques(s *pasadaJPEG) []arranqueJPEG {
	b := s.tramos[0]
	hilos := runtime.NumCPU()
	nt := min(len(b)/minTrozoJPEG, 2*hilos)
	if hilos < 4 || nt < 4 || len(b) > 1<<30 || int(jpegEnCurso.Load()) > hilos/4 {
		return nil
	}
	desde := func(k int) int {
		p := len(b) / nt * k
		if p > 0 && b[p-1] == 0xFF {
			p++ // el cero de relleno
		}
		return p
	}
	ex := make([]exploraJPEG, nt)
	paralelo(0, nt, len(b)*64, func(ka, kb int) {
		for k := ka; k < kb; k++ {
			e := &ex[k]
			e.marcas = make([]marcaJPEG, 0, min(maxMarcasJPEG, s.total/nt*2+64))
			fin := len(b)
			if k+1 < nt {
				fin = desde(k + 1)
			}
			e.bien = s.explorar(e, bitsJPEG{b: b, p: desde(k)}, fin, k > 0, k+1 == nt)
		}
	})
	for k := range ex {
		if !ex[k].bien {
			return nil
		}
	}
	// Cada uno sigue hasta encontrarse con el siguiente.
	punto := make([]int, nt) // la marca del trozo en que se encuentran
	paralelo(0, nt-1, len(b)*64, func(ka, kb int) {
		for k := ka; k < kb; k++ {
			punto[k+1] = s.encontrar(&ex[k].fin, ex[k+1].marcas)
		}
	})
	as := make([]arranqueJPEG, nt)
	as[0].r = bitsJPEG{b: b}
	for k := 1; k < nt; k++ {
		if punto[k] < 0 {
			return nil
		}
		// Lo que ha avanzado el anterior desde donde empezó a ir bien.
		e, i, a := &ex[k-1], punto[k-1], &as[k]
		a.r = e.fin.r
		a.m = as[k-1].m + e.fin.m - i
		for c := range a.ant {
			a.ant[c] = as[k-1].ant[c] + e.fin.ant[c] - e.marcas[i].ant[c]
		}
		if a.m <= as[k-1].m || a.m >= s.total {
			return nil
		}
	}
	return as
}

// explorar recorre unidades desde r hasta pasar de fin, o con soloMarcas hasta tener bastantes. A tientas, si algo no es
// un código vuelve a empezar un bit más allá.
func (s *pasadaJPEG) explorar(e *exploraJPEG, r bitsJPEG, fin int, aTientas, soloMarcas bool) bool {
	var ant [4]int32
	m := 0
	for r.p-r.n>>3 < fin {
		if r.falsos > 0 && r.pasado() {
			return soloMarcas
		}
		if len(e.marcas) < maxMarcasJPEG {
			e.marcas = append(e.marcas, marcaJPEG{int32(r.p), int32(r.n), ant})
		} else if soloMarcas {
			return true
		}
		if !s.saltarUnidad(&r, &ant) {
			if !aTientas {
				return false
			}
			if r.n < 1 {
				r.rellenar()
			}
			r.a <<= 1
			r.n--
			e.marcas, m, ant = e.marcas[:0], 0, [4]int32{}
			continue
		}
		m++
	}
	e.fin = arranqueJPEG{m, r, ant}
	return len(e.marcas) > 0
}

// encontrar avanza a hasta una de las marcas y dice cuál, o -1.
func (s *pasadaJPEG) encontrar(a *arranqueJPEG, marcas []marcaJPEG) int {
	j := 0
	for {
		if a.r.falsos > 0 {
			return -1
		}
		x := lugarJPEG(a.r.b, a.r.p, a.r.n)
		for j < len(marcas) && lugarJPEG(a.r.b, int(marcas[j].p), int(marcas[j].n)) < x {
			j++
		}
		if j == len(marcas) {
			return -1
		}
		if lugarJPEG(a.r.b, int(marcas[j].p), int(marcas[j].n)) == x {
			return j
		}
		if !s.saltarUnidad(&a.r, &a.ant) {
			return -1
		}
		a.m++
	}
}

// lugarJPEG da el primer bit por leer de un lector que va por el octeto p y tiene n bits: el mismo aunque los haya cogido
// en otros momentos.
func lugarJPEG(b []byte, p, n int) int {
	for ; n > 0 && p > 0; n -= 8 {
		p--
		if p > 0 && b[p] == 0 && b[p-1] == 0xFF {
			p--
		}
	}
	return 8*p - n
}

func (s *pasadaJPEG) saltarUnidad(r *bitsJPEG, ant *[4]int32) bool {
	for i := range s.comp {
		c := &s.comp[i]
		for range c.h * c.v {
			if !r.saltarBloque(c.dc, c.ac, &ant[i]) {
				return false
			}
		}
	}
	return true
}

// saltarBloque es bloque sin guardar los coeficientes ni mirar si el primero se sale: a tientas aún no se sabe cuánto vale.
func (r *bitsJPEG) saltarBloque(dc *tablaDC, ac *tablaAC, ant *int32) bool {
	if r.n < 32 {
		r.rellenar()
	}
	var s, k int
	if e := dc.t[r.a>>(64-bitsTablaJPEG)]; e != 0 {
		s, k = int(e>>8), int(e&255)
	} else {
		v, n := dc.largo(r.a)
		if n == 0 {
			return false
		}
		s, k = int(v), n
	}
	if s > 16 {
		return false
	}
	a, n := r.a<<k, r.n-k
	if s > 0 {
		*ant += extender(a, s)
		a <<= s
		n -= s
	}
	for z := 1; z < 64; z++ {
		if n < 32 {
			r.a, r.n = a, n
			r.rellenar()
			a, n = r.a, r.n
		}
		e := ac.t[a>>(64-bitsTablaJPEG)]
		if e == 0 {
			v, k := ac.largo(a)
			if k == 0 {
				return false
			}
			e = entradaAC(v, k)
		}
		a <<= e & 63
		n -= int(e & 63)
		z += int(e >> 8 & 15)
		switch {
		case e&acValor != 0:
		case e&acBits != 0:
			a <<= e >> 16
			n -= int(e >> 16)
		case e&acFin != 0:
			r.a, r.n = a, n
			return e>>8&15 == 0
		}
		if z > 63 && e&(acValor|acBits) != 0 {
			return false
		}
	}
	r.a, r.n = a, n
	return true
}
