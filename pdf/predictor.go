package pdf

import (
	"encoding/binary"
	"sync"
)

// Predictores PNG (ISO 15948, 9.2): cada fila lleva delante su filtro y guarda la diferencia con lo que el filtro
// predice a partir del píxel de la izquierda y de la fila de arriba.

// desfiltrar deja en o la fila src, filtrada con tipo; prev es la de arriba ya sin filtrar. o no se pisa con src ni prev.
func desfiltrar(tipo byte, o, src, prev []byte, bpp int) {
	n := len(o)
	src, prev = src[:n], prev[:n]
	k := min(bpp, n)
	switch tipo {
	case 1:
		copy(o[:k], src)
		if bpp == 3 {
			izquierda3(o, src)
			return
		}
		for i := k; i < n; i++ {
			o[i] = src[i] + o[i-bpp]
		}
	case 2:
		i := 0
		const m = 0x7f7f7f7f7f7f7f7f
		for ; i+8 <= n; i += 8 {
			a, b := binary.LittleEndian.Uint64(src[i:]), binary.LittleEndian.Uint64(prev[i:])
			binary.LittleEndian.PutUint64(o[i:], (a&m+b&m)^(a^b)&^m)
		}
		for ; i < n; i++ {
			o[i] = src[i] + prev[i]
		}
	case 3:
		for i := range k {
			o[i] = src[i] + prev[i]>>1
		}
		if bpp == 3 {
			media3(o, src, prev)
			return
		}
		for i := k; i < n; i++ {
			o[i] = src[i] + byte((int(o[i-bpp])+int(prev[i]))>>1)
		}
	case 4:
		for i := range k {
			o[i] = src[i] + prev[i]
		}
		if bpp == 3 {
			paeth3(o, src, prev)
			return
		}
		for i := k; i < n; i++ {
			o[i] = src[i] + byte(paeth(int32(o[i-bpp]), int32(prev[i]), int32(prev[i-bpp])))
		}
	default:
		copy(o, src)
	}
}

// paeth, sin saltos: con datos ruidosos no se predicen.
func paeth(a, b, c int32) int32 {
	pa, pb := b-c, a-c
	pc := pa + pb
	if pa < 0 {
		pa = -pa
	}
	if pb < 0 {
		pb = -pb
	}
	if pc < 0 {
		pc = -pc
	}
	if pb < pa {
		pa, a = pb, b
	}
	if pc < pa {
		a = c
	}
	return a
}

// Con tres octetos por píxel, los tres canales van en registros: son independientes y se hacen a la vez.

func izquierda3(o, src []byte) {
	if len(o) < 3 {
		return
	}
	r, g, b := o[0], o[1], o[2]
	i := 3
	for ; i+3 <= len(o) && i+3 <= len(src); i += 3 {
		s, d := src[i:i+3:i+3], o[i:i+3:i+3]
		r += s[0]
		g += s[1]
		b += s[2]
		d[0], d[1], d[2] = r, g, b
	}
	for ; i < len(o); i++ {
		o[i] = src[i] + o[i-3]
	}
}

func media3(o, src, prev []byte) {
	if len(o) < 3 {
		return
	}
	r, g, b := uint32(o[0]), uint32(o[1]), uint32(o[2])
	i := 3
	for ; i+3 <= len(o) && i+3 <= len(src) && i+3 <= len(prev); i += 3 {
		s, p, d := src[i:i+3:i+3], prev[i:i+3:i+3], o[i:i+3:i+3]
		r = uint32(byte((r+uint32(p[0]))>>1 + uint32(s[0])))
		g = uint32(byte((g+uint32(p[1]))>>1 + uint32(s[1])))
		b = uint32(byte((b+uint32(p[2]))>>1 + uint32(s[2])))
		d[0], d[1], d[2] = byte(r), byte(g), byte(b)
	}
	for ; i < len(o); i++ {
		o[i] = src[i] + byte((int(o[i-3])+int(prev[i]))>>1)
	}
}

func paeth3(o, src, prev []byte) {
	if len(o) < 3 {
		return
	}
	r, g, b := int32(o[0]), int32(o[1]), int32(o[2])
	cr, cg, cb := int32(prev[0]), int32(prev[1]), int32(prev[2])
	i := 3
	for ; i+3 <= len(o) && i+3 <= len(src) && i+3 <= len(prev); i += 3 {
		s, p, d := src[i:i+3:i+3], prev[i:i+3:i+3], o[i:i+3:i+3]
		br, bg, bb := int32(p[0]), int32(p[1]), int32(p[2])
		r = int32(byte(paeth(r, br, cr) + int32(s[0])))
		g = int32(byte(paeth(g, bg, cg) + int32(s[1])))
		b = int32(byte(paeth(b, bb, cb) + int32(s[2])))
		cr, cg, cb = br, bg, bb
		d[0], d[1], d[2] = byte(r), byte(g), byte(b)
	}
	for ; i < len(o); i++ {
		o[i] = src[i] + byte(paeth(int32(o[i-3]), int32(prev[i]), int32(prev[i-3])))
	}
}

// DesfiltroPNG quita el predictor PNG de unas filas que llegan a trozos, en cualquier orden y desde varios hilos (los de
// InflarParalelo). Una fila sin filtro o con el de la izquierda no depende de la anterior, así que cada trozo puede
// empezar en la primera que tenga; las de delante esperan, copiadas, a que esté la fila que les falta. Si se acumula
// demasiado esperando (una imagen sin ninguna de esas filas), espera quien lo trae.
type DesfiltroPNG struct {
	fila, bpp, alto int
	emitir          func(y int, b []byte)

	mu    sync.Mutex
	cond  sync.Cond
	filas map[int]*estadoFila
	pend  int // octetos en espera
	n     int // filas emitidas
	pila  sync.Pool
}

