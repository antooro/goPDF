package render

import (
	"reflect"

	"gopdf/pdf"
)

// Grupos de transparencia no aislados y de exclusión (knockout), ISO 32000-1 11.4.

// componerExcluyente es Componer en un lienzo de un grupo de exclusión: cada elemento se compone con el fondo
// inicial del grupo (c.baseKO, o transparente si es nil), no con los elementos anteriores, y sustituye a lo
// que hubiera en la medida de su forma (la cobertura). La opacidad (alfa, máscara) no es forma: un elemento a
// medio transparente también borra los de debajo.
func (c *Lienzo) componerExcluyente(cov *Cobertura, r IRect, p Pintura) {
	paralelo(r.Y0, r.Y1, 4*r.W()*r.H(), func(ya, yb int) { c.excluirFilas(cov, r, p, ya, yb) })
}

func (c *Lienzo) excluirFilas(cov *Cobertura, r IRect, p Pintura, ya, yb int) {
	src := make([]float32, 4*r.W())
	for y := ya; y < yb; y++ {
		p.Fuente.Fila(y, r.X0, r.X1, src)
		fila := 4 * ((y-c.R.Y0)*c.R.W() + (r.X0 - c.R.X0))
		var ant [4][4]float32 // el último: lo que se pinta, lo que había, el fondo y el resultado
		var fAnt, qAnt float32
		for x := r.X0; x < r.X1; x++ {
			f := float32(1)
			if cov != nil {
				f = cov.A[(y-cov.R.Y0)*cov.R.W()+(x-cov.R.X0)]
			}
			s := src[4*(x-r.X0) : 4*(x-r.X0)+4]
			q := p.Alfa
			switch p.Forma {
			case alfaEsForma:
				f *= s[3]
			case formaDondeToca:
				if s[3] <= 0 {
					f = 0
				}
				fallthrough
			default:
				q *= s[3]
			}
			if p.Mascara != nil {
				q *= p.Mascara.en(x, y)
			}
			if f <= 0 {
				continue
			}
			i := fila + 4*(x-r.X0)
			d := (*[4]float32)(c.P[i:])
			var base [4]float32
			if c.baseKO != nil {
				base = [4]float32(c.baseKO[i:])
			}
			if f == fAnt && q == qAnt && [4]float32(s) == ant[0] && *d == ant[1] && base == ant[2] { // casi todos son como el de al lado
				*d = ant[3]
				continue
			}
			fAnt, qAnt, ant[0], ant[1], ant[2] = f, q, [4]float32(s), *d, base
			c.excluir(x, y, [3]float32{s[0], s[1], s[2]}, min(f, 1), q, p.Modo)
			ant[3] = *d
		}
	}
}

// hasta da la máscara c en los píxeles r: fuera de los suyos no deja ver nada.
func (c *Cobertura) hasta(r IRect) *Cobertura {
	n := &Cobertura{R: r, A: make([]float32, r.W()*r.H())}
	d := r.Interseca(c.R)
	for y := d.Y0; y < d.Y1; y++ {
		copy(n.A[(y-r.Y0)*r.W()+d.X0-r.X0:][:d.W()], c.A[(y-c.R.Y0)*c.R.W()+d.X0-c.R.X0:])
	}
	return n
}

// excluir pone en el píxel (x, y) el color cs con forma f y opacidad q sobre el fondo inicial del grupo.
func (c *Lienzo) excluir(x, y int, cs [3]float32, f, q float32, modo Fusion) {
	if f <= 0 {
		return
	}
	i := 4 * ((y-c.R.Y0)*c.R.W() + (x - c.R.X0))
	var t [4]float32
	if c.baseKO != nil {
		copy(t[:], c.baseKO[i:i+4])
	}
	if q > 0 {
		mezclar(t[:], cs, min(q, 1), modo)
	}
	d := c.P[i : i+4 : i+4]
	for k := range d {
		d[k] = d[k]*(1-f) + t[k]*f
	}
}

