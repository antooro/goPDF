// Package jbig2 decodifica imágenes JBIG2 (ITU-T T.88, ISO 14492) tal como van dentro de un PDF: segmentos sueltos,
// sin cabecera de fichero, con los comunes en un flujo aparte.
package jbig2

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
)

var (
	errMal = errors.New("jbig2: datos no válidos")
	errFin = errors.New("jbig2: datos cortados")
)

const (
	maxLado  = 1 << 20
	maxJunto = 1 << 26 // de la fila de símbolos de un diccionario: son muchos, uno al lado de otro
	maxGasto = 600e6   // trabajo que se admite por imagen, en píxeles aritméticos: un A0 a 600 ppp
)

// Imagen es el resultado: un bit por píxel, 1 = negro, el píxel de la izquierda en el bit de más peso; Paso palabras
// por fila, con ceros al final.
type Imagen struct {
	W, H, Paso int
	B          []uint64
}

type segmento struct {
	num, tipo, largo int
	refs             []int
	datos            []byte
	indefinido       bool // no decía cuánto ocupa
}

// hecho es lo que deja un segmento para los que se refieren a él.
type hecho struct {
	simbolos *lista
	patrones []*mapa
	tabla    *tabla
	region   *mapa
	dicc     bool
	cxG, cxR []uint8
}

type deco struct {
	hechos map[int]*hecho
	pag    *mapa
	alto   int  // tope de filas de una página sin alto declarado
	crece  bool // la página no dice cuántas filas tiene
	negro  bool // color de fondo
	gasto  int
}

func (q *deco) gastar(n int) {
	if q.gasto += n; q.gasto > maxGasto {
		panic(errMal)
	}
}

// cabe comprueba las medidas de un mapa antes de hacerlo.
func (q *deco) cabe(w, h int) { q.cabeHasta(w, h, maxLado) }

func (q *deco) cabeHasta(w, h, ancho int) {
	if w < 0 || h < 0 || w > ancho || h > maxLado {
		panic(errMal)
	}
	q.gastar((w+63)&^63*h/16 + 64)
}

// Lo que cuesta decodificar w x h píxeles de cada manera. Los adaptables fuera de su sitio van por el camino lento.
func (q *deco) gastarGenerica(w, h, tipo int, ats []at) {
	n := w * h
	for i, a := range ats {
		if a != plantillas[tipo].ats[i] {
			n += 2 * w * h
		}
	}
	q.gastar(n)
}

func (q *deco) gastarRefinar(w, h int) { q.gastar(4 * w * h) }

// Decodificar lee la página que hay en datos, con los segmentos comunes de globales (puede ser nil). alto es el de la
// imagen del PDF, por si la página no lo dice. Con datos malos o cortados da lo que haya podido leer, y un error solo si
// no hay página.
func Decodificar(datos, globales []byte, alto int) (*Imagen, error) {
	q := &deco{hechos: map[int]*hecho{}, alto: alto}
	var err error
	for _, d := range [][]byte{globales, datos} {
		if e := protegido(func() { q.flujo(d) }); e != nil {
			err = e
		}
	}
	if q.pag == nil {
		if err == nil {
			err = errFin
		}
		return nil, err
	}
	return &Imagen{q.pag.w, q.pag.h, q.pag.paso, q.pag.b}, nil
}

func protegido(f func()) (err error) {
	defer func() {
		switch e := recover().(type) {
		case nil:
		case runtime.Error:
			err = fmt.Errorf("jbig2: %v", e)
		case error:
			err = e
		default:
			panic(e)
		}
	}()
	f()
	return nil
}

// maxSegmentos: ceros, por ejemplo, son segmentos vacíos de 11 octetos, uno tras otro.
const maxSegmentos = 1 << 18

