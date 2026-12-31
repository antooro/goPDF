package jbig2

// ctxTexto son los contextos aritméticos de una región de texto.
type ctxTexto struct {
	dt, fs, ds, it, ri, rdw, rdh, rdx, rdy ctxEntero
	id                                     []uint8
	idLargo                                map[int]*uint8 // si serían demasiados
}

// maxLargoID: con más bits, los contextos de los números de símbolo se hacen según se usan.
const maxLargoID = 20

func nuevoCtxTexto(largoID int) *ctxTexto {
	if largoID > maxLargoID {
		return &ctxTexto{idLargo: map[int]*uint8{}}
	}
	return &ctxTexto{id: make([]uint8, 1<<uint(largoID))}
}

// identidad lee un número de símbolo.
func (c *ctxTexto) identidad(t *arit, n int) int {
	if c.idLargo == nil {
		return t.identidad(c.id, n)
	}
	prev := 1
	for range n {
		p := c.idLargo[prev]
		if p == nil {
			p = new(uint8)
			c.idLargo[prev] = p
		}
		prev = prev<<1 | int(t.bit(p))
	}
	return prev - 1<<uint(n)
}

// texto son los parámetros de una región de texto (6.4).
type texto struct {
	huff, refina, transpuesta bool
	w, h, n                   int
	logTiras                  uint
	previos                   *lista // los primeros símbolos; puede ser nil
	simbolos                  []*mapa
	largoID                   int
	ids                       *tabla
	defecto                   bool
	op                        operador
	esquina                   int // 0 abajo izquierda, 1 arriba izquierda, 2 abajo derecha, 3 arriba derecha
	masS                      int
	fs, ds, dt                *tabla
	rdw, rdh, rdx, rdy, rsize *tabla
	plR                       int
	atR                       []at
}

// decodificar pinta la región en m. Lee de t o, con Huffman, de l; cx y cxR son los contextos.
func (p *texto) decodificar(q *deco, m *mapa, t *arit, l *lector, cx *ctxTexto, cxR []uint8) {
	leer := func(h *tabla, e *ctxEntero) (int, bool) {
		if p.huff {
			return h.leer(l)
		}
		return t.entero(e)
	}
	valor := func(h *tabla, e *ctxEntero) int {
		v, ok := leer(h, e)
		if !ok {
			panic(errMal)
		}
		return v
	}
	tiras := 1 << p.logTiras
	ty := -valor(p.dt, &cx.dt) * tiras
	primera, hechos := 0, 0
	for hechos < p.n {
		q.gastar(64)
		ty += valor(p.dt, &cx.dt) * tiras
		primera += valor(p.fs, &cx.fs)
		s := primera
		for i := 0; ; i++ {
			if i > 0 {
				d, ok := leer(p.ds, &cx.ds)
				if !ok {
					break
				}
				s += d + p.masS
			}
			if hechos >= p.n {
				return // sobra: no hay fin de tira
			}
			v := ty
			if tiras > 1 {
				if p.huff {
					v += int(l.bits(int(p.logTiras)))
				} else {
					v += valor(nil, &cx.it)
				}
			}
			var id int
			if p.huff {
				id = p.ids.valor(l)
			} else {
				id = cx.identidad(t, p.largoID)
			}
			b := simboloDe(p.previos, p.simbolos, id)
			refinado := false
			if p.refina {
				if p.huff {
					refinado = l.bit() != 0
				} else {
					refinado = valor(nil, &cx.ri) != 0
				}
			}
			if refinado {
				dw, dh := valor(p.rdw, &cx.rdw), valor(p.rdh, &cx.rdh)
				dx, dy := valor(p.rdx, &cx.rdx), valor(p.rdy, &cx.rdy)
				a := t
				if p.huff {
					a = nuevoArit(l.tomar(p.rsize.valor(l)))
				}
				w, h := b.w+dw, b.h+dh
				q.cabe(w, h)
				q.gastarRefinar(w, h)
				b = a.refinar(w, h, p.plR, b, dw>>1+dx, dh>>1+dy, false, p.atR, cxR)
			}
			q.gastar(128 + b.h*b.paso)
			derecha, abajo := p.esquina >= 2, p.esquina&1 == 0
			x, y := s, v
			if p.transpuesta {
				x, y = v, s
				if derecha {
					x -= b.w - 1
				}
				s += b.h - 1
			} else {
				s += b.w - 1 // x se queda en el borde izquierdo con cualquier esquina
				if abajo {
					y -= b.h - 1
				}
			}
			m.componer(b, x, y, p.op)
			hechos++
		}
	}
}

// simboloDe da el símbolo id de los de previos seguidos de los de ms.
func simboloDe(previos *lista, ms []*mapa, id int) (b *mapa) {
	if previos != nil && id < previos.n {
		b = previos.en(id)
	} else {
		if previos != nil {
			id -= previos.n
		}
		if id < len(ms) {
			b = ms[id]
		}
	}
	if b == nil {
		panic(errMal)
	}
	return b
}

