package render

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Lector de los JPEG que no lee jpeg.go: con códigos aritméticos, de 12 bits, de dos componentes, con cualquier
// submuestreo, sin alto en la cabecera (DNL), cortados o estropeados. Va seguido, en un solo hilo, y ante un dato malo no
// se para: lo que no llega queda en gris y se vuelve a empezar en la siguiente marca de reinicio (T.81, anexos D a G).

// maxMuestrasRaro: muestras de todos los componentes que se admiten; las medidas de un JPEG roto pueden ser cualquiera.
const maxMuestrasRaro = 1 << 30

type jpegRaro struct {
	lectorJPEG // las tablas y las marcas
	prec       int
	arit       bool
	hDC, hAC   [4]*codigosRapidos
	// Condiciones de las tablas aritméticas (F.1.4.4.1.4 y F.1.4.4.2).
	bajo, alto [4]uint
	corte      [4]int
	sinAlto    bool // la cabecera no lo dice
	filas      int  // de unidades, con datos en la primera pasada
	pasadas    int

	// Lectura del tramo comprimido.
	p      int
	marca  byte // la que ha parado la lectura, si la hay
	a      uint64
	n      int
	seco   bool // ya se han dado bits que no están
	ea, ec int32
	ect    int
	esDC   [4][64]uint8
	esAC   [4][256]uint8
	fijo   uint8
	ctxDC  [4]int
	ant    [4]int32
	faltan int
}

// leerJPEGRaro lee lo que se pueda de b. altoPDF es el que dice el diccionario de la imagen, por si el JPEG no lo da o da uno
// al que no llegan los datos.
func leerJPEGRaro(b []byte, altoPDF int) (*imagenJPEG, error) {
	k := bytes.Index(b[:min(len(b), 1024)], []byte{0xFF, 0xD8})
	if k < 0 {
		return nil, errJPEG
	}
	l := &jpegRaro{}
	l.b = b[k:]
	for i := range l.alto {
		l.alto[i], l.corte[i] = 1, 5
	}
	l.tablasDeSiempre()
	if err := l.segmentos(altoPDF); err != nil {
		return nil, err
	}
	return l.acabar(altoPDF)
}

func (l *jpegRaro) segmentos(altoPDF int) error {
	b, p := l.b, 2
	for {
		// La siguiente marca, se salte lo que se salte.
		for p+1 < len(b) && (b[p] != 0xFF || b[p+1] == 0 || b[p+1] == 0xFF) {
			p++
		}
		if p+1 >= len(b) || b[p+1] == 0xD9 {
			return nil
		}
		m := b[p+1]
		p += 2
		if m >= 0xD0 && m <= 0xD8 || m == 1 {
			continue
		}
		if p+2 > len(b) {
			return nil
		}
		n := int(binary.BigEndian.Uint16(b[p:]))
		if n < 2 {
			continue
		}
		d := b[p+2 : max(p+2, min(p+n, len(b)))]
		p = min(p+n, len(b))
		switch {
		case m == 0xC4:
			l.huffman(d)
		case m == 0xCC:
			for ; len(d) >= 2; d = d[2:] {
				if i := d[0] & 3; d[0]>>4 == 0 {
					l.bajo[i], l.alto[i] = uint(d[1]&15), uint(d[1]>>4)
				} else {
					l.corte[i] = int(d[1])
				}
			}
		case m == 0xC3 || m >= 0xC5 && m <= 0xC8 || m >= 0xCB && m <= 0xCF:
			return errJPEG // sin pérdida o jerárquicos: nadie los mete en un PDF
		case m >= 0xC0 && m <= 0xCA:
			if l.comp == nil {
				l.prog, l.arit = m&3 == 2, m >= 0xC8
				if err := l.marco(d, altoPDF); err != nil {
					return err
				}
			}
		case m == 0xDB:
			l.cuantizacion(d) // una tabla mala no impide leer las demás
		case m == 0xDD && len(d) >= 2:
			l.ri = int(binary.BigEndian.Uint16(d))
		case m == 0xE0:
			l.jfif = l.jfif || bytes.HasPrefix(d, []byte("JFIF\x00"))
		case m == 0xEE:
			if len(d) >= 12 && string(d[:5]) == "Adobe" {
				l.adobe, l.transf = true, d[11]
			}
		case m == 0xDA:
			p = l.pasada(d, p)
		}
	}
}

