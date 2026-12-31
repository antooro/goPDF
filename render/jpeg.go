package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"

	"gopdf/pdf"
)

// Lector de JPEG secuenciales y progresivos.
//
// Da lo mismo, octeto a octeto, que image/jpeg (que no lee los de cuatro tintas sin marca de Adobe), pero reparte el trabajo: un hilo lee los códigos de Huffman y los demás
// hacen las transformadas; con marcas de reinicio, o si se encuentra por dónde cortar (ver arranques), cada tramo se lee aparte; y en los progresivos, cada pasada empieza en
// cuanto acaban las que tocan sus mismos coeficientes. Los colores no se convierten hasta que alguien pide las filas.
//
// Solo lee archivos correctos y corrientes. Ante cualquier otra cosa da un error, y se recurre a jpegraro.go.

var errJPEG = errors.New("jpeg: no es de los que se leen aquí")

type compJPEG struct {
	id     byte
	h, v   int
	tq     byte
	bw, bh int // bloques por fila y por columna, con los de relleno
	plano  []byte
	coefs  []int16 // solo si llegan en varias pasadas
}

type lectorJPEG struct {
	b    []byte
	w, h int
	comp []compJPEG
	maxH int
	maxV int
	mxx  int
	myy  int
	q    [4]*[64]int32 // por columnas, como los coeficientes
	dc   [4]*tablaDC
	ac   [4]*tablaAC
	ri   int
	prog bool
	base bool

	jfif, adobe bool
	transf      byte

	pasadas []*pasadaJPEG
	fallo   atomic.Bool
}

// zigzagJPEG: el lugar de cada coeficiente en un bloque guardado por columnas.
var zigzagJPEG = func() (t [64]uint8) {
	f, c := 0, 0
	for i := range t {
		t[i] = uint8(8*c + f)
		switch {
		case (f+c)&1 == 0: // hacia arriba
			if c == 7 {
				f++
			} else if f == 0 {
				c++
			} else {
				f, c = f-1, c+1
			}
		case f == 7:
			c++
		case c == 0:
			f++
		default:
			f, c = f+1, c-1
		}
	}
	return
}()

// ---------------------------------------------------------------- códigos

// codigosJPEG: una tabla de Huffman para los códigos largos.
type codigosJPEG struct {
	tope  [18]uint32 // primer código de más de n bits, alineado a 16 bits
	resta [17]int32
	vals  [256]byte
	n     int
}

func (c *codigosJPEG) largo(a uint64) (v byte, n int) {
	x := uint32(a >> 48)
	for n = 1; n <= 16; n++ {
		if x < c.tope[n] {
			return c.vals[(int32(x>>(16-n))+c.resta[n])&255], n
		}
	}
	return 0, 0
}

const bitsTablaJPEG = 10

type tablaDC struct {
	codigosJPEG
	t [1 << bitsTablaJPEG]uint16 // valor<<8 | bits
}

// tablaAC: por los siguientes bits, bits que se gastan (los 8 de abajo), ceros que se saltan (4), qué es (4) y el valor o
// cuántos bits tiene (16).
type tablaAC struct {
	codigosJPEG
	t [1 << bitsTablaJPEG]uint32
}

const (
	acValor = 1 << 12 // el valor va en la propia entrada
	acBits  = 1 << 13 // el valor va detrás del código
	acFin   = 1 << 14 // fin de bloque (o de varios)
)

func (c *codigosJPEG) leer(cuenta, vals []byte) error {
	cod, k := uint32(0), 0
	for n := 1; n <= 16; n++ {
		c.resta[n] = int32(k) - int32(cod)
		k += int(cuenta[n-1])
		cod += uint32(cuenta[n-1])
		if cod > 1<<n {
			return errJPEG
		}
		if cuenta[n-1] > 0 {
			c.tope[n] = cod << (16 - n)
		}
		cod <<= 1
	}
	copy(c.vals[:], vals)
	c.n = k
	return nil
}

func nuevaTablaDC(cuenta, vals []byte) (*tablaDC, error) {
	t := &tablaDC{}
	if err := t.codigosJPEG.leer(cuenta, vals); err != nil {
		return nil, err
	}
	for i := range t.t {
		if v, n := t.largo(uint64(i) << (64 - bitsTablaJPEG)); n > 0 && n <= bitsTablaJPEG {
			t.t[i] = uint16(v)<<8 | uint16(n)
		}
	}
	return t, nil
}

func nuevaTablaAC(cuenta, vals []byte) (*tablaAC, error) {
	t := &tablaAC{}
	if err := t.codigosJPEG.leer(cuenta, vals); err != nil {
		return nil, err
	}
	for i := range t.t {
		a := uint64(i) << (64 - bitsTablaJPEG)
		if v, n := t.largo(a); n > 0 && n <= bitsTablaJPEG {
			t.t[i] = entradaAC(v, n)
			if s := int(v & 15); s > 0 && n+s <= bitsTablaJPEG {
				t.t[i] = uint32(uint16(extender(a<<n, s)))<<16 | acValor | uint32(v>>4)<<8 | uint32(n+s)
			}
		}
	}
	return t, nil
}

