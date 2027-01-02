package render

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"sync/atomic"
)

// Programas de las fuentes TrueType.
//
// Las instrucciones de una TrueType ajustan los contornos a la rejilla de una pantalla de pocos píxeles, y a la
// resolución de hoy no hacen falta. Salvo en algunas fuentes chinas: guardan cada trazo una vez, en cualquier sitio y de
// cualquier largo, y es el programa del carácter el que lo coloca y lo estira. Sin ejecutarlo salen trazos sueltos.
//
// Se nota en que el programa común (fpgm) es enorme, porque es el que sabe hacer trazos: decenas de KB, y en las demás no
// llega a cuatro. En esas se ejecutan los glifos a tantos píxeles como unidades tiene la fuente, donde ajustar a la rejilla
// no cambia nada, y se rehace con lo que sale.

var errTT = errors.New("programa TrueType no válido")

const (
	maxPasosGlifo  = 1 << 20
	maxPasosFuente = 1 << 27 // entre todos los glifos de una
	maxPasosDoc    = 1 << 29 // entre todas las fuentes de un documento
	maxPilaTT      = 1 << 14
	maxGlyf        = 1 << 28
	minMontadora   = 16 << 10 // octetos de fpgm
)

type vecTT struct{ x, y float64 }

func (a vecTT) por(b vecTT) float64 { return a.x*b.x + a.y*b.y }

// unitario da v con longitud 1 en 2.14, o el eje x si no tiene.
func (v vecTT) unitario() vecTT {
	l := math.Hypot(v.x, v.y)
	if l == 0 {
		return vecTT{1, 0}
	}
	return vecTT{math.Round(v.x/l*16384) / 16384, math.Round(v.y/l*16384) / 16384}
}

func (v vecTT) girado() vecTT { return vecTT{-v.y, v.x} }

// zonaTT son puntos en 26.6: donde están y donde estaban.
type zonaTT struct {
	act, ori []vecTT
	toca     []uint8 // 1: movido en x; 2: en y
	curva    []bool
	fin      []int // último punto de cada contorno
}

func (z *zonaTT) copia() zonaTT {
	return zonaTT{slices.Clone(z.act), slices.Clone(z.ori), slices.Clone(z.toca), slices.Clone(z.curva), slices.Clone(z.fin)}
}

// estadoTT es el estado gráfico.
type estadoTT struct {
	pv, fv, dv       vecTT // proyección, libertad y proyección sobre los puntos de antes
	rp, zp           [3]int
	vuelta           int
	minimo           int
	corte            int
	corteUno, uno    int
	voltea           bool
	base, paso       int
	per, fase, umbal float64 // redondeo; per 0: no se redondea
	control          int
}

var estadoTTInicial = estadoTT{pv: vecTT{1, 0}, fv: vecTT{1, 0}, dv: vecTT{1, 0}, zp: [3]int{1, 1, 1}, vuelta: 1, minimo: 64,
	corte: 68, voltea: true, base: 9, paso: 3, per: 64, umbal: 32}

// maquinaTT ejecuta los programas de una fuente.
type maquinaTT struct {
	escalado bool // alguna pieza lleva el desplazamiento escalado, que sfnt no mira
	t        tablasTT
	ppem     int
	fun      map[int][]byte
	ins      map[int][]byte
	cvt      []int
	mem      map[int]int
	crep     zonaTT // la zona 0
	gl       zonaTT
	e, prep  estadoTT
	pila     []int
	pasos    int
	fijas    bool // ya no se definen funciones: las comparten los hilos
}

// abrirMaquinaTT ejecuta fpgm y prep. nil si la fuente no trae programas o no valen.
func abrirMaquinaTT(t tablasTT) *maquinaTT {
	be := binary.BigEndian
	maxp, head := t["maxp"], t["head"]
	if len(maxp) < 32 || len(head) < 52 || len(t["fpgm"]) == 0 || len(t["glyf"]) == 0 {
		return nil
	}
	m := &maquinaTT{t: t, ppem: int(be.Uint16(head[18:])), fun: map[int][]byte{}, ins: map[int][]byte{}, mem: map[int]int{}}
	if m.ppem < 16 {
		return nil
	}
	cvt := t["cvt "]
	for i := 0; i+2 <= len(cvt); i += 2 {
		m.cvt = append(m.cvt, 64*int(int16(be.Uint16(cvt[i:]))))
	}
	n := int(be.Uint16(maxp[16:])) + 4
	m.crep = zonaTT{act: make([]vecTT, n), ori: make([]vecTT, n), toca: make([]uint8, n), curva: make([]bool, n)}
	m.e = estadoTTInicial
	m.pasos = maxPasosGlifo
	if m.ejecutar(t["fpgm"], 0) != nil {
		return nil
	}
	m.e, m.pila = estadoTTInicial, m.pila[:0]
	if m.ejecutar(t["prep"], 0) != nil || m.e.control&1 != 0 {
		return nil
	}
	m.prep = estadoTTInicial
	if m.e.control&2 == 0 {
		m.prep = m.e
		i := &estadoTTInicial
		m.prep.pv, m.prep.fv, m.prep.dv, m.prep.rp, m.prep.zp, m.prep.vuelta = i.pv, i.fv, i.dv, i.rp, i.zp, 1
	}
	return m
}

// copia para ejecutar un glifo sin que lo que escriba llegue a los demás.
func (m *maquinaTT) copia() *maquinaTT {
	c := *m
	c.cvt = slices.Clone(m.cvt)
	c.mem = make(map[int]int, len(m.mem))
	for k, v := range m.mem {
		c.mem[k] = v
	}
	c.crep = m.crep.copia()
	c.pila, c.fijas = nil, true
	c.pasos = maxPasosGlifo
	return &c
}

// ---------------------------------------------------------------- glifos