func (l *jpegRaro) huffman(d []byte) {
	for len(d) >= 17 {
		n := 0
		for _, v := range d[1:17] {
			n += int(v)
		}
		if n > 256 || len(d) < 17+n {
			return
		}
		t := &codigosRapidos{}
		if t.leer(d[1:17], d[17:17+n]) == nil {
			if d[0]>>4 == 0 {
				l.hDC[d[0]&3] = t
			} else {
				l.hAC[d[0]&3] = t
			}
		}
		d = d[17+n:]
	}
}

// tablasDeSiempre pone las del anexo K: hay quien (los vídeos en JPEG) no las escribe.
func (l *jpegRaro) tablasDeSiempre() {
	dc := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}
	ac := func(principio string) []byte {
		v := []byte(principio)
		var hay [256]bool
		for _, c := range v {
			hay[c] = true
		}
		// Los demás, todos con códigos de 16 bits, van en orden.
		for c := range 256 {
			if s := c & 15; s >= 1 && s <= 10 && !hay[c] {
				v = append(v, byte(c))
			}
		}
		return v
	}
	for i, t := range []struct{ dc, ac, vals string }{
		{"\x00\x01\x05\x01\x01\x01\x01\x01\x01\x00\x00\x00\x00\x00\x00\x00", "\x00\x02\x01\x03\x03\x02\x04\x03\x05\x05\x04\x04\x00\x00\x01\x7d",
			"\x01\x02\x03\x00\x04\x11\x05\x12\x21\x31\x41\x06\x13\x51\x61\x07\x22\x71\x14\x32\x81\x91\xa1\x08\x23\x42\xb1\xc1\x15\x52\xd1\xf0\x24\x33\x62\x72\x82"},
		{"\x00\x03\x01\x01\x01\x01\x01\x01\x01\x01\x01\x00\x00\x00\x00\x00", "\x00\x02\x01\x02\x04\x04\x03\x04\x07\x05\x04\x04\x00\x01\x02\x77",
			"\x00\x01\x02\x03\x11\x04\x05\x21\x31\x06\x12\x41\x51\x07\x61\x71\x13\x22\x32\x81\x08\x14\x42\x91\xa1\xb1\xc1\x09\x23\x33\x52\xf0\x15\x62\x72\xd1\x0a\x16\x24\x34\xe1\x25\xf1"},
	} {
		l.hDC[i], l.hAC[i] = &codigosRapidos{}, &codigosRapidos{}
		l.hDC[i].leer([]byte(t.dc), dc)
		l.hAC[i].leer([]byte(t.ac), ac(t.vals))
	}
}

func (l *jpegRaro) marco(d []byte, altoPDF int) error {
	if len(d) < 6 || d[0] != 8 && d[0] != 12 {
		return errJPEG
	}
	nc := int(d[5])
	l.prec = int(d[0])
	l.h, l.w = int(binary.BigEndian.Uint16(d[1:])), int(binary.BigEndian.Uint16(d[3:]))
	if l.h == 0 { // lo dice un DNL tras la primera pasada (B.2.5)
		l.h, l.sinAlto = altoPDF, true
		if k := bytes.Index(l.b, []byte{0xFF, 0xDC, 0, 4}); k >= 0 && k+6 <= len(l.b) {
			l.h = int(binary.BigEndian.Uint16(l.b[k+4:]))
		}
	}
	if l.w == 0 || l.h <= 0 || l.h > 65535 || nc < 1 || nc > 4 || len(d) < 6+3*nc {
		return errJPEG
	}
	l.maxH, l.maxV = 1, 1
	for i := range nc {
		c := compJPEG{id: d[6+3*i], h: int(d[7+3*i] >> 4), v: int(d[7+3*i] & 15), tq: d[8+3*i] & 3}
		if nc == 1 {
			c.h, c.v = 1, 1
		}
		if c.h < 1 || c.h > 4 || c.v < 1 || c.v > 4 {
			return errJPEG
		}
		l.maxH, l.maxV = max(l.maxH, c.h), max(l.maxV, c.v)
		l.comp = append(l.comp, c)
	}
	if altoPDF > 0 && l.h > altoPDF && l.w*l.h*nc > maxMuestrasRaro {
		l.h = altoPDF
	}
	if l.w*l.h*nc > maxMuestrasRaro {
		return errJPEG
	}
	l.mxx, l.myy = (l.w+8*l.maxH-1)/(8*l.maxH), (l.h+8*l.maxV-1)/(8*l.maxV)
	for i := range l.comp {
		c := &l.comp[i]
		c.bw, c.bh = l.mxx*c.h, l.myy*c.v
		if l.prog {
			c.coefs = make([]int16, 64*c.bw*c.bh)
		}
		c.plano = make([]byte, 64*c.bw*c.bh)
		c.plano[0] = 128
		for k := 1; k < len(c.plano); k *= 2 {
			copy(c.plano[k:], c.plano[:k])
		}
	}
	return nil
}

