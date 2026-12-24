// Package mq es el decodificador aritmético MQ, común a JPEG 2000 (ISO 15444-1, anexo C) y JBIG2 (T.88, anexo E).
package mq

import "math/bits"

// Estado es una fila de Tabla.
type Estado struct {
	Q48        uint64 // qe << 48
	Qe, n      uint32 // n: lo que hay que desplazar qe para renormalizar
	nmps, nlps uint8  // estado siguiente, ya con el símbolo más probable en el bit bajo
}

// Tabla da el estado que sigue a cada contexto: índice de probabilidad por dos más el símbolo más probable.
var Tabla = func() (t [128]Estado) {
	base := [47]struct {
		Qe         uint32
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
			t[2*i+int(m)] = Estado{uint64(e.Qe) << 48, e.Qe, uint32(bits.LeadingZeros16(uint16(e.Qe))), e.nmps<<1 | m, e.nlps<<1 | (m ^ e.cambia)}
		}
	}
	return
}()

// Lector lee los octetos por adelantado: el código es de 64 bits, con la parte que se compara en los 16 de arriba y detrás
// los octetos que ya se han sumado, cada uno en el sitio al que habría llegado leyéndolo cuando toca.
type Lector struct {
	ct uint32 // bits de datos que quedan por debajo
	p  int
	d  []byte // acaba en dos 0xFF, que paran la lectura

	sobra int // octetos dados después del final
}

// Agotado dice si los datos se acabaron hace tanto que lo que se decodifique ya no significa nada: quien codifica puede
// ahorrarse los últimos octetos, pero no tantos. Si paró en una marca que está en los datos (y no en los dos 0xFF
// añadidos), el flujo está entero: lo que falta son unos, por muchos que sean.
func (m *Lector) Agotado() bool { return m.sobra > 64 && m.p+1 >= len(m.d)-2 }

// El intervalo (a) y el código (c) van fuera, en variables de quien decodifica, para que vivan en registros. El caso
// corriente (cae en el subintervalo de arriba y no hay que renormalizar) se escribe en cada sitio, como en Bit; los
// otros dos los hacen Menos y Mas.

// Iniciar empieza a leer d, que acaba en dos 0xFF añadidos.
func (m *Lector) Iniciar(d []byte) (a uint32, c uint64) {
	m.d, m.p, m.ct, m.sobra = d, 0, 0, 0
	// El primer octeto va ocho bits más arriba que los demás, y todo se desplaza siete.
	c = uint64(d[0]) << 48
	c = m.leer(c)
	m.ct -= 7
	return 0x8000, c << 7
}

// leer suma octetos mientras quepan.
func (m *Lector) leer(c uint64) uint64 {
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
			m.sobra++
		}
	}
	m.ct, m.p = ct, p
	return c
}

// Menos: el código cae en el subintervalo de abajo (a ya lleva restado qe).
func (m *Lector) Menos(e *Estado, cx *uint8, a uint32, c uint64) (uint32, uint32, uint64) {
	d := uint32(*cx & 1)
	if a < e.Qe {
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
	return d, e.Qe << n, c << n
}

// Mas: cae en el de arriba, pero hay que renormalizar (uno o dos bits).
func (m *Lector) Mas(e *Estado, cx *uint8, a uint32, c uint64) (uint32, uint32, uint64) {
	d := uint32(*cx & 1)
	if a < e.Qe {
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

// Bit decodifica un símbolo con el contexto cx.
func (m *Lector) Bit(cx *uint8, a uint32, c uint64) (uint32, uint32, uint64) {
	e := &Tabla[*cx&127]
	a -= e.Qe
	if c < e.Q48 {
		return m.Menos(e, cx, a, c)
	}
	c -= e.Q48
	if a&0x8000 == 0 {
		return m.Mas(e, cx, a, c)
	}
	return uint32(*cx & 1), a, c
}