func (q *deco) flujo(d []byte) {
	if bytes.HasPrefix(d, []byte("\x97JB2\r\n\x1a\n")) && len(d) > 13 { // un fichero entero, que no debería ser
		if d[8]&2 == 0 {
			d = d[4:]
		}
		d = d[9:]
	}
	l := &lector{d: d}
	var ultimo error
	for n := 0; len(l.resto()) >= 11 && n < maxSegmentos; n++ {
		s := leerCabecera(l)
		resto := l.resto()
		if s.largo == 0xFFFFFFFF {
			s.indefinido, s.largo = true, largoDesconocido(s.tipo, resto)
		}
		s.datos = resto[:min(s.largo, len(resto))]
		l.p += 8 * len(s.datos)
		if s.tipo == 51 || s.tipo == 49 {
			break
		}
		// Un segmento malo no impide leer los demás.
		if e := protegido(func() { q.segmento(s) }); e != nil {
			ultimo = e
			if q.gasto > maxGasto {
				break
			}
		}
	}
	if ultimo != nil {
		panic(ultimo)
	}
}

func leerCabecera(l *lector) *segmento {
	s := &segmento{num: l.u32()}
	f := l.u8()
	s.tipo = f & 63
	n := l.u8()
	if n >>= 5; n == 7 {
		l.p -= 8
		n = l.u32() & 0x1FFFFFFF
		l.tomar(n/8 + 1)
	}
	if n > len(l.d) {
		panic(errMal)
	}
	for range n {
		switch {
		case s.num <= 256:
			s.refs = append(s.refs, l.u8())
		case s.num <= 65536:
			s.refs = append(s.refs, l.u16())
		default:
			s.refs = append(s.refs, l.u32())
		}
	}
	if f&0x40 != 0 {
		l.u32()
	} else {
		l.u8()
	}
	s.largo = l.u32()
	return s
}

// largoDesconocido busca el final de una región genérica que no dice cuánto ocupa (7.2.7).
func largoDesconocido(tipo int, d []byte) int {
	if (tipo == 38 || tipo == 36 || tipo == 39) && len(d) > 18 {
		marca := []byte{0xFF, 0xAC}
		if d[17]&1 != 0 {
			marca = []byte{0, 0}
		}
		if k := bytes.Index(d[18:], marca); k >= 0 {
			return 18 + k + 6
		}
	}
	return len(d)
}

// region es la cabecera común de las regiones (7.4.1).
type region struct {
	w, h, x, y int
	op         operador
}

func (q *deco) leerRegion(l *lector) (r region) {
	r.w, r.h, r.x, r.y = l.u32(), l.u32(), l.s32(), l.s32()
	r.op = operador(min(l.u8()&7, int(opPone)))
	return r
}

func leerAT(l *lector, n int) (as []at) {
	for range n {
		x := l.s8()
		as = append(as, at{x, l.s8()})
	}
	return as
}

// comoRegion decodifica con f una región y la pinta en la página o, si es intermedia, la guarda.
func (q *deco) comoRegion(s *segmento, r region, f func() *mapa) {
	m := f()
	if s.tipo&3 == 0 { // 4, 20, 36, 40: intermedias
		q.hechos[s.num] = &hecho{region: m}
		return
	}
	q.pintar(m, r)
}

func (q *deco) pintar(m *mapa, r region) {
	if q.pag == nil {
		panic(errMal)
	}
	if q.crece && r.y+m.h > q.pag.h && r.y >= 0 {
		q.crecer(r.y + m.h)
	}
	q.pag.componer(m, r.x, r.y, r.op)
}

func (q *deco) crecer(h int) {
	if q.alto > 0 {
		h = min(h, q.alto)
	}
	if h <= q.pag.h {
		return
	}
	q.cabe(q.pag.w, h-q.pag.h)
	n := make([]uint64, h*q.pag.paso)
	if q.negro {
		for i := range n {
			n[i] = ^uint64(0)
		}
	}
	copy(n, q.pag.b)
	q.pag.b, q.pag.h = n, h
	q.pag.recortar()
}

func (q *deco) segmento(s *segmento) {
	l := &lector{d: s.datos}
	switch s.tipo {
	case 0:
		q.simbolos(s, l)
	case 4, 6, 7:
		q.texto(s, l)
	case 16:
		q.patrones(s, l)
	case 20, 22, 23:
		q.semitono(s, l)
	case 36, 38, 39:
		q.generica(s, l)
	case 40, 42, 43:
		q.refinada(s, l)
	case 48:
		q.pagina(l)
	case 50:
		if q.crece && q.pag != nil {
			q.crecer(l.u32() + 1)
		}
	case 53:
		q.hechos[s.num] = &hecho{tabla: leerTabla(l)}
	}
}