func entradaAC(v byte, n int) uint32 {
	e := uint32(v>>4)<<8 | uint32(n)
	switch {
	case v&15 != 0:
		return e | acBits | uint32(v&15)<<16
	case v>>4 != 15:
		return e | acFin
	}
	return e // dieciséis ceros
}

// extender: el número con signo de los s primeros bits de a (F.2.2.1).
func extender(a uint64, s int) int32 {
	v := int32(a >> (64 - s))
	if int64(a) >= 0 {
		v += int32(-1)<<s + 1
	}
	return v
}

// bitsJPEG lee bits de un tramo de datos comprimidos. Los n primeros de a (por arriba) están por leer. Pasado el final da
// ceros, y falsos cuenta cuántos.
type bitsJPEG struct {
	b      []byte
	p      int
	a      uint64
	n      int
	falsos int
}

func (r *bitsJPEG) rellenar() {
	if r.p+8 <= len(r.b) {
		v := binary.BigEndian.Uint64(r.b[r.p:])
		if (^v-0x0101010101010101)&v&0x8080808080808080 == 0 { // ningún 0xFF
			r.a |= v >> r.n
			k := (64 - r.n) >> 3
			r.p += k
			r.n += k << 3
			return
		}
	}
	for r.n <= 56 {
		if r.p >= len(r.b) {
			r.falsos += 8
			r.n += 8
			continue
		}
		c := r.b[r.p]
		r.p++
		if c == 0xFF {
			r.p++ // el cero de relleno (ver finTramo)
		}
		// Puede haber ahí bits de una lectura de ocho octetos: los mismos.
		r.a |= uint64(c) << (56 - r.n)
		r.n += 8
	}
}

// pasado dice si se han usado bits de más allá del final.
func (r *bitsJPEG) pasado() bool { return r.n < r.falsos }

// finTramo: dónde acaban los datos comprimidos que empiezan en p, en una marca.
func finTramo(b []byte, p int) int {
	for p < len(b) {
		k := bytes.IndexByte(b[p:], 0xFF)
		if k < 0 || p+k+1 >= len(b) {
			break
		}
		if p += k; b[p+1] != 0 {
			return p
		}
		p += 2
	}
	return -1
}

// bloque lee un bloque entero de una imagen secuencial en c, que está a ceros. Devuelve si tiene algo más que el primer
// coeficiente.
func (r *bitsJPEG) bloque(c *[64]int16, dc *tablaDC, ac *tablaAC, ant *int32) (lleno, bien bool) {
	if r.n < 32 {
		r.rellenar()
	}
	var s, k int
	if e := dc.t[r.a>>(64-bitsTablaJPEG)]; e != 0 {
		s, k = int(e>>8), int(e&255)
	} else {
		v, n := dc.largo(r.a)
		if n == 0 {
			return false, false
		}
		s, k = int(v), n
	}
	if s > 16 {
		return false, false
	}
	r.a <<= k
	r.n -= k
	if s > 0 {
		*ant += extender(r.a, s)
		r.a <<= s
		r.n -= s
	}
	if *ant != int32(int16(*ant)) {
		return false, false
	}
	c[0] = int16(*ant)
	a, n := r.a, r.n
	for z := 1; z < 64; z++ {
		if n < 32 {
			r.a, r.n = a, n
			r.rellenar()
			a, n = r.a, r.n
		}
		e := ac.t[a>>(64-bitsTablaJPEG)]
		if e&acValor != 0 {
			z += int(e >> 8 & 15)
			if z > 63 {
				return false, false
			}
			a <<= e & 63
			n -= int(e & 63)
			c[zigzagJPEG[z]] = int16(e >> 16)
			lleno = true
			continue
		}
		if e == 0 {
			v, k := ac.largo(a)
			if k == 0 {
				return false, false
			}
			e = entradaAC(v, k)
		}
		a <<= e & 63
		n -= int(e & 63)
		switch {
		case e&acBits != 0:
			z += int(e >> 8 & 15)
			if z > 63 {
				return false, false
			}
			s := int(e >> 16)
			c[zigzagJPEG[z]] = int16(extender(a, s))
			lleno = true
			a <<= s
			n -= s
		case e&acFin != 0:
			if e>>8&15 != 0 {
				return false, false // varios bloques de golpe: solo en las progresivas
			}
			r.a, r.n = a, n
			return lleno, true
		default:
			z += 15
		}
	}
	r.a, r.n = a, n
	return lleno, true
}

// ---------------------------------------------------------------- segmentos

func leerJPEGPropio(b []byte) (*imagenJPEG, error) {
	l := &lectorJPEG{b: b}
	if err := l.leer(); err != nil {
		return nil, err
	}
	return l.imagen()
}

