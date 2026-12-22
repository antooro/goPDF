package jpx

// Decodificador aritmético MQ (ISO 15444-1, anexo C) y lector de bits sin codificar de los pasos «perezosos».

type estadoMQ struct {
	qe         uint32
	nmps, nlps uint8 // estado siguiente, ya con el símbolo más probable en el bit bajo
}

var tablaMQ = func() (t [94]estadoMQ) {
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
			t[2*i+int(m)] = estadoMQ{e.qe, e.nmps<<1 | m, e.nlps<<1 | (m ^ e.cambia)}
		}
	}
	return
}()

type mq struct {
	c, a uint32
	ct   int32
	p    int
	d    []byte // acaba en dos 0xFF, que paran la lectura
}

func (m *mq) iniciar(d []byte) {
	m.d, m.p = d, 0
	m.c = uint32(d[0]) << 16
	m.leer()
	m.c <<= 7
	m.ct -= 7
	m.a = 0x8000
}

func (m *mq) leer() {
	if m.d[m.p] == 0xFF {
		if b := m.d[m.p+1]; b > 0x8F {
			m.c += 0xFF00
			m.ct = 8
		} else {
			m.p++
			m.c += uint32(b) << 9
			m.ct = 7
		}
		return
	}
	m.p++
	m.c += uint32(m.d[m.p]) << 8
	m.ct = 8
}

// bit decodifica un símbolo con el contexto cx.
func (m *mq) bit(cx *uint8) uint32 {
	e := &tablaMQ[*cx%94]
	d := uint32(*cx & 1)
	m.a -= e.qe
	if m.c>>16 < e.qe {
		if m.a < e.qe {
			*cx = e.nmps
		} else {
			d ^= 1
			*cx = e.nlps
		}
		m.a = e.qe
	} else {
		m.c -= e.qe << 16
		if m.a&0x8000 != 0 {
			return d
		}
		if m.a < e.qe {
			d ^= 1
			*cx = e.nlps
		} else {
			*cx = e.nmps
		}
	}
	for {
		if m.ct == 0 {
			m.leer()
		}
		m.a <<= 1
		m.c <<= 1
		m.ct--
		if m.a&0x8000 != 0 {
			return d
		}
	}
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