func (q *deco) pagina(l *lector) {
	if q.pag != nil {
		panic(errMal) // una imagen de PDF es una sola página
	}
	w, h := l.u32(), l.u32()
	l.tomar(8)
	f := l.u8()
	l.u16()
	q.negro = f&4 != 0
	if h == 0xFFFFFFFF {
		q.crece, h = true, 0
	}
	q.cabe(w, h)
	q.pag = nuevoMapa(w, h)
	if q.negro {
		q.pag.llenar()
	}
}

func (q *deco) generica(s *segmento, l *lector) {
	r := q.leerRegion(l)
	f := l.u8()
	pl := f >> 1 & 3
	if f&1 == 0 && pl == 0 && f&16 != 0 {
		panic(errMal) // plantilla extendida de doce píxeles, de una enmienda que nadie usa
	}
	if s.indefinido && len(s.datos) > 22 { // el número de filas de verdad va detrás
		fin := &lector{d: s.datos[len(s.datos)-4:]}
		r.h = min(r.h, fin.u32())
	}
	q.cabe(r.w, r.h)
	q.comoRegion(s, r, func() *mapa {
		if f&1 != 0 {
			m, _ := mmr(l.resto(), r.w, r.h)
			return m
		}
		as := leerAT(l, len(plantillas[pl].ats))
		q.gastarGenerica(r.w, r.h, pl, as)
		return nuevoArit(l.resto()).generica(r.w, r.h, pl, f&8 != 0, as, make([]uint8, 1<<16), nil)
	})
}

func (q *deco) refinada(s *segmento, l *lector) {
	r := q.leerRegion(l)
	f := l.u8()
	var as []at
	if f&1 == 0 {
		as = leerAT(l, 2)
	}
	q.cabe(r.w, r.h)
	var ref *mapa
	for _, k := range s.refs {
		if h := q.hechos[k]; h != nil && h.region != nil {
			ref = h.region
		}
	}
	q.gastarRefinar(r.w, r.h)
	dx, dy := 0, 0
	if ref == nil {
		if ref = q.pag; ref == nil {
			panic(errMal)
		}
		dx, dy = -r.x, -r.y
	}
	q.comoRegion(s, r, func() *mapa {
		return nuevoArit(l.resto()).refinar(r.w, r.h, f&1, ref, dx, dy, f&2 != 0, as, make([]uint8, 1<<13))
	})
}

// propias reparte las tablas de Huffman a las que se refiere un segmento, en orden.
type propias struct{ ts []*tabla }

func (q *deco) propias(s *segmento) *propias {
	p := &propias{}
	for _, k := range s.refs {
		if h := q.hechos[k]; h != nil && h.tabla != nil {
			p.ts = append(p.ts, h.tabla)
		}
	}
	return p
}

// elegir da la tabla de la norma número de[v], o la siguiente propia si v es la última opción.
func (p *propias) elegir(v, propia int, de ...int) *tabla {
	if v == propia {
		if len(p.ts) == 0 {
			panic(errMal)
		}
		t := p.ts[0]
		p.ts = p.ts[1:]
		return t
	}
	if v >= len(de) {
		panic(errMal)
	}
	return normas[de[v]]
}

func (q *deco) simbolosDe(s *segmento) *lista {
	var ls []*lista
	for _, k := range s.refs {
		if h := q.hechos[k]; h != nil && h.simbolos != nil {
			ls = append(ls, h.simbolos)
		}
	}
	l := juntar(ls)
	q.gastar(len(ls) + len(l.hoja))
	return l
}