// ---------------------------------------------------------------- pasadas

// pasada lee la que empieza en p, con la cabecera d, y dice dónde seguir.
func (l *jpegRaro) pasada(d []byte, p int) int {
	if l.comp == nil || len(d) < 1 || d[0] < 1 || d[0] > 4 || len(d) < 1+2*int(d[0]) {
		return p
	}
	n := int(d[0])
	s := &pasadaJPEG{z1: 63}
	if l.prog {
		if len(d) < 4+2*n {
			return p
		}
		s.z0, s.z1, s.ah, s.al = int(d[1+2*n]), int(d[2+2*n]), int(d[3+2*n]>>4), int(d[3+2*n]&15)
		if s.z0 > s.z1 || s.z1 > 63 || s.z0 > 0 && n > 1 || s.al > 13 {
			return p
		}
		if s.z0 == 0 {
			s.z1 = 0
		}
	}
	type parte struct {
		*compJPEG
		dc, ac int
	}
	var cs []parte
	usado := [4]bool{}
	for i := range n {
		for k := range l.comp { // con identificadores repetidos, por orden
			if l.comp[k].id == d[1+2*i] && !usado[k] {
				usado[k] = true
				cs = append(cs, parte{&l.comp[k], int(d[2+2*i] >> 4 & 3), int(d[2+2*i] & 3)})
				break
			}
		}
	}
	if len(cs) != n {
		return p
	}
	for _, c := range cs {
		if !l.arit && (s.z0 == 0 && l.hDC[c.dc] == nil || s.z1 > 0 && l.hAC[c.ac] == nil) {
			return p
		}
	}
	ancho, alto := l.mxx, l.myy
	if n == 1 {
		ancho, alto = l.enBloques(cs[0].compJPEG)
	}
	l.p, l.marca = p, 0
	l.empezar()
	var suelto [64]int16
	quedan, sig := l.ri, byte(0)
	llegan := 0
	for m := range ancho * alto {
		if l.ri > 0 && quedan == 0 {
			l.reiniciar(sig)
			sig, quedan = (sig+1)&7, l.ri
		}
		quedan--
		if l.seco {
			if l.ri == 0 {
				break // ya no viene nada
			}
			continue
		}
		llegan = m/ancho + 1
		for i, c := range cs {
			bloques := c.h * c.v
			if n == 1 {
				bloques = 1
			}
			for j := range bloques {
				x, y := m%ancho, m/ancho
				if n > 1 {
					x, y = x*c.h+j%c.h, y*c.v+j/c.h
				}
				b := &suelto
				if l.prog {
					b = (*[64]int16)(c.coefs[64*(y*c.bw+x):])
				} else {
					clear(b[:])
				}
				if l.arit {
					l.bloqueArit(b, s, i, c.dc, c.ac)
				} else {
					l.bloqueHuff(b, s, i, l.hDC[c.dc], l.hAC[c.ac])
				}
				if !l.prog {
					l.transformar(c.compJPEG, b, x, y)
				}
			}
		}
	}
	if l.pasadas++; l.pasadas == 1 {
		l.filas = llegan * l.myy / alto
	}
	if l.marca != 0 {
		return l.p - 2
	}
	return l.p
}