// estadoFila: lo que hay que recordar de una fila mientras no está todo hecho.
type estadoFila struct {
	trozos  []byte // la fila con su filtro, si llega partida
	hay     int
	arriba  *[]byte // la fila anterior, ya sin filtrar
	espera  []byte  // filas seguidas, desde esta, que esperan a la anterior
	noUsada bool    // no necesita la anterior
}

var maxEsperaPNG = 256 << 20

// NuevoDesfiltroPNG: filas de fila octetos (sin contar el del filtro) y bpp octetos por píxel. emitir recibe cada fila,
// desde varios hilos y en cualquier orden, y no puede quedarse con b.
func NuevoDesfiltroPNG(fila, bpp, alto int, emitir func(y int, b []byte)) *DesfiltroPNG {
	p := &DesfiltroPNG{fila: fila, bpp: bpp, alto: alto, emitir: emitir, filas: map[int]*estadoFila{}}
	p.cond.L = &p.mu
	p.pila.New = func() any { b := make([]byte, fila); return &b }
	return p
}

// Completo dice si ya han salido todas las filas.
func (p *DesfiltroPNG) Completo() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n == p.alto
}

// estado de la fila y, con p.mu cogido.
func (p *DesfiltroPNG) estado(y int) *estadoFila {
	e := p.filas[y]
	if e == nil {
		e = &estadoFila{}
		p.filas[y] = e
	}
	return e
}

// Poner recibe los octetos [off, off+len(b)) de los datos. No se queda con b ni lo cambia.
func (p *DesfiltroPNG) Poner(off int64, b []byte) {
	if len(b) == 0 {
		return
	}
	paso := p.fila + 1
	y, ini := int(off/int64(paso)), int(off%int64(paso))
	if ini > 0 {
		k := min(len(b), paso-ini)
		p.parte(y, ini, b[:k])
		b = b[k:]
		y++
	}
	if n := min(len(b)/paso, p.alto-y); n > 0 {
		p.seguidas(y, b[:n*paso])
		b = b[n*paso:]
		y += n
	}
	if len(b) > 0 {
		p.parte(y, 0, b[:min(len(b), paso)])
	}
}

// parte: un trozo de una fila que llega partida.
func (p *DesfiltroPNG) parte(y, ini int, b []byte) {
	if y >= p.alto {
		return
	}
	p.mu.Lock()
	e := p.estado(y)
	if e.trozos == nil {
		e.trozos = make([]byte, p.fila+1)
	}
	t := e.trozos
	p.mu.Unlock()
	copy(t[ini:], b)
	p.mu.Lock()
	e.hay += len(b)
	entera := e.hay == len(t)
	if entera {
		e.trozos = nil
	}
	p.mu.Unlock()
	if entera {
		p.seguidas(y, t)
	}
}

// seguidas: filas enteras seguidas desde la y.
func (p *DesfiltroPNG) seguidas(y int, b []byte) {
	paso := p.fila + 1
	var arriba *[]byte
	if suelta := y == 0 || !usaArriba(b[0]); suelta {
		p.mu.Lock()
		if e := p.estado(y); y == 0 {
			delete(p.filas, y)
		} else if e.arriba != nil { // ya estaba, y no hace falta
			p.pila.Put(e.arriba)
			delete(p.filas, y)
		} else {
			e.noUsada = true
		}
		p.mu.Unlock()
	} else {
		k := paso // hasta la primera que no dependa de la de arriba
		for k < len(b) && usaArriba(b[k]) {
			k += paso
		}
		p.mu.Lock()
		e := p.estado(y)
		for e.arriba == nil && p.pend+k > maxEsperaPNG {
			p.cond.Wait()
		}
		if e.arriba == nil {
			e.espera = append([]byte(nil), b[:k]...)
			p.pend += k
			y += k / paso
			if b = b[k:]; len(b) > 0 {
				p.estado(y).noUsada = true
			}
		} else {
			arriba = e.arriba
			delete(p.filas, y)
		}
		p.mu.Unlock()
	}
	for len(b) > 0 {
		n := len(b) / paso
		arriba = p.hacer(y, b, arriba)
		y += n
		if y >= p.alto {
			p.pila.Put(arriba)
			return
		}
		// ¿Hay filas esperando a la última?
		p.mu.Lock()
		e := p.estado(y)
		b = e.espera
		switch {
		case b != nil:
			p.pend -= len(b)
			delete(p.filas, y)
		case e.noUsada:
			p.pila.Put(arriba)
			delete(p.filas, y)
		default:
			e.arriba = arriba
		}
		p.cond.Broadcast()
		p.mu.Unlock()
	}
}

func usaArriba(tipo byte) bool { return tipo >= 2 && tipo <= 4 }

// hacer quita el filtro de las filas de b y las emite. arriba es la anterior, o nil si la primera no la usa (o es la
// primera de la imagen). Devuelve la última.
func (p *DesfiltroPNG) hacer(y int, b []byte, arriba *[]byte) *[]byte {
	paso := p.fila + 1
	n := len(b) / paso
	if arriba == nil {
		arriba = p.pila.Get().(*[]byte)
		clear(*arriba)
	}
	o := p.pila.Get().(*[]byte)
	for i := range n {
		f := b[i*paso : (i+1)*paso]
		desfiltrar(f[0], *o, f[1:], *arriba, p.bpp)
		p.emitir(y+i, *o)
		arriba, o = o, arriba
	}
	p.pila.Put(o)
	p.mu.Lock()
	p.n += n
	p.mu.Unlock()
	return arriba
}