// datosGlifo son los octetos del glifo g en glyf; nil si está vacío.
func (t tablasTT) datosGlifo(g int) []byte {
	be := binary.BigEndian
	glyf, loca := t["glyf"], t["loca"]
	if g < 0 || len(t["head"]) < 52 {
		return nil
	}
	var a, b int
	if be.Uint16(t["head"][50:]) != 0 {
		if 4*g+8 > len(loca) {
			return nil
		}
		a, b = int(be.Uint32(loca[4*g:])), int(be.Uint32(loca[4*g+4:]))
	} else {
		if 2*g+4 > len(loca) {
			return nil
		}
		a, b = 2*int(be.Uint16(loca[2*g:])), 2*int(be.Uint16(loca[2*g+2:]))
	}
	if a+10 > b || b > len(glyf) {
		return nil
	}
	return glyf[a:b]
}

// fantasmas son los cuatro puntos de más de un glifo: origen y avance, en horizontal y en vertical.
func (m *maquinaTT) fantasmas(g int, d []byte) [4]vecTT {
	be := binary.BigEndian
	hhea, hmtx := m.t["hhea"], m.t["hmtx"]
	av, lsb, xmin := 0, 0, int(int16(be.Uint16(d[2:])))
	if len(hhea) >= 36 {
		if n := int(be.Uint16(hhea[34:])); n > 0 && 4*n <= len(hmtx) {
			k := min(g, n-1)
			av, lsb = int(be.Uint16(hmtx[4*k:])), int(int16(be.Uint16(hmtx[4*k+2:])))
			if o := 4*n + 2*(g-n); g >= n && o+2 <= len(hmtx) {
				lsb = int(int16(be.Uint16(hmtx[o:])))
			}
		}
	}
	x := float64(64 * (xmin - lsb))
	return [4]vecTT{{x, 0}, {x + float64(64*av), 0}, {}, {}}
}

// glifo ejecuta el glifo g, con sus piezas, y deja sus puntos y sus fantasmas.
func (m *maquinaTT) glifo(g, hondo int) (z zonaTT, fan [4]vecTT, err error) {
	be := binary.BigEndian
	d := m.t.datosGlifo(g)
	if d == nil {
		return z, fan, nil
	}
	if m.pasos -= 16; hondo > 6 || m.pasos < 0 {
		return z, fan, errTT
	}
	fan = m.fantasmas(g, d)
	var prog []byte
	nc := int(int16(be.Uint16(d)))
	if nc >= 0 {
		if z, prog, err = puntosTT(d, nc); err != nil {
			return z, fan, err
		}
		m.gastar(4 * len(z.act)) // muchos glifos pueden ser los mismos octetos
	} else {
		mas := true
		i := 10
		fl := 0
		for mas {
			if i+4 > len(d) {
				return z, fan, errTT
			}
			fl = int(be.Uint16(d[i:]))
			h := int(be.Uint16(d[i+2:]))
			i += 4
			largo := 2
			if fl&1 != 0 {
				largo = 4
			}
			matriz := 0
			switch {
			case fl&8 != 0:
				matriz = 1
			case fl&0x40 != 0:
				matriz = 2
			case fl&0x80 != 0:
				matriz = 4
			}
			if i+largo+2*matriz > len(d) {
				return z, fan, errTT
			}
			var a1, a2 int
			switch {
			case fl&3 == 3:
				a1, a2 = int(int16(be.Uint16(d[i:]))), int(int16(be.Uint16(d[i+2:])))
			case fl&1 != 0:
				a1, a2 = int(be.Uint16(d[i:])), int(be.Uint16(d[i+2:]))
			case fl&2 != 0:
				a1, a2 = int(int8(d[i])), int(int8(d[i+1]))
			default:
				a1, a2 = int(d[i]), int(d[i+1])
			}
			i += largo
			k := [4]float64{1, 0, 0, 1}
			f := func(j int) float64 { return float64(int16(be.Uint16(d[i+2*j:]))) / 16384 }
			switch matriz {
			case 1:
				k[0], k[3] = f(0), f(0)
			case 2:
				k[0], k[3] = f(0), f(1)
			case 4:
				k = [4]float64{f(0), f(1), f(2), f(3)}
			}
			i += 2 * matriz
			p, fp, err := m.glifo(h, hondo+1)
			if err != nil {
				return z, fan, err
			}
			if len(z.act)+len(p.act) > 1<<15 {
				return z, fan, errTT
			}
			if fl&0x200 != 0 {
				fan = fp
			}
			if matriz != 0 {
				for j, v := range p.act {
					p.act[j] = vecTT{math.Round(v.x*k[0] + v.y*k[2]), math.Round(v.x*k[1] + v.y*k[3])}
				}
			}
			var q vecTT
			if fl&2 != 0 {
				q = vecTT{float64(64 * a1), float64(64 * a2)}
				if fl&0x800 != 0 && matriz != 0 {
					// Con una matriz inclinada la norma no es clara; así lo hacen los demás lectores.
					q.x, q.y = math.Round(q.x*math.Hypot(k[0], k[2])), math.Round(q.y*math.Hypot(k[1], k[3]))
					m.escalado = true
				}
			} else {
				if a1 >= len(z.act) || a2 >= len(p.act) {
					return z, fan, errTT
				}
				q = vecTT{z.act[a1].x - p.act[a2].x, z.act[a1].y - p.act[a2].y}
			}
			n := len(z.act)
			for j := range p.act {
				z.act = append(z.act, vecTT{p.act[j].x + q.x, p.act[j].y + q.y})
			}
			z.curva = append(z.curva, p.curva...)
			for _, u := range p.fin {
				z.fin = append(z.fin, u+n)
			}
			mas = fl&0x20 != 0
		}
		if fl&0x100 != 0 && i+2 <= len(d) {
			n := int(be.Uint16(d[i:]))
			if i+2+n > len(d) {
				return z, fan, errTT
			}
			prog = d[i+2 : i+2+n]
		}
	}
	if len(prog) == 0 || m.fun == nil {
		return z, fan, nil
	}
	n := len(z.act)
	z.act = append(z.act, fan[:]...)
	z.curva = append(z.curva, true, true, true, true)
	z.ori = slices.Clone(z.act)
	z.toca = make([]uint8, n+4)
	m.gl, m.e, m.pila = z, m.prep, m.pila[:0]
	if err := m.ejecutar(prog, 0); err != nil {
		return z, fan, err
	}
	z = m.gl
	copy(fan[:], z.act[n:])
	z.act, z.curva = z.act[:n], z.curva[:n]
	return z, fan, nil
}