func (q *deco) simbolos(s *segmento, l *lector) {
	f := l.u16()
	p := diccionario{huff: f&1 != 0, agrega: f&2 != 0, pl: f >> 10 & 3, plR: f >> 12 & 1}
	if p.huff {
		ts := q.propias(s)
		p.dh = ts.elegir(f>>2&3, 3, 4, 5)
		p.dw = ts.elegir(f>>4&3, 3, 2, 3)
		p.bm = ts.elegir(f>>6&1, 1, 1)
		p.inst = ts.elegir(f>>7&1, 1, 1)
	} else {
		p.ats = leerAT(l, len(plantillas[p.pl].ats))
	}
	if p.agrega && p.plR == 0 {
		p.atR = leerAT(l, 2)
	}
	p.salen, p.nuevos = l.u32(), l.u32()
	if p.nuevos > 1<<22 {
		panic(errMal)
	}
	p.previos = q.simbolosDe(s)
	h := &hecho{dicc: true}
	if f&0x100 != 0 { // los contextos siguen donde los dejó el último diccionario
		for _, k := range s.refs {
			if a := q.hechos[k]; a != nil && a.dicc {
				h.cxG, h.cxR = bytes.Clone(a.cxG), bytes.Clone(a.cxR)
			}
		}
	}
	if h.cxG == nil {
		h.cxG = make([]uint8, 1<<16)
	}
	if h.cxR == nil {
		h.cxR = make([]uint8, 1<<13)
	}
	h.simbolos = p.decodificar(q, l.resto(), h.cxG, h.cxR)
	if f&0x200 == 0 {
		h.cxG, h.cxR = nil, nil
	}
	q.hechos[s.num] = h
}

func (q *deco) texto(s *segmento, l *lector) {
	r := q.leerRegion(l)
	f := l.u16()
	p := texto{huff: f&1 != 0, refina: f&2 != 0, w: r.w, h: r.h, logTiras: uint(f >> 2 & 3), esquina: f >> 4 & 3,
		transpuesta: f&64 != 0, op: operador(f >> 7 & 3), defecto: f&512 != 0, masS: int(int8(f>>10&31<<3)) >> 3, plR: f >> 15 & 1}
	hf := 0
	if p.huff {
		hf = l.u16()
	}
	if p.refina && p.plR == 0 {
		p.atR = leerAT(l, 2)
	}
	p.n = l.u32()
	p.previos = q.simbolosDe(s)
	q.cabe(r.w, r.h)
	p.largoID = techoLog(p.previos.n)
	var t *arit
	if p.huff {
		ts := q.propias(s)
		p.fs = ts.elegir(hf&3, 3, 6, 7)
		p.ds = ts.elegir(hf>>2&3, 3, 8, 9, 10)
		p.dt = ts.elegir(hf>>4&3, 3, 11, 12, 13)
		p.rdw = ts.elegir(hf>>6&3, 3, 14, 15)
		p.rdh = ts.elegir(hf>>8&3, 3, 14, 15)
		p.rdx = ts.elegir(hf>>10&3, 3, 14, 15)
		p.rdy = ts.elegir(hf>>12&3, 3, 14, 15)
		p.rsize = ts.elegir(hf>>14&1, 1, 1)
		q.gastar(p.previos.n)
		p.ids = leerIDs(l, p.previos.n)
	} else {
		t = nuevoArit(l.resto())
	}
	q.comoRegion(s, r, func() *mapa {
		m := nuevoMapa(r.w, r.h)
		if p.defecto {
			m.llenar()
		}
		// Si se corta a medias, vale lo que ya se ha pintado.
		if err := protegido(func() {
			p.decodificar(q, m, t, l, nuevoCtxTexto(p.largoID), make([]uint8, 1<<13))
		}); err != nil && q.gasto > maxGasto {
			panic(err)
		}
		return m
	})
}