func (l *jpegRaro) empezar() {
	l.a, l.n, l.seco, l.faltan = 0, 0, false, 0
	l.ant, l.ctxDC = [4]int32{}, [4]int{}
	l.ea, l.ec, l.ect = 0, 0, -16
	l.esDC, l.esAC, l.fijo = [4][64]uint8{}, [4][256]uint8{}, 113
}

// reiniciar busca la marca de reinicio sig y deja todo como al principio de la pasada. Si la que hay es de un poco más
// adelante, se han perdido datos: lo que toca ahora se queda como está, y esa marca espera a su turno.
func (l *jpegRaro) reiniciar(sig byte) {
	for {
		if l.marca == 0 {
			b := l.b
			for l.p+1 < len(b) && (b[l.p] != 0xFF || b[l.p+1] == 0 || b[l.p+1] == 0xFF) {
				l.p++
			}
			if l.p+1 >= len(b) {
				l.p = len(b)
				l.empezar()
				l.seco = true
				return
			}
			l.marca = b[l.p+1]
			l.p += 2
		}
		if l.marca < 0xC0 {
			l.marca = 0 // no es ninguna
			continue
		}
		if l.marca < 0xD0 || l.marca > 0xD7 {
			break // se acabó la pasada
		}
		k := (l.marca - 0xD0 - sig) & 7
		if k == 1 || k == 2 {
			break
		}
		l.marca = 0
		if k < 6 { // la que toca, o una tan lejana que da igual
			break
		}
	}
	l.empezar()
	l.seco = l.marca != 0
}

// octeto da el siguiente de los datos, o falso si los para una marca o el final.
func (l *jpegRaro) octeto() (byte, bool) {
	if l.marca != 0 || l.p >= len(l.b) {
		return 0, false
	}
	c := l.b[l.p]
	l.p++
	if c != 0xFF {
		return c, true
	}
	for l.p < len(l.b) && l.b[l.p] == 0xFF {
		l.p++
	}
	if l.p >= len(l.b) {
		return 0, false
	}
	m := l.b[l.p]
	l.p++
	if m == 0 {
		return 0xFF, true
	}
	l.marca = m
	return 0, false
}

// ---------------------------------------------------------------- Huffman

// codigosRapidos: con una tabla para los códigos cortos, valor<<8 | bits. Cero: es más largo, o no existe.
type codigosRapidos struct {
	codigosJPEG
	t [1 << bitsTablaJPEG]uint16
}

func (c *codigosRapidos) leer(cuenta, vals []byte) error {
	if err := c.codigosJPEG.leer(cuenta, vals); err != nil {
		return err
	}
	for i := range c.t {
		if v, n := c.largo(uint64(i) << (64 - bitsTablaJPEG)); n > 0 && n <= bitsTablaJPEG {
			c.t[i] = uint16(v)<<8 | uint16(n)
		}
	}
	return nil
}

// cargar llena a de una vez si en lo que viene no hay ninguna marca ni ningún 0xFF; si lo hay, no hace nada.
func (l *jpegRaro) cargar() {
	if l.marca != 0 || l.p+8 > len(l.b) || l.n > 56 {
		return
	}
	v := binary.BigEndian.Uint64(l.b[l.p:])
	if c := ^v; (c-0x0101010101010101)&^c&0x8080808080808080 != 0 {
		return
	}
	k := (64 - l.n) >> 3
	v &= ^uint64(0) << (64 - 8*k)
	l.a |= v >> l.n
	l.p += k
	l.n += 8 * k
}

// tener deja en a al menos k bits (k <= 32). Los que falten son ceros.
func (l *jpegRaro) tener(k int) {
	if l.n < k {
		l.cargar()
	}
	for l.n < k {
		c, ok := l.octeto()
		if !ok {
			l.seco = true
			l.n = 64 // ceros
			return
		}
		l.a |= uint64(c) << (56 - l.n)
		l.n += 8
	}
}