// puntosTT lee un glifo simple y su programa.
func puntosTT(d []byte, nc int) (z zonaTT, prog []byte, err error) {
	be := binary.BigEndian
	if nc == 0 {
		return z, nil, nil
	}
	i := 10 + 2*nc
	if i+2 > len(d) {
		return z, nil, errTT
	}
	ant := -1
	for k := range nc {
		f := int(be.Uint16(d[10+2*k:]))
		if f < ant {
			return z, nil, errTT
		}
		z.fin = append(z.fin, f)
		ant = f
	}
	n := ant + 1
	li := int(be.Uint16(d[i:]))
	i += 2
	if i+li > len(d) || n > 1<<15 {
		return z, nil, errTT
	}
	prog = d[i : i+li]
	i += li
	marcas := make([]byte, 0, n)
	for len(marcas) < n {
		if i >= len(d) {
			return z, nil, errTT
		}
		f, r := d[i], 1
		i++
		if f&8 != 0 {
			if i >= len(d) {
				return z, nil, errTT
			}
			r += int(d[i])
			i++
		}
		for ; r > 0 && len(marcas) < n; r-- {
			marcas = append(marcas, f)
		}
	}
	z.act, z.curva = make([]vecTT, n), make([]bool, n)
	for eje := range 2 {
		corto, igual := byte(2)<<eje, byte(16)<<eje
		v := 0
		for k, f := range marcas {
			switch {
			case f&corto != 0:
				if i >= len(d) {
					return z, nil, errTT
				}
				if f&igual != 0 {
					v += int(d[i])
				} else {
					v -= int(d[i])
				}
				i++
			case f&igual == 0:
				if i+2 > len(d) {
					return z, nil, errTT
				}
				v += int(int16(be.Uint16(d[i:])))
				i += 2
			}
			if eje == 0 {
				z.act[k].x = float64(64 * v)
				z.curva[k] = f&1 != 0
			} else {
				z.act[k].y = float64(64 * v)
			}
		}
	}
	return z, prog, nil
}

// escribirTT pone en out el glifo simple z, sin programa.
func escribirTT(out []byte, z *zonaTT, dx float64) []byte {
	be := binary.BigEndian
	n := len(z.act)
	xs, ys := make([]int, n), make([]int, n)
	x0, y0, x1, y1 := math.MaxInt16, math.MaxInt16, math.MinInt16, math.MinInt16
	en := func(v float64) int { return int(recortar(math.Round(v/64), -16000, 16000)) }
	for i, p := range z.act {
		xs[i], ys[i] = en(p.x+dx), en(p.y)
		x0, y0, x1, y1 = min(x0, xs[i]), min(y0, ys[i]), max(x1, xs[i]), max(y1, ys[i])
	}
	for _, v := range []int{len(z.fin), x0, y0, x1, y1} {
		out = be.AppendUint16(out, uint16(int16(v)))
	}
	for _, f := range z.fin {
		out = be.AppendUint16(out, uint16(f))
	}
	out = append(out, 0, 0)
	for _, c := range z.curva {
		b := byte(0)
		if c {
			b = 1
		}
		out = append(out, b)
	}
	for _, vs := range [][]int{xs, ys} {
		ant := 0
		for _, v := range vs {
			out = be.AppendUint16(out, uint16(int16(v-ant)))
			ant = v
		}
	}
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	return out
}

// montar devuelve las tablas con los glifos ya ejecutados si la fuente es de las que los monta su programa, o nil.
// dados son los pasos que llevan todas las del documento, que puede traer miles (nil: no se cuentan).
func (t tablasTT) montar(dados *atomic.Int64) tablasTT {
	if len(t["fpgm"]) < minMontadora || dados != nil && dados.Load() > maxPasosDoc {
		return nil
	}
	m := abrirMaquinaTT(t)
	if m == nil {
		if dados != nil {
			dados.Add(maxPasosGlifo)
		}
		return nil
	}
	be := binary.BigEndian
	ng := int(be.Uint16(t["maxp"][4:]))
	var hay []int
	for g := range ng {
		if t.datosGlifo(g) != nil {
			hay = append(hay, g)
		}
	}
	if len(hay) == 0 {
		return nil
	}
	hechos := make([][]byte, len(hay))
	paralelo(0, len(hay), umbralParalelo, func(a, b int) {
		pasos := maxPasosFuente / len(hay) * (b - a)
		for k := a; k < b && pasos > 0 && (dados == nil || dados.Load() <= maxPasosDoc); k++ {
			g := hay[k]
			c := m.copia()
			z, fan, err := c.glifo(g, 0)
			n := maxPasosGlifo - c.pasos + len(m.crep.act) + len(m.cvt)/8 + 4*len(m.mem)
			pasos -= n
			if dados != nil {
				dados.Add(int64(n))
			}
			if err == nil && len(z.fin) > 0 {
				hechos[k] = escribirTT(nil, &z, -fan[0].x) // desde el origen que deja
			}
		}
	})
	var glyf []byte
	loca := make([]byte, 4*(ng+1))
	k := 0
	for g := range ng {
		be.PutUint32(loca[4*g:], uint32(len(glyf)))
		if k == len(hay) || hay[k] != g {
			continue
		}
		d := hechos[k]
		if k++; d == nil {
			d = t.datosGlifo(g)
		}
		if len(glyf)+len(d) > maxGlyf {
			return nil // muchos glifos en los mismos octetos: por separado no caben
		}
		glyf = append(glyf, d...)
		glyf = append(glyf, make([]byte, -len(glyf)&3)...)
	}
	be.PutUint32(loca[4*ng:], uint32(len(glyf)))
	r := tablasTT{}
	for n, b := range t {
		r[n] = b
	}
	r["glyf"], r["loca"], r["head"] = glyf, loca, slices.Clone(t["head"])
	be.PutUint16(r["head"][50:], 1)
	return r
}