// grupoSobreFondo dibuja un grupo no aislado: sus elementos se funden con lo que ya hay debajo. Se pinta sobre
// una copia del fondo y el resultado se mezcla con él según el alfa y la máscara del grupo, que en modo
// Normal equivale a componer el grupo sin su fondo. pintar, si no es nil, lo dibuja en vez de contenido.
func (it *Interprete) grupoSobreFondo(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye bool, pintar func(h *Interprete)) {
	lim = lim.Interseca(it.dest.R)
	if lim.Vacio() {
		return
	}
	h := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	h.borde = it.borde
	h.baseFija = &ctm
	alfa, masc := it.gs.AlfaR, it.gs.Mascara
	masc.retener()
	it.aplazaPatrones(recursos)
	it.dest.directo(func(d *Lienzo) {
		g := &Lienzo{R: lim, P: tomarPix(4*lim.W()*lim.H(), false)}
		w := 4 * lim.W()
		paralelo(lim.Y0, lim.Y1, lim.W()*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				copy(g.P[(y-lim.Y0)*w:(y-lim.Y0+1)*w], d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):])
			}
		})
		if excluye {
			g.ko, g.baseKO = true, tomarPix(len(g.P), false)
			copy(g.baseKO, g.P)
		}
		h.dest = g
		if pintar != nil {
			pintar(h)
		} else {
			h.recortarCaja(caja)
			h.Ejecutar(contenido)
		}
		h.vaciarPend()
		g.vaciarCola()
		paralelo(lim.Y0, lim.Y1, 2*lim.W()*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				dst := d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):][:w]
				src := g.P[(y-lim.Y0)*w:][:w]
				if masc == nil {
					hacia(dst, src, alfa)
					continue
				}
				if y < masc.R.Y0 || y >= masc.R.Y1 {
					continue
				}
				for x := max(lim.X0, masc.R.X0); x < min(lim.X1, masc.R.X1); x++ {
					k := alfa * masc.A[(y-masc.R.Y0)*masc.R.W()+(x-masc.R.X0)]
					i := 4 * (x - lim.X0)
					for c := i; c < i+4; c++ {
						dst[c] += (src[c] - dst[c]) * k
					}
				}
			}
		})
		g.Liberar()
		poolPix.guardar(g.baseKO)
	})
}