func (l *lectorJPEG) leer() error {
	b := l.b
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return errJPEG
	}
	p := 2
	for {
		if p+4 > len(b) && !(p+2 <= len(b) && b[p] == 0xFF && b[p+1] == 0xD9) || b[p] != 0xFF {
			return errJPEG
		}
		m := b[p+1]
		if m == 0xD9 {
			break
		}
		if m == 0xFF {
			p++
			continue
		}
		if m < 0xC0 || m >= 0xD0 && m <= 0xD8 {
			return errJPEG
		}
		n := int(binary.BigEndian.Uint16(b[p+2:]))
		if n < 2 || p+2+n > len(b) {
			return errJPEG
		}
		d := b[p+4 : p+2+n]
		p += 2 + n
		var err error
		switch {
		case m == 0xC0 || m == 0xC1 || m == 0xC2:
			l.base, l.prog = m == 0xC0, m == 0xC2
			err = l.marco(d)
		case m == 0xC4:
			err = l.huffman(d)
		case m == 0xDB:
			err = l.cuantizacion(d)
		case m == 0xDD:
			if len(d) != 2 {
				return errJPEG
			}
			l.ri = int(binary.BigEndian.Uint16(d))
		case m == 0xDA:
			p, err = l.pasada(d, p)
		case m == 0xE0:
			if len(d) >= 5 {
				l.jfif = string(d[:5]) == "JFIF\x00"
			}
		case m == 0xEE:
			if len(d) >= 12 && string(d[:5]) == "Adobe" {
				l.adobe, l.transf = true, d[11]
			}
		case m > 0xE0 && m <= 0xEF || m == 0xFE:
		default:
			return errJPEG
		}
		if err != nil {
			return err
		}
	}
	return l.acabarPasadas()
}

func (l *lectorJPEG) marco(d []byte) error {
	if l.comp != nil || len(d) < 6 || d[0] != 8 || len(d) != 6+3*int(d[5]) {
		return errJPEG
	}
	nc := int(d[5])
	l.h, l.w = int(binary.BigEndian.Uint16(d[1:])), int(binary.BigEndian.Uint16(d[3:]))
	if l.w == 0 || l.h == 0 || nc != 1 && nc != 3 && nc != 4 {
		return errJPEG
	}
	for i := range nc {
		c := compJPEG{id: d[6+3*i], h: int(d[7+3*i] >> 4), v: int(d[7+3*i] & 15), tq: d[8+3*i]}
		for _, o := range l.comp {
			if o.id == c.id {
				return errJPEG
			}
		}
		if nc == 1 {
			c.h, c.v = 1, 1
		}
		if c.tq > 3 || c.h != 1 && c.h != 2 && c.h != 4 || c.v != 1 && c.v != 2 && c.v != 4 {
			return errJPEG
		}
		l.comp = append(l.comp, c)
	}
	// El primero manda; los colores, iguales entre sí y como mucho a un cuarto; el negro, como el primero.
	c := l.comp
	l.maxH, l.maxV = c[0].h, c[0].v
	if nc >= 3 && (c[1].h != c[2].h || c[1].v != c[2].v || c[1].h > c[0].h || c[1].v > c[0].v || c[0].v > 2*c[1].v ||
		c[0].h == 4*c[1].h && c[0].v != c[1].v) || nc == 4 && (c[3].h != c[0].h || c[3].v != c[0].v) {
		return errJPEG
	}
	l.mxx, l.myy = (l.w+8*l.maxH-1)/(8*l.maxH), (l.h+8*l.maxV-1)/(8*l.maxV)
	bloques := 0
	for i := range c {
		c[i].bw, c[i].bh = l.mxx*c[i].h, l.myy*c[i].v
		bloques += c[i].bw * c[i].bh
	}
	if bloques > 8*len(l.b) { // cada uno gasta al menos un bit: las medidas mienten o faltan datos
		return errJPEG
	}
	return nil
}

func (l *lectorJPEG) huffman(d []byte) error {
	for len(d) > 0 {
		if len(d) < 17 {
			return errJPEG
		}
		n := 0
		for _, v := range d[1:17] {
			n += int(v)
		}
		cl, i := d[0]>>4, d[0]&15
		if cl > 1 || i > 3 || l.base && i > 1 || n == 0 || n > 256 || len(d) < 17+n {
			return errJPEG
		}
		var err error
		if cl == 0 {
			l.dc[i], err = nuevaTablaDC(d[1:17], d[17:17+n])
		} else {
			l.ac[i], err = nuevaTablaAC(d[1:17], d[17:17+n])
		}
		if err != nil {
			return err
		}
		d = d[17+n:]
	}
	return nil
}

func (l *lectorJPEG) cuantizacion(d []byte) error {
	for len(d) > 0 {
		i, k := d[0]&15, 1+int(d[0]>>4)
		if i > 3 || k > 2 || len(d) < 1+64*k {
			return errJPEG
		}
		q := new([64]int32)
		for z := range q {
			if k == 1 {
				q[zigzagJPEG[z]] = int32(d[1+z])
			} else {
				q[zigzagJPEG[z]] = int32(binary.BigEndian.Uint16(d[1+2*z:]))
			}
		}
		l.q[i] = q
		d = d[1+64*k:]
	}
	return nil
}

// ---------------------------------------------------------------- pasadas

type compPasada struct {
	*compJPEG
	i  int
	dc *tablaDC
	ac *tablaAC
	q  *[64]int32
}

type pasadaJPEG struct {
	comp           []compPasada
	z0, z1, ah, al int
	tramos         [][]byte
	porTramo       int // unidades en cada uno
	total          int
	hecha          chan struct{}
}