// ---------------------------------------------------------------- instrucciones

func (m *maquinaTT) mete(v int) { m.pila = append(m.pila, int(int32(v))) }

func (m *maquinaTT) meteSi(b bool) {
	if b {
		m.mete(1)
	} else {
		m.mete(0)
	}
}

// saca da lo último de la pila; de una vacía, cero, como casi todos los intérpretes.
func (m *maquinaTT) saca() int {
	n := len(m.pila)
	if n == 0 {
		return 0
	}
	v := m.pila[n-1]
	m.pila = m.pila[:n-1]
	return v
}

func (m *maquinaTT) zona(i int) *zonaTT {
	if m.e.zp[i] == 0 {
		return &m.crep
	}
	return &m.gl
}

// punto da la zona y el punto, y si existe.
func (m *maquinaTT) punto(zp, i int) (*zonaTT, bool) {
	z := m.zona(zp)
	return z, i >= 0 && i < len(z.act)
}

func (m *maquinaTT) proy(v vecTT) int    { return int(math.Round(v.por(m.e.pv))) }
func (m *maquinaTT) proyOri(v vecTT) int { return int(math.Round(v.por(m.e.dv))) }

func resta(a, b vecTT) vecTT { return vecTT{a.x - b.x, a.y - b.y} }

// mover lleva el punto i por el vector de libertad hasta que su proyección cambie en d.
func (m *maquinaTT) mover(z *zonaTT, i, d int) {
	f := m.e.fv
	k := f.por(m.e.pv)
	if math.Abs(k) < 1.0/16 {
		k = 1
	}
	if f.x != 0 {
		z.act[i].x += math.Round(float64(d) * f.x / k)
		z.toca[i] |= 1
	}
	if f.y != 0 {
		z.act[i].y += math.Round(float64(d) * f.y / k)
		z.toca[i] |= 2
	}
}

func (m *maquinaTT) redondear(v int) int {
	e := &m.e
	if e.per == 0 {
		return v
	}
	x := math.Abs(float64(v))
	r := math.Floor((x-e.fase+e.umbal)/e.per)*e.per + e.fase
	if r < 0 {
		r = e.fase
	}
	if v < 0 {
		r = -r
	}
	return int(math.Round(r))
}

func (m *maquinaTT) valorCVT(i int) int {
	if i < 0 || i >= len(m.cvt) {
		return 0
	}
	return m.cvt[i]
}

// largoTT: lo que ocupa la instrucción de p[i], con sus datos.
func largoTT(p []byte, i int) int {
	switch o := p[i]; {
	case (o == 0x40 || o == 0x41) && i+1 >= len(p):
		return 2 // cortada
	case o == 0x40:
		return 2 + int(p[i+1])
	case o == 0x41:
		return 2 + 2*int(p[i+1])
	case o >= 0xB0 && o <= 0xB7:
		return 2 + int(o-0xB0)
	case o >= 0xB8 && o <= 0xBF:
		return 3 + 2*int(o-0xB8)
	}
	return 1
}

// saltarSi devuelve dónde sigue el programa tras un IF que no se cumple (o tras el ELSE de uno que sí).
func saltarSi(p []byte, i int, hastaElse bool) int {
	for hondo := 0; i < len(p); i += largoTT(p, i) {
		switch p[i] {
		case 0x58:
			hondo++
		case 0x1B:
			if hondo == 0 && hastaElse {
				return i + 1
			}
		case 0x59:
			if hondo == 0 {
				return i + 1
			}
			hondo--
		}
	}
	return i
}

