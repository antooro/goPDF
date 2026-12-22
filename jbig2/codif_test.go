package jbig2

import (
	"encoding/binary"
	"math/bits"
	"math/rand"
	"slices"
)

// Codificador JBIG2 solo para las pruebas. Los contextos se calculan píxel a píxel, según las figuras de la norma, y no
// como en el decodificador.

var probMQ = [47][4]int{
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

type cod struct {
	a, c, ct uint32
	b        []byte // b[0] sobra
	pasos    int    // desplazamientos hechos, los mismos que hará quien lo lea
}

func nuevoCod() *cod { return &cod{a: 0x8000, ct: 12, b: []byte{0}} }

func (t *cod) sacar() {
	u := len(t.b) - 1
	if t.b[u] != 0xFF && t.c >= 0x8000000 {
		t.b[u]++
		if t.b[u] == 0xFF {
			t.c &= 0x7FFFFFF
		}
	}
	if t.b[u] == 0xFF {
		t.b = append(t.b, byte(t.c>>20))
		t.c &= 0xFFFFF
		t.ct = 7
		return
	}
	t.b = append(t.b, byte(t.c>>19))
	t.c &= 0x7FFFF
	t.ct = 8
}

// bit codifica d; el contexto guarda 2·índice + símbolo más probable.
func (t *cod) bit(cx *uint8, d uint32) {
	e := probMQ[*cx>>1]
	q := uint32(e[0])
	mps := uint32(*cx & 1)
	t.a -= q
	if d == mps {
		if t.a&0x8000 != 0 {
			t.c += q
			return
		}
		if t.a < q {
			t.a = q
		} else {
			t.c += q
		}
		*cx = uint8(e[1])<<1 | uint8(mps)
	} else {
		if t.a < q {
			t.c += q
		} else {
			t.a = q
		}
		*cx = uint8(e[2])<<1 | uint8(mps^uint32(e[3]))
	}
	for {
		t.pasos++
		t.a <<= 1
		t.c <<= 1
		if t.ct--; t.ct == 0 {
			t.sacar()
		}
		if t.a&0x8000 != 0 {
			return
		}
	}
}

func (t *cod) fin() []byte {
	x := t.c + t.a
	t.c |= 0xFFFF
	if t.c >= x {
		t.c -= 0x8000
	}
	t.c <<= t.ct
	t.sacar()
	t.c <<= t.ct
	t.sacar()
	if t.b[len(t.b)-1] != 0xFF {
		t.b = append(t.b, 0xFF)
	}
	return append(t.b[1:], 0xAC)
}

// finJusto acaba donde se quedará el decodificador de la norma, dos octetos después del que tenga entre manos: es lo que
// esperan algunos lectores de un mapa refinado dentro de un texto con Huffman.
func (t *cod) finJusto() []byte {
	d := append(t.fin(), 0xFF, 0xAC)
	p, ct := 0, 0
	leer := func() {
		if d[p] != 0xFF {
			p, ct = p+1, 8
		} else if d[p+1] <= 0x8F {
			p, ct = p+1, 7
		} else {
			ct = 8
		}
	}
	leer()
	ct -= 7
	for range t.pasos {
		if ct == 0 {
			leer()
		}
		ct--
	}
	return d[:p+2]
}

func (t *cod) entero(cx *ctxEntero, v int, oob bool) {
	prev := 1
	bit := func(d int) {
		t.bit(&cx[prev], uint32(d))
		if prev < 256 {
			prev = prev<<1 | d
		} else {
			prev = (prev<<1|d)&511 | 256
		}
	}
	s := 0
	if v < 0 || oob {
		s, v = 1, max(v, -v)
	}
	bit(s)
	for i, e := range [6][2]int{{2, 0}, {4, 4}, {6, 20}, {8, 84}, {12, 340}, {32, 4436}} {
		if i < 5 && v < e[1]+1<<e[0] || i == 5 {
			if i < 5 {
				bit(0)
			}
			for k := e[0] - 1; k >= 0; k-- {
				bit((v - e[1]) >> k & 1)
			}
			return
		}
		bit(1)
	}
}

func (t *cod) identidad(cx []uint8, n, v int) {
	prev := 1
	for k := n - 1; k >= 0; k-- {
		d := v >> k & 1
		t.bit(&cx[prev], uint32(d))
		prev = prev<<1 | d
	}
}

// Los píxeles fijos de cada plantilla genérica, del bit bajo al alto; -1000: el adaptable que toque.
var figGen = [4][]at{
	{{-1, 0}, {-2, 0}, {-3, 0}, {-4, 0}, {-1000, 0}, {2, -1}, {1, -1}, {0, -1}, {-1, -1}, {-2, -1}, {-1000, 1}, {-1000, 2},
		{1, -2}, {0, -2}, {-1, -2}, {-1000, 3}},
	{{-1, 0}, {-2, 0}, {-3, 0}, {-1000, 0}, {2, -1}, {1, -1}, {0, -1}, {-1, -1}, {-2, -1}, {2, -2}, {1, -2}, {0, -2}, {-1, -2}},
	{{-1, 0}, {-2, 0}, {-1000, 0}, {1, -1}, {0, -1}, {-1, -1}, {-2, -1}, {1, -2}, {0, -2}, {-1, -2}},
	{{-1, 0}, {-2, 0}, {-3, 0}, {-4, 0}, {-1000, 0}, {1, -1}, {0, -1}, {-1, -1}, {-2, -1}, {-3, -1}},
}

func (t *cod) generica(m *mapa, tipo int, tpgd bool, ats []at, cx []uint8, saltar *mapa) {
	antes := uint32(0)
	for y := range m.h {
		if tpgd {
			igual := uint32(1)
			for x := range m.w {
				if m.punto(x, y) != m.punto(x, y-1) {
					igual = 0
				}
			}
			t.bit(&cx[[4]int{0x9B25, 0x0795, 0x00E5, 0x0195}[tipo]], igual^antes)
			if antes = igual; igual == 1 {
				continue
			}
		}
		for x := range m.w {
			if saltar != nil && saltar.punto(x, y) != 0 {
				continue
			}
			k := uint32(0)
			for i, p := range figGen[tipo] {
				if p.x == -1000 {
					p = ats[p.y]
				}
				k |= m.punto(x+p.x, y+p.y) << i
			}
			t.bit(&cx[k], m.punto(x, y))
		}
	}
}

func (t *cod) refinar(m, ref *mapa, tipo, dx, dy int, tpgr bool, ats []at, cx []uint8) {
	liso := func(x, y int) (bool, uint32) {
		s := uint32(0)
		for i := range 9 {
			s += ref.punto(x-dx+i%3-1, y-dy+i/3-1)
		}
		return s == 0 || s == 9, s / 9
	}
	antes := uint32(0)
	for y := range m.h {
		ltp := uint32(0)
		if tpgr {
			ltp = 1
			for x := range m.w {
				if l, v := liso(x, y); l && v != m.punto(x, y) {
					ltp = 0
				}
			}
			t.bit(&cx[[2]int{0x100, 0x80}[tipo]], ltp^antes)
			antes = ltp
		}
		for x := range m.w {
			if l, _ := liso(x, y); l && ltp == 1 {
				continue
			}
			k, n := uint32(0), 0
			pon := func(v uint32) { k |= v << n; n++ }
			pon(m.punto(x-1, y))
			pon(m.punto(x+1, y-1))
			pon(m.punto(x, y-1))
			r := func(i, j int) { pon(ref.punto(x-dx+i, y-dy+j)) }
			if tipo == 0 {
				pon(m.punto(x+ats[0].x, y+ats[0].y))
				r(1, 1)
				r(0, 1)
				r(-1, 1)
				r(1, 0)
				r(0, 0)
				r(-1, 0)
				r(1, -1)
				r(0, -1)
				r(ats[1].x, ats[1].y)
			} else {
				pon(m.punto(x-1, y-1))
				r(1, 1)
				r(0, 1)
				r(1, 0)
				r(0, 0)
				r(-1, 0)
				r(0, -1)
			}
			t.bit(&cx[k], m.punto(x, y))
		}
	}
}

// escritor de bits.
type escritor struct {
	b []byte
	n int
}

func (e *escritor) bits(v uint64, n int) {
	for k := n - 1; k >= 0; k-- {
		if e.n&7 == 0 {
			e.b = append(e.b, 0)
		}
		e.b[e.n>>3] |= byte(v>>k&1) << (7 - e.n&7)
		e.n++
	}
}
func (e *escritor) alinear() { e.n = 8 * len(e.b) }
func (e *escritor) octetos(b []byte) {
	e.alinear()
	e.b = append(e.b, b...)
	e.alinear()
}

func (e *escritor) huff(t *tabla, v int, oob bool) {
	for i, l := range t.ls {
		cabe := false
		extra := 0
		switch {
		case oob || l.clase == fuera:
			cabe = oob && l.clase == fuera
		case l.clase == inferior:
			extra = l.base - v
			cabe = extra >= 0
		default:
			extra = v - l.base
			cabe = extra >= 0 && extra < 1<<l.rango
		}
		if cabe {
			e.bits(uint64(t.primero[l.largo])+uint64(i-t.ini[l.largo]), l.largo)
			if !oob {
				e.bits(uint64(extra), l.rango)
			}
			return
		}
	}
	panic("la tabla no tiene ese valor")
}

// emisor escribe los números de texto y diccionarios de las dos maneras.
type emisor struct {
	*cod
	*escritor
	con  bool // con Huffman
	cx   map[string]*ctxEntero
	tabs map[string]*tabla
	id   []uint8
	nID  int
	ids  *tabla
	cxG  []uint8
	cxR  []uint8
}

func nuevoEmisor(huff bool, nID int) *emisor {
	return &emisor{cod: nuevoCod(), escritor: &escritor{}, con: huff, cx: map[string]*ctxEntero{}, tabs: map[string]*tabla{},
		id: make([]uint8, 1<<nID), nID: nID, cxG: make([]uint8, 1<<16), cxR: make([]uint8, 1<<13)}
}

func (e *emisor) num(clase string, v int) { e.numO(clase, v, false) }
func (e *emisor) numO(clase string, v int, oob bool) {
	if e.con {
		e.huff(e.tabs[clase], v, oob)
		return
	}
	if e.cx[clase] == nil {
		e.cx[clase] = &ctxEntero{}
	}
	e.entero(e.cx[clase], v, oob)
}

func (e *emisor) datos() []byte {
	if e.con {
		return e.b2()
	}
	return e.fin()
}
func (e *emisor) b2() []byte { return e.escritor.b }

// puesto es un símbolo colocado: su esquina de arriba a la izquierda y, si va refinado, con qué cambia.
type puesto struct {
	id, x, y int
	nuevo    *mapa // la versión refinada, o nil
	rdx, rdy int
}

func (p puesto) mapa(sims []*mapa) *mapa {
	if p.nuevo != nil {
		return p.nuevo
	}
	return sims[p.id]
}

// texto codifica los puestos y devuelve en qué orden se pintan.
func (e *emisor) texto(p *texto, ps []puesto) []puesto {
	type st struct {
		puesto
		s, t int
	}
	var v []st
	for _, q := range ps {
		m := q.mapa(p.simbolos)
		x, y := q.x, q.y
		if p.esquina >= 2 {
			x += m.w - 1
		}
		if p.esquina&1 == 0 {
			y += m.h - 1
		}
		if p.transpuesta {
			x, y = y, x
		}
		v = append(v, st{q, x, y})
	}
	tiras := 1 << p.logTiras
	piso := func(t int) int { return t >> p.logTiras }
	slices.SortStableFunc(v, func(a, b st) int {
		if d := piso(a.t) - piso(b.t); d != 0 {
			return d
		}
		return a.s - b.s
	})
	e.num("dt", 3) // la primera tira empieza en -3
	tira, primera := -3, 0
	var orden []puesto
	for i := 0; i < len(v); {
		k := piso(v[i].t)
		e.num("dt", k-tira)
		tira = k
		s := 0
		for j := i; ; j++ {
			if j == len(v) || piso(v[j].t) != k {
				e.numO("ds", 0, true)
				i = j
				break
			}
			q := v[j]
			m := q.mapa(p.simbolos)
			largo := m.w - 1
			if p.transpuesta {
				largo = m.h - 1
			}
			antes := p.transpuesta && p.esquina&1 == 0 || !p.transpuesta && p.esquina >= 2
			ini := q.s
			if antes {
				ini -= largo
			}
			if j == i {
				e.num("fs", ini-primera)
				primera = ini
			} else {
				e.num("ds", ini-s-p.masS)
			}
			s = ini + largo
			if tiras > 1 {
				if e.con {
					e.bits(uint64(q.t-k*tiras), int(p.logTiras))
				} else {
					e.num("it", q.t-k*tiras)
				}
			}
			if e.con {
				e.huff(e.ids, q.id, false)
			} else {
				e.identidad(e.id, e.nID, q.id)
			}
			if p.refina {
				r := 0
				if q.nuevo != nil {
					r = 1
				}
				if e.con {
					e.bits(uint64(r), 1)
				} else {
					e.num("ri", r)
				}
				if r == 1 {
					b := p.simbolos[q.id]
					dw, dh := q.nuevo.w-b.w, q.nuevo.h-b.h
					e.num("rdw", dw)
					e.num("rdh", dh)
					e.num("rdx", q.rdx)
					e.num("rdy", q.rdy)
					e.refinado(q.nuevo, b, p.plR, dw>>1+q.rdx, dh>>1+q.rdy, p.atR)
				}
			}
			orden = append(orden, q.puesto)
		}
	}
	return orden
}

// refinado codifica un mapa refinado; con Huffman va aparte, con su tamaño delante.
func (e *emisor) refinado(m, ref *mapa, tipo, dx, dy int, ats []at) {
	if !e.con {
		e.cod.refinar(m, ref, tipo, dx, dy, false, ats, e.cxR)
		return
	}
	c := nuevoCod()
	c.refinar(m, ref, tipo, dx, dy, false, ats, e.cxR)
	d := c.finJusto()
	e.num("rsize", len(d))
	e.octetos(d)
}

// nuevoSim es un símbolo de un diccionario: tal cual, o hecho con otros (agrega).
type nuevoSim struct {
	m     *mapa
	id    int // con uno solo: el que se refina, y su desplazamiento
	dx    int
	dy    int
	junta []puesto // con varios
}

// diccionario codifica los símbolos nuevos, que vienen por alturas crecientes, y qué se exporta.
func (e *emisor) diccionario(p *diccionario, nuevos []nuevoSim, exporta []bool, conMMR bool) {
	todos := slices.Clone(p.entrada)
	alto := 0
	for i := 0; i < len(nuevos); {
		h := nuevos[i].m.h
		e.num("dh", h-alto)
		alto = h
		j, ancho := i, 0
		var juntos []*mapa
		for ; j < len(nuevos) && nuevos[j].m.h == h; j++ {
			n := nuevos[j]
			e.num("dw", n.m.w-ancho)
			ancho = n.m.w
			switch {
			case !p.agrega && p.huff:
				juntos = append(juntos, n.m)
			case !p.agrega:
				e.cod.generica(n.m, p.pl, false, p.ats, e.cxG, nil)
			case len(n.junta) == 0:
				e.num("ai", 1)
				if p.huff {
					e.bits(uint64(n.id), e.nID)
				} else {
					e.identidad(e.id, e.nID, n.id)
				}
				e.num("rdx", n.dx)
				e.num("rdy", n.dy)
				e.refinado(n.m, todos[n.id], p.plR, n.dx, n.dy, p.atR)
			default:
				e.num("ai", len(n.junta))
				t := &texto{refina: true, simbolos: todos, esquina: 1, plR: p.plR, atR: p.atR}
				e.texto(t, n.junta)
			}
			todos = append(todos, n.m)
		}
		e.numO("dw", 0, true)
		if juntos != nil {
			suma := 0
			for _, m := range juntos {
				suma += m.w
			}
			g := nuevoMapa(suma, h)
			x := 0
			for _, m := range juntos {
				pintar(g, m, x, 0, opO)
				x += m.w
			}
			if conMMR {
				d := codMMR(g)
				e.num("bm", len(d))
				e.octetos(d)
			} else {
				e.num("bm", 0)
				e.octetos(g.octetos())
			}
		}
		i = j
	}
	dentro, n := false, 0
	for _, x := range exporta {
		if x != dentro {
			e.num("ex", n)
			n, dentro = 0, x
		}
		n++
	}
	e.num("ex", n)
	if !dentro && len(exporta) > 0 {
		return
	}
}

func (m *mapa) octetos() (o []byte) {
	for y := range m.h {
		for x := 0; x < m.w; x += 8 {
			v := byte(0)
			for i := range 8 {
				v = v<<1 | byte(m.punto(x+i, y))
			}
			o = append(o, v)
		}
	}
	return o
}

func (m *mapa) poner(x, y int, v uint32) {
	if x < 0 || y < 0 || x >= m.w || y >= m.h {
		return
	}
	b := uint64(1) << (63 - x&63)
	m.b[y*m.paso+x>>6] &^= b
	if v != 0 {
		m.b[y*m.paso+x>>6] |= b
	}
}

// pintar es componer, píxel a píxel.
func pintar(m, s *mapa, x, y int, op operador) {
	for j := range s.h {
		for i := range s.w {
			a, b := m.punto(x+i, y+j), s.punto(i, j)
			m.poner(x+i, y+j, [5]uint32{a | b, a & b, a ^ b, a ^ b ^ 1, b}[op])
		}
	}
}

// codMMR codifica en T.6 con las carreras en códigos de T.4.
func codMMR(m *mapa) []byte {
	e := &escritor{}
	pon := func(s string) {
		for _, c := range s {
			e.bits(uint64(c-'0'), 1)
		}
	}
	carrera := func(n int, negro bool) {
		t, r := &t4Blanco, &t4RellenoBlanco
		if negro {
			t, r = &t4Negro, &t4RellenoNegro
		}
		for n >= 2560 {
			pon(t4RellenoExt[len(t4RellenoExt)-1])
			n -= 2560
		}
		if n >= 1792 {
			pon(t4RellenoExt[(n-1792)/64])
			n %= 64
		} else if n >= 64 {
			pon(r[n/64-1])
			n %= 64
		}
		pon(t[n])
	}
	for y := range m.h {
		a0, color := -1, uint32(0)
		cambio := func(fila, x int, c uint32) int { // primer píxel desde x que no es c
			for x < m.w && m.punto(x, fila) == c {
				x++
			}
			return x
		}
		for a0 < m.w {
			a1 := cambio(y, max(a0, 0), color)
			// b1: primer cambio de la fila de arriba a la derecha de a0 hacia el color contrario.
			b1 := a0 + 1
			for b1 < m.w && !(m.punto(b1, y-1) != color && m.punto(b1-1, y-1) == color) {
				b1++
			}
			b2 := cambio(y-1, b1, color^1)
			switch d := a1 - b1; {
			case b2 < a1:
				pon("0001")
				a0 = b2
				continue
			case d >= -3 && d <= 3:
				pon([]string{"0000010", "000010", "010", "1", "011", "000011", "0000011"}[d+3])
				a0 = a1
				color ^= 1
			default:
				a2 := cambio(y, a1, color^1)
				pon("001")
				carrera(a1-max(a0, 0), color == 1)
				carrera(a2-a1, color == 0)
				a0 = a2
			}
		}
	}
	pon("000000000001000000000001")
	return e.b
}

// mezcla de segmentos.
type fichero struct{ b []byte }

func (f *fichero) segmento(num, tipo int, refs []int, datos []byte) {
	f.cabecera(num, tipo, refs, len(datos))
	f.b = append(f.b, datos...)
}

func (f *fichero) cabecera(num, tipo int, refs []int, largo int) {
	f.b = binary.BigEndian.AppendUint32(f.b, uint32(num))
	f.b = append(f.b, byte(tipo))
	if len(refs) <= 4 {
		f.b = append(f.b, byte(len(refs)<<5))
	} else {
		f.b = binary.BigEndian.AppendUint32(f.b, 7<<29|uint32(len(refs)))
		f.b = append(f.b, make([]byte, len(refs)/8+1)...)
	}
	for _, r := range refs {
		switch {
		case num <= 256:
			f.b = append(f.b, byte(r))
		case num <= 65536:
			f.b = binary.BigEndian.AppendUint16(f.b, uint16(r))
		default:
			f.b = binary.BigEndian.AppendUint32(f.b, uint32(r))
		}
	}
	f.b = append(f.b, 1)
	f.b = binary.BigEndian.AppendUint32(f.b, uint32(largo))
}

func (f *fichero) pagina(num, w, h int, negro bool, tira int) {
	b := binary.BigEndian.AppendUint32(nil, uint32(w))
	b = binary.BigEndian.AppendUint32(b, uint32(h))
	b = append(b, make([]byte, 8)...)
	fl := byte(0x40) // las regiones pueden usar otro operador
	if negro {
		fl |= 4
	}
	b = append(b, fl)
	if tira > 0 {
		tira |= 0x8000
	}
	b = binary.BigEndian.AppendUint16(b, uint16(tira))
	f.segmento(num, 48, nil, b)
}

func u16(b []byte, v int) []byte { return binary.BigEndian.AppendUint16(b, uint16(v)) }
func u32(b []byte, v int) []byte { return binary.BigEndian.AppendUint32(b, uint32(v)) }

func cabRegion(w, h, x, y int, op operador) []byte {
	return append(u32(u32(u32(u32(nil, w), h), x), y), byte(op))
}

func conAT(b []byte, ats []at) []byte {
	for _, a := range ats {
		b = append(b, byte(a.x), byte(a.y))
	}
	return b
}

// dibujo hace un mapa con manchas, filas repetidas y algo de ruido.
func dibujo(r *rand.Rand, w, h int) *mapa {
	m := nuevoMapa(w, h)
	for range 2 + w*h/200 {
		x, y, a, b := r.Intn(w), r.Intn(h), 1+r.Intn(1+w/4), 1+r.Intn(1+h/4)
		v := uint32(1)
		if r.Intn(4) == 0 {
			v = 0
		}
		for j := y; j < y+b; j++ {
			for i := x; i < x+a; i++ {
				m.poner(i, j, v)
			}
		}
	}
	for range w * h / 60 {
		m.poner(r.Intn(w), r.Intn(h), uint32(r.Intn(2)))
	}
	return m
}

// parecido da una versión retocada de m, con otras medidas y desplazada (dx, dy).
func parecido(r *rand.Rand, m *mapa, w, h, dx, dy int) *mapa {
	o := nuevoMapa(w, h)
	pintar(o, m, dx, dy, opO)
	for range 1 + w*h/25 {
		o.poner(r.Intn(w), r.Intn(h), uint32(r.Intn(2)))
	}
	return o
}

func largoCod(n int) int { return bits.Len(uint(n - 1)) }