// leerIDs lee los códigos de Huffman de los símbolos (7.4.3.1.7).
func leerIDs(l *lector, n int) *tabla {
	ls := make([]linea, 35)
	for i := range ls {
		ls[i] = linea{largo: int(l.bits(4)), base: i}
	}
	t := nuevaTabla(ls)
	ls = make([]linea, 0, n)
	for len(ls) < n {
		v, largo, veces := t.valor(l), 0, 1
		switch {
		case v < 32:
			largo = v
		case v == 32:
			if len(ls) == 0 {
				panic(errMal)
			}
			largo, veces = ls[len(ls)-1].largo, 3+int(l.bits(2))
		case v == 33:
			veces = 3 + int(l.bits(3))
		default:
			veces = 11 + int(l.bits(7))
		}
		for ; veces > 0 && len(ls) < n; veces-- {
			ls = append(ls, linea{largo: largo, base: len(ls)})
		}
	}
	l.alinear()
	return nuevaTabla(ls)
}

func (q *deco) patrones(s *segmento, l *lector) {
	f := l.u8()
	w, h := l.u8(), l.u8()
	n := l.u32() + 1
	if w == 0 || h == 0 || n > maxLado {
		panic(errMal)
	}
	q.gastar(3*n*w*h + 64*n)
	var m *mapa
	if pl := f >> 1 & 3; f&1 != 0 {
		m, _ = mmr(l.resto(), n*w, h)
	} else {
		as := append([]at{{-w, 0}}, plantillas[pl].ats[1:]...)
		m = nuevoArit(l.resto()).generica(n*w, h, pl, false, as, make([]uint8, 1<<16), nil)
	}
	e := &hecho{}
	for i := range n {
		e.patrones = append(e.patrones, m.cortar(i*w, w))
	}
	q.hechos[s.num] = e
}

func (q *deco) semitono(s *segmento, l *lector) {
	r := q.leerRegion(l)
	f := l.u8()
	gw, gh, gx, gy := l.u32(), l.u32(), l.s32(), l.s32()
	rx, ry := l.u16(), l.u16()
	var pats []*mapa
	for _, k := range s.refs {
		if h := q.hechos[k]; h != nil && h.patrones != nil {
			pats = h.patrones
		}
	}
	if len(pats) == 0 {
		panic(errMal)
	}
	q.cabe(r.w, r.h)
	planos := techoLog(len(pats))
	q.cabe(gw, gh*max(1, planos))
	pw, ph := pats[0].w, pats[0].h
	q.gastar(gw * gh * (8 + ph + 4*planos))
	donde := func(m, n int) (int, int) { return (gx + m*ry + n*rx) >> 8, (gy + m*rx - n*ry) >> 8 }
	q.comoRegion(s, r, func() *mapa {
		o := nuevoMapa(r.w, r.h)
		if f&128 != 0 {
			o.llenar()
		}
		var saltar *mapa
		if f&8 != 0 {
			saltar = nuevoMapa(gw, gh)
			for m := range gh {
				for n := range gw {
					if x, y := donde(m, n); x+pw <= 0 || x >= r.w || y+ph <= 0 || y >= r.h {
						saltar.fila(m)[n>>6] |= 1 << (63 - uint(n)&63)
					}
				}
			}
		}
		// El índice de cada celda va en planos de bits con código Gray, del alto al bajo (anexo C).
		gris := make([]uint32, gw*gh)
		var t *arit
		pl := f >> 1 & 3
		as := append([]at{}, plantillas[pl].ats...)
		cx := make([]uint8, 1<<16)
		d := l.resto()
		if f&1 == 0 {
			t = nuevoArit(d)
		}
		var antes *mapa
		for range planos {
			var p *mapa
			if t == nil {
				var usados int
				p, usados = mmr(d, gw, gh)
				d = d[usados:]
			} else {
				p = t.generica(gw, gh, pl, false, as, cx, saltar)
			}
			if antes != nil {
				for i := range p.b {
					p.b[i] ^= antes.b[i]
				}
			}
			for y := range gh {
				f, g := p.fila(y), gris[y*gw:(y+1)*gw]
				for x := range g {
					g[x] = g[x]<<1 | uint32(f[x>>6]>>(63-uint(x)&63))&1
				}
			}
			antes = p
		}
		op := operador(min(f>>4&7, int(opPone)))
		for m := range gh {
			for n := range gw {
				x, y := donde(m, n)
				o.componer(pats[min(int(gris[m*gw+n]), len(pats)-1)], x, y, op)
			}
		}
		return o
	})
}