func (m *maquinaTT) ejecutar(p []byte, hondo int) error {
	if m.prep.control&1 != 0 && hondo == 0 {
		return nil
	}
	if hondo > 64 {
		return errTT
	}
	e := &m.e
	for i := 0; i < len(p); {
		if m.pasos--; m.pasos < 0 || len(m.pila) > maxPilaTT {
			return errTT
		}
		o := p[i]
		sig := i + largoTT(p, i)
		if sig > len(p) {
			return errTT
		}
		switch {
		case o == 0x40 || o >= 0xB0 && o <= 0xB7:
			d := p[i+1 : sig]
			if o == 0x40 {
				d = d[1:]
			}
			m.gastar(len(d) / 8)
			for _, b := range d {
				m.mete(int(b))
			}
		case o == 0x41 || o >= 0xB8 && o <= 0xBF:
			d := p[i+1 : sig]
			if o == 0x41 {
				d = d[1:]
			}
			m.gastar(len(d) / 16)
			for ; len(d) >= 2; d = d[2:] {
				m.mete(int(int16(binary.BigEndian.Uint16(d))))
			}
		case o >= 0xE0:
			m.mirp(o)
		case o >= 0xC0:
			m.mdrp(o)
		case o <= 0x05: // SVTCA, SPVTCA, SFVTCA
			v := vecTT{0, 1}
			if o&1 != 0 {
				v = vecTT{1, 0}
			}
			if o < 4 {
				e.pv, e.dv = v, v
			}
			if o < 2 || o >= 4 {
				e.fv = v
			}
		case o <= 0x09: // SPVTL, SFVTL
			a, b := m.saca(), m.saca()
			z2, ok2 := m.punto(2, a)
			z1, ok1 := m.punto(1, b)
			if !ok1 || !ok2 {
				break
			}
			v := resta(z1.act[b], z2.act[a]).unitario()
			if o&1 != 0 {
				v = v.girado()
			}
			if o < 8 {
				e.pv, e.dv = v, v
			} else {
				e.fv = v
			}
		case o == 0x0A || o == 0x0B: // SPVFS, SFVFS
			y, x := m.saca(), m.saca()
			v := vecTT{float64(int16(x)), float64(int16(y))}.unitario()
			if o == 0x0A {
				e.pv, e.dv = v, v
			} else {
				e.fv = v
			}
		case o == 0x0C || o == 0x0D: // GPV, GFV
			v := e.pv
			if o == 0x0D {
				v = e.fv
			}
			m.mete(int(v.x * 16384))
			m.mete(int(v.y * 16384))
		case o == 0x0E:
			e.fv = e.pv
		case o == 0x0F:
			m.isect()
		case o >= 0x10 && o <= 0x12:
			e.rp[o-0x10] = m.saca()
		case o >= 0x13 && o <= 0x16: // SZP0..2, SZPS
			v := m.saca()
			if v != 0 && v != 1 {
				return errTT
			}
			if o == 0x16 {
				e.zp = [3]int{v, v, v}
			} else {
				e.zp[o-0x13] = v
			}
		case o == 0x17:
			if e.vuelta = m.saca(); e.vuelta < 0 {
				return errTT
			}
		case o == 0x18:
			e.per, e.fase, e.umbal = 64, 0, 32
		case o == 0x19:
			e.per, e.fase, e.umbal = 64, 32, 32
		case o == 0x3D:
			e.per, e.fase, e.umbal = 32, 0, 16
		case o == 0x7A:
			e.per = 0
		case o == 0x7C:
			e.per, e.fase, e.umbal = 64, 0, 63
		case o == 0x7D:
			e.per, e.fase, e.umbal = 64, 0, 0
		case o == 0x76 || o == 0x77: // SROUND, S45ROUND
			v := m.saca()
			per := 64.0
			if o == 0x77 {
				per = 64 * math.Sqrt2 / 2
			}
			switch v >> 6 & 3 {
			case 0:
				per /= 2
			case 2:
				per *= 2
			}
			e.per, e.fase = per, per*float64(v>>4&3)/4
			if v&15 == 0 {
				e.umbal = per - 1
			} else {
				e.umbal = per * float64(v&15-4) / 8
			}
		case o == 0x1A:
			e.minimo = m.saca()
		case o == 0x1B:
			sig = saltarSi(p, i+1, false)
			m.pasos -= (sig - i) / 8
		case o == 0x1C || o == 0x78 || o == 0x79: // JMPR, JROT, JROF
			ok := true
			if o != 0x1C {
				ok = (m.saca() != 0) == (o == 0x78)
			}
			if d := m.saca(); ok {
				if sig = i + d; d == 0 || sig < 0 || sig > len(p) {
					return errTT
				}
			}
		case o == 0x1D:
			e.corte = m.saca()
		case o == 0x1E:
			e.corteUno = m.saca()
		case o == 0x1F:
			e.uno = 64 * m.saca()
		case o == 0x20:
			v := m.saca()
			m.mete(v)
			m.mete(v)
		case o == 0x21:
			m.saca()
		case o == 0x22:
			m.pila = m.pila[:0]
		case o == 0x23:
			a, b := m.saca(), m.saca()
			m.mete(a)
			m.mete(b)
		case o == 0x24:
			m.mete(len(m.pila))
		case o == 0x25 || o == 0x26: // CINDEX, MINDEX
			k := len(m.pila) - 1
			k -= m.saca()
			if k < 0 || k >= len(m.pila) {
				return errTT
			}
			v := m.pila[k]
			if o == 0x26 {
				m.pasos -= (len(m.pila) - k) / 64
				m.pila = slices.Delete(m.pila, k, k+1)
			}
			m.mete(v)
		case o == 0x27: // ALIGNPTS
			a, b := m.saca(), m.saca()
			z1, ok1 := m.punto(1, a)
			z0, ok0 := m.punto(0, b)
			if ok0 && ok1 {
				d := m.proy(resta(z0.act[b], z1.act[a])) / 2
				m.mover(z1, a, d)
				m.mover(z0, b, -d)
			}
		case o == 0x29: // UTP
			a := m.saca()
			if z, ok := m.punto(0, a); ok {
				if e.fv.x != 0 {
					z.toca[a] &^= 1
				}
				if e.fv.y != 0 {
					z.toca[a] &^= 2
				}
			}
		case o == 0x2A || o == 0x2B: // LOOPCALL, CALL
			f, n := m.fun[m.saca()], 1
			if o == 0x2A {
				n = m.saca()
			}
			if f == nil {
				return errTT
			}
			for ; n > 0; n-- {
				if err := m.ejecutar(f, hondo+1); err != nil {
					return err
				}
				if m.pasos--; m.pasos < 0 {
					return errTT
				}
			}
		case o == 0x2C || o == 0x89: // FDEF, IDEF
			n, j := m.saca(), i+1
			for j < len(p) && p[j] != 0x2D {
				j += largoTT(p, j)
			}
			if j >= len(p) || m.fijas {
				return errTT
			}
			m.pasos -= (j - i) / 8
			if o == 0x2C {
				m.fun[n] = p[i+1 : j]
			} else {
				m.ins[n] = p[i+1 : j]
			}
			sig = j + 1
		case o == 0x2D:
			return nil
		case o == 0x2E || o == 0x2F: // MDAP
			a := m.saca()
			if z, ok := m.punto(0, a); ok {
				d := 0
				if o&1 != 0 {
					v := m.proy(z.act[a])
					d = m.redondear(v) - v
				}
				m.mover(z, a, d)
			}
			e.rp[0], e.rp[1] = a, a
		case o == 0x30 || o == 0x31:
			m.iup(int(o & 1))
		case o >= 0x32 && o <= 0x37:
			m.desplazar(o)
		case o == 0x38: // SHPIX
			d := float64(m.saca())
			for range m.vueltas() {
				a := m.saca()
				if z, ok := m.punto(2, a); ok {
					m.llevar(z, a, vecTT{math.Round(d * e.fv.x), math.Round(d * e.fv.y)}, true)
				}
			}
		case o == 0x39:
			m.ip()
		case o == 0x3A || o == 0x3B: // MSIRP
			d, a := m.saca(), m.saca()
			z1, ok1 := m.punto(1, a)
			z0, ok0 := m.punto(0, e.rp[0])
			if ok0 && ok1 {
				if e.zp[1] == 0 {
					z1.ori[a] = z0.ori[e.rp[0]]
					z1.ori[a].x += math.Round(float64(d) * e.fv.x)
					z1.ori[a].y += math.Round(float64(d) * e.fv.y)
					z1.act[a] = z1.ori[a]
				}
				m.mover(z1, a, d-m.proy(resta(z1.act[a], z0.act[e.rp[0]])))
			}
			e.rp[1], e.rp[2] = e.rp[0], a
			if o&1 != 0 {
				e.rp[0] = a
			}
		case o == 0x3C: // ALIGNRP
			z0, ok0 := m.punto(0, e.rp[0])
			for range m.vueltas() {
				a := m.saca()
				if z1, ok := m.punto(1, a); ok && ok0 {
					m.mover(z1, a, -m.proy(resta(z1.act[a], z0.act[e.rp[0]])))
				}
			}
		case o == 0x3E || o == 0x3F: // MIAP
			v, a := m.valorCVT(m.saca()), m.saca()
			if z, ok := m.punto(0, a); ok {
				if e.zp[0] == 0 {
					z.ori[a] = vecTT{math.Round(float64(v) * e.fv.x), math.Round(float64(v) * e.fv.y)}
					z.act[a] = z.ori[a]
				}
				x := m.proy(z.act[a])
				if o&1 != 0 {
					if absI(v-x) > e.corte {
						v = x
					}
					v = m.redondear(v)
				}
				m.mover(z, a, v-x)
			}
			e.rp[0], e.rp[1] = a, a
		case o == 0x42:
			v := m.saca()
			if k := m.saca(); len(m.mem) < 1<<16 {
				m.mem[k] = v
			}
		case o == 0x43:
			m.mete(m.mem[m.saca()])
		case o == 0x44 || o == 0x70: // WCVTP, WCVTF
			v, k := m.saca(), m.saca()
			if o == 0x70 {
				v *= 64
			}
			if k >= 0 && k < len(m.cvt) {
				m.cvt[k] = v
			}
		case o == 0x45:
			m.mete(m.valorCVT(m.saca()))
		case o == 0x46 || o == 0x47: // GC
			a := m.saca()
			z, ok := m.punto(2, a)
			switch {
			case !ok:
				m.mete(0)
			case o == 0x46:
				m.mete(m.proy(z.act[a]))
			default:
				m.mete(m.proyOri(z.ori[a]))
			}
		case o == 0x48: // SCFS
			v, a := m.saca(), m.saca()
			if z, ok := m.punto(2, a); ok {
				m.mover(z, a, v-m.proy(z.act[a]))
				if e.zp[2] == 0 {
					z.ori[a] = z.act[a]
				}
			}
		case o == 0x49 || o == 0x4A: // MD
			a, b := m.saca(), m.saca()
			z1, ok1 := m.punto(1, a)
			z0, ok0 := m.punto(0, b)
			switch {
			case !ok0 || !ok1:
				m.mete(0)
			case o == 0x49:
				m.mete(m.proy(resta(z0.act[b], z1.act[a])))
			default:
				m.mete(m.proyOri(resta(z0.ori[b], z1.ori[a])))
			}
		case o == 0x4B || o == 0x4C: // MPPEM, MPS
			m.mete(m.ppem)
		case o == 0x4D:
			e.voltea = true
		case o == 0x4E:
			e.voltea = false
		case o == 0x4F:
			return errTT
		case o >= 0x50 && o <= 0x55 || o == 0x5A || o == 0x5B || o >= 0x60 && o <= 0x63 || o == 0x8B || o == 0x8C:
			b, a := m.saca(), m.saca()
			switch o {
			case 0x50:
				m.meteSi(a < b)
			case 0x51:
				m.meteSi(a <= b)
			case 0x52:
				m.meteSi(a > b)
			case 0x53:
				m.meteSi(a >= b)
			case 0x54:
				m.meteSi(a == b)
			case 0x55:
				m.meteSi(a != b)
			case 0x5A:
				m.meteSi(a != 0 && b != 0)
			case 0x5B:
				m.meteSi(a != 0 || b != 0)
			case 0x60:
				m.mete(a + b)
			case 0x61:
				m.mete(a - b)
			case 0x62:
				if b == 0 {
					return errTT
				}
				m.mete(a * 64 / b)
			case 0x63:
				m.mete(int(math.Round(float64(a) * float64(b) / 64)))
			case 0x8B:
				m.mete(max(a, b))
			case 0x8C:
				m.mete(min(a, b))
			}
		case o == 0x56 || o == 0x57: // ODD, EVEN
			m.meteSi((m.redondear(m.saca())&127 == 64) == (o == 0x56))
		case o == 0x58:
			if m.saca() == 0 {
				sig = saltarSi(p, i+1, true)
				m.pasos -= (sig - i) / 8
			}
		case o == 0x59:
		case o == 0x5C:
			m.meteSi(m.saca() == 0)
		case o == 0x5D || o == 0x71 || o == 0x72 || o >= 0x73 && o <= 0x75:
			m.delta(o)
		case o == 0x5E:
			e.base = m.saca()
		case o == 0x5F:
			if e.paso = m.saca(); e.paso < 0 || e.paso > 6 {
				return errTT
			}
		case o == 0x64:
			m.mete(absI(m.saca()))
		case o == 0x65:
			m.mete(-m.saca())
		case o == 0x66:
			m.mete(m.saca() &^ 63)
		case o == 0x67:
			m.mete((m.saca() + 63) &^ 63)
		case o >= 0x68 && o <= 0x6B:
			m.mete(m.redondear(m.saca()))
		case o >= 0x6C && o <= 0x6F: // NROUND: sin compensación, nada
		case o == 0x7E || o == 0x7F || o == 0x85 || o == 0x8D: // SANGW, AA, SCANCTRL, SCANTYPE
			m.saca()
		case o == 0x80: // FLIPPT
			for range m.vueltas() {
				if a := m.saca(); a >= 0 && a < len(m.gl.curva) {
					m.gl.curva[a] = !m.gl.curva[a]
				}
			}
		case o == 0x81 || o == 0x82: // FLIPRGON, FLIPRGOFF
			b, a := min(m.saca(), len(m.gl.curva)-1), max(m.saca(), 0)
			m.gastar(b - a)
			for ; a <= b; a++ {
				m.gl.curva[a] = o == 0x81
			}
		case o == 0x86 || o == 0x87: // SDPVTL
			a, b := m.saca(), m.saca()
			z2, ok2 := m.punto(2, a)
			z1, ok1 := m.punto(1, b)
			if ok1 && ok2 {
				e.dv = resta(z1.ori[b], z2.ori[a]).unitario()
				e.pv = resta(z1.act[b], z2.act[a]).unitario()
				if o&1 != 0 {
					e.dv, e.pv = e.dv.girado(), e.pv.girado()
				}
			}
		case o == 0x88: // GETINFO: la versión 35, la del intérprete clásico, sin estirar ni girar
			if m.saca()&1 != 0 {
				m.mete(35)
			} else {
				m.mete(0)
			}
		case o == 0x8A: // ROLL
			a, b, c := m.saca(), m.saca(), m.saca()
			m.mete(b)
			m.mete(a)
			m.mete(c)
		case o == 0x8E: // INSTCTRL
			s, v := m.saca(), m.saca()
			if s == 1 || s == 2 {
				e.control &^= s
				if v != 0 {
					e.control |= s
				}
			}
		default:
			f := m.ins[int(o)]
			if f == nil {
				return errTT
			}
			if err := m.ejecutar(f, hondo+1); err != nil {
				return err
			}
		}
		i = sig
	}
	return nil
}