func (l *jpegRaro) bits(k int) int32 {
	if k == 0 {
		return 0
	}
	l.tener(k)
	v := int32(l.a >> (64 - k))
	l.a <<= k
	l.n -= k
	return v
}

// numero lee uno con signo de k bits.
func (l *jpegRaro) numero(k int) int32 {
	if k == 0 {
		return 0
	}
	l.tener(k)
	v := extender(l.a, k)
	l.a <<= k
	l.n -= k
	return v
}

// codigo lee uno de t. Uno que no existe vale cero y gasta un bit más que el más largo, como en los demás lectores.
func (l *jpegRaro) codigo(t *codigosRapidos) int {
	if l.n < 17 {
		l.cargar()
	}
	if e := t.t[l.a>>(64-bitsTablaJPEG)]; e != 0 && int(e&31) <= l.n {
		l.a <<= e & 31
		l.n -= int(e & 31)
		return int(e >> 8)
	}
	for l.n < 17 { // sin dar los datos por acabados: al código puede no hacerle falta tanto
		c, ok := l.octeto()
		if !ok {
			break
		}
		l.a |= uint64(c) << (56 - l.n)
		l.n += 8
	}
	v, k := t.largo(l.a)
	if k == 0 {
		v, k = 0, 17
	}
	if k > l.n {
		l.seco = true
		l.a, l.n = 0, 64
		return 0
	}
	l.a <<= k
	l.n -= k
	return int(v)
}

func (l *jpegRaro) bloqueHuff(b *[64]int16, s *pasadaJPEG, i int, dc, ac *codigosRapidos) {
	uno := int16(1) << s.al
	if s.z0 == 0 {
		if s.ah != 0 {
			if l.bits(1) != 0 {
				b[0] |= uno
			}
			return
		}
		l.ant[i] += l.numero(min(l.codigo(dc), 16))
		b[0] = int16(l.ant[i] << s.al)
		if s.z1 == 0 {
			return
		}
	}
	z := max(s.z0, 1)
	if s.ah == 0 {
		if l.faltan > 0 {
			l.faltan--
			return
		}
		for ; z <= s.z1; z++ {
			v := l.codigo(ac)
			r, k := v>>4, v&15
			if k == 0 {
				if r == 15 {
					z += 15
					continue
				}
				if l.prog {
					l.faltan = 1<<r + int(l.bits(r)) - 1
				}
				return
			}
			z += r
			x := l.numero(k)
			if z <= s.z1 {
				b[zigzagJPEG[z]] = int16(x << s.al)
			}
		}
		return
	}
	afinar := func(p *int16) {
		if l.bits(1) != 0 && *p&uno == 0 {
			if *p >= 0 {
				*p += uno
			} else {
				*p -= uno
			}
		}
	}
	if l.faltan == 0 {
		for ; z <= s.z1; z++ {
			v := l.codigo(ac)
			r, x := v>>4, int16(0)
			if v&15 != 0 {
				if x = -uno; l.bits(1) != 0 {
					x = uno
				}
			} else if r != 15 {
				l.faltan = 1<<r + int(l.bits(r))
				break
			}
			for ; z <= s.z1; z++ {
				p := &b[zigzagJPEG[z]]
				if *p != 0 {
					afinar(p)
				} else if r--; r < 0 {
					break
				}
			}
			if x != 0 && z <= s.z1 {
				b[zigzagJPEG[z]] = x
			}
		}
	}
	if l.faltan > 0 {
		for ; z <= s.z1; z++ {
			if p := &b[zigzagJPEG[z]]; *p != 0 {
				afinar(p)
			}
		}
		l.faltan--
	}
}

// ---------------------------------------------------------------- códigos aritméticos

// estadoArit es una fila de la tabla D.3: la probabilidad del símbolo menos probable y a qué estado se pasa tras cada uno.
type estadoArit struct {
	qe         uint16
	nlps, nmps uint8
	cambia     bool
}