func (l *lectorJPEG) pasada(d []byte, p int) (int, error) {
	if l.comp == nil || len(d) < 1 || len(d) != 4+2*int(d[0]) || d[0] == 0 || int(d[0]) > len(l.comp) {
		return 0, errJPEG
	}
	s := &pasadaJPEG{z1: 63}
	n := int(d[0])
	hv := 0
	if l.prog {
		s.z0, s.z1, s.ah, s.al = int(d[1+2*n]), int(d[2+2*n]), int(d[3+2*n]>>4), int(d[3+2*n]&15)
		if s.z0 == 0 && s.z1 != 0 || s.z0 > s.z1 || s.z1 > 63 || s.z0 > 0 && n > 1 || s.ah != 0 && s.ah != s.al+1 || s.al > 13 {
			return 0, errJPEG
		}
	}
	for i := range n {
		id, t := d[1+2*i], d[2+2*i]
		k := -1
		for j := range l.comp {
			if l.comp[j].id == id {
				k = j
			}
		}
		if k < 0 || t>>4 > 3 || t&15 > 3 {
			return 0, errJPEG
		}
		for _, o := range s.comp {
			if o.i == k {
				return 0, errJPEG
			}
		}
		c := compPasada{compJPEG: &l.comp[k], i: k, dc: l.dc[t>>4], ac: l.ac[t&15]}
		if s.z0 == 0 && s.ah == 0 && c.dc == nil || s.z1 > 0 && c.ac == nil {
			return 0, errJPEG
		}
		hv += c.h * c.v
		s.comp = append(s.comp, c)
	}
	if len(l.comp) > 1 && hv > 10 {
		return 0, errJPEG
	}
	s.total = l.mxx * l.myy
	if n == 1 {
		c := s.comp[0]
		aw, ah := l.enBloques(c.compJPEG)
		s.total = aw * ah
	}
	s.porTramo = s.total
	if l.ri > 0 {
		s.porTramo = min(l.ri, s.total)
	}
	for k := range (s.total + s.porTramo - 1) / s.porTramo {
		f := finTramo(l.b, p)
		if f < 0 {
			return 0, errJPEG
		}
		s.tramos = append(s.tramos, l.b[p:f:f])
		p = f
		if (k+1)*s.porTramo < s.total {
			if l.b[f+1] != 0xD0+byte(k&7) {
				return 0, errJPEG
			}
			p = f + 2
		}
	}
	if !l.prog && n == len(l.comp) {
		for i := range s.comp {
			c := &s.comp[i]
			if c.q = l.q[c.tq]; c.q == nil {
				return 0, errJPEG
			}
			if c.plano == nil {
				c.plano = planosJPEG.tomar(64 * c.bw * c.bh)
			}
		}
		return p, l.directa(s)
	}
	// Los coeficientes llegan por partes.
	if len(l.comp) > 1 && s.z0 == 0 && !l.prog && n > 1 {
		return 0, errJPEG
	}
	for _, c := range s.comp {
		if c.coefs == nil {
			c.compJPEG.coefs = make([]int16, 64*c.bw*c.bh)
		}
	}
	l.lanzar(s)
	return p, nil
}

// enBloques: los bloques de un componente que tienen algo de la imagen.
func (l *lectorJPEG) enBloques(c *compJPEG) (w, h int) {
	return ((l.w*c.h+l.maxH-1)/l.maxH + 7) / 8, ((l.h*c.v+l.maxV-1)/l.maxV + 7) / 8
}

// lote: unidades (MCU) seguidas de una pasada directa, ya leídas y por transformar.
// bloquesLote: los que lleva un lote. En una pasada caben al menos diez por unidad.
const bloquesLote = 768

var lotesJPEG prestados[loteJPEG]

type loteJPEG struct {
	ini, n int
	c      []int16
	lleno  []bool
	usado  int // coeficientes que pueden no ser cero
}

