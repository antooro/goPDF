package jbig2

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// caso es un flujo con la página que tiene que dar.
type caso struct {
	nombre           string
	globales, pagina []byte
	quiero           *mapa
}

func simbolosAzar(r *rand.Rand, n int) (ms []*mapa) {
	for range n {
		w := 3 + r.Intn(25)
		if r.Intn(9) == 0 {
			w = 60 + r.Intn(80)
		}
		ms = append(ms, dibujo(r, w, 5+3*r.Intn(8)))
	}
	slices.SortStableFunc(ms, func(a, b *mapa) int {
		if a.h != b.h {
			return a.h - b.h
		}
		return a.w - b.w
	})
	return ms
}

func todosSi(n int) []bool { return slices.Repeat([]bool{true}, n) }

func casos() (cs []caso) {
	r := rand.New(rand.NewSource(11))
	hacer := func(nombre string, globales []byte, f *fichero, m *mapa) {
		f.segmento(99, 49, nil, nil)
		cs = append(cs, caso{nombre, globales, f.b, m})
	}

	// Regiones genéricas.
	raros := [4][]at{{{-5, 0}, {7, -3}, {2, -2}, {-9, -4}}, {{6, -2}}, {{-3, 0}}, {{-8, -1}}}
	for tipo := range 4 {
		for v := range 4 {
			m := dibujo(r, 131+v*20, 57)
			copy(m.b[10*m.paso:20*m.paso], bytesDe(m, 9, 10)) // filas repetidas
			as := plantillas[tipo].ats
			if v&2 != 0 {
				as = raros[tipo]
			}
			f := &fichero{}
			f.pagina(1, 200, 80, false, 0)
			b := conAT(append(cabRegion(m.w, m.h, 5, 7, opO), byte(tipo<<1|v&1<<3)), as)
			c := nuevoCod()
			c.generica(m, tipo, v&1 != 0, as, make([]uint8, 1<<16), nil)
			f.segmento(2, 38, nil, append(b, c.fin()...))
			q := nuevoMapa(200, 80)
			pintar(q, m, 5, 7, opO)
			hacer(fmt.Sprintf("gen-%d-%d", tipo, v), nil, f, q)
		}
	}
	for v := range 3 {
		m := dibujo(r, []int{200, 65, 3000}[v], 90)
		f := &fichero{}
		f.pagina(1, m.w, m.h, false, 0)
		f.segmento(2, 39, nil, append(append(cabRegion(m.w, m.h, 0, 0, opO), 1), codMMR(m)...))
		hacer(fmt.Sprintf("gen-mmr-%d", v), nil, f, m)
	}
	{ // sin largo ni alto declarados, por tiras
		a, b := dibujo(r, 100, 30), dibujo(r, 100, 25)
		f := &fichero{}
		f.pagina(1, 100, sinAlto, false, 30)
		for i, m := range []*mapa{a, b} {
			c := nuevoCod()
			c.generica(m, 0, false, plantillas[0].ats, make([]uint8, 1<<16), nil)
			f.cabecera(2+2*i, 38, nil, sinAlto)
			f.b = append(f.b, conAT(append(cabRegion(100, m.h, 0, 30*i, opO), 0), plantillas[0].ats)...)
			f.b = u32(append(f.b, c.fin()...), m.h)
			f.segmento(3+2*i, 50, nil, u32(nil, 30*i+m.h-1))
		}
		q := nuevoMapa(100, 55)
		pintar(q, a, 0, 0, opO)
		pintar(q, b, 0, 30, opO)
		hacer("gen-tiras", nil, f, q)
	}
	{ // operadores y fondo negro
		f := &fichero{}
		f.pagina(1, 150, 150, true, 0)
		q := nuevoMapa(150, 150)
		q.llenar()
		for i := range 5 {
			m := dibujo(r, 90, 80)
			c := nuevoCod()
			c.generica(m, 3, false, plantillas[3].ats, make([]uint8, 1<<16), nil)
			x, y := 11*i, 13*i
			f.segmento(2+i, 38, nil, append(conAT(append(cabRegion(90, 80, x, y, operador(i)), 6), plantillas[3].ats), c.fin()...))
			pintar(q, m, x, y, operador(i))
		}
		hacer("gen-ops", nil, f, q)
	}

	// Refinado de una región intermedia y de la página.
	for v := range 8 {
		tipo := v & 1
		m := dibujo(r, 140, 60)
		n := parecido(r, m, 140, 60, 0, 0)
		if v&2 != 0 { // con ruido escaso, para que las filas típicas sirvan
			n = nuevoMapa(140, 60)
			pintar(n, m, 0, 0, opO)
			n.poner(70, 30, 1)
		}
		as := []at{{-1, -1}, {-1, -1}}
		if v&4 != 0 {
			as = []at{{-3, -1}, {2, 3}}
		}
		f := &fichero{}
		f.pagina(1, 160, 80, false, 0)
		c := nuevoCod()
		c.generica(m, 0, false, plantillas[0].ats, make([]uint8, 1<<16), nil)
		b := append(conAT(append(cabRegion(140, 60, 6, 9, opO), 0), plantillas[0].ats), c.fin()...)
		var refs []int
		op := opPone
		if v&4 == 0 {
			f.segmento(2, 36, nil, b)
			refs = []int{2}
		} else {
			f.segmento(2, 38, nil, b)
		}
		c = nuevoCod()
		c.refinar(n, m, tipo, 0, 0, v&2 != 0, as, make([]uint8, 1<<13))
		b = append(cabRegion(140, 60, 6, 9, op), byte(tipo|v&2))
		if tipo == 0 {
			b = conAT(b, as)
		}
		f.segmento(3, 42, refs, append(b, c.fin()...))
		q := nuevoMapa(160, 80)
		pintar(q, n, 6, 9, opPone)
		hacer(fmt.Sprintf("ref-%d", v), nil, f, q)
	}

	// Texto: v elige esquina, transposición, tiras, operador, desplazamiento...
	for v := range 64 {
		huff := v >= 32
		refina := v&3 == 3
		sims := simbolosAzar(r, 9+r.Intn(20))
		ex := todosSi(len(sims))
		var g, f fichero
		pl := v >> 2 & 3
		as := plantillas[pl].ats
		if v&16 != 0 {
			as = raros[pl]
		}
		propia := huff && v&12 == 12
		// Diccionario de símbolos.
		e := nuevoEmisor(huff, 1)
		d := &diccionario{huff: huff, pl: pl, ats: as}
		fl := pl << 10
		if huff {
			fl = 1
			e.tabs["dh"], e.tabs["dw"], e.tabs["bm"], e.tabs["ex"] = normas[4], normas[2], normas[1], normas[1]
			if v&1 != 0 && !refina {
				e.tabs["dh"], e.tabs["dw"] = normas[5], normas[3]
				fl |= 1<<2 | 1<<4
			}
		}
		var nuevos []nuevoSim
		for _, m := range sims {
			nuevos = append(nuevos, nuevoSim{m: m})
		}
		if v&8 != 0 { // uno no se exporta
			ex[3] = false
		}
		var refs []int
		if propia {
			t, b := tablaPropia()
			g.segmento(1, 53, nil, b)
			refs = []int{1, 1, 1, 1}
			fl = 1 | 3<<2 | 3<<4 | 1<<6 | 1<<7
			for _, c := range []string{"dh", "dw", "bm"} {
				e.tabs[c] = t
			}
		}
		e.diccionario(d, nuevos, ex, v&2 != 0 && !refina)
		b := u16(nil, fl)
		if !huff {
			b = conAT(b, as)
		}
		var salen []*mapa
		for i, m := range sims {
			if ex[i] {
				salen = append(salen, m)
			}
		}
		b = u32(u32(b, len(salen)), len(sims))
		g.segmento(2, 0, refs, append(b, e.datos()...))

		// Región.
		w, h := 260, 200
		p := &texto{huff: huff, refina: refina, transpuesta: v&4 != 0, w: w, h: h, simbolos: salen, esquina: v & 3,
			logTiras: uint(v >> 3 & 3), op: operador(v >> 1 & 3), masS: v%7 - 3, plR: v >> 4 & 1}
		if v%5 == 0 {
			p.defecto = true
		}
		p.atR = []at{{-1, -1}, {-1, -1}}
		if v&8 != 0 {
			p.atR = []at{{2, -2}, {-4, 1}}
		}
		n := 40
		var ps []puesto
		for range n {
			q := puesto{id: r.Intn(len(salen)), x: r.Intn(w) - 5, y: r.Intn(h - 30)}
			if p.transpuesta { // en las tablas de Huffman no hay tiras negativas
				q.x = max(q.x, 0)
			}
			if refina && r.Intn(2) == 0 {
				m := salen[q.id]
				dw, dh := r.Intn(5)-2, r.Intn(5)-2
				q.rdx, q.rdy = r.Intn(3)-1, r.Intn(3)-1
				q.nuevo = parecido(r, m, m.w+dw, m.h+dh, dw>>1+q.rdx, dh>>1+q.rdy)
			}
			ps = append(ps, q)
		}
		e = nuevoEmisor(huff, largoCod(len(salen)))
		fl = p.esquina<<4 | int(p.logTiras)<<2 | int(p.op)<<7 | p.masS&31<<10 | p.plR<<15
		if huff {
			fl |= 1
		}
		if refina {
			fl |= 2
		}
		if p.transpuesta {
			fl |= 64
		}
		if p.defecto {
			fl |= 512
		}
		b = u16(cabRegion(w, h, 3, 4, opX), fl)
		refs = []int{2}
		if huff {
			k := v % 3
			e.tabs = map[string]*tabla{"fs": normas[6+k%2], "ds": normas[8+k], "dt": normas[11+k], "rdw": normas[14+k%2],
				"rdh": normas[15-k%2], "rdx": normas[14+k%2], "rdy": normas[15], "rsize": normas[1]}
			hf := k%2 | k<<2 | k<<4 | k%2<<6 | (1-k%2)<<8 | k%2<<10 | 1<<12
			if propia {
				t, _ := tablaPropia()
				refs = append(refs, 1, 1, 1, 1, 1, 1, 1, 1)
				hf = 0x7FFF
				for c := range e.tabs {
					e.tabs[c] = t
				}
			}
			b = u16(b, hf)
		}
		if refina && p.plR == 0 {
			b = conAT(b, p.atR)
		}
		b = u32(b, n)
		if huff {
			e.ids = ponerIDs(e.escritor, len(salen), v&1 != 0)
		}
		orden := e.texto(p, ps)
		f.pagina(3, 270, 210, false, 0)
		f.segmento(4, 6, refs, append(b, e.datos()...))
		m := nuevoMapa(w, h)
		if p.defecto {
			m.llenar()
		}
		for _, q := range orden {
			pintar(m, q.mapa(salen), q.x, q.y, p.op)
		}
		q := nuevoMapa(270, 210)
		pintar(q, m, 3, 4, opX)
		hacer(fmt.Sprintf("txt-%02d", v), g.b, &f, q)
	}

	// Diccionarios hechos a partir de otros, refinando uno o juntando varios, y contextos heredados.
	for v := range 8 {
		huff := v&1 != 0
		base := simbolosAzar(r, 7)
		var g, f fichero
		e := nuevoEmisor(huff, 1)
		norm := func(e *emisor) {
			e.tabs = map[string]*tabla{"dh": normas[4], "dw": normas[2], "bm": normas[1], "ex": normas[1], "ai": normas[1],
				"rdx": normas[15], "rdy": normas[15], "rdw": normas[15], "rdh": normas[15], "rsize": normas[1],
				"fs": normas[6], "ds": normas[8], "dt": normas[11]}
		}
		norm(e)
		d := &diccionario{huff: huff, pl: 1, ats: plantillas[1].ats, entrada: nil}
		var nuevos []nuevoSim
		for _, m := range base {
			nuevos = append(nuevos, nuevoSim{m: m})
		}
		e.diccionario(d, nuevos, todosSi(len(base)), false)
		b := u16(nil, 1)
		if !huff {
			b = conAT(u16(nil, 1<<10), d.ats)
		}
		g.segmento(1, 0, nil, append(u32(u32(b, len(base)), len(base)), e.datos()...))

		plR := v >> 1 & 1
		as := []at{{-1, -1}, {-1, -1}}
		if v&4 != 0 {
			as = []at{{1, -2}, {3, -1}}
		}
		nuevos = nil
		todos := slices.Clone(base)
		for i := range 10 {
			h := 9 + 4*(i/3)
			id := r.Intn(len(todos))
			s := nuevoSim{id: id, dx: r.Intn(3) - 1, dy: r.Intn(3) - 1}
			w := 8 + 7*(i%3)
			if i%2 == 0 {
				s.m = parecido(r, todos[id], w, h, s.dx, s.dy)
			} else {
				s.m = nuevoMapa(w, h)
				for range 2 + i%3 {
					s.junta = append(s.junta, puesto{id: r.Intn(len(todos)), x: r.Intn(6), y: r.Intn(5)})
				}
				k := &s.junta[1]
				a := todos[k.id]
				k.rdx = 1
				k.nuevo = parecido(r, a, a.w+2, a.h-1, 2, -1)
			}
			if s.junta != nil {
				slices.SortStableFunc(s.junta, func(a, b puesto) int {
					if a.y != b.y {
						return a.y - b.y
					}
					return a.x - b.x
				})
				for _, q := range s.junta {
					pintar(s.m, q.mapa(todos), q.x, q.y, opO)
				}
			}
			nuevos = append(nuevos, s)
			todos = append(todos, s.m)
		}
		nID := largoCod(len(todos))
		e = nuevoEmisor(huff, nID)
		norm(e)
		if huff {
			ls := make([]linea, len(todos))
			for i := range ls {
				ls[i] = linea{largo: nID, base: i}
			}
			e.ids = nuevaTabla(ls)
		}
		ex := todosSi(len(todos))
		ex[0], ex[len(base)], ex[len(todos)-1] = false, false, false
		e.diccionario(&diccionario{huff: huff, agrega: true, entrada: base, plR: plR, atR: as, pl: 1}, nuevos, ex, false)
		fl := 2 | plR<<12 | 1<<9
		if huff {
			fl |= 1
		} else {
			fl |= 1 << 10
		}
		b = u16(nil, fl)
		if !huff {
			b = conAT(b, plantillas[1].ats)
		}
		if plR == 0 {
			b = conAT(b, as)
		}
		g.segmento(2, 0, []int{1}, append(u32(u32(b, len(todos)-3), len(nuevos)), e.datos()...))
		var salen []*mapa
		for i, m := range todos {
			if ex[i] {
				salen = append(salen, m)
			}
		}
		// Se enseñan todos en fila.
		p := &texto{simbolos: salen, esquina: 1}
		var ps []puesto
		x := 0
		q := nuevoMapa(700, 60)
		for i, m := range salen {
			ps = append(ps, puesto{id: i, x: x})
			pintar(q, m, x, 0, opO)
			x += m.w + 1
		}
		e = nuevoEmisor(false, largoCod(len(salen)))
		e.texto(p, ps)
		f.pagina(3, 700, 60, false, 0)
		f.segmento(4, 6, []int{2}, append(u32(u16(cabRegion(700, 60, 0, 0, opO), 1<<4), len(ps)), e.datos()...))
		hacer(fmt.Sprintf("agr-%d", v), g.b, &f, q)
	}
	{ // contextos que siguen de un diccionario al siguiente, y dos diccionarios juntos
		var g, f fichero
		s1, s2 := simbolosAzar(r, 6), simbolosAzar(r, 6)
		cx := make([]uint8, 1<<16)
		for i, ss := range [][]*mapa{s1, s2} {
			e := nuevoEmisor(false, 1)
			e.cxG = cx
			var nuevos []nuevoSim
			for _, m := range ss {
				nuevos = append(nuevos, nuevoSim{m: m})
			}
			d := &diccionario{ats: plantillas[0].ats}
			ex, refs, fl := todosSi(6), []int(nil), 1<<9
			if i == 1 {
				d.entrada, ex, refs, fl = s1, append(make([]bool, 6), ex...), []int{1}, 1<<8
			}
			e.diccionario(d, nuevos, ex, false)
			g.segmento(1+i, 0, refs, append(u32(u32(conAT(u16(nil, fl), d.ats), 6), 6), e.datos()...))
		}
		sims := append(slices.Clone(s1), s2...)
		e := nuevoEmisor(false, 4)
		q := nuevoMapa(900, 60)
		var ps []puesto
		x := 0
		for i, m := range sims {
			ps = append(ps, puesto{id: i, x: x, y: 2})
			pintar(q, m, x, 2, opO)
			x += m.w + 1
		}
		e.texto(&texto{simbolos: sims, esquina: 1}, ps)
		f.pagina(3, 900, 60, false, 0)
		f.segmento(4, 6, []int{1, 2}, append(u32(u16(cabRegion(900, 60, 0, 0, opO), 1<<4), 12), e.datos()...))
		hacer("ctx", g.b, &f, q)
	}

	// Semitonos.
	for v := range 10 {
		pl, conMMR := v&3, v >= 8
		var g, f fichero
		np, pw, ph := []int{17, 16, 5, 2, 33}[v%5], 4+v, 5
		juntos := nuevoMapa(np*pw, ph)
		var pats []*mapa
		for i := range np {
			m := nuevoMapa(pw, ph)
			for k := range pw * ph {
				if r.Intn(np) < i {
					m.poner(k%pw, k/pw, 1)
				}
			}
			pats = append(pats, m)
			pintar(juntos, m, i*pw, 0, opO)
		}
		b := u32([]byte{byte(pl << 1), byte(pw), byte(ph)}, np-1)
		if conMMR {
			b[0] = 1
			b = append(b, codMMR(juntos)...)
		} else {
			c := nuevoCod()
			c.generica(juntos, pl, false, append([]at{{-pw, 0}}, plantillas[pl].ats[1:]...), make([]uint8, 1<<16), nil)
			b = append(b, c.fin()...)
		}
		g.segmento(1, 16, nil, b)
		gw, gh, w, h := 40, 30, 170, 130
		gx, gy, rx, ry := 0, 0, pw*256, 0
		if v&1 != 0 {
			gx, gy, rx, ry = -3000, 9000, pw*230, 300
		}
		op := operador(v % 5)
		salta := v&2 != 0 && !conMMR
		m, saltar := nuevoMapa(w, h), nuevoMapa(gw, gh)
		vals := make([]int, gw*gh)
		for j := range gh {
			for i := range gw {
				x, y := (gx+j*ry+i*rx)>>8, (gy+j*rx-i*ry)>>8
				if salta && (x+pw <= 0 || x >= w || y+ph <= 0 || y >= h) {
					saltar.poner(i, j, 1)
					continue
				}
				k := (i*np/gw + j*np/gh) / 2
				vals[j*gw+i] = k
				pintar(m, pats[k], x, y, op)
			}
		}
		if !salta {
			saltar = nil
		}
		fl := pl<<1 | int(op)<<4
		if salta {
			fl |= 8
		}
		if conMMR {
			fl |= 1
		}
		b = append(cabRegion(w, h, 2, 3, opO), byte(fl))
		b = u16(u16(u32(u32(u32(u32(b, gw), gh), gx), gy), rx), ry)
		c, cx := nuevoCod(), make([]uint8, 1<<16)
		for k := largoCod(np) - 1; k >= 0; k-- {
			p := nuevoMapa(gw, gh)
			for i, v := range vals {
				p.poner(i%gw, i/gw, uint32((v^v>>1)>>k&1))
			}
			if conMMR {
				b = append(b, codMMR(p)...)
			} else {
				c.generica(p, pl, false, plantillas[pl].ats, cx, saltar)
			}
		}
		if !conMMR {
			b = append(b, c.fin()...)
		}
		f.pagina(2, 180, 140, false, 0)
		f.segmento(3, 22, []int{1}, b)
		q := nuevoMapa(180, 140)
		pintar(q, m, 2, 3, opO)
		hacer(fmt.Sprintf("semi-%d", v), g.b, &f, q)
	}
	return cs
}