var estadosArit = func() (t [114]estadoArit) {
	// Cada fila: qe, siguiente tras el menos probable (con el bit 7 si cambia cuál es) y siguiente tras el más probable.
	const c = 0x80
	for i, e := range [114][3]uint16{
		{0x5A1D, c | 1, 1}, {0x2586, 14, 2}, {0x1114, 16, 3}, {0x080B, 18, 4}, {0x03D8, 20, 5}, {0x01DA, 23, 6}, {0x00E5, 25, 7},
		{0x006F, 28, 8}, {0x0036, 30, 9}, {0x001A, 33, 10}, {0x000D, 35, 11}, {0x0006, 9, 12}, {0x0003, 10, 13}, {0x0001, 12, 13},
		{0x5A7F, c | 15, 15}, {0x3F25, 36, 16}, {0x2CF2, 38, 17}, {0x207C, 39, 18}, {0x17B9, 40, 19}, {0x1182, 42, 20}, {0x0CEF, 43, 21},
		{0x09A1, 45, 22}, {0x072F, 46, 23}, {0x055C, 48, 24}, {0x0406, 49, 25}, {0x0303, 51, 26}, {0x0240, 52, 27}, {0x01B1, 54, 28},
		{0x0144, 56, 29}, {0x00F5, 57, 30}, {0x00B7, 59, 31}, {0x008A, 60, 32}, {0x0068, 62, 33}, {0x004E, 63, 34}, {0x003B, 32, 35},
		{0x002C, 33, 9}, {0x5AE1, c | 37, 37}, {0x484C, 64, 38}, {0x3A0D, 65, 39}, {0x2EF1, 67, 40}, {0x261F, 68, 41}, {0x1F33, 69, 42},
		{0x19A8, 70, 43}, {0x1518, 72, 44}, {0x1177, 73, 45}, {0x0E74, 74, 46}, {0x0BFB, 75, 47}, {0x09F8, 77, 48}, {0x0861, 78, 49},
		{0x0706, 79, 50}, {0x05CD, 48, 51}, {0x04DE, 50, 52}, {0x040F, 50, 53}, {0x0363, 51, 54}, {0x02D4, 52, 55}, {0x025C, 53, 56},
		{0x01F8, 54, 57}, {0x01A4, 55, 58}, {0x0160, 56, 59}, {0x0125, 57, 60}, {0x00F6, 58, 61}, {0x00CB, 59, 62}, {0x00AB, 61, 63},
		{0x008F, 61, 32}, {0x5B12, c | 65, 65}, {0x4D04, 80, 66}, {0x412C, 81, 67}, {0x37D8, 82, 68}, {0x2FE8, 83, 69}, {0x293C, 84, 70},
		{0x2379, 86, 71}, {0x1EDF, 87, 72}, {0x1AA9, 87, 73}, {0x174E, 72, 74}, {0x1424, 72, 75}, {0x119C, 74, 76}, {0x0F6B, 74, 77},
		{0x0D51, 75, 78}, {0x0BB6, 77, 79}, {0x0A40, 77, 48}, {0x5832, c | 80, 81}, {0x4D1C, 88, 82}, {0x438E, 89, 83}, {0x3BDD, 90, 84},
		{0x34EE, 91, 85}, {0x2EAE, 92, 86}, {0x299A, 93, 87}, {0x2516, 86, 71}, {0x5570, c | 88, 89}, {0x4CA9, 95, 90}, {0x44D9, 96, 91},
		{0x3E22, 97, 92}, {0x3824, 99, 93}, {0x32B4, 99, 94}, {0x2E17, 93, 86}, {0x56A8, c | 95, 96}, {0x4F46, 101, 97}, {0x47E5, 102, 98},
		{0x41CF, 103, 99}, {0x3C3D, 104, 100}, {0x375E, 99, 93}, {0x5231, 105, 102}, {0x4C0F, 106, 103}, {0x4639, 107, 104},
		{0x415E, 103, 99}, {0x5627, c | 105, 106}, {0x50E7, 108, 107}, {0x4B85, 109, 103}, {0x5597, 110, 109}, {0x504F, 111, 107},
		{0x5A10, c | 110, 111}, {0x5522, 112, 109}, {0x59EB, c | 112, 111},
		{0x5A1D, 113, 113}, // la de probabilidad fija, para los signos
	} {
		t[i] = estadoArit{e[0], uint8(e[1] & 0x7F), uint8(e[2]), e[1]&c != 0}
	}
	return
}()