func absI(v int) int { return max(v, -v) }

// gastar apunta el trabajo de una instrucción que recorre n cosas. Nunca devuelve pasos: un programa que los ganara no
// acabaría nunca. Y recorrer nada también cuesta (un contorno vacío, por ejemplo: puede haber miles).
func (m *maquinaTT) gastar(n int) { m.pasos -= max(n, 1) }

// vueltas gasta el contador de repeticiones: cuántos puntos saca de la pila la instrucción.
func (m *maquinaTT) vueltas() int {
	n := min(m.e.vuelta, len(m.pila))
	m.e.vuelta = 1
	m.pasos -= n
	return n
}

// llevar desplaza un punto en los ejes por los que hay libertad.
func (m *maquinaTT) llevar(z *zonaTT, a int, d vecTT, toca bool) {
	if m.e.fv.x != 0 {
		z.act[a].x += d.x
		if toca {
			z.toca[a] |= 1
		}
	}
	if m.e.fv.y != 0 {
		z.act[a].y += d.y
		if toca {
			z.toca[a] |= 2
		}
	}
}

func (m *maquinaTT) isect() {
	var q [5]int
	for i := range q {
		q[i] = m.saca()
	}
	z0, ok0 := m.punto(0, q[0])
	z0b, ok1 := m.punto(0, q[1])
	z1, ok2 := m.punto(1, q[2])
	z1b, ok3 := m.punto(1, q[3])
	z, ok4 := m.punto(2, q[4])
	if !ok0 || !ok1 || !ok2 || !ok3 || !ok4 {
		return
	}
	b1, b0, a1, a0 := z0.act[q[0]], z0b.act[q[1]], z1.act[q[2]], z1b.act[q[3]]
	da, db, d := resta(a1, a0), resta(b1, b0), resta(b0, a0)
	p := vecTT{math.Round((a0.x + a1.x + b0.x + b1.x) / 4), math.Round((a0.y + a1.y + b0.y + b1.y) / 4)}
	if det := da.x*db.y - da.y*db.x; math.Abs(det)*19 > math.Abs(da.por(db)) { // si no, son casi paralelas
		k := (d.x*db.y - d.y*db.x) / det
		p = vecTT{math.Round(a0.x + k*da.x), math.Round(a0.y + k*da.y)}
	}
	z.act[q[4]] = p
	z.toca[q[4]] |= 3
}