func bytesDe(m *mapa, y, veces int) (o []uint64) {
	return slices.Repeat(slices.Clone(m.fila(y)), veces)
}

// tablaPropia da una tabla de Huffman con «fuera de banda» y el segmento que la define.
func tablaPropia() (*tabla, []byte) {
	e := &escritor{}
	e.bits(1|3<<1|3<<4, 8) // prefijos y rangos de 4 bits
	e.b = u32(u32(e.b, sinAlto-39), 88)
	e.n = 8 * len(e.b)
	for _, l := range [][2]int{{3, 5}, {2, 3}, {2, 3}, {3, 4}, {4, 6}} { // -40, -8, 0, 8, 24..87
		e.bits(uint64(l[0]), 4)
		e.bits(uint64(l[1]), 4)
	}
	for _, l := range []int{5, 6, 6} {
		e.bits(uint64(l), 4)
	}
	return leerTabla(&lector{d: e.b}), e.b
}

// ponerIDs escribe los largos de los códigos de n símbolos y da su tabla.
func ponerIDs(e *escritor, n int, desigual bool) *tabla {
	k := largoCod(n)
	largos := slices.Repeat([]int{k}, n)
	if desigual { // un símbolo con código corto y el resto con uno más
		for i := range largos {
			largos[i]++
		}
		largos[n/2] = 1
	}
	// Códigos de los largos: 0-7 con 4 bits, y 32 (repetir) con 1.
	pref := make([]linea, 35)
	for i := range pref {
		pref[i].base = i
		if i < 8 {
			pref[i].largo = 4
		}
		if i == 32 {
			pref[i].largo = 1
		}
		e.bits(uint64(pref[i].largo), 4)
	}
	t := nuevaTabla(pref)
	ls := make([]linea, n)
	for i := 0; i < n; {
		ls[i] = linea{largo: largos[i], base: i}
		e.huff(t, largos[i], false)
		i++
		j := i
		for j < n && j < i+6 && largos[j] == largos[i-1] {
			j++
		}
		if j-i >= 3 {
			e.huff(t, 32, false)
			e.bits(uint64(j-i-3), 2)
			for ; i < j; i++ {
				ls[i] = linea{largo: largos[i], base: i}
			}
		}
	}
	e.alinear()
	return nuevaTabla(ls)
}

