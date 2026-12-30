package pdf

import (
	"encoding/binary"
	"errors"
	"math"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Inflador Deflate propio, pensado para descomprimir flujos enormes en paralelo.
//
// El flujo comprimido se corta en trozos. En cada trozo (salvo el primero) se busca el comienzo de un
// bloque con códigos dinámicos, validándolo con su cabecera y descomprimiendo de prueba. Cada trozo se
// descomprime sin conocer los 32 KiB anteriores: las referencias a esa ventana desconocida se guardan como
// marcas (valores de 256 en adelante en una salida de uint16). Cuando se conoce el final del trozo
// anterior se sustituyen las marcas. Solo los últimos 32 KiB de cada trozo se resuelven en orden; el resto,
// en paralelo.

const ventana = 32768

var errDeflate = errors.New("deflate: datos no válidos")

// errMucho: un trozo da más de maxPorTrozo; hay que seguir en serie.
var errMucho = errors.New("deflate: demasiada salida para un trozo")

// lectorBits lee bits de menor a mayor peso, como pide Deflate.
type lectorBits struct {
	b    []byte
	pos  int    // siguiente byte por cargar
	buf  uint64 // bits pendientes
	nbit uint
}

func (l *lectorBits) ponerEn(bit int64) {
	l.pos = int(bit >> 3)
	l.buf = 0
	l.nbit = 0
	l.cargar()
	sobra := uint(bit & 7)
	l.buf >>= sobra
	l.nbit -= sobra
}

// bitActual: posición en bits del siguiente bit sin consumir.
func (l *lectorBits) bitActual() int64 { return int64(l.pos)*8 - int64(l.nbit) }

func (l *lectorBits) cargar() {
	if l.pos+8 <= len(l.b) {
		v := binary.LittleEndian.Uint64(l.b[l.pos:])
		l.buf |= v << l.nbit
		n := (63 - l.nbit) >> 3
		l.pos += int(n)
		l.nbit += n * 8
		return
	}
	for l.nbit <= 56 {
		if l.pos < len(l.b) {
			l.buf |= uint64(l.b[l.pos]) << l.nbit
		}
		l.pos++
		l.nbit += 8
	}
}

func (l *lectorBits) agotado() bool { return int64(l.pos)*8-int64(l.nbit) > int64(len(l.b))*8 }

func (l *lectorBits) bits(n uint) uint32 {
	if l.nbit < n {
		l.cargar()
	}
	v := uint32(l.buf & (1<<n - 1))
	l.buf >>= n
	l.nbit -= n
	return v
}

// ---------------------------------------------------------------- tablas de Huffman

const (
	bitsLit  = 11
	bitsDist = 9
)

// Entrada de tabla: símbolo<<8 | longitud. Si la longitud es 0, es un enlace a subtabla:
// (inicio<<8) | 0 y los bits extra en (símbolo & 0xF) — ver construir.
type tablaH struct {
	prim    []uint32
	sub     []uint32
	bitsP   uint
	maxLong uint
}

var errCodigo = errors.New("deflate: código de Huffman no válido")

// construir crea la tabla a partir de las longitudes. completo exige que el código no tenga huecos
// (salvo el caso de un único código).
//
// val, si no es nil, da el valor que guarda cada símbolo (ver valLit y valDist); si es nil, el símbolo.
func (t *tablaH) construir(long []uint8, bitsP uint, val []uint32) error {
	var cuenta [16]int
	maxL := uint(0)
	for _, l := range long {
		cuenta[l]++
		if uint(l) > maxL {
			maxL = uint(l)
		}
	}
	cuenta[0] = 0
	// Comprobar que no está sobresuscrito.
	izq := 1
	for l := 1; l <= 15; l++ {
		izq <<= 1
		izq -= cuenta[l]
		if izq < 0 {
			return errCodigo
		}
	}
	// Códigos canónicos.
	var codigo [16]uint32
	cc := uint32(0)
	for l := 1; l <= 15; l++ {
		cc = (cc + uint32(cuenta[l-1])) << 1
		codigo[l] = cc
	}
	t.bitsP = bitsP
	t.maxLong = maxL
	if cap(t.prim) < 1<<bitsP {
		t.prim = make([]uint32, 1<<bitsP)
	}
	t.prim = t.prim[:1<<bitsP]
	clear(t.prim)
	t.sub = t.sub[:0]
	if izq == 0 && maxL <= bitsP {
		t.llenar(long, &cuenta, maxL, val)
		return nil
	}
	// Primero los códigos cortos (directos en la tabla primaria).
	type largo struct {
		cod uint32
		l   uint
		sym int
	}
	var bufLargos [320]largo // en la pila: como mucho 288 + 32 símbolos
	largos := bufLargos[:0]
	for sym, l8 := range long {
		l := uint(l8)
		if l == 0 {
			continue
		}
		cod := codigo[l]
		codigo[l]++
		r := invertir(cod, l)
		v := uint32(sym)
		if val != nil {
			v = val[sym]
		}
		if l <= bitsP {
			e := v<<8 | uint32(l)
			for i := r; i < 1<<bitsP; i += 1 << l {
				t.prim[i] = e
			}
		} else {
			largos = append(largos, largo{r, l, int(v)})
		}
	}
	if len(largos) == 0 {
		return nil
	}
	// Subtablas indexadas por los bits que siguen a los bitsP primeros.
	extra := maxL - bitsP
	// Una subtabla por prefijo, en el orden en que aparecen los prefijos.
	var subDe [1 << bitsLit]int32
	var bufOrden [320]uint32
	orden := bufOrden[:0]
	for _, g := range largos {
		p := g.cod & (1<<bitsP - 1)
		if subDe[p] == 0 {
			orden = append(orden, p)
			subDe[p] = int32(len(orden))
		}
	}
	for _, p := range orden {
		ini := len(t.sub)
		for i := 0; i < 1<<extra; i++ {
			t.sub = append(t.sub, 0)
		}
		for _, g := range largos {
			if g.cod&(1<<bitsP-1) != p {
				continue
			}
			resto := g.cod >> bitsP
			lr := g.l - bitsP
			e := uint32(g.sym)<<8 | uint32(g.l)
			for i := resto; i < 1<<extra; i += 1 << lr {
				t.sub[ini+int(i)] = e
			}
		}
		// Enlace: longitud 0, símbolo = inicio de la subtabla (desplazado), bits extra en la parte baja.
		t.prim[p] = uint32(ini)<<12 | uint32(extra)<<8 | 0
	}
	return nil
}

// llenar es construir para un código sin huecos que cabe en la tabla primaria. Los códigos van del más corto al más largo:
// al pasar a uno más largo, lo que hay vale también para los índices con otro bit delante, y se copia de una vez.
func (t *tablaH) llenar(long []uint8, cuenta *[16]int, maxL uint, val []uint32) {
	var pos [17]int
	for l := 1; l <= 15; l++ {
		pos[l+1] = pos[l] + cuenta[l]
	}
	var orden [320]uint16
	for sym, l := range long {
		if l > 0 {
			orden[pos[l]] = uint16(sym)
			pos[l]++
		}
	}
	k, cod, hechos := 0, uint32(0), 1
	for l := uint(1); l <= maxL; l++ {
		copy(t.prim[hechos:2*hechos], t.prim[:hechos])
		hechos *= 2
		for range cuenta[l] {
			v := uint32(orden[k])
			if val != nil {
				v = val[v]
			}
			k++
			t.prim[cod] = v<<8 | uint32(l)
			// El siguiente, sumando uno por el bit alto (van del revés).
			if q := cod ^ uint32(hechos-1); q != 0 {
				b := uint32(1) << (bits.Len32(q) - 1)
				cod = cod&(b-1) | b
			}
		}
	}
	for ; hechos < len(t.prim); hechos *= 2 {
		copy(t.prim[hechos:], t.prim[:hechos])
	}
}

// Entradas de literales de la tabla primaria tras parear: el bit 31, cuántos literales da (1 o 2) en los bits 24-25, y
// los literales en los bits 8-15 y 16-23. La longitud (bits 0-7) es la de los dos códigos juntos.
const esLiteral = 1 << 31

// parear marca las entradas de literales de la tabla primaria y, donde caben los códigos de dos seguidos, pone los
// dos: en el texto (cifras de 3 o 4 bits) una consulta da casi siempre dos octetos.
func (t *tablaH) parear() {
	// De arriba abajo: la entrada del segundo código está siempre en un índice menor, aún sin tocar.
	for i := len(t.prim) - 1; i >= 0; i-- {
		e := t.prim[i]
		ln := e & 0xFF
		if ln == 0 || e>>8 >= 256 {
			continue
		}
		v := esLiteral | 1<<24 | e
		if e2 := t.prim[i>>ln]; e2&0xFF != 0 && e2>>8 < 256 && uint(ln+e2&0xFF) <= t.bitsP {
			v = esLiteral | 2<<24 | e2>>8<<16 | e&0xFF00 | (ln + e2&0xFF)
		}
		t.prim[i] = v
	}
}

func invertir(c uint32, l uint) uint32 { return bits.Reverse32(c) >> (32 - l) }

// Tabla de tramos: cada entrada da de una vez lo que haya en los próximos bitsTramo bits: hasta tres literales y, si
// cabe entera, la longitud de la copia que los sigue. En el texto de un plano lo que hay entre copia y copia son cero,
// una o dos cifras, casi al azar: con un salto por cada caso el procesador falla la predicción en casi todas.
//
// Bits 0-47: los literales, de 16 en 16. 48-51: cuántos bits ocupa todo. 52-53: cuántos literales. 54-62: la longitud
// (0: sin copia). 63: nada de esto vale (subtabla, fin de bloque, longitud que no cabe...).
const (
	bitsTramo  = 11
	tramoLento = 1 << 63
)

// sinCopia: la entrada de distancia de un tramo sin copia. No ocupa ningún bit (los bits 0-4 son 0), pero vale.
const sinCopia = 16<<12 | 0x80

// minTramos: con menos datos por leer que esto no se calcula la tabla, que cuesta como descomprimir unos 12 KB.
const minTramos = 6 << 10

// maxLentos: se deja la tabla cuando, tras estos primeros, hay más de un paso lento por cada tantos octetos leídos; y
// los bloquesDescanso siguientes, que suelen ser del mismo estilo, ni la calculan.
const (
	maxLentos       = 32
	bloquesDescanso = 64
)

// minCopias: con menos copias (ver inflador.copias) tampoco: en datos que casi no se repiten cada tramo daría un solo
// literal, y leyendo literales seguidos se va más deprisa.
const minCopias = 1 << 15 / 8

type tablaTramos [1 << bitsTramo]uint64

// construir la calcula a partir de la tabla primaria de literales, ya pareada.
func (r *tablaTramos) construir(prim *[1 << bitsLit]uint32) {
	for i := range r {
		e := prim[i&(1<<bitsLit-1)]
		ln := e & 0xFF
		switch {
		case int32(e) < 0:
			// Uno o dos literales y lo que diga la entrada de los bits que siguen (un índice menor, ya calculado), si
			// no usa bits que aquí no se ven.
			n := e >> 24 & 3
			v := uint64(e>>8&0xFF) | uint64(e>>16&0xFF)<<16 | uint64(ln)<<48 | uint64(n)<<52
			if i > 0 {
				s := r[i>>ln]
				if int64(s) >= 0 && uint32(s>>48&15)+ln <= bitsTramo && uint32(s>>52&3)+n <= 3 {
					v += s&(1<<48-1)<<(16*n) + s>>48<<48
				}
			}
			r[i] = v
		case ln != 0 && e>>8 >= 512:
			sym := e>>8 - 512
			x := sym & 15
			if ln+x > bitsTramo {
				r[i] = tramoLento
				continue
			}
			n := sym>>4 + uint32(i)>>ln&(1<<x-1)
			r[i] = uint64(ln+x)<<48 | uint64(n)<<54
		default:
			r[i] = tramoLento
		}
	}
}

// decodificar lee un símbolo.
func (l *lectorBits) simbolo(t *tablaH) (int, bool) {
	if l.nbit < 15 {
		l.cargar()
	}
	e := t.prim[l.buf&(1<<t.bitsP-1)]
	ln := e & 0xFF
	if ln == 0 {
		if e == 0 {
			return 0, false
		}
		extra := uint((e >> 8) & 0xF)
		ini := e >> 12
		idx := (l.buf >> t.bitsP) & (1<<extra - 1)
		e = t.sub[ini+uint32(idx)]
		ln = e & 0xFF
		if ln == 0 {
			return 0, false
		}
	}
	if uint(ln) > l.nbit {
		return 0, false
	}
	l.buf >>= ln
	l.nbit -= uint(ln)
	return int(e >> 8), true
}

// ---------------------------------------------------------------- bloques

// valLit y valDist: lo que guarda cada símbolo en las tablas de literales/longitudes y de distancias, para
// no buscar la base y los bits extra aparte. Literales: el byte; 256: fin de bloque; longitudes: 512 +
// base<<4 | bits extra; 286 y 287 (no válidos): 257. Distancias: base<<4 | bits extra (nunca 0); 30 y 31
// (no válidas): 0.
var valLit, valDist = func() (l [288]uint32, d [32]uint32) {
	for s := 0; s <= 256; s++ {
		l[s] = uint32(s)
	}
	for s := 257; s < 286; s++ {
		l[s] = 512 + uint32(baseLong[s-257])<<4 | uint32(extraLong[s-257])
	}
	l[286], l[287] = 257, 257
	for s := 0; s < 30; s++ {
		d[s] = baseDist[s]<<4 | uint32(extraDist[s])
	}
	return
}()

var (
	baseLong  = [29]uint16{3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258}
	extraLong = [29]uint8{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0}
	baseDist  = [30]uint32{1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577}
	extraDist = [30]uint8{0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13}
	ordenCL   = [19]uint8{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}
)

type inflador struct {
	l        lectorBits
	lit, dis tablaH
	cl       tablaH
	longs    [320]uint8
	fijas    bool
	copias   int // de cada 1<<15 símbolos, cuántos se espera que sean copias, por el largo de sus códigos
	descanso int // cuántos bloques más van sin tabla de tramos, porque en uno no servía
	tope     int // si no es 0: con más de esto en la salida se para, con errMucho, y se puede seguir (ver cuerpo)
	tramos   tablaTramos
}

// cabecera lee la cabecera de un bloque. Devuelve el tipo (0 almacenado, 1 fijo, 2 dinámico) y final.
func (f *inflador) cabecera() (tipo int, final bool, err error) {
	final = f.l.bits(1) == 1
	tipo = int(f.l.bits(2))
	switch tipo {
	case 1:
		if !f.fijas {
			var ls [288]uint8
			for i := range ls {
				switch {
				case i < 144:
					ls[i] = 8
				case i < 256:
					ls[i] = 9
				case i < 280:
					ls[i] = 7
				default:
					ls[i] = 8
				}
			}
			f.lit.construir(ls[:], bitsLit, valLit[:])
			f.lit.parear()
			f.copias = cuantasCopias(ls[:])
			var ds [30]uint8
			for i := range ds {
				ds[i] = 5
			}
			f.dis.construir(ds[:], bitsDist, valDist[:])
		}
		f.fijas = true
	case 2:
		f.fijas = false
		err = f.dinamica()
	case 3:
		err = errDeflate
	}
	return
}

func (f *inflador) dinamica() error {
	hlit := int(f.l.bits(5)) + 257
	hdist := int(f.l.bits(5)) + 1
	hclen := int(f.l.bits(4)) + 4
	if hlit > 286 || hdist > 30 {
		return errDeflate
	}
	var lcl [19]uint8
	for i := 0; i < hclen; i++ {
		lcl[ordenCL[i]] = uint8(f.l.bits(3))
	}
	if err := f.cl.construir(lcl[:], 7, nil); err != nil {
		return err
	}
	if !completo(lcl[:]) {
		return errDeflate
	}
	n := hlit + hdist
	ls := f.longs[:n]
	for i := 0; i < n; {
		s, ok := f.l.simbolo(&f.cl)
		if !ok {
			return errDeflate
		}
		switch {
		case s < 16:
			ls[i] = uint8(s)
			i++
		case s == 16:
			if i == 0 {
				return errDeflate
			}
			r := 3 + int(f.l.bits(2))
			if i+r > n {
				return errDeflate
			}
			for k := 0; k < r; k++ {
				ls[i+k] = ls[i-1]
			}
			i += r
		default:
			var r int
			if s == 17 {
				r = 3 + int(f.l.bits(3))
			} else {
				r = 11 + int(f.l.bits(7))
			}
			if i+r > n {
				return errDeflate
			}
			for k := 0; k < r; k++ {
				ls[i+k] = 0
			}
			i += r
		}
	}
	if ls[256] == 0 {
		return errDeflate
	}
	if !completo(ls[:hlit]) || !completoODist(ls[hlit:n]) {
		return errDeflate
	}
	if err := f.lit.construir(ls[:hlit], bitsLit, valLit[:hlit]); err != nil {
		return err
	}
	f.lit.parear()
	f.copias = cuantasCopias(ls[:hlit])
	if err := f.dis.construir(ls[hlit:], bitsDist, valDist[:len(ls)-hlit]); err != nil {
		return err
	}
	return nil
}

// cuantasCopias: ver inflador.copias. long son los largos de los códigos de literales y longitudes.
func cuantasCopias(long []uint8) int {
	n := 0
	for _, l := range long[257:] {
		if l > 0 {
			n += 1 << (15 - l)
		}
	}
	return n
}

// completo: el código de longitudes no tiene huecos (o tiene un solo símbolo).
func completo(long []uint8) bool {
	suma := 0
	n := 0
	for _, l := range long {
		if l > 0 {
			suma += 1 << (15 - l)
			n++
		}
	}
	return suma == 1<<15 || n == 1
}

// bloque descomprime el contenido de un bloque (ya leída la cabecera) añadiendo a out. inicio es la
// posición de out que corresponde al principio del trozo: las referencias anteriores son marcas.
func bloque[T uint16 | byte](f *inflador, tipo int, out []T, inicio int, sinVentana bool) ([]T, error) {
	l := &f.l
	if tipo == 0 {
		// Almacenado: alinear a byte.
		l.bits(l.nbit & 7)
		n := int(l.bits(16))
		nn := int(l.bits(16))
		if n != ^nn&0xFFFF {
			return out, errDeflate
		}
		for i := 0; i < n; i++ {
			out = append(out, T(l.bits(8)))
		}
		if l.agotado() {
			return out, errDeflate
		}
		return out, nil
	}
	return cuerpo(f, out, sinVentana)
}

// cuerpo lee los símbolos de un bloque comprimido, desde el principio o desde donde se paró con errMucho: un solo bloque de
// 1 MB puede dar 1 GB, y no se puede esperar a que acabe para ver que no cabe.
func cuerpo[T uint16 | byte](f *inflador, out []T, sinVentana bool) ([]T, error) {
	l := &f.l
	if f.descanso > 0 {
		f.descanso--
	} else if f.copias >= minCopias && len(l.b)-l.pos > minTramos {
		return porTramos(f, out, sinVentana)
	}
	return huffman(f, out, sinVentana)
}

// porTramos hace lo que huffman con la tabla de tramos. Va aparte: en la misma función, el compilador reparte peor los
// registros y pierden los dos bucles.
func porTramos[T uint16 | byte](f *inflador, out []T, sinVentana bool) ([]T, error) {
	l := &f.l
	lp := (*[1 << bitsLit]uint32)(f.lit.prim)
	dp := (*[1 << bitsDist]uint32)(f.dis.prim)
	f.tramos.construir(lp)
	b := l.b
	o := len(out)
	out = out[:cap(out)]
	lentos, ini := 0, l.pos
	for {
		if l.pos+16 <= len(b) {
			buf, nbit, pos := l.buf, l.nbit, l.pos
			// El camino corriente, tramo a tramo (ver tablaTramos) y con una sola recarga: de los 56 bits que deja, un
			// tramo usa 11 como mucho y una distancia con sus bits extra, 28. Con los 17 que quedan ya se busca el tramo
			// siguiente, sin esperar a la otra recarga. Lo que no encaje sale sin gastar nada, y lo hace la vuelta de abajo.
			buf |= binary.LittleEndian.Uint64(b[pos:]) << (nbit & 63)
			pos += int((63 - nbit) >> 3)
			nbit |= 56
			e := f.tramos[buf&(1<<bitsTramo-1)]
			base := unsafe.Pointer(unsafe.SliceData(out))
			for pos+8 <= len(b) && o+300 <= len(out) {
				buf |= binary.LittleEndian.Uint64(b[pos:]) << (nbit & 63)
				pos += int((63 - nbit) >> 3)
				nbit |= 56
				if int64(e) < 0 {
					break
				}
				le := uint(e >> 48 & 15)
				n := int(e >> 54)
				buf2 := buf >> le
				d := dp[buf2&(1<<bitsDist-1)]
				if n == 0 {
					d = sinCopia // sin salto: una copia de nada
				}
				ld := uint(d & 31)
				x := uint(d >> 8 & 15)
				ol := o + int(e>>52&3)
				desde := ol - int(d>>12) - int(buf2>>ld&(1<<x-1))
				if d&0xFF == 0 || desde < 0 || d < 16<<12 {
					break
				}
				buf = buf2 >> (ld + x)
				nbit -= le + ld + x
				// Siempre se escriben cuatro literales y dieciséis de la copia: lo que sobre se sobrescribe después.
				if unsafe.Sizeof(T(0)) == 2 {
					*(*uint64)(unsafe.Add(base, 2*o)) = e
					e = f.tramos[buf&(1<<bitsTramo-1)]
					a := *(*[4]uint64)(unsafe.Add(base, 2*desde))
					*(*[4]uint64)(unsafe.Add(base, 2*ol)) = a
					for k := 16; k < n; k += 16 {
						a := *(*[4]uint64)(unsafe.Add(base, 2*(desde+k)))
						*(*[4]uint64)(unsafe.Add(base, 2*(ol+k))) = a
					}
				} else {
					*(*uint32)(unsafe.Add(base, o)) = uint32(e)&0xFF | uint32(e>>8)&0xFF00 | uint32(e>>16)&0xFF0000
					e = f.tramos[buf&(1<<bitsTramo-1)]
					a := *(*[2]uint64)(unsafe.Add(base, desde))
					*(*[2]uint64)(unsafe.Add(base, ol)) = a
					for k := 16; k < n; k += 16 {
						a := *(*[2]uint64)(unsafe.Add(base, desde+k))
						*(*[2]uint64)(unsafe.Add(base, ol+k)) = a
					}
				}
				o = ol + n
			}
			l.buf, l.nbit, l.pos = buf, nbit, pos
		}
		if o+300 > len(out) {
			if f.tope > 0 && o > f.tope {
				return out[:o], errMucho
			}
			out = crecer(out[:o], 300)
			out = out[:cap(out)]
		}
		if o < ventana && !sinVentana {
			// Aún salen marcas, que siempre van por aquí: no dicen nada de lo que viene después.
			ini = l.pos
		} else if lentos++; lentos > maxLentos+(l.pos-ini)/maxLentos {
			// Casi nada encaja (una imagen que se repite a pocos octetos, por ejemplo): lo que queda, como siempre.
			f.descanso = bloquesDescanso
			return huffman(f, out[:o], sinVentana)
		}
		var fin bool
		var err error
		if o, fin, err = unSimbolo(f, out, o, sinVentana); fin || err != nil {
			return out[:o], err
		}
	}
}

// unSimbolo lee una entrada de literales, o una copia, o el fin del bloque: lo que a porTramos no le encaja, sin prisa.
// En out caben al menos 300 más desde o.
func unSimbolo[T uint16 | byte](f *inflador, out []T, o int, sinVentana bool) (int, bool, error) {
	l := &f.l
	l.cargar()
	e, ok := l.entrada(&f.lit)
	if !ok {
		return o, false, errDeflate
	}
	if int32(e) < 0 {
		out[o], out[o+1] = T(uint8(e>>8)), T(uint8(e>>16))
		return o + int(e>>24&3), false, l.falta()
	}
	s := int(e >> 8)
	switch {
	case s < 256:
		out[o] = T(s)
		return o + 1, false, l.falta()
	case s == 256:
		return o, true, l.falta()
	case s < 512:
		return o, false, errDeflate
	}
	s -= 512
	n := s>>4 + int(l.bits(uint(s&15)))
	l.cargar()
	e, ok = l.entrada(&f.dis)
	d := int(e >> 8)
	if !ok || d == 0 {
		return o, false, errDeflate
	}
	desde := o - d>>4 - int(l.bits(uint(d&15)))
	if desde < 0 && (sinVentana || desde < -ventana) {
		return o, false, errDeflate
	}
	for k := range n {
		if p := desde + k; p < 0 {
			out[o+k] = T(256 + ventana + p)
		} else {
			out[o+k] = out[p]
		}
	}
	return o + n, false, l.falta()
}

// falta da error si se han leído más bits de los que hay.
func (l *lectorBits) falta() error {
	if l.agotado() {
		return errDeflate
	}
	return nil
}

// entrada consume el código que sigue (con los bits ya cargados) y da su entrada de la tabla, primaria o de subtabla.
func (l *lectorBits) entrada(t *tablaH) (uint32, bool) {
	e := t.prim[l.buf&(1<<t.bitsP-1)]
	if e&0xFF == 0 {
		if e == 0 {
			return 0, false
		}
		i := int(e>>12) + int(l.buf>>t.bitsP&(1<<(e>>8&15)-1))
		if i >= len(t.sub) || t.sub[i]&0xFF == 0 {
			return 0, false
		}
		e = t.sub[i]
	}
	l.buf >>= e & 0xFF
	l.nbit -= uint(e & 0xFF)
	return e, true
}

// huffman descomprime un bloque con códigos de Huffman. Todo el estado del lector va en variables locales
// y las tablas primarias como arrays de tamaño fijo, para que no haya comprobaciones de límites.
func huffman[T uint16 | byte](f *inflador, out []T, sinVentana bool) ([]T, error) {
	l := &f.l
	lp := (*[1 << bitsLit]uint32)(f.lit.prim)
	dp := (*[1 << bitsDist]uint32)(f.dis.prim)
	ls, dsub := f.lit.sub, f.dis.sub
	b := l.b
	buf, nbit, pos := l.buf, l.nbit, l.pos
	o := len(out)
	out = out[:cap(out)]
	guardar := func() {
		l.buf, l.nbit, l.pos = buf, nbit, pos
	}
	cargar := func() {
		if pos+8 <= len(b) {
			buf |= binary.LittleEndian.Uint64(b[pos:]) << nbit
			pos += int((63 - nbit) >> 3)
			nbit |= 56
			return
		}
		l.buf, l.nbit, l.pos = buf, nbit, pos
		l.cargar()
		buf, nbit, pos = l.buf, l.nbit, l.pos
	}
	for {
		if o+300 > len(out) {
			if f.tope > 0 && o > f.tope {
				guardar()
				return out[:o], errMucho
			}
			out = crecer(out[:o], 300)
			out = out[:cap(out)]
		}
		// Recarga sin mirar cuántos bits quedan (la fórmula vale para cualquier nbit < 64): después hay al
		// menos 56, bastantes para un símbolo de longitud y uno de distancia con sus bits extra (48).
		//
		// La entrada primaria se busca antes de recargar, con los bits que ya había (cada vuelta deja al
		// menos bitsLit, ver abajo): así la búsqueda no espera a la lectura de la entrada, que va en paralelo.
		var e uint32
		if pos+8 <= len(b) && nbit >= bitsLit {
			e = lp[buf&(1<<bitsLit-1)]
			buf |= binary.LittleEndian.Uint64(b[pos:]) << nbit
			pos += int((63 - nbit) >> 3)
			nbit |= 56
		} else {
			if pos+8 <= len(b) {
				buf |= binary.LittleEndian.Uint64(b[pos:]) << nbit
				pos += int((63 - nbit) >> 3)
				nbit |= 56
			} else if nbit < 48 {
				cargar()
				if pos > len(b)+16 {
					// Datos agotados sin fin de bloque (flujo truncado): no seguir leyendo ceros.
					guardar()
					return out[:o], errDeflate
				}
			}
			e = lp[buf&(1<<bitsLit-1)]
		}
		// Hasta tres entradas de literales sin recargar (dos dejan 24 bits o más, bastantes para un símbolo de longitud
		// con sus bits extra). Se escriben siempre dos octetos y se avanza lo que diga la entrada.
		if int32(e) < 0 {
			out[o], out[o+1] = T(uint8(e>>8)), T(uint8(e>>16))
			o += int(e >> 24 & 3)
			buf >>= e & 0xFF
			nbit -= uint(e & 0xFF)
			e = lp[buf&(1<<bitsLit-1)]
			if int32(e) < 0 {
				out[o], out[o+1] = T(uint8(e>>8)), T(uint8(e>>16))
				o += int(e >> 24 & 3)
				buf >>= e & 0xFF
				nbit -= uint(e & 0xFF)
				e = lp[buf&(1<<bitsLit-1)]
				if int32(e) < 0 {
					out[o], out[o+1] = T(uint8(e>>8)), T(uint8(e>>16))
					o += int(e >> 24 & 3)
					buf >>= e & 0xFF
					nbit -= uint(e & 0xFF)
					continue
				}
			}
		}
		ln := e & 0xFF
		if ln == 0 {
			if e == 0 {
				guardar()
				return out[:o], errDeflate
			}
			extra := uint((e >> 8) & 0xF)
			idx := int(e>>12) + int((buf>>bitsLit)&(1<<extra-1))
			if idx >= len(ls) {
				guardar()
				return out[:o], errDeflate
			}
			e = ls[idx]
			ln = e & 0xFF
			if ln == 0 {
				guardar()
				return out[:o], errDeflate
			}
		}
		buf >>= ln
		nbit -= uint(ln)
		sym := int(e >> 8)
		if sym < 256 {
			out[o] = T(sym)
			o++
			continue
		}
		if sym == 256 {
			guardar()
			if l.agotado() {
				return out[:o], errDeflate
			}
			return out[:o], nil
		}
		if sym < 512 {
			guardar()
			return out[:o], errDeflate
		}
		sym -= 512
		// Sin salto aunque no haya bits extra (máscara 0, desplazamiento 0).
		x := uint(sym & 15)
		n := sym>>4 + int(buf&(1<<x-1))
		buf >>= x
		nbit -= x
		// Distancia y sus bits extra: como mucho 28; recargar si no quedarían bitsLit para la vuelta siguiente.
		if nbit < 28+bitsLit {
			cargar()
		}
		e = dp[buf&(1<<bitsDist-1)]
		ln = e & 0xFF
		if ln == 0 {
			if e == 0 {
				guardar()
				return out[:o], errDeflate
			}
			extra := uint((e >> 8) & 0xF)
			idx := int(e>>12) + int((buf>>bitsDist)&(1<<extra-1))
			if idx >= len(dsub) {
				guardar()
				return out[:o], errDeflate
			}
			e = dsub[idx]
			ln = e & 0xFF
			if ln == 0 {
				guardar()
				return out[:o], errDeflate
			}
		}
		buf >>= ln
		nbit -= uint(ln)
		ds := int(e >> 8)
		if ds == 0 {
			guardar()
			return out[:o], errDeflate
		}
		x = uint(ds & 15)
		if nbit < x {
			cargar()
		}
		dist := ds>>4 + int(buf&(1<<x-1))
		buf >>= x
		nbit -= x
		desde := o - dist
		if desde >= 0 && unsafe.Sizeof(out[0]) == 1 && (dist >= 8 || dist == 1) {
			// Bytes: copia de 8 en 8. Puede escribir hasta 7 bytes de más tras o+n, que caben en el margen
			// de 300 y se sobrescriben después.
			base := unsafe.Pointer(unsafe.SliceData(out))
			if dist == 1 {
				v := uint64(out[desde]) * 0x0101010101010101
				for k := 0; k < n; k += 8 {
					*(*uint64)(unsafe.Add(base, o+k)) = v
				}
			} else if dist >= 16 {
				// De 16 en 16; la primera vuelta sin preguntar (las coincidencias suelen ser cortas).
				a := *(*[2]uint64)(unsafe.Add(base, desde))
				*(*[2]uint64)(unsafe.Add(base, o)) = a
				for k := 16; k < n; k += 16 {
					a := *(*[2]uint64)(unsafe.Add(base, desde+k))
					*(*[2]uint64)(unsafe.Add(base, o+k)) = a
				}
			} else {
				for k := 0; k < n; k += 8 {
					*(*uint64)(unsafe.Add(base, o+k)) = *(*uint64)(unsafe.Add(base, desde+k))
				}
			}
			o += n
			continue
		}
		if desde >= 0 && unsafe.Sizeof(out[0]) == 2 && (dist >= 4 || dist == 1) {
			// Con marcas (uint16): igual, de 4 en 4 elementos.
			base := unsafe.Pointer(unsafe.SliceData(out))
			if dist == 1 {
				v := uint64(out[desde]) * 0x0001000100010001
				for k := 0; k < n; k += 4 {
					*(*uint64)(unsafe.Add(base, 2*(o+k))) = v
				}
			} else if dist >= 16 {
				// Las primeras 16 sin preguntar: casi ninguna coincidencia es más larga.
				a := *(*[4]uint64)(unsafe.Add(base, 2*desde))
				*(*[4]uint64)(unsafe.Add(base, 2*o)) = a
				for k := 16; k < n; k += 16 {
					a := *(*[4]uint64)(unsafe.Add(base, 2*(desde+k)))
					*(*[4]uint64)(unsafe.Add(base, 2*(o+k))) = a
				}
			} else if dist >= 8 {
				a := *(*[2]uint64)(unsafe.Add(base, 2*desde))
				*(*[2]uint64)(unsafe.Add(base, 2*o)) = a
				for k := 8; k < n; k += 8 {
					a := *(*[2]uint64)(unsafe.Add(base, 2*(desde+k)))
					*(*[2]uint64)(unsafe.Add(base, 2*(o+k))) = a
				}
			} else {
				for k := 0; k < n; k += 4 {
					*(*uint64)(unsafe.Add(base, 2*(o+k))) = *(*uint64)(unsafe.Add(base, 2*(desde+k)))
				}
			}
			o += n
			continue
		}
		if desde >= 0 {
			if dist >= n {
				if n <= 16 {
					src := out[desde : desde+n : desde+n]
					dst := out[o : o+n : o+n]
					for k := range src {
						dst[k] = src[k]
					}
				} else {
					copy(out[o:o+n], out[desde:desde+n])
				}
			} else {
				for k := 0; k < n; k++ {
					out[o+k] = out[desde+k]
				}
			}
			o += n
			continue
		}
		if sinVentana || desde < -ventana {
			guardar()
			return out[:o], errDeflate
		}
		for k := 0; k < n; k++ {
			p := desde + k
			if p < 0 {
				out[o+k] = T(256 + ventana + p)
			} else {
				out[o+k] = out[p]
			}
		}
		o += n
	}
}

func crecer[T uint16 | byte](out []T, n int) []T {
	if len(out)+n <= cap(out) {
		return out[:len(out)+n]
	}
	nuevo := make([]T, len(out)+n, 2*cap(out)+n+1024)
	copy(nuevo, out)
	return nuevo
}

// ---------------------------------------------------------------- búsqueda de bloques

// krafts: para cuatro longitudes seguidas de 3 bits, la suma de 2^(7-longitud) de las que no son cero y, desde el bit
// 10, cuántas son.
var krafts = func() (t [1 << 12]uint16) {
	for i := range t {
		for v := i; v > 0; v >>= 3 {
			if v&7 != 0 {
				t[i] += 128>>(v&7) + 1<<10
			}
		}
	}
	return t
}()

// bits64 da los 64 bits que empiezan en bit (ceros, después del final).
func bits64(datos []byte, bit int64) uint64 {
	p := int(bit >> 3)
	if p+9 <= len(datos) {
		return binary.LittleEndian.Uint64(datos[p:])>>(bit&7) | uint64(datos[p+8])<<(63-bit&7)<<1
	}
	var b [9]byte
	if p < len(datos) {
		copy(b[:], datos[p:])
	}
	return bits64(b[:], bit&7)
}

// siguienteDinamico da el primer bit desde uno dado, y antes de hasta, donde puede empezar un bloque dinámico que no es
// el último: su tipo, el número de códigos de cada clase y las longitudes del código de longitudes son válidos (dinamica
// rechazaría los que se salta). Si no hay, hasta o más.
func siguienteDinamico(datos []byte, bit, hasta int64) int64 {
	for ; bit < hasta; bit += 48 {
		w := bits64(datos, bit)
		// Un bit por cada una de las 48 posiciones: BFINAL 0 y BTYPE 2 (0, 0, 1), y ni HLIT ni HDIST de 30 o 31.
		m := ^w & ^(w >> 1) & (w >> 2) & (1<<48 - 1)
		alto := w & (w >> 1)
		alto &= alto >> 2 // cuatro unos seguidos
		m &^= alto>>4 | alto>>9
		for ; m != 0; m &= m - 1 {
			b := bit + int64(bits.TrailingZeros64(m))
			if b >= hasta {
				return hasta
			}
			v := bits64(datos, b+13)
			n := 3 * (uint(v&15) + 4)
			v = v >> 4 & (1<<n - 1)
			k := krafts[v&0xFFF] + krafts[v>>12&0xFFF] + krafts[v>>24&0xFFF] + krafts[v>>36&0xFFF] + krafts[v>>48&0xFFF]
			if k&1023 == 128 || k>>10 == 1 {
				return b
			}
		}
	}
	return hasta
}

// buscarBloque busca, desde el bit desde y antes del bit hasta, el comienzo de un bloque dinámico que
// se pueda descomprimir entero (con ventana desconocida). Devuelve -1 si no hay.
func buscarBloque(datos []byte, desde, hasta int64) int64 {
	e := poolInf.Get().(*estadoInf)
	defer func() { e.f.l.b = nil; poolInf.Put(e) }()
	f := &e.f
	f.l = lectorBits{b: datos}
	f.fijas = false
	prueba := e.prueba[:0]
	defer func() { e.prueba = prueba }()
	for bit := desde - 1; ; {
		if bit = siguienteDinamico(datos, bit+1, hasta); bit >= hasta {
			break
		}
		f.l.ponerEn(bit)
		tipo, final, err := f.cabecera()
		if err != nil || tipo != 2 || final {
			continue
		}
		prueba = prueba[:0]
		f.tope = maxPrueba
		prueba, err = bloque(f, 2, prueba, 0, false)
		if err == errMucho {
			return bit // si no fuera un bloque, habría fallado mucho antes
		}
		if err != nil || len(prueba) < 1024 {
			continue
		}
		// Segundo bloque: tiene que tener una cabecera válida también.
		tipo2, _, err := f.cabecera()
		if err != nil {
			continue
		}
		if tipo2 != 0 {
			if prueba, err = bloque(f, tipo2, prueba, 0, false); err != nil && err != errMucho {
				continue
			}
		}
		return bit
	}
	return -1
}

// ---------------------------------------------------------------- en paralelo

// estadoInf: un inflador (con sus tablas) y un búfer de prueba, reutilizados entre trozos: sin esto cada
// trozo de un flujo de gigas reserva memoria nueva, y en macOS cada página nueva del montón cuesta una
// llamada a madvise además del fallo de página.
type estadoInf struct {
	f      inflador
	prueba []uint16
	fin    []byte // ver FinFlate
}

var poolInf = sync.Pool{New: func() any { return new(estadoInf) }}

// poolTmp: búferes de bytes para resolver las marcas (pasoResolver bytes).
var poolTmp = sync.Pool{New: func() any { b := make([]byte, pasoResolver); return &b }}

const pasoResolver = 1 << 20

type trozoInf struct {
	ini, fin int64    // bits: [ini, fin) — fin es el inicio del trozo siguiente
	out      []uint16 // salida con marcas
	off      int64    // posición en la salida total
	err      error
	ultimo   bool
}

// InflarParalelo descomprime un flujo zlib (o deflate crudo) grande en paralelo. consumir recibe trozos
// consecutivos de la salida con su posición; se llama desde varias goroutines a la vez y en cualquier
// orden. Devuelve el tamaño total.
func InflarParalelo(datos []byte, consumir func(off int64, b []byte)) (int64, error) {
	return inflarParalelo(datos, nil, consumir, nil)
}

// inflarParalelo: como InflarParalelo; si destino no es nil y devuelve n bytes para la posición off, las
// marcas se resuelven directamente ahí (y consumir recibe ese mismo trozo), sin pasar por un búfer. avance (si no
// es nil) recibe, según se sabe, cuántos bytes de datos han dado cuántos de salida.
func inflarParalelo(datos []byte, destino func(off int64, n int) []byte, consumir func(off int64, b []byte), avance func(leido, salido int64)) (int64, error) {
	return repartoInflar{trozo: int64(tamTrozoInflar), tope: maxPorTrozo, escalones: true}.inflar(datos, destino, consumir, avance)
}

// repartoInflar: cómo se reparte un flujo.
type repartoInflar struct {
	trozo     int64 // octetos comprimidos por trozo
	tope      int   // octetos que puede dar uno
	escalones bool  // los primeros, más pequeños; y si alguno se pasa de tope, se sigue en serie
}

func (rp repartoInflar) inflar(datos []byte, destino func(off int64, n int) []byte, consumir func(off int64, b []byte), avance func(leido, salido int64)) (int64, error) {
	ini := int64(0)
	if len(datos) >= 2 && (uint16(datos[0])<<8|uint16(datos[1]))%31 == 0 && datos[0]&0x0F == 8 {
		ini = 16
	}
	nw := runtime.NumCPU()
	tamTrozo := rp.trozo
	n := int((int64(len(datos)) + tamTrozo - 1) / tamTrozo)
	if n < 2 || nw < 2 {
		return inflarSecuencial(datos, ini, consumir)
	}
	// Si los datos vienen de un fichero proyectado en memoria que no está en la caché, que el sistema
	// empiece ya a leerlo entero (en vez de una página cada vez, cuando cada hilo llega a ella).
	// (En otro hilo: madvise tarda milisegundos y aquí no hace falta esperarlo.)
	go precargar(datos)
	// 1. Buscar comienzos de bloque en paralelo, desde cada corte hasta el siguiente. Los primeros trozos
	// son más pequeños (1/16, 1/16, 1/8, 1/4, 1/2 del normal): la salida solo se entrega cuando un trozo
	// está entero, y quien la lee (el contenido de una página que se dibuja según llega) espera al primero.
	cortes := []int64{0}
	for _, c := range []int64{tamTrozo / 16, tamTrozo / 8, tamTrozo / 4, tamTrozo / 2} {
		if rp.escalones && c > 0 && c < int64(len(datos)) {
			cortes = append(cortes, c)
		}
	}
	for c := tamTrozo; c < int64(len(datos)); c += tamTrozo {
		cortes = append(cortes, c)
	}
	n = len(cortes)
	// La búsqueda va por delante de la descompresión: el trozo i empieza en cuanto se conoce su final (el
	// comienzo encontrado tras el corte i+1), sin esperar a las demás búsquedas.
	inicios := make([]int64, n)
	buscado := make([]chan struct{}, n)
	for i := range buscado {
		buscado[i] = make(chan struct{})
	}
	close(buscado[0])
	sem := make(chan struct{}, nw)
	var abortado atomic.Bool
	// Al volver nadie sigue leyendo datos, aunque se acabe antes de tiempo (quien llama puede liberarlos).
	defer func() {
		abortado.Store(true)
		for _, b := range buscado {
			<-b
		}
	}()
	go func() {
		for i := 1; i < n; i++ {
			sem <- struct{}{}
			go func(i int) {
				defer close(buscado[i])
				defer func() { <-sem }()
				if abortado.Load() {
					inicios[i] = -1
					return
				}
				a := cortes[i] * 8
				fin := int64(len(datos))
				if i+1 < n {
					fin = cortes[i+1]
				}
				b := min(fin*8, int64(len(datos))*8-64)
				inicios[i] = buscarBloque(datos, a, b)
			}(i)
		}
	}()
	inicios[0] = ini
	// Cadena sin barreras: un lanzador descomprime los trozos (con marcas) en paralelo, como mucho K a la
	// vez; el encadenador recorre los trozos en orden y calcula la ventana de cada uno a partir de la del
	// anterior (solo hace falta resolver la cola); luego otra goroutine resuelve las marcas y entrega.
	type tarea struct {
		ini, fin int64
		primero  bool
		o        *salidaTrozo
		final    bool
		err      error
		hecho    chan struct{}
		previa   [ventana]byte
		off      int64
	}
	// Uno por núcleo: más trozos en vuelo solo añaden memoria nueva (búferes de decenas de MB que el sistema
	// tiene que preparar) sin descomprimir antes.
	K := nw
	// Con muchos por delante, cada hilo lleva dos a la vez (ver descomprimirDos), menos los primeros, que se esperan.
	dePar := n
	if hayDosTramos && n >= 3*nw {
		dePar = min(nw, n/4)
		K = 2 * nw
	}
	libres := make(chan *salidaTrozo, K)
	for k := 0; k < K; k++ {
		libres <- &salidaTrozo{}
	}
	orden := make(chan *tarea, K)
	go func() {
		defer close(orden)
		// Desde cur hasta el siguiente comienzo encontrado (los cortes sin ninguno se saltan).
		cur, j := inicios[0], 1
		siguiente := func(primero bool) *tarea {
			fin := int64(-1)
			for ; j < n; j++ {
				<-buscado[j]
				if inicios[j] >= 0 {
					fin = inicios[j]
					j++
					break
				}
			}
			o := <-libres
			if abortado.Load() {
				libres <- o
				return nil
			}
			ta := &tarea{ini: cur, fin: fin, primero: primero, o: o, hecho: make(chan struct{})}
			cur = fin
			return ta
		}
		for primero := true; ; primero = false {
			ta := siguiente(primero)
			if ta == nil {
				return
			}
			if j <= dePar || ta.fin < 0 {
				go func() {
					ta.final, ta.err = descomprimirTrozo(datos, ta.ini, ta.fin, ta.primero, ta.o, rp.tope)
					close(ta.hecho)
				}()
				orden <- ta
				if ta.fin < 0 {
					return
				}
				continue
			}
			tb := siguiente(false)
			if tb == nil {
				ta.err = errDeflate // ya no hace falta
				close(ta.hecho)
				orden <- ta
				return
			}
			go func() {
				par := [2]*tarea{ta, tb}
				descomprimirDos(datos, [2]int64{ta.ini, tb.ini}, [2]int64{ta.fin, tb.fin}, [2]*salidaTrozo{ta.o, tb.o}, rp.tope,
					func(k int, final bool, err error) {
						par[k].final, par[k].err = final, err
						close(par[k].hecho)
					})
			}()
			orden <- ta
			orden <- tb
			if tb.fin < 0 {
				return
			}
		}
	}()
	var vent [ventana]byte
	var tmpCola []byte
	off := int64(0)
	var errFinal error
	var wgR sync.WaitGroup
	terminado := false
	enSerie := int64(-1) // desde qué bit seguir en serie, si algún trozo da demasiado
	for ta := range orden {
		<-ta.hecho
		if errFinal != nil || terminado {
			libres <- ta.o
			continue
		}
		if ta.err == errMucho {
			enSerie = ta.ini
			terminado = true
			abortado.Store(true)
			libres <- ta.o
			continue
		}
		if ta.err != nil {
			errFinal = ta.err
			abortado.Store(true)
			libres <- ta.o
			continue
		}
		ta.previa = vent
		ta.off = off
		off += int64(ta.o.largo())
		if avance != nil {
			leido := int64(len(datos))
			if ta.fin >= 0 && !ta.final {
				leido = ta.fin / 8
			}
			avance(leido, off)
		}
		cola := ta.o.post[ta.o.salto:]
		// Nueva ventana: los últimos 32 KiB de (ventana anterior, pre resuelto, cola).
		var nv [ventana]byte
		pos := ventana
		m := min(pos, len(cola))
		copy(nv[pos-m:pos], cola[len(cola)-m:])
		pos -= m
		if pos > 0 && len(ta.o.pre) > 0 {
			m = min(pos, len(ta.o.pre))
			tmpCola = append(tmpCola[:0], make([]byte, m)...)
			resolver(ta.o.pre[len(ta.o.pre)-m:], tmpCola, &vent)
			copy(nv[pos-m:pos], tmpCola)
			pos -= m
		}
		if pos > 0 {
			copy(nv[:pos], vent[ventana-pos:])
		}
		vent = nv
		if ta.final {
			terminado = true
			abortado.Store(true)
		}
		wgR.Add(1)
		go func(ta *tarea) {
			defer wgR.Done()
			const paso = pasoResolver
			pt := poolTmp.Get().(*[]byte)
			defer poolTmp.Put(pt)
			tmp := *pt
			tab := poolTab.Get().(*tablaResolver)
			defer poolTab.Put(tab)
			tab.preparar(&ta.previa)
			for p := 0; p < len(ta.o.pre); p += paso {
				q := min(p+paso, len(ta.o.pre))
				dst := tmp[:q-p]
				if destino != nil {
					if d := destino(ta.off+int64(p), q-p); d != nil {
						dst = d
					}
				}
				tab.resolver(ta.o.pre[p:q], dst)
				consumir(ta.off+int64(p), dst)
			}
			cola := ta.o.post[ta.o.salto:]
			o := ta.off + int64(len(ta.o.pre))
			for p := 0; p < len(cola); p += paso {
				consumir(o+int64(p), cola[p:min(p+paso, len(cola))])
			}
			libres <- ta.o
		}(ta)
	}
	wgR.Wait()
	if errFinal != nil {
		return off, errFinal
	}
	if enSerie >= 0 {
		if !rp.escalones {
			return off, errMucho // quien llama lo hará de otra manera
		}
		return inflarSecuencialDesde(datos, enSerie, vent[ventana-min(off, ventana):], off, consumir)
	}
	return off, nil
}

func resolver(in []uint16, out []byte, vent *[ventana]byte) {
	var t tablaResolver
	t.preparar(vent)
	t.resolver(in, out)
}

// tablaResolver: valor de cada símbolo con marcas (0-255 el byte, 256+ la ventana), para resolver sin
// saltos: en datos con muchas marcas mezcladas con literales, la bifurcación se predice mal. Tiene 2^16
// entradas para indexar con el uint16 sin comprobar límites (solo se tocan las 256 + 32 Ki primeras).
type tablaResolver [1 << 16]byte

var poolTab = sync.Pool{New: func() any { return new(tablaResolver) }}

func (t *tablaResolver) preparar(vent *[ventana]byte) {
	for i := 0; i < 256; i++ {
		t[i] = byte(i)
	}
	copy(t[256:], vent[:])
}

func (t *tablaResolver) resolver(in []uint16, out []byte) {
	out = out[:len(in)]
	// De 8 en 8, con una sola escritura (casi el doble de rápido que byte a byte).
	for len(in) >= 8 && len(out) >= 8 {
		v := (*[8]uint16)(in)
		a := uint64(t[v[0]]) | uint64(t[v[1]])<<8 | uint64(t[v[2]])<<16 | uint64(t[v[3]])<<24
		b := uint64(t[v[4]])<<32 | uint64(t[v[5]])<<40 | uint64(t[v[6]])<<48 | uint64(t[v[7]])<<56
		binary.LittleEndian.PutUint64(out, a|b)
		in, out = in[8:], out[8:]
	}
	for i, v := range in {
		out[i] = t[v]
	}
}

// salidaTrozo: la salida de un trozo es pre (con marcas) seguida de post[salto:] (bytes ya resueltos).
type salidaTrozo struct {
	pre   []uint16
	post  []byte
	salto int
}

func (o *salidaTrozo) largo() int { return len(o.pre) + len(o.post) - o.salto }

// descomprimirTrozo descomprime bloques desde el bit ini hasta llegar exactamente al bit fin (o al
// bloque final si fin < 0). En cuanto los últimos 32 KiB no tienen marcas, sigue en bytes. Si da más de tope, errMucho.
func descomprimirTrozo(datos []byte, ini, fin int64, primero bool, o *salidaTrozo, tope int) (bool, error) {
	e := poolInf.Get().(*estadoInf)
	defer func() { e.f.l.b = nil; poolInf.Put(e) }()
	e.f.empezar(datos, ini)
	o.reservar(datos, ini, fin, primero)
	return e.f.trozo(o, fin, primero, tope)
}

func (f *inflador) empezar(datos []byte, ini int64) {
	f.l = lectorBits{b: datos}
	f.fijas, f.tope = false, 0
	f.l.ponerEn(ini)
}

func (o *salidaTrozo) reservar(datos []byte, ini, fin int64, primero bool) {
	// Reserva de una vez para la salida, contando con mucha compresión (los contenidos de página pasan de
	// 5:1): crecer copia lo hecho, y la memoria reservada que no se llega a tocar no cuesta nada. El último
	// trozo (fin < 0) llega hasta el final de los datos.
	hasta := fin
	if hasta < ini {
		hasta = int64(len(datos)) * 8
	}
	n := int((hasta-ini)/8) * 8
	// Lo mismo para todos los trozos de largo parecido: o se recicla, y si cada uno que es algo más largo que los de antes
	// pidiera otra, casi todos estrenarían memoria.
	if m := reservaTrozo(tamTrozoInflar); n > m/4 {
		n = max(n, m)
	}
	if !primero && cap(o.pre) < n {
		o.pre = make([]uint16, 0, n)
	}
	if primero && cap(o.post) < n && fin >= 0 {
		o.post = make([]byte, 0, n)
	}
	o.pre = o.pre[:0]
	o.post = o.post[:0]
	o.salto = 0
}

// aBytes: si los últimos 32 KiB de pre no tienen marcas, los pasa a post, donde hay que seguir.
func (o *salidaTrozo) aBytes() bool {
	if len(o.pre) < ventana || !sinMarcas(o.pre[len(o.pre)-ventana:]) {
		return false
	}
	for _, v := range o.pre[len(o.pre)-ventana:] {
		o.post = append(o.post, byte(v))
	}
	o.salto = ventana
	return true
}

// trozo sigue en o desde el comienzo de un bloque, con marcas o (enBytes) sin ellas.
func (f *inflador) trozo(o *salidaTrozo, fin int64, enBytes bool, tope int) (bool, error) {
	f.tope = tope
	for {
		if fin >= 0 {
			p := f.l.bitActual()
			if p == fin {
				return false, nil
			}
			if p > fin {
				return false, errors.New("deflate: el trozo no acaba donde empieza el siguiente")
			}
		}
		tipo, final, err := f.cabecera()
		if err != nil {
			return false, err
		}
		if enBytes {
			o.post, err = bloque(f, tipo, o.post, 0, true)
		} else {
			o.pre, err = bloque(f, tipo, o.pre, 0, false)
			if err == nil {
				enBytes = o.aBytes()
			}
		}
		if err != nil {
			return false, err
		}
		if final {
			if fin >= 0 {
				return true, errors.New("deflate: bloque final antes de tiempo")
			}
			return true, nil
		}
		if len(o.pre)+len(o.post) > tope {
			return false, errMucho
		}
	}
}

// maxPorTrozo: lo que puede dar un trozo. Unos pocos MB comprimidos pueden ser varios GB, y entre todos los trozos en vuelo
// tendrían en memoria la salida entera, dos veces. Lo que se comprime tanto son copias largas, que en serie van igual de
// deprisa.
const maxPorTrozo = 24 << 20

// maxPrueba: lo que se lee de un bloque, como mucho, para saber si lo es.
const maxPrueba = 4 << 20

// reservaTrozo: la salida que se reserva para un trozo de tam bytes, con sitio para los que acaban en un bloque tardío y
// los que se comprimen algo más de lo normal.
func reservaTrozo(tam int) int { return 12 * tam }

func sinMarcas(v []uint16) bool {
	for _, x := range v {
		if x >= 256 {
			return false
		}
	}
	return true
}

// inflarSecuencial: lo mismo en un solo hilo (flujos pequeños). Entrega la salida según sale, y solo guarda la
// ventana: unos pocos MB comprimidos pueden dar varios GB.
func inflarSecuencial(datos []byte, ini int64, consumir func(off int64, b []byte)) (int64, error) {
	return inflarSecuencialDesde(datos, ini, nil, 0, consumir)
}

// inflarSecuencialDesde sigue a partir del byte off de la salida, con los últimos que se han dado ya en antes.
func inflarSecuencialDesde(datos []byte, ini int64, antes []byte, off int64, consumir func(off int64, b []byte)) (int64, error) {
	e := poolInf.Get().(*estadoInf)
	defer func() { e.f.l.b = nil; poolInf.Put(e) }()
	f := &e.f
	const entrega = 4 << 20
	f.empezar(datos, ini)
	f.tope = entrega
	out := make([]byte, 0, min(4*len(datos), 2*entrega)+ventana)
	out = append(out, antes...)
	off -= int64(len(antes))
	dado := len(antes)            // out[0] es el byte off; out[:dado] ya está entregado
	ultimo, medio := false, false // el bloque que se lee es el último; se ha parado a medias
	for {
		var err error
		if medio {
			out, err = cuerpo(f, out, true)
		} else {
			var tipo int
			if tipo, ultimo, err = f.cabecera(); err != nil {
				return 0, err
			}
			out, err = bloque(f, tipo, out, 0, true)
		}
		if medio = err == errMucho; err != nil && !medio {
			return 0, err
		}
		final := ultimo && !medio
		if final || len(out) >= entrega {
			consumir(off+int64(dado), out[dado:])
			if final {
				return off + int64(len(out)), nil
			}
			n := len(out) - ventana
			copy(out, out[n:])
			off += int64(n)
			out, dado = out[:ventana], ventana
		}
	}
}

// sobrante guarda lo que un flujo descomprimido se pasa del búfer previsto. Con más de maxSobrante solo se cuenta: se
// descomprime otra vez cuando ya se sabe cuánto ocupa, que es mejor que tener dos copias de varios GB.
type sobrante struct {
	mu     sync.Mutex
	partes map[int64][]byte
	bytes  int
	tirado bool
}

var maxSobrante = 64 << 20

func (s *sobrante) guardar(off int64, b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tirado || s.bytes+len(b) > maxSobrante {
		s.tirado, s.partes = true, nil
		return
	}
	if s.partes == nil {
		s.partes = map[int64][]byte{}
	}
	s.partes[off] = append([]byte(nil), b...)
	s.bytes += len(b)
}

// poner completa todo (el flujo datos descomprimido entero, del que ya están los primeros hay bytes).
func (s *sobrante) poner(todo []byte, hay int, datos []byte) error {
	if !s.tirado {
		for off, b := range s.partes {
			copy(todo[off:], b)
		}
		return nil
	}
	n, err := inflarParalelo(datos, func(off int64, n int) []byte {
		if off >= int64(hay) && off+int64(n) <= int64(len(todo)) {
			return todo[off : off+int64(n)]
		}
		return nil
	}, func(off int64, b []byte) {
		// Lo de antes de hay no se toca: puede haber quien lo esté leyendo.
		if q := int64(hay) - off; q > 0 {
			if q >= int64(len(b)) {
				return
			}
			off, b = off+q, b[q:]
		}
		if off < int64(len(todo)) && len(b) > 0 && &todo[off] != &b[0] {
			copy(todo[off:], b)
		}
	}, nil)
	if err == nil && n != int64(len(todo)) {
		err = errDeflate
	}
	return err
}

// completoODist: como completo, pero también vale sin ningún código (bloque solo de literales).
func completoODist(long []uint8) bool {
	for _, l := range long {
		if l != 0 {
			return completo(long)
		}
	}
	return true
}

// InflarRapido descomprime entero un flujo zlib o deflate crudo, en un solo hilo. Ante cualquier error
// devuelve error (y quien llama usa el lector tolerante).
func InflarRapido(datos []byte) ([]byte, error) { return inflarRapido(datos, math.MaxInt) }

func inicioDeflate(datos []byte) int64 {
	if len(datos) >= 2 && (uint16(datos[0])<<8|uint16(datos[1]))%31 == 0 && datos[0]&0x0F == 8 {
		return 16
	}
	return 0
}

// muyComprimido: los primeros 64 KB dan más de cien veces lo que ocupan.
func muyComprimido(datos []byte) bool {
	const n = 64 << 10
	o := salidaTrozo{post: make([]byte, 0, 1<<20)}
	_, err := descomprimirTrozo(datos[:min(n, len(datos))], inicioDeflate(datos), -1, true, &o, 100*n)
	return err == errMucho
}

// inflarRapido: con más de tope, solo los primeros.
func inflarRapido(datos []byte, tope int) ([]byte, error) {
	if len(datos) > umbralParalelo && tope < math.MaxInt && muyComprimido(datos) {
		// Cada trozo daría un giga, y son muchos a la vez: seguido, y solo hasta el tope.
		o := salidaTrozo{post: make([]byte, 0, tope+ventana)}
		if _, err := descomprimirTrozo(datos, inicioDeflate(datos), -1, true, &o, tope); err != nil && err != errMucho {
			return nil, err
		}
		return o.post[:min(len(o.post), tope)], nil
	}
	if len(datos) > umbralParalelo {
		// En paralelo, sobre un búfer reservado de una vez; lo que no quepa va aparte y se junta al final.
		out := make([]byte, 6*len(datos))
		var fuera sobrante
		total, err := inflarParalelo(datos, func(off int64, n int) []byte {
			if off+int64(n) <= int64(len(out)) {
				return out[off : off+int64(n)]
			}
			return nil
		}, func(off int64, b []byte) {
			if off+int64(len(b)) <= int64(len(out)) {
				if len(b) > 0 && &out[off] == &b[0] {
					return // ya está en su sitio
				}
				copy(out[off:], b)
				return
			}
			fuera.guardar(off, b)
		}, nil)
		if err != nil {
			return nil, err
		}
		if total <= int64(len(out)) {
			return out[:min(total, int64(tope))], nil
		}
		if total > int64(tope) {
			out, fuera.partes = nil, nil
			if out = inflarHasta(datos, tope); out == nil {
				return nil, errDeflate
			}
			return out, nil
		}
		todo := make([]byte, total)
		if !fuera.tirado {
			copy(todo, out)
		}
		out = nil
		if err := fuera.poner(todo, 0, datos); err != nil {
			return nil, err
		}
		return todo, nil
	}
	ini := int64(0)
	if len(datos) >= 2 && (uint16(datos[0])<<8|uint16(datos[1]))%31 == 0 && datos[0]&0x0F == 8 {
		ini = 16
	}
	if len(datos) >= minMediana && tope >= 6*len(datos) {
		if out, total := repartirMediana(datos, 6*len(datos)); total >= 0 && total <= int64(len(out)) {
			return out[:total], nil
		}
	}
	o := salidaTrozo{post: make([]byte, 0, 4*len(datos)+1024)}
	if _, err := descomprimirTrozo(datos, ini, -1, true, &o, tope); err != nil && err != errMucho {
		return nil, err
	}
	return o.post[:min(len(o.post), tope)], nil
}

// tamTrozoInflar: bytes comprimidos por trozo en InflarParalelo. Con más, los búferes (que se estrenan enteros) son mayores
// y no se va más deprisa; con menos, pesa buscar los comienzos.
var tamTrozoInflar = 1 << 20

// umbralParalelo: tamaño comprimido a partir del cual compensa descomprimir en paralelo.
var umbralParalelo = 2 << 20