// directa lee una pasada con todo y deja los píxeles en los planos.
func (l *lectorJPEG) directa(s *pasadaJPEG) error {
	porMCU := 0
	for _, c := range s.comp {
		porMCU += c.h * c.v
	}
	cabe := max(1, bloquesLote/porMCU)
	nuevo := func() *loteJPEG {
		// Los coeficientes de un lote prestado están a cero, salvo los usados, que borra leer.
		t := lotesJPEG.tomar()
		if t.c == nil {
			t.c, t.lleno = make([]int16, 64*bloquesLote), make([]bool, bloquesLote)
		}
		return t
	}
	// leer: las siguientes n unidades del tramo.
	leer := func(r *bitsJPEG, ant *[4]int32, t *loteJPEG, ini, n int) bool {
		clear(t.c[:t.usado])
		t.ini, t.n, t.usado = ini, n, 64*porMCU*n
		k := 0
		for range n {
			for i := range s.comp {
				c := &s.comp[i]
				for range c.h * c.v {
					var bien bool
					if t.lleno[k], bien = r.bloque((*[64]int16)(t.c[64*k:]), c.dc, c.ac, &ant[i]); !bien {
						return false
					}
					k++
				}
			}
		}
		return !r.pasado()
	}
	hilos := runtime.NumCPU()
	if len(s.tramos) > 1 {
		paralelo(0, len(s.tramos), 64*porMCU*s.total, func(ta, tb int) {
			t := nuevo()
			defer lotesJPEG.devolver(t)
			for k := ta; k < tb && !l.fallo.Load(); k++ {
				r, ant := bitsJPEG{b: s.tramos[k]}, [4]int32{}
				fin := min((k+1)*s.porTramo, s.total)
				for m := k * s.porTramo; m < fin; m += cabe {
					if !leer(&r, &ant, t, m, min(cabe, fin-m)) {
						l.fallo.Store(true)
						return
					}
					l.transformar(s, t)
				}
			}
		})
		if l.fallo.Load() {
			return errJPEG
		}
		return nil
	}
	jpegEnCurso.Add(1)
	defer jpegEnCurso.Add(-1)
	as := l.arranques(s)
	if espiaArranques != nil {
		espiaArranques(s, as)
	}
	if as != nil {
		paralelo(0, len(as), 64*porMCU*s.total, func(ka, kb int) {
			t := nuevo()
			defer lotesJPEG.devolver(t)
			for k := ka; k < kb && !l.fallo.Load(); k++ {
				r, ant, fin := as[k].r, as[k].ant, s.total
				if k+1 < len(as) {
					fin = as[k+1].m
				}
				for m := as[k].m; m < fin; m += cabe {
					if !leer(&r, &ant, t, m, min(cabe, fin-m)) {
						l.fallo.Store(true)
						return
					}
					l.transformar(s, t)
				}
			}
		})
		if l.fallo.Load() {
			return errJPEG
		}
		return nil
	}
	r, ant := bitsJPEG{b: s.tramos[0]}, [4]int32{}
	if s.total <= cabe || hilos == 1 {
		t := nuevo()
		defer lotesJPEG.devolver(t)
		for m := 0; m < s.total; m += cabe {
			if !leer(&r, &ant, t, m, min(cabe, s.total-m)) {
				return errJPEG
			}
			l.transformar(s, t)
		}
		return nil
	}
	n := min(hilos-1, 4, (s.total+cabe-1)/cabe)
	libres, listos := make(chan *loteJPEG, n+2), make(chan *loteJPEG, n+2)
	for range n + 2 {
		libres <- nil
	}
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range listos {
				l.transformar(s, t)
				libres <- t
			}
		}()
	}
	var err error
	for m := 0; m < s.total; m += cabe {
		t := <-libres
		if t == nil {
			t = nuevo()
		}
		if !leer(&r, &ant, t, m, min(cabe, s.total-m)) {
			err = errJPEG
			break
		}
		listos <- t
	}
	close(listos)
	wg.Wait()
	close(libres)
	for t := range libres {
		if t != nil {
			lotesJPEG.devolver(t)
		}
	}
	return err
}

func (l *lectorJPEG) transformar(s *pasadaJPEG, t *loteJPEG) {
	k := 0
	for m := t.ini; m < t.ini+t.n; m++ {
		mx, my := m%l.mxx, m/l.mxx
		for i := range s.comp {
			c := &s.comp[i]
			paso := 8 * c.bw
			for j := range c.h * c.v {
				dst := c.plano[8*((my*c.v+j/c.h)*8*c.bw+mx*c.h+j%c.h):]
				if b := (*[64]int16)(t.c[64*k:]); t.lleno[k] {
					idctBloque(b, c.q, dst, paso)
				} else {
					idctPlano(int32(b[0])*c.q[0], dst, paso)
				}
				k++
			}
		}
	}
}

// lanzar lee una pasada parcial en otro hilo, cuando acaben las anteriores que tocan lo mismo.
func (l *lectorJPEG) lanzar(s *pasadaJPEG) {
	var antes []*pasadaJPEG
	for _, o := range l.pasadas {
		if s.z0 > o.z1 || o.z0 > s.z1 {
			continue
		}
		for _, c := range s.comp {
			for _, d := range o.comp {
				if c.i == d.i {
					antes = append(antes, o)
				}
			}
		}
	}
	s.hecha = make(chan struct{})
	l.pasadas = append(l.pasadas, s)
	go func() {
		defer close(s.hecha)
		for _, o := range antes {
			<-o.hecha
		}
		paralelo(0, len(s.tramos), 64*s.total, func(a, b int) {
			for k := a; k < b; k++ {
				if l.fallo.Load() || !l.leerParcial(s, k) {
					l.fallo.Store(true)
					return
				}
			}
		})
	}()
}

func (l *lectorJPEG) acabarPasadas() error {
	for _, s := range l.pasadas {
		<-s.hecha
	}
	if l.fallo.Load() || l.comp == nil {
		return errJPEG
	}
	algo := false
	for i := range l.comp {
		c := &l.comp[i]
		if c.plano != nil {
			algo = true
		}
		if c.coefs == nil {
			continue
		}
		algo = true
		q := l.q[c.tq]
		if q == nil {
			return errJPEG
		}
		if c.plano == nil {
			c.plano = make([]byte, 64*c.bw*c.bh)
		}
		aw, ah := l.enBloques(c)
		paralelo(0, ah, 64*aw*ah, func(ya, yb int) {
			for y := ya; y < yb; y++ {
				for x := range aw {
					idctBloque((*[64]int16)(c.coefs[64*(y*c.bw+x):]), q, c.plano[8*(y*8*c.bw+x):], 8*c.bw)
				}
			}
		})
		c.coefs = nil
	}
	if !algo {
		return errJPEG
	}
	for i := range l.comp { // de lo que no ha llegado, ceros
		if c := &l.comp[i]; c.plano == nil {
			c.plano = make([]byte, 64*c.bw*c.bh)
		}
	}
	return nil
}