func TestDecodificar(t *testing.T) {
	for _, c := range casos() {
		im, err := Decodificar(c.pagina, c.globales, 0)
		if err != nil {
			t.Errorf("%s: %v", c.nombre, err)
		}
		if im == nil {
			continue
		}
		if im.W != c.quiero.w || im.H != c.quiero.h {
			t.Errorf("%s: %dx%d, quiero %dx%d", c.nombre, im.W, im.H, c.quiero.w, c.quiero.h)
			continue
		}
		mal := 0
		m := &mapa{im.W, im.H, im.Paso, im.B}
		for i := range im.W * im.H {
			if m.punto(i%im.W, i/im.W) != c.quiero.punto(i%im.W, i/im.W) {
				mal++
			}
		}
		if mal > 0 {
			t.Errorf("%s: %d píxeles distintos de %d", c.nombre, mal, im.W*im.H)
		}
	}
	// Para comparar con otros lectores: JBIG2_VOLCAR=carpeta go test -run Decodificar ./jbig2
	if d := os.Getenv("JBIG2_VOLCAR"); d != "" {
		for _, c := range casos() {
			os.WriteFile(filepath.Join(d, c.nombre+".jb2e"), c.pagina, 0o644)
			os.WriteFile(filepath.Join(d, c.nombre+".jb2g"), c.globales, 0o644)
			b := fmt.Appendf(nil, "P4\n%d %d\n", c.quiero.w, c.quiero.h)
			os.WriteFile(filepath.Join(d, c.nombre+".pbm"), append(b, c.quiero.octetos()...), 0o644)
		}
	}
}