// diccionario son los parámetros de un diccionario de símbolos (6.5).
type diccionario struct {
	huff, agrega  bool
	previos       *lista  // los de los diccionarios a los que se refiere
	entrada       []*mapa // o estos, si no son muchos
	nuevos, salen int
	dh, dw        *tabla
	bm, inst      *tabla
	pl, plR       int
	ats, atR      []at
}

func techoLog(n int) (k int) {
	for 1<<uint(k) < n {
		k++
	}
	return k
}

func (p *diccionario) decodificar(q *deco, d []byte, cxG, cxR []uint8) *lista {
	var t *arit
	l := &lector{d: d}
	if !p.huff {
		t = nuevoArit(d)
	}
	previos, base := p.previos, 0
	if previos != nil && previos.n <= maxHoja {
		p.entrada, previos = previos.hoja, nil
	} else if previos != nil {
		base = previos.n
	}
	todos := append(make([]*mapa, 0, len(p.entrada)+min(p.nuevos, 1<<16)), p.entrada...)
	fin := base + len(p.entrada) + p.nuevos
	largoID := techoLog(fin)
	if p.huff {
		largoID = max(1, largoID)
	}
	var iadh, iadw, iaai, iaex ctxEntero
	var cx *ctxTexto
	if p.agrega {
		cx = nuevoCtxTexto(largoID)
	}
	leer := func(h *tabla, e *ctxEntero) (int, bool) {
		if p.huff {
			return h.leer(l)
		}
		return t.entero(e)
	}
	valor := func(h *tabla, e *ctxEntero) int {
		v, ok := leer(h, e)
		if !ok {
			panic(errMal)
		}
		return v
	}
	alto := 0
	for base+len(todos) < fin {
		q.gastar(64)
		alto += valor(p.dh, &iadh)
		ancho, suma, ini := 0, 0, len(todos)
		var anchos []int
		for {
			dw, ok := leer(p.dw, &iadw)
			if !ok {
				break
			}
			if base+len(todos)+len(anchos) >= fin {
				panic(errMal)
			}
			ancho += dw
			q.cabe(ancho, alto)
			if p.huff && !p.agrega {
				suma += ancho
				anchos = append(anchos, ancho)
				continue
			}
			if !p.agrega {
				q.gastarGenerica(ancho, alto, p.pl, p.ats)
				todos = append(todos, t.generica(ancho, alto, p.pl, false, p.ats, cxG, nil))
				continue
			}
			q.gastarRefinar(ancho, alto)
			n := valor(p.inst, &iaai)
			if n == 1 {
				var id, dx, dy int
				a := t
				if p.huff {
					id = int(l.bits(largoID))
					dx, dy = normas[15].valor(l), normas[15].valor(l)
					a = nuevoArit(l.tomar(normas[1].valor(l)))
				} else {
					id = cx.identidad(t, largoID)
					dx, dy = valor(nil, &cx.rdx), valor(nil, &cx.rdy)
				}
				todos = append(todos, a.refinar(ancho, alto, p.plR, simboloDe(previos, todos, id), dx, dy, false, p.atR, cxR))
				continue
			}
			r := texto{huff: p.huff, refina: true, w: ancho, h: alto, n: n, previos: previos, simbolos: todos, largoID: largoID, esquina: 1,
				plR: p.plR, atR: p.atR}
			if p.huff {
				r.fs, r.ds, r.dt, r.rsize = normas[6], normas[8], normas[11], normas[1]
				r.rdw, r.rdh, r.rdx, r.rdy = normas[15], normas[15], normas[15], normas[15]
				q.gastar(fin)
				ls := make([]linea, fin)
				for i := range ls {
					ls[i] = linea{largo: largoID, base: i}
				}
				r.ids = nuevaTabla(ls)
			}
			m := nuevoMapa(ancho, alto)
			r.decodificar(q, m, t, l, cx, cxR)
			todos = append(todos, m)
		}
		if p.huff && !p.agrega && len(anchos) > 0 {
			// Los símbolos de la misma altura van en un solo mapa, uno al lado de otro.
			q.cabeHasta(suma, alto, maxJunto)
			n := p.bm.valor(l)
			var junto *mapa
			if n == 0 {
				junto = nuevoMapa(suma, alto)
				paso := (suma + 7) / 8
				f := l.tomar(paso * alto)
				for y := range alto {
					junto.ponerOctetos(y, f[y*paso:(y+1)*paso])
				}
			} else {
				junto, _ = mmr(l.tomar(n), suma, alto)
			}
			x := 0
			for _, w := range anchos {
				todos = append(todos, junto.cortar(x, w))
				x += w
			}
		}
		if len(todos) == ini {
			q.gastar(1 << 12) // clase de altura vacía: legal, pero que no sea eterno
		}
	}
	juntos := unaLista(todos)
	if previos != nil {
		juntos = juntar([]*lista{previos, juntos})
	}
	var salida []*lista
	sale := false
	for i := 0; i < fin; {
		n := valor(normas[1], &iaex)
		if n < 0 || n > fin-i {
			panic(errMal)
		}
		if sale {
			salida = append(salida, juntos.trozo(i, i+n))
		}
		i += n
		sale = !sale
		q.gastar(256)
	}
	return juntar(salida)
}