// leerParcial lee el tramo k de una pasada que solo trae una parte de los coeficientes, o de los componentes.
func (l *lectorJPEG) leerParcial(s *pasadaJPEG, k int) bool {
	r := &bitsJPEG{b: s.tramos[k]}
	var ant [4]int32
	ini, fin := k*s.porTramo, min((k+1)*s.porTramo, s.total)
	if len(s.comp) > 1 { // solo el primer coeficiente
		for m := ini; m < fin; m++ {
			mx, my := m%l.mxx, m/l.mxx
			for i := range s.comp {
				c := &s.comp[i]
				for j := range c.h * c.v {
					if !r.primero(&c.coefs[64*((my*c.v+j/c.h)*c.bw+mx*c.h+j%c.h)], c.dc, &ant[i], s) {
						return false
					}
				}
			}
		}
		return !r.pasado()
	}
	c := &s.comp[0]
	aw, _ := l.enBloques(c.compJPEG)
	faltan := 0 // bloques seguidos que ya no traen nada
	for m := ini; m < fin; m++ {
		b := (*[64]int16)(c.coefs[64*((m/aw)*c.bw+m%aw):])
		switch {
		case !l.prog:
			if _, bien := r.bloque(b, c.dc, c.ac, &ant[0]); !bien {
				return false
			}
		case s.z0 == 0:
			if !r.primero(&b[0], c.dc, &ant[0], s) {
				return false
			}
		case s.ah == 0:
			if faltan > 0 {
				faltan--
				continue
			}
			if !r.banda(b, c.ac, s, &faltan) {
				return false
			}
		default:
			if !r.afinar(b, c.ac, s, &faltan) {
				return false
			}
		}
	}
	return !r.pasado()
}

// primero lee el primer coeficiente de un bloque de una progresiva, o un bit más de él.
func (r *bitsJPEG) primero(c *int16, dc *tablaDC, ant *int32, s *pasadaJPEG) bool {
	if r.n < 32 {
		r.rellenar()
	}
	if s.ah != 0 {
		if int64(r.a) < 0 {
			*c |= 1 << s.al
		}
		r.a <<= 1
		r.n--
		return true
	}
	v, n := byte(0), 0
	if e := dc.t[r.a>>(64-bitsTablaJPEG)]; e != 0 {
		v, n = byte(e>>8), int(e&255)
	} else if v, n = dc.largo(r.a); n == 0 {
		return false
	}
	if v > 16 {
		return false
	}
	r.a <<= n
	r.n -= n
	if v > 0 {
		*ant += extender(r.a, int(v))
		r.a <<= v
		r.n -= int(v)
	}
	x := *ant << s.al
	*c = int16(x)
	return x == int32(int16(x)) && *ant == int32(int16(*ant))
}

// simbolo lee un código de coeficientes: ceros que se saltan y bits del valor.
func (r *bitsJPEG) simbolo(ac *tablaAC) (ceros, bits int, bien bool) {
	if r.n < 32 {
		r.rellenar()
	}
	v, n := ac.largo(r.a)
	r.a <<= n
	r.n -= n
	return int(v >> 4), int(v & 15), n > 0
}

// tanda: cuántos bloques más acaban ya, con el código de fin e.
func (r *bitsJPEG) tanda(e int) int {
	if e == 0 {
		return 0
	}
	v := int(r.a >> (64 - e))
	r.a <<= e
	r.n -= e
	return 1<<e + v - 1
}

// banda lee por primera vez los coeficientes z0..z1 de un bloque.
func (r *bitsJPEG) banda(b *[64]int16, ac *tablaAC, s *pasadaJPEG, faltan *int) bool {
	for z := s.z0; z <= s.z1; z++ {
		if r.n < 32 {
			r.rellenar()
		}
		e := ac.t[r.a>>(64-bitsTablaJPEG)]
		if e == 0 {
			v, k := ac.largo(r.a)
			if k == 0 {
				return false
			}
			e = entradaAC(v, k)
		}
		r.a <<= e & 63
		r.n -= int(e & 63)
		ceros := int(e >> 8 & 15)
		var x int32
		switch {
		case e&acValor != 0:
			x = int32(int16(e >> 16))
		case e&acBits != 0:
			k := int(e >> 16)
			x = extender(r.a, k)
			r.a <<= k
			r.n -= k
		case e&acFin != 0:
			*faltan = r.tanda(ceros)
			return true
		default:
			z += 15
			continue
		}
		if z += ceros; z > s.z1 {
			return false
		}
		if x <<= s.al; x != int32(int16(x)) {
			return false
		}
		b[zigzagJPEG[z]] = int16(x)
	}
	return true
}