// grupoFundido dibuja un grupo no aislado que se compone en un modo que no es Normal y que dentro también tiene modos. Se
// pinta sobre una copia del fondo, se le quita luego el fondo al color (11.4.8) y lo que queda se funde con él. Para quitarlo
// hace falta la opacidad del grupo solo: se dibuja otra vez aparte sin modos, que no la cambian (soloAlfa).
func (it *Interprete) grupoFundido(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye bool, pintar func(h *Interprete)) {
	lim = lim.Interseca(it.dest.R)
	if lim.Vacio() {
		return
	}
	h, ha := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos), it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	ha.soloAlfa = true
	alfa, modo, masc := it.gs.AlfaR, it.gs.Modo, it.gs.Mascara
	masc.retener()
	it.aplazaPatrones(recursos)
	it.dest.directo(func(d *Lienzo) {
		w := 4 * lim.W()
		g, a := &Lienzo{R: lim, P: tomarPix(w*lim.H(), false)}, &Lienzo{R: lim, P: tomarPix(w*lim.H(), false)}
		// El fondo no cambia hasta el final: si el grupo es tan grande como el lienzo, vale el suyo.
		entero := lim == d.R
		if excluye {
			g.ko, a.ko = true, true
			if g.baseKO = d.P; !entero {
				g.baseKO = tomarPix(len(g.P), false)
			}
		}
		paralelo(lim.Y0, lim.Y1, 2*lim.W()*lim.H(), func(ya, yb int) {
			clear(a.P[(ya-lim.Y0)*w : (yb-lim.Y0)*w])
			for y := ya; y < yb; y++ {
				fondo := d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):][:w]
				copy(g.P[(y-lim.Y0)*w:], fondo)
				if excluye && !entero {
					copy(g.baseKO[(y-lim.Y0)*w:], fondo)
				}
			}
		})
		for i, h := range [2]*Interprete{h, ha} {
			h.dest = [2]*Lienzo{g, a}[i]
			h.borde, h.baseFija = it.borde, &ctm
			if pintar != nil {
				pintar(h)
			} else {
				h.recortarCaja(caja)
				h.Ejecutar(contenido)
			}
			h.vaciarPend()
			h.dest.vaciarCola()
		}
		paralelo(lim.Y0, lim.Y1, 2*lim.W()*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				dst := d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):][:w]
				var ant [3][4]float32 // el último: del grupo, del fondo y el resultado
				var agAnt, kAnt float32
				for x := range lim.W() {
					i := (y-lim.Y0)*w + 4*x
					ag := min(a.P[i+3], 1)
					if ag <= 0 {
						continue
					}
					k := alfa * ag
					if masc != nil {
						mx := x + lim.X0
						if mx < masc.R.X0 || mx >= masc.R.X1 || y < masc.R.Y0 || y >= masc.R.Y1 {
							continue
						}
						k *= masc.A[(y-masc.R.Y0)*masc.R.W()+mx-masc.R.X0]
					}
					s, t := g.P[i:i+4:i+4], dst[4*x:4*x+4:4*x+4]
					if k <= 0 || s[3] <= 0 {
						continue
					}
					if ag == agAnt && k == kAnt && [4]float32(s) == ant[0] && [4]float32(t) == ant[1] { // casi todos son como el de al lado
						*(*[4]float32)(t) = ant[2]
						continue
					}
					agAnt, kAnt, ant[0], ant[1] = ag, k, [4]float32(s), [4]float32(t)
					var cs [3]float32
					for c := range cs {
						// Como sinFondo, pero aquí: Go lo compila mucho mejor.
						cs[c] = s[c] / s[3]
						if t[3] > 0 {
							cs[c] += (cs[c] - t[c]/t[3]) * (t[3]/ag - t[3])
						}
						cs[c] = min(max(cs[c], 0), 1)
					}
					mezclar(t, cs, k, modo)
					ant[2] = [4]float32(t)
				}
			}
		})
		if excluye && !entero {
			poolPix.guardar(g.baseKO)
		}
		g.baseKO = nil
		g.Liberar()
		a.Liberar()
	})
}

// sinFondo quita el fondo t (premultiplicado) del color cs de un grupo no aislado de opacidad ag (11.4.8).
func sinFondo(cs [3]float32, t []float32, ag float32) [3]float32 {
	for c := range cs {
		if t[3] > 0 {
			cs[c] += (cs[c] - t[c]/t[3]) * (t[3]/ag - t[3])
		}
		cs[c] = min(max(cs[c], 0), 1)
	}
	return cs
}

// usaFusion dice si un contenido con esos recursos puede pintar en un modo de fusión que no sea Normal (mira
// también los formularios y patrones que usa).
func usaFusion(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool) bool {
	return usaModo(d, recursos, vistos, func(m Fusion) bool { return m != FNormal })
}

// paginaAislada dice si hay que dibujar la página como lo que es, un grupo aislado que al final se pone sobre el papel
// (11.4.7): donde aún no hay nada, un objeto deja su color tal cual, sea cual sea su modo de fusión. Con Normal y con
// Multiply sale lo mismo pintando directamente sobre blanco, que es más rápido. Da
// igual que la página lo diga o no con /Group: lo es siempre (§11.4.7).
func paginaAislada(d *pdf.Doc, recursos pdf.Dict) bool {
	return usaModo(d, recursos, map[*pdf.Stream]bool{}, func(m Fusion) bool { return m != FNormal && m != FMultiply })
}

// ponerPapel deja el lienzo de una página aislada ya sobre el blanco: las anotaciones se dibujan encima de eso.
func (c *Lienzo) ponerPapel() {
	c.vaciarCola()
	paralelo(0, len(c.P)/4, len(c.P)/4, func(a, b int) {
		p := c.P[4*a : 4*b]
		for i := 0; i+3 < len(p); i += 4 {
			if f := 1 - p[i+3]; f != 0 {
				p[i], p[i+1], p[i+2], p[i+3] = p[i]+f, p[i+1]+f, p[i+2]+f, 1
			}
		}
	})
}