func (m *maquinaTT) mdrp(o byte) {
	e := &m.e
	a := m.saca()
	z1, ok1 := m.punto(1, a)
	z0, ok0 := m.punto(0, e.rp[0])
	if ok0 && ok1 {
		d := m.proyOri(resta(z1.ori[a], z0.ori[e.rp[0]]))
		if absI(absI(d)-e.uno) < e.corteUno {
			d = signoTT(d) * e.uno
		}
		r := d
		if o&4 != 0 {
			r = m.redondear(d)
		}
		if o&8 != 0 {
			r = alMenos(r, d, e.minimo)
		}
		m.mover(z1, a, r-m.proy(resta(z1.act[a], z0.act[e.rp[0]])))
	}
	e.rp[1], e.rp[2] = e.rp[0], a
	if o&16 != 0 {
		e.rp[0] = a
	}
}

func signoTT(v int) int {
	if v < 0 {
		return -1
	}
	return 1
}

// alMenos da r, que sale de redondear d, con el signo de d y sin bajar del mínimo.
func alMenos(r, d, minimo int) int {
	if d >= 0 {
		return max(r, minimo)
	}
	return min(r, -minimo)
}

func (m *maquinaTT) mirp(o byte) {
	e := &m.e
	v, a := m.valorCVT(m.saca()), m.saca()
	z1, ok1 := m.punto(1, a)
	z0, ok0 := m.punto(0, e.rp[0])
	if ok0 && ok1 {
		r0 := e.rp[0]
		if absI(absI(v)-e.uno) < e.corteUno {
			v = signoTT(v) * e.uno
		}
		if e.zp[1] == 0 {
			z1.ori[a] = z0.ori[r0]
			z1.ori[a].x += math.Round(float64(v) * e.fv.x)
			z1.ori[a].y += math.Round(float64(v) * e.fv.y)
			z1.act[a] = z1.ori[a]
		}
		d := m.proyOri(resta(z1.ori[a], z0.ori[r0]))
		if e.voltea && d^v < 0 {
			v = -v
		}
		if o&4 != 0 {
			if e.zp[0] == e.zp[1] && absI(v-d) > e.corte {
				v = d
			}
			v = m.redondear(v)
		}
		if o&8 != 0 {
			v = alMenos(v, d, e.minimo)
		}
		m.mover(z1, a, v-m.proy(resta(z1.act[a], z0.act[r0])))
	}
	e.rp[1], e.rp[2] = e.rp[0], a
	if o&16 != 0 {
		e.rp[0] = a
	}
}