// afinar lee un bit más de los coeficientes z0..z1 de un bloque (G.1.2.3).
func (r *bitsJPEG) afinar(b *[64]int16, ac *tablaAC, s *pasadaJPEG, faltan *int) bool {
	uno := int16(1) << s.al
	z := s.z0
	// saltar pasa por encima de n ceros, afinando lo que no lo es, y se queda en el siguiente cero.
	saltar := func(n int) {
		for ; z <= s.z1; z++ {
			p := &b[zigzagJPEG[z]]
			if *p == 0 {
				if n == 0 {
					return
				}
				n--
				continue
			}
			if r.n < 1 {
				r.rellenar()
			}
			if int64(r.a) < 0 {
				if *p >= 0 {
					*p += uno
				} else {
					*p -= uno
				}
			}
			r.a <<= 1
			r.n--
		}
	}
	if *faltan == 0 {
		for ; z <= s.z1; z++ {
			ceros, bits, bien := r.simbolo(ac)
			if !bien || bits > 1 {
				return false
			}
			x := int16(0)
			if bits == 1 {
				if x = -uno; int64(r.a) < 0 {
					x = uno
				}
				r.a <<= 1
				r.n--
			} else if ceros != 15 {
				*faltan = r.tanda(ceros) + 1
				break
			}
			saltar(ceros)
			if z > s.z1 {
				return false
			}
			if x != 0 {
				b[zigzagJPEG[z]] = x
			}
		}
	}
	if *faltan > 0 {
		*faltan--
		saltar(-1)
	}
	return true
}

// ---------------------------------------------------------------- filas

// imagenJPEG da las filas de un JPEG ya leído, con los colores como los espera un PDF: gris, RGB o tintas tal cual.
type imagenJPEG struct {
	w, h, nc int
	comp     []compJPEG
	maxH     int
	maxV     int
	ycc      bool // los tres primeros son YCbCr
	adobe    bool // lo dice la marca de Adobe
	fundir   bool // los colores con la mitad de muestras se interpolan: solo se nota si la imagen no se reduce
}

func (l *lectorJPEG) imagen() (*imagenJPEG, error) {
	m := &imagenJPEG{w: l.w, h: l.h, nc: len(l.comp), comp: l.comp, maxH: l.maxH, maxV: l.maxV, adobe: l.adobe}
	switch m.nc {
	case 3:
		c := l.comp
		m.ycc = l.jfif || !(c[0].id == 'R' && c[1].id == 'G' && c[2].id == 'B')
		if l.adobe {
			m.ycc = l.transf != 0
		}
		if !m.ycc && c[0].v != c[1].v {
			return nil, errJPEG
		}
	case 4:
		m.ycc = l.adobe && l.transf != 0 // sin marca, tintas
	}
	return m, nil
}

// leerFoto lee un JPEG, aunque sea raro o esté estropeado. alto es el que dice el PDF y transf, su /ColorTransform, si lo da: si
// los colores van en YCbCr. La marca de Adobe manda más (7.4.8).
func leerFoto(b []byte, alto int, transf any) (*imagenJPEG, error) {
	m, err := leerJPEGPropio(b)
	if err != nil {
		if m, err = leerJPEGRaro(b, alto); err != nil {
			return nil, err
		}
	}
	if v, ok := pdf.Int(transf); ok && !m.adobe && m.nc >= 3 && (v == 0 || v == 1) {
		m.ycc = v == 1
	}
	return m, nil
}

// filasJPEG es lo que necesita un hilo para sacar filas.
type filasJPEG struct {
	*imagenJPEG
	cb, cr, rgb []byte
	ya          int      // la fila de color que hay en cb y cr, más uno
	suma        []uint16 // ver fundirColor
}

func (m *imagenJPEG) lector() *filasJPEG {
	f := &filasJPEG{imagenJPEG: m}
	if m.nc > 1 {
		f.cb, f.cr = make([]byte, m.w), make([]byte, m.w)
	}
	if m.nc == 4 {
		f.rgb = make([]byte, 3*m.w)
	}
	return f
}

// fila deja en dst la fila y.
func (f *filasJPEG) fila(y int, dst []byte) {
	c, w := f.comp, f.w
	lum := c[0].plano[y*8*c[0].bw:][:w]
	if f.nc == 1 {
		copy(dst, lum)
		return
	}
	if f.nc == 2 {
		for x, v := range c[1].plano[y*8*c[1].bw:][:w] {
			dst[2*x], dst[2*x+1] = lum[x], v
		}
		return
	}
	yc := y * c[1].v / f.maxV
	if f.fundir && f.funde() {
		f.fundirColor(f.cb, &c[1], y)
		f.fundirColor(f.cr, &c[2], y)
		f.colores(dst, lum, f.cb, f.cr, y)
		return
	}
	cb, cr := c[1].plano[yc*8*c[1].bw:][:8*c[1].bw], c[2].plano[yc*8*c[2].bw:][:8*c[2].bw]
	if k := f.maxH / c[1].h; k == 1 {
		cb, cr = cb[:w], cr[:w]
	} else {
		if f.ya != yc+1 {
			f.ya = yc + 1
			ampliarFila(f.cb, cb, k)
			ampliarFila(f.cr, cr, k)
		}
		cb, cr = f.cb, f.cr
	}
	f.colores(dst, lum, cb, cr, y)
}