// usaModo busca un modo de fusión que cumpla vale en los recursos y en los de sus formularios y patrones.
func usaModo(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool, vale func(Fusion) bool) bool {
	return usaEstado(d, recursos, vistos, func(e pdf.Dict) bool { return vale(modoFusion(d, e["BM"])) })
}

// modoFusion lee un /BM: un nombre o una lista, de la que vale el primero que se conozca. Si no, Normal.
func modoFusion(d *pdf.Doc, o any) Fusion {
	switch b := d.Resolver(o).(type) {
	case pdf.Name:
		return nombresFusion[string(b)]
	case pdf.Array:
		for _, x := range b {
			if m, ok := nombresFusion[string(d.Nombre(x))]; ok {
				return m
			}
		}
	}
	return FNormal
}

// usaEstado busca un /ExtGState que cumpla vale en los recursos y en los de sus formularios y patrones.
func usaEstado(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool, vale func(pdf.Dict) bool) bool {
	return usaEstadoEn(d, recursos, vistos, recursosVistos{}, vale)
}

// recursosVistos son los diccionarios de recursos (/XObject, /Pattern) ya recorridos: miles de formularios pueden compartir uno
// que nombra a miles de ellos.
type recursosVistos map[uintptr]bool

// nuevos da lo que hay en r, o nada si ya se había recorrido.
func (v recursosVistos) nuevos(r pdf.Dict) pdf.Dict {
	k := reflect.ValueOf(r).Pointer()
	if v[k] {
		return nil
	}
	v[k] = true
	return r
}

func usaEstadoEn(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool, dics recursosVistos, vale func(pdf.Dict) bool) bool {
	for _, v := range d.Dic(recursos["ExtGState"]) {
		if e := d.Dic(v); e != nil && vale(e) {
			return true
		}
	}
	for _, k := range []pdf.Name{"XObject", "Pattern"} {
		for _, v := range dics.nuevos(d.Dic(recursos[k])) {
			if len(vistos) >= maxVistos {
				return true // no se sabe
			}
			s := d.Str(v)
			if s == nil && k == "Pattern" {
				if e := d.Dic(d.Dic(v)["ExtGState"]); e != nil && vale(e) {
					return true
				}
			}
			if s == nil || vistos[s] {
				continue
			}
			vistos[s] = true
			if r := d.Dic(s.Dict["Resources"]); r != nil && usaEstadoEn(d, r, vistos, dics, vale) {
				return true
			}
		}
	}
	for _, r := range recursosType3(d, recursos, vistos) {
		if usaEstadoEn(d, r, vistos, dics, vale) {
			return true
		}
	}
	return false
}

// maxVistos: formularios, patrones y fuentes que se miran, como mucho, para saber qué usa un contenido.
const maxVistos = 20000

// recursosType3 da los recursos de las fuentes Type 3 que no se hayan visto: sus glifos dibujan lo que quieran.
func recursosType3(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool) (l []pdf.Dict) {
	for _, v := range d.Dic(recursos["Font"]) {
		f := d.Dic(v)
		if f == nil || d.Nombre(f["Subtype"]) != "Type3" {
			continue
		}
		r := d.Dic(f["Resources"])
		if r == nil {
			continue
		}
		// La fuente se reconoce por uno de sus glifos.
		for _, g := range d.Dic(f["CharProcs"]) {
			if s := d.Str(g); s != nil {
				if !vistos[s] && len(vistos) < maxVistos {
					l = append(l, r)
				}
				vistos[s] = true
			}
		}
	}
	return l
}

// repetido recuerda la última mezcla de una fila: casi todos los píxeles son como el de al lado, y fundir es caro.
type repetido struct {
	cs             [3]float32
	as             float32
	antes, después [4]float32
}

func (r *repetido) mezclar(d []float32, cs [3]float32, as float32, modo Fusion) {
	p := (*[4]float32)(d)
	if *p == r.antes && cs == r.cs && as == r.as {
		*p = r.después
		return
	}
	r.antes, r.cs, r.as = *p, cs, as
	mezclar(d, cs, as, modo)
	r.después = *p
}