// bit decodifica un símbolo con el estado e: el índice en la tabla y, en el bit 7, el símbolo más probable (D.2).
func (l *jpegRaro) bit(e *uint8) int {
	for l.ea < 0x8000 {
		if l.ect--; l.ect < 0 {
			c, _ := l.octeto() // tras los datos, ceros: el final puede venir recortado
			l.ec = l.ec<<8 | int32(c)
			if l.ect += 8; l.ect < 0 {
				if l.ect++; l.ect == 0 {
					l.ea = 0x8000
				}
			}
		}
		l.ea <<= 1
	}
	q := &estadosArit[*e&0x7F]
	qe, mas := int32(q.qe), *e>>7
	l.ea -= qe
	menos := false
	if t := l.ea << l.ect; l.ec >= t {
		l.ec -= t
		menos = l.ea >= qe
		l.ea = qe
	} else if l.ea >= 0x8000 {
		return int(mas)
	} else {
		menos = l.ea < qe
	}
	if !menos {
		*e = mas<<7 | q.nmps
		return int(mas)
	}
	n := mas
	if q.cambia {
		n ^= 1
	}
	*e = n<<7 | q.nlps
	return int(mas ^ 1)
}

// magnitud lee lo que queda de un número: m es ya el orden de la parte alta y e, el estado de sus bits.
func (l *jpegRaro) magnitud(m int, e *uint8, neg int) int32 {
	v := m
	for m >>= 1; m != 0; m >>= 1 {
		if l.bit(e) != 0 {
			v |= m
		}
	}
	if v++; neg != 0 {
		v = -v
	}
	return int32(v)
}

func (l *jpegRaro) bloqueArit(b *[64]int16, s *pasadaJPEG, i, tdc, tac int) {
	uno := int16(1) << s.al
	if s.z0 == 0 {
		if s.ah != 0 {
			if l.bit(&l.fijo) != 0 {
				b[0] |= uno
			}
			return
		}
		es := &l.esDC[tdc]
		k := l.ctxDC[i]
		l.ctxDC[i] = 0
		if l.bit(&es[k]) != 0 {
			neg := l.bit(&es[k+1])
			k += 2 + neg
			m := l.bit(&es[k])
			if m != 0 {
				for k = 20; l.bit(&es[k]) != 0; k++ {
					if m <<= 1; m == 0x8000 {
						l.seco = true // imposible
						return
					}
				}
			}
			switch {
			case m < 1<<l.bajo[tdc]>>1:
			case m > 1<<l.alto[tdc]>>1:
				l.ctxDC[i] = 12 + 4*neg
			default:
				l.ctxDC[i] = 4 + 4*neg
			}
			l.ant[i] += l.magnitud(m, &es[k+14], neg)
		}
		b[0] = int16(l.ant[i] << s.al)
		if s.z1 == 0 {
			return
		}
	}
	es := &l.esAC[tac]
	if s.ah == 0 {
		for z := max(s.z0, 1); z <= s.z1; z++ {
			k := 3 * (z - 1)
			if l.bit(&es[k]) != 0 {
				return // fin de bloque
			}
			for l.bit(&es[k+1]) == 0 {
				k += 3
				if z++; z > s.z1 {
					l.seco = true
					return
				}
			}
			neg := l.bit(&l.fijo)
			k += 2
			m := l.bit(&es[k])
			if m != 0 && l.bit(&es[k]) != 0 {
				m <<= 1
				if k = 217; z <= l.corte[tac] {
					k = 189
				}
				for ; l.bit(&es[k]) != 0; k++ {
					if m <<= 1; m == 0x8000 {
						l.seco = true
						return
					}
				}
			}
			b[zigzagJPEG[z]] = int16(l.magnitud(m, &es[k+14], neg) << s.al)
		}
		return
	}
	ultimo := s.z1
	for ultimo > 0 && b[zigzagJPEG[ultimo]] == 0 {
		ultimo--
	}
	for z := max(s.z0, 1); z <= s.z1; z++ {
		k := 3 * (z - 1)
		if z > ultimo && l.bit(&es[k]) != 0 {
			return
		}
		for {
			p := &b[zigzagJPEG[z]]
			if *p != 0 {
				if l.bit(&es[k+2]) != 0 {
					if *p > 0 {
						*p += uno
					} else {
						*p -= uno
					}
				}
				break
			}
			if l.bit(&es[k+1]) != 0 {
				if *p = uno; l.bit(&l.fijo) != 0 {
					*p = -uno
				}
				break
			}
			k += 3
			if z++; z > s.z1 {
				l.seco = true
				return
			}
		}
	}
}