// desplazar: SHP, SHC y SHZ mueven un punto, un contorno o una zona lo que se movió el punto de referencia.
func (m *maquinaTT) desplazar(o byte) {
	e := &m.e
	zr, r := 1, e.rp[2]
	if o&1 != 0 {
		zr, r = 0, e.rp[1]
	}
	z, ok := m.punto(zr, r)
	var d vecTT
	if ok {
		k := e.fv.por(e.pv)
		if math.Abs(k) < 1.0/16 {
			k = 1
		}
		v := float64(m.proy(resta(z.act[r], z.ori[r])))
		d = vecTT{math.Round(v * e.fv.x / k), math.Round(v * e.fv.y / k)}
	}
	if o < 0x34 {
		for range m.vueltas() {
			a := m.saca()
			if z2, ok2 := m.punto(2, a); ok && ok2 {
				m.llevar(z2, a, d, true)
			}
		}
		return
	}
	c := m.saca()
	z2 := m.zona(2)
	a, b := 0, len(z2.act)
	if o < 0x36 {
		if c < 0 || c >= len(z2.fin) {
			return
		}
		if c > 0 {
			a = z2.fin[c-1] + 1
		}
		b = z2.fin[c] + 1
	} else if z2 == &m.gl {
		b = max(b-4, 0) // sin los fantasmas; en prep no hay ni eso
	}
	if !ok {
		return
	}
	m.gastar(b - a)
	for i := a; i < b; i++ {
		if z != z2 || i != r {
			m.llevar(z2, i, d, o < 0x36)
		}
	}
}

func (m *maquinaTT) ip() {
	e := &m.e
	z0, ok0 := m.punto(0, e.rp[1])
	z1, ok1 := m.punto(1, e.rp[2])
	ok := ok0 && ok1
	var antes, ahora int
	if ok {
		antes = m.proyOri(resta(z1.ori[e.rp[2]], z0.ori[e.rp[1]]))
		ahora = m.proy(resta(z1.act[e.rp[2]], z0.act[e.rp[1]]))
	}
	for range m.vueltas() {
		a := m.saca()
		z, okp := m.punto(2, a)
		if !ok || !okp {
			continue
		}
		d := m.proyOri(resta(z.ori[a], z0.ori[e.rp[1]]))
		n := d
		if antes != 0 {
			n = int(math.Round(float64(d) * float64(ahora) / float64(antes)))
		}
		m.mover(z, a, n-m.proy(resta(z.act[a], z0.act[e.rp[1]])))
	}
}

func (m *maquinaTT) delta(o byte) {
	e := &m.e
	salto := map[byte]int{0x5D: 0, 0x71: 16, 0x72: 32, 0x73: 0, 0x74: 16, 0x75: 32}[o]
	n := min(m.saca(), len(m.pila)/2)
	m.gastar(n)
	for range n {
		a, arg := m.saca(), m.saca()
		if m.ppem != e.base+salto+arg>>4&15 {
			continue
		}
		d := arg&15 - 8
		if d >= 0 {
			d++
		}
		d *= 64 >> e.paso
		if o >= 0x73 {
			if a >= 0 && a < len(m.cvt) {
				m.cvt[a] += d
			}
		} else if z, ok := m.punto(0, a); ok {
			m.mover(z, a, d)
		}
	}
}

// iup recoloca los puntos sin tocar de cada contorno entre los que sí se han movido. eje: 1 es x, 0 es y.
func (m *maquinaTT) iup(eje int) {
	z := &m.gl
	marca := uint8(2)
	de := func(v *vecTT) *float64 { return &v.y }
	if eje == 1 {
		marca = 1
		de = func(v *vecTT) *float64 { return &v.x }
	}
	ini := 0
	for _, fin := range z.fin {
		n := fin + 1 - ini
		pri := -1
		for i := ini; i <= fin; i++ {
			if z.toca[i]&marca != 0 {
				pri = i
				break
			}
		}
		m.gastar(n)
		if pri < 0 {
			ini = fin + 1
			continue
		}
		entre := func(a, b, r, s int) { // los puntos de a a b, que están entre los tocados r y s
			or, os := *de(&z.ori[r]), *de(&z.ori[s])
			ar, as := *de(&z.act[r]), *de(&z.act[s])
			if or > os {
				or, os, ar, as = os, or, as, ar
			}
			for i := a; i <= b; i++ {
				v := *de(&z.ori[i])
				switch {
				case v <= or:
					v += ar - or
				case v >= os:
					v += as - os
				default:
					v = ar + math.Round((v-or)*(as-ar)/(os-or))
				}
				*de(&z.act[i]) = v
			}
		}
		ult := pri
		for i := pri + 1; i <= fin; i++ {
			if z.toca[i]&marca != 0 {
				entre(ult+1, i-1, ult, i)
				ult = i
			}
		}
		entre(ult+1, fin, ult, pri)
		entre(ini, pri-1, ult, pri)
		ini = fin + 1
	}
}