// Las tablas de la norma están completas: sus códigos llenan justo todo el espacio y sus rangos no dejan huecos.
func TestTablas(t *testing.T) {
	for i, n := range normas[1:] {
		suma := 0.0
		var rs [][2]int
		for _, l := range n.ls {
			suma += 1 / float64(uint64(1)<<l.largo)
			if l.clase == normal && l.rango < 32 {
				rs = append(rs, [2]int{l.base, l.base + 1<<l.rango})
			}
		}
		if suma != 1 {
			t.Errorf("B.%d: los códigos suman %v", i+1, suma)
		}
		slices.SortFunc(rs, func(a, b [2]int) int { return a[0] - b[0] })
		for k := 1; k < len(rs); k++ {
			if rs[k][0] != rs[k-1][1] {
				t.Errorf("B.%d: hueco o solape en %d", i+1, rs[k][0])
			}
		}
		for _, l := range n.ls {
			if l.clase == inferior && l.base != rs[0][0]-1 || l.clase == normal && l.rango == 32 && l.base != rs[len(rs)-1][1] {
				t.Errorf("B.%d: extremo en %d", i+1, l.base)
			}
		}
	}
}

// Ficheros cortados o con octetos cambiados: ni se cae ni se eterniza.
func TestRotos(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	veces := 60
	if testing.Short() {
		veces = 8
	}
	for _, c := range casos() {
		for k := range veces {
			g, p := bytes.Clone(c.globales), bytes.Clone(c.pagina)
			for n := 1 + r.Intn(4); n > 0; n-- {
				q := p
				if len(g) > 0 && r.Intn(2) == 0 {
					q = g
				}
				q[r.Intn(len(q))] = byte(r.Intn(256))
			}
			if k%5 == 0 {
				p = p[:r.Intn(len(p))]
			}
			ini := time.Now()
			Decodificar(p, g, 200)
			if d := time.Since(ini); d > 8*time.Second {
				t.Errorf("%s, cambio %d: %v", c.nombre, k, d)
			}
		}
	}
}

// sinAlto: el alto que dice que la página no lo sabe. Es -1 en 32 bits.
var todoUnos = ^uint32(0)

var sinAlto = int(todoUnos)