// ---------------------------------------------------------------- píxeles

// cosenos[k][x]: la base de la transformada, para las muestras de 12 bits.
var cosenos = func() (t [8][8]float32) {
	for k := range t {
		c := 0.5
		if k == 0 {
			c = math.Sqrt(0.125)
		}
		for x := range t[k] {
			t[k][x] = float32(c * math.Cos(float64(2*x+1)*float64(k)*math.Pi/16))
		}
	}
	return
}()

// transformar deja en el plano el bloque (x, y) de c.
func (l *jpegRaro) transformar(c *compJPEG, b *[64]int16, x, y int) {
	q, dst := l.q[c.tq], c.plano[8*(y*8*c.bw+x):]
	if q == nil {
		return
	}
	if l.prec == 8 {
		var resto int16
		for _, v := range b[1:] {
			if resto |= v; resto != 0 {
				break
			}
		}
		if resto == 0 {
			idctPlano(int32(b[0])*q[0], dst, 8*c.bw)
			return
		}
		idctBloque(b, q, dst, 8*c.bw)
		return
	}
	var t [64]float32 // por columnas, como b
	for u := range 8 {
		for v := range 8 {
			if w := float32(int32(b[8*u+v]) * q[8*u+v]); w != 0 {
				for f := range 8 {
					t[8*u+f] += w * cosenos[v][f]
				}
			}
		}
	}
	for f := range 8 {
		for k := range 8 {
			s := float32(2048)
			for u := range 8 {
				s += t[8*u+f] * cosenos[u][k]
			}
			dst[f*8*c.bw+k] = byte(max(0, min(255, s*(255./4095)+0.5)))
		}
	}
}

func (l *jpegRaro) acabar(altoPDF int) (*imagenJPEG, error) {
	if l.comp == nil || l.pasadas == 0 {
		return nil, errJPEG
	}
	if l.prog {
		for i := range l.comp {
			c := &l.comp[i]
			aw, ah := l.enBloques(c)
			paralelo(0, ah, 64*aw*ah, func(ya, yb int) {
				for y := ya; y < yb; y++ {
					for x := range aw {
						l.transformar(c, (*[64]int16)(c.coefs[64*(y*c.bw+x):]), x, y)
					}
				}
			})
			c.coefs = nil
		}
	}
	// Un alto al que no llegan los datos y que tampoco es el del PDF es mentira.
	if altoPDF > 0 && altoPDF < l.h && l.filas < l.myy {
		l.h = altoPDF
	}
	// Los colores, a la medida de la imagen.
	filas := &filasJPEG{imagenJPEG: &imagenJPEG{w: l.w, h: l.h, maxH: l.maxH, maxV: l.maxV}}
	mitad := func(todo, n int) bool { return todo == n || todo == 2*n }
	for i := range l.comp {
		c := &l.comp[i]
		if c.h == l.maxH && c.v == l.maxV {
			c.h, c.v = 1, 1
			continue
		}
		bw := (l.w + 7) / 8
		p := make([]byte, 8*bw*l.h)
		for y := range l.h {
			if mitad(l.maxH, c.h) && mitad(l.maxV, c.v) {
				filas.fundirColor(p[8*bw*y:][:l.w], c, y)
				continue
			}
			o, f := p[8*bw*y:][:l.w], c.plano[y*c.v/l.maxV*8*c.bw:][:8*c.bw]
			for x := range o {
				o[x] = f[x*c.h/l.maxH]
			}
		}
		c.plano, c.bw, c.h, c.v = p, bw, 1, 1
	}
	l.maxH, l.maxV = 1, 1
	return l.imagen()
}