// colores junta en dst las muestras de la fila y.
func (f *filasJPEG) colores(dst, lum, cb, cr []byte, y int) {
	c, w := f.comp, f.w
	if f.nc == 3 {
		if f.ycc {
			yccARGB(dst, lum, cb, cr)
			return
		}
		for x, v := range lum {
			dst[3*x], dst[3*x+1], dst[3*x+2] = v, cb[x], cr[x]
		}
		return
	}
	k := c[3].plano[y*8*c[3].bw:][:w]
	if f.ycc {
		yccARGB(f.rgb, lum, cb, cr)
		for x, v := range k {
			q, p := dst[4*x:4*x+4:4*x+4], f.rgb[3*x:3*x+3:3*x+3]
			q[0], q[1], q[2], q[3] = 255-p[0], 255-p[1], 255-p[2], v
		}
		return
	}
	for x, v := range k {
		q := dst[4*x : 4*x+4 : 4*x+4]
		q[0], q[1], q[2], q[3] = lum[x], cb[x], cr[x], v
	}
}

// funde dice si los dos colores tienen la mitad de muestras, a lo ancho, a lo alto o las dos cosas.
func (m *imagenJPEG) funde() bool {
	a, b := &m.comp[1], &m.comp[2]
	return a.h == b.h && a.v == b.v && m.maxH <= 2*a.h && m.maxV <= 2*a.v && m.maxH%a.h == 0 && m.maxV%a.v == 0 && (m.maxH > a.h || m.maxV > a.v)
}

// fundirColor deja en dst la fila y del color c. Cada muestra cubre dos píxeles, con su centro entre ellos: el píxel lleva tres
// cuartos de la suya y uno de la vecina de su lado.
func (f *filasJPEG) fundirColor(dst []byte, c *compJPEG, y int) {
	w, h := (f.w*c.h+f.maxH-1)/f.maxH, (f.h*c.v+f.maxV-1)/f.maxV
	fila := func(y int) []byte { return c.plano[min(max(y, 0), h-1)*8*c.bw:][:w] }
	if f.suma == nil {
		f.suma = make([]uint16, f.w)
	}
	s := f.suma[:w]
	if f.maxV > c.v {
		a, b := fila(y/2), fila(y/2+y%2*2-1)
		for x := range s {
			s[x] = 3*uint16(a[x]) + uint16(b[x])
		}
	} else {
		for x, v := range fila(y) {
			s[x] = 4 * uint16(v)
		}
	}
	if f.maxH == c.h {
		for x, v := range s {
			dst[x] = byte((v + 2) >> 2)
		}
		return
	}
	n := len(dst) / 2
	dst[0] = byte((s[0] + 2) >> 2)
	if n > 0 && w > n {
		dst[2*n] = byte((3*s[n] + s[max(n-1, 0)] + 8) >> 4) // la última, si el ancho es impar
	}
	v := s[0]
	for x, d := 0, dst[1:]; x+1 < w && len(d) >= 2; x, d = x+1, d[2:] {
		sig := s[x+1]
		d[0], d[1] = byte((3*v+sig+7)>>4), byte((3*sig+v+8)>>4)
		v = sig
	}
	if w == n {
		dst[2*n-1] = byte((s[w-1]*4 + 7) >> 4)
	}
}

func ampliarFila(dst, src []byte, k int) {
	if k == 2 {
		doblar(dst, src)
		return
	}
	for i := range dst {
		dst[i] = src[i/k]
	}
}

// pixeles: todas las filas seguidas.
func (m *imagenJPEG) pixeles() []byte {
	paso := m.nc * m.w
	out := make([]byte, paso*m.h)
	paralelo(0, m.h, 2*m.w*m.h, func(a, b int) {
		f := m.lector()
		for y := a; y < b; y++ {
			f.fila(y, out[y*paso:(y+1)*paso])
		}
	})
	return out
}

// almacenPlanos guarda planos de fotos ya usadas para las siguientes. Uno nuevo de varios MB, en Go, se pone a cero en un
// solo hilo o estrena memoria del sistema, y aquí se escribe entero.
type almacenPlanos struct {
	mu    sync.Mutex
	libre [][]byte
	total int
}

var planosJPEG almacenPlanos

const (
	minPlanoGuardado = 1 << 16
	maxPlanos        = 32 << 20 // octetos guardados como mucho
)

// tomar da n octetos con lo que tuvieran.
func (a *almacenPlanos) tomar(n int) []byte {
	a.mu.Lock()
	mejor := -1
	for i, b := range a.libre {
		if cap(b) >= n && cap(b) <= 2*n && (mejor < 0 || cap(b) < cap(a.libre[mejor])) {
			mejor = i
		}
	}
	if mejor < 0 {
		a.mu.Unlock()
		return make([]byte, n)
	}
	b, u := a.libre[mejor], len(a.libre)-1
	a.libre[mejor], a.libre[u] = a.libre[u], nil
	a.libre = a.libre[:u]
	a.total -= cap(b)
	a.mu.Unlock()
	return b[:n]
}

// soltar deja los planos para otra foto. Ya no se pueden pedir filas.
func (m *imagenJPEG) soltar() {
	a := &planosJPEG
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range m.comp {
		b := m.comp[i].plano
		m.comp[i].plano = nil
		if n := cap(b); n >= minPlanoGuardado && n <= maxPlanos {
			for a.total+n > maxPlanos { // fuera los más antiguos
				a.total -= cap(a.libre[0])
				a.libre = append(a.libre[:0], a.libre[1:]...)
			}
			a.libre = append(a.libre, b)
			a.total += n
		}
	}
}
