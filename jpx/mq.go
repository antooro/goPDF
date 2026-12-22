package jpx

import "math/bits"

// Decodificador aritmético MQ (ISO 15444-1, anexo C) y lector de bits sin codificar de los pasos «perezosos».

type estadoMQ struct {
	q48        uint64 // qe << 48
	qe, n      uint32 // n: lo que hay que desplazar qe para renormalizar
	nmps, nlps uint8  // estado siguiente, ya con el símbolo más probable en el bit bajo
}

var tablaMQ = func() (t [128]estadoMQ) {
	base := [47]struct {
		qe         uint32
		nmps, nlps uint8
		cambia     uint8
	}{
		{0x5601, 1, 1, 1}, {0x3401, 2, 6, 0}, {0x1801, 3, 9, 0}, {0x0AC1, 4, 12, 0}, {0x0521, 5, 29, 0},
		{0x0221, 38, 33, 0}, {0x5601, 7, 6, 1}, {0x5401, 8, 14, 0}, {0x4801, 9, 14, 0}, {0x3801, 10, 14, 0},
		{0x3001, 11, 17, 0}, {0x2401, 12, 18, 0}, {0x1C01, 13, 20, 0}, {0x1601, 29, 21, 0}, {0x5601, 15, 14, 1},
		{0x5401, 16, 14, 0}, {0x5101, 17, 15, 0}, {0x4801, 18, 16, 0}, {0x3801, 19, 17, 0}, {0x3401, 20, 18, 0},
		{0x3001, 21, 19, 0}, {0x2801, 22, 19, 0}, {0x2401, 23, 20, 0}, {0x2201, 24, 21, 0}, {0x1C01, 25, 22, 0},
		{0x1801, 26, 23, 0}, {0x1601, 27, 24, 0}, {0x1401, 28, 25, 0}, {0x1201, 29, 26, 0}, {0x1101, 30, 27, 0},
		{0x0AC1, 31, 28, 0}, {0x09C1, 32, 29, 0}, {0x08A1, 33, 30, 0}, {0x0521, 34, 31, 0}, {0x0441, 35, 32, 0},
		{0x02A1, 36, 33, 0}, {0x0221, 37, 34, 0}, {0x0141, 38, 35, 0}, {0x0111, 39, 36, 0}, {0x0085, 40, 37, 0},
		{0x0049, 41, 38, 0}, {0x0025, 42, 39, 0}, {0x0015, 43, 40, 0}, {0x0009, 44, 41, 0}, {0x0005, 45, 42, 0},
		{0x0001, 45, 43, 0}, {0x5601, 46, 46, 0},
	}
	for i, e := range base {
		for m := uint8(0); m < 2; m++ {
			t[2*i+int(m)] = estadoMQ{uint64(e.qe) << 48, e.qe, uint32(bits.LeadingZeros16(uint16(e.qe))), e.nmps<<1 | m, e.nlps<<1 | (m ^ e.cambia)}
		}
	}
	return
}()

// mq lee los octetos por adelantado: el código es de 64 bits, con la parte que se compara en los 16 de arriba y detrás
// los octetos que ya se han sumado, cada uno en el sitio al que habría llegado leyéndolo cuando toca.
type mq struct {
	ct uint32 // bits de datos que quedan por debajo
	p  int
	d  []byte // acaba en dos 0xFF, que paran la lectura
}

// El intervalo (a) y el código (c) van fuera, en variables de quien decodifica, para que vivan en registros. El caso
// corriente (cae en el subintervalo de arriba y no hay que renormalizar) se escribe en cada sitio, como en bit; los
// otros dos los hacen menos y mas.

func (m *mq) iniciar(d []byte) (a uint32, c uint64) {
	m.d, m.p, m.ct = d, 0, 0
	// El primer octeto va ocho bits más arriba que los demás, y todo se desplaza siete.
	c = uint64(d[0]) << 48
	c = m.leer(c)
	m.ct -= 7
	return 0x8000, c << 7
}

// leer suma octetos mientras quepan.
func (m *mq) leer(c uint64) uint64 {
	ct, p, d := m.ct, m.p, m.d
	for ct <= 40 {
		if d[p] != 0xFF {
			p++
			c += uint64(d[p]) << (40 - ct)
			ct += 8
		} else if b := d[p+1]; b <= 0x8F {
			p++
			c += uint64(b) << (41 - ct)
			ct += 7
		} else {
			c += 0xFF << (40 - ct)
			ct += 8
		}
	}
	m.ct, m.p = ct, p
	return c
}

// menos: el código cae en el subintervalo de abajo (a ya lleva restado qe).
func (m *mq) menos(e *estadoMQ, cx *uint8, a uint32, c uint64) (uint32, uint32, uint64) {
	d := uint32(*cx & 1)
	if a < e.qe {
		*cx = e.nmps
	} else {
		d ^= 1
		*cx = e.nlps
	}
	if m.ct < 16 {
		c = m.leer(c)
	}
	n := e.n & 31
	m.ct -= n
	return d, e.qe << n, c << n
}

// mas: cae en el de arriba, pero hay que renormalizar (uno o dos bits).
func (m *mq) mas(e *estadoMQ, cx *uint8, a uint32, c uint64) (uint32, uint32, uint64) {
	d := uint32(*cx & 1)
	if a < e.qe {
		d ^= 1
		*cx = e.nlps
	} else {
		*cx = e.nmps
	}
	if m.ct < 16 {
		c = m.leer(c)
	}
	n := uint32(bits.LeadingZeros16(uint16(a))) & 31
	m.ct -= n
	return d, a << n, c << n
}

// bit decodifica un símbolo con el contexto cx.
func (m *mq) bit(cx *uint8, a uint32, c uint64) (uint32, uint32, uint64) {
	e := &tablaMQ[*cx&127]
	a -= e.qe
	if c < e.q48 {
		return m.menos(e, cx, a, c)
	}
	c -= e.q48
	if a&0x8000 == 0 {
		return m.mas(e, cx, a, c)
	}
	return uint32(*cx & 1), a, c
}

// crudo lee bits tal cual; detrás de un 0xFF solo van siete.
type crudo struct {
	d  []byte
	p  int
	b  uint32
	ct uint32
}

func (r *crudo) iniciar(d []byte) { *r = crudo{d: d} }

func (r *crudo) bit() uint32 {
	if r.ct == 0 {
		r.ct = 8
		if r.b == 0xFF {
			r.ct = 7
		}
		r.b = 0xFF
		if r.p < len(r.d) {
			r.b = uint32(r.d[r.p])
			r.p++
		}
	}
	r.ct--
	return r.b >> r.ct & 1
}
