package render

import (
	"math"
	"reflect"
	"sync"
	"sync/atomic"

	"gopdf/pdf"
)

// Un grupo aislado, o la página, se mezcla en el espacio de color que dice su /CS (11.3.4 y 11.6.6): en gris o en tintas las
// opacidades y los modos de fusión no dan lo mismo que en RGB. Todo lo demás del programa trabaja con tres componentes
// aditivos, y así sigue: lo de dentro se dibuja con los colores ya llevados a ese espacio. El gris va en los tres. Las cuatro
// tintas, en dos dibujos, uno con lo que falta de C, M y Y (los modos de fusión se aplican al complemento: 11.3.4) y otro con
// lo que falta de K en los tres. Los modos que no son separables salen también bien: un gris que se funde con otro da el del
// fondo, y en Luminosity el de encima, que es lo que hay que hacer con K (11.3.5.3).
//
// Si dentro no hay transparencias no hay nada que mezclar, y los colores se quedan como estaban.

// tinta es un espacio de mezcla que no es RGB.
type tinta struct {
	esp    EspacioColor // sus componentes a sRGB
	partes []*parteTinta
	// De sRGB a tintas (ver invertir). Cada punto se calcula la primera vez que hace falta: la tabla entera son decenas de
	// milisegundos, y una página suele usar unos pocos. Si coinciden dos hilos, les sale lo mismo.
	tabla [ladoTinta * ladoTinta * ladoTinta]atomic.Pointer[[4]float32]
}

// parteTinta es lo que se dibuja de una vez.
type parteTinta struct {
	t *tinta
	k int // 0: CMY, 1: K
}

func nuevaTinta(esp EspacioColor) *tinta {
	t := &tinta{esp: esp}
	t.partes = []*parteTinta{{t, 0}}
	if esp.N() == 4 {
		t.partes = append(t.partes, &parteTinta{t, 1})
	}
	return t
}

var (
	tintaGris = nuevaTinta(esGray{})
	tintaCMYK = nuevaTinta(esCMYK{})
)

// espacioMezcla da el espacio en el que se mezcla un grupo aislado: nil si es RGB, o si da igual.
func (it *Interprete) espacioMezcla(grupo, recursos pdf.Dict) *tinta {
	cs := grupo["CS"]
	if cs == nil {
		return it.parte.espacio() // el de fuera
	}
	t := it.c.tintaDe(it.doc, cs, recursos)
	if t != it.parte.espacio() && !it.usaFusion(recursos) && !it.usaOpacidad(recursos) && !it.usaMascaras(recursos) {
		return it.parte.espacio()
	}
	return t
}

func (p *parteTinta) espacio() *tinta {
	if p == nil {
		return nil
	}
	return p.t
}

func (c *Caches) tintaDe(d *pdf.Doc, cs any, recursos pdf.Dict) *tinta {
	switch e := c.espacio(d, cs, recursos).(type) {
	case esGray:
		return tintaGris
	case esCMYK:
		return tintaCMYK
	case *esICC:
		switch e.n {
		case 1:
			return tintaGris
		case 4:
			c.mu.Lock()
			defer c.mu.Unlock()
			t := c.tintas[e]
			if t == nil {
				if c.tintas == nil {
					c.tintas = map[*esICC]*tinta{}
				}
				t = nuevaTinta(e)
				c.tintas[e] = t
			}
			return t
		}
	}
	return nil
}

// de da lo que se dibuja de un color sRGB.
func (p *parteTinta) de(r, g, b float32) (float32, float32, float32) {
	if len(p.t.partes) == 1 {
		v := grisDe(r, g, b)
		return v, v, v
	}
	return p.deTintas(p.t.invertir(r, g, b))
}

func (p *parteTinta) deTintas(v [4]float32) (float32, float32, float32) {
	if p.k == 1 {
		return 1 - v[3], 1 - v[3], 1 - v[3]
	}
	return 1 - v[0], 1 - v[1], 1 - v[2]
}

// grisDe da el gris igual de claro: la Y del color, con el blanco D50 de los perfiles.
func grisDe(r, g, b float32) float32 {
	if r == g && g == b {
		return r
	}
	return luzASRGB(0.2225*lineal(r) + 0.7169*lineal(g) + 0.0606*lineal(b))
}

func lineal(v float32) float32 {
	const n = 1024
	x := min(max(v, 0), 1) * n
	i := int(x)
	t := tablaLineal()
	return t[i] + (t[i+1]-t[i])*(x-float32(i))
}

var tablaLineal = sync.OnceValue(func() *[1026]float32 {
	t := new([1026]float32)
	for i := range t {
		if v := float64(i) / 1024; v <= 0.04045 {
			t[i] = float32(v / 12.92)
		} else {
			t[i] = float32(math.Pow((v+0.055)/1.055, 2.4))
		}
	}
	return t
})

// ladoTinta: puntos por lado de la tabla de sRGB a tintas.
const ladoTinta = 25

// invertir da las tintas con las que se ve un color sRGB, o el más parecido que se pueda imprimir.
func (t *tinta) invertir(r, g, b float32) (o [4]float32) {
	const n = ladoTinta
	var i [3]int
	var f [3]float32
	for k, v := range [3]float32{r, g, b} {
		v = min(max(v, 0), 1) * (n - 1)
		i[k] = min(int(v), n-2)
		f[k] = v - float32(i[k])
	}
	base := (i[0]*n+i[1])*n + i[2]
	for e := range 8 {
		p, q := float32(1), base
		for k, paso := range [3]int{n * n, n, 1} {
			if e>>k&1 != 0 {
				p *= f[k]
				q += paso
			} else {
				p *= 1 - f[k]
			}
		}
		if p == 0 {
			continue
		}
		v := t.tabla[q].Load()
		if v == nil {
			v = t.punto(q)
		}
		for k := range o {
			o[k] += p * v[k]
		}
	}
	return
}

// punto calcula el punto q de la tabla.
func (t *tinta) punto(q int) *[4]float32 {
	const n = ladoTinta
	v := t.buscar([3]float64{float64(q/(n*n)) / (n - 1), float64(q/n%n) / (n - 1), float64(q%n) / (n - 1)})
	t.tabla[q].Store(&v)
	return &v
}

// buscar resuelve qué tintas dan el color rgb. K se elige según lo oscuro que sea, como en una separación normal, y C, M y Y
// por Gauss-Newton sin salirse de [0, 1]. Si con esas no se llega a lo oscuro, se sube K.
func (t *tinta) buscar(rgb [3]float64) [4]float32 {
	// La diferencia, como se ve: si un color no se puede imprimir, el más cercano en RGB es otro color.
	quiere := oklab(float32(rgb[0]), float32(rgb[1]), float32(rgb[2]))
	ver := func(x *[4]float64) (e [3]float64) {
		e = oklab(t.esp.RGB(x[:]))
		for i := range e {
			e[i] -= quiere[i]
		}
		e[0] *= 0.7 // antes que cambiar de tono, algo más claro o más oscuro
		return
	}
	mejor, menos := [4]float64{}, math.Inf(1)
	oscuro := 1 - max(rgb[0], rgb[1], rgb[2])
	for _, k := range [...]float64{oscuro * oscuro, (oscuro + oscuro*oscuro) / 2, oscuro, 1} {
		x := [4]float64{(1 - rgb[0]) * (1 - k), (1 - rgb[1]) * (1 - k), (1 - rgb[2]) * (1 - k), k}
		for range 12 {
			e := ver(&x)
			if s := e[0]*e[0] + e[1]*e[1] + e[2]*e[2]; s < menos {
				if mejor, menos = x, s; s < 1e-8 {
					break
				}
			}
			// J^T J + λI, por diferencias.
			var a [3][4]float64
			var j [3][3]float64
			for c := range 3 {
				h := 0.01
				if x[c] > 0.5 {
					h = -h
				}
				y := x
				y[c] += h
				ey := ver(&y)
				for q := range 3 {
					j[q][c] = (ey[q] - e[q]) / h
				}
			}
			for c := range 3 {
				for q := range 3 {
					for w := range 3 {
						a[c][w] += j[q][c] * j[q][w]
					}
					a[c][3] -= j[q][c] * e[q]
				}
				a[c][c] += 1e-6
				// En el borde y empujando hacia fuera: esa tinta se queda como está.
				if x[c] <= 0 && a[c][3] < 0 || x[c] >= 1 && a[c][3] > 0 {
					a[c] = [4]float64{}
					a[c][c] = 1
				}
			}
			dx, ok := resolver3(a)
			if !ok {
				break
			}
			for c := range 3 {
				x[c] = recortar(x[c]+dx[c], 0, 1)
			}
		}
		if menos < 1e-6 {
			break
		}
	}
	return [4]float32{float32(mejor[0]), float32(mejor[1]), float32(mejor[2]), float32(mejor[3])}
}

// oklab: un color sRGB en claridad y dos ejes de color, con distancias parecidas a las que se ven (Ottosson, 2020).
func oklab(r, g, b float32) [3]float64 {
	x, y, z := float64(lineal(r)), float64(lineal(g)), float64(lineal(b))
	l := math.Cbrt(0.4122214708*x + 0.5363325363*y + 0.0514459929*z)
	m := math.Cbrt(0.2119034982*x + 0.6806995451*y + 0.1073969566*z)
	s := math.Cbrt(0.0883024619*x + 0.2817188376*y + 0.6299787005*z)
	return [3]float64{0.2104542553*l + 0.7936177850*m - 0.0040720468*s, 1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s}
}

// resolver3 resuelve un sistema de 3 ecuaciones por eliminación.
func resolver3(a [3][4]float64) (x [3]float64, ok bool) {
	for i := range 3 {
		p := i
		for k := i + 1; k < 3; k++ {
			if math.Abs(a[k][i]) > math.Abs(a[p][i]) {
				p = k
			}
		}
		if a[i], a[p] = a[p], a[i]; math.Abs(a[i][i]) < 1e-12 {
			return x, false
		}
		for k := i + 1; k < 3; k++ {
			f := a[k][i] / a[i][i]
			for j := i; j < 4; j++ {
				a[k][j] -= f * a[i][j]
			}
		}
	}
	for i := 2; i >= 0; i-- {
		x[i] = a[i][3]
		for j := i + 1; j < 3; j++ {
			x[i] -= a[i][j] * x[j]
		}
		x[i] /= a[i][i]
	}
	return x, true
}

// enTinta es un espacio de color que da los colores en una parte de una tinta.
type enTinta struct {
	EspacioColor
	p *parteTinta
}

func (e enTinta) RGB(c []float64) (float32, float32, float32) {
	if e.EspacioColor == e.p.t.esp && len(e.p.t.partes) > 1 && len(c) >= 4 {
		var v [4]float32
		for k := range v {
			v[k] = float32(recortar(c[k], 0, 1))
		}
		return e.p.deTintas(v)
	}
	return e.p.de(e.EspacioColor.RGB(c))
}

// envolver mete un espacio en el que se va a poner un color. p puede ser nil.
func (p *parteTinta) envolver(e EspacioColor) EspacioColor {
	if p == nil || e == nil {
		return e
	}
	switch v := e.(type) {
	case enTinta:
		return e
	case esPatron:
		return esPatron{p.envolver(v.base)}
	case *esSeparacion:
		if v.ninguno {
			return e
		}
		if v.f != nil && v.alt != nil {
			c := *v // las tintas planas que se dan en CMYK no pasan por RGB
			c.alt = p.envolver(v.alt)
			return &c
		}
	}
	return enTinta{e, p}
}

// envuelto es envolver, pero da siempre el mismo para el mismo espacio: va en las claves de otras cachés.
func (c *Caches) envuelto(e EspacioColor, p *parteTinta) EspacioColor {
	if !reflect.TypeOf(e).Comparable() {
		return p.envolver(e)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k := enTinta{e, p}
	r, ok := c.envueltos[k]
	if !ok {
		if c.envueltos == nil || len(c.envueltos) >= maxDegradados {
			c.envueltos = map[enTinta]EspacioColor{}
		}
		r = p.envolver(e)
		c.envueltos[k] = r
	}
	return r
}

// imagenEnTinta dice si las muestras de una imagen ya son las tintas en las que se mezcla: entonces no pasan por RGB.
func (it *Interprete) imagenEnTinta(dic pdf.Dict, recursos pdf.Dict) bool {
	if it.parte == nil || len(it.parte.t.partes) < 2 {
		return false
	}
	cs, ok := dic["ColorSpace"]
	if !ok {
		cs = dic["CS"]
	}
	return cs != nil && it.c.espacio(it.doc, abreviaturaEspacio(it.doc.Resolver(cs)), recursos) == it.parte.t.esp
}

// colores lleva a p los colores con los que empieza un contenido, que están en RGB.
func (gs *Estado) colores(p *parteTinta) {
	if p == nil {
		return
	}
	for _, c := range [2]*Color{&gs.Relleno, &gs.Trazo} {
		c.Esp = p.envolver(c.Esp)
		c.r, c.g, c.b = p.de(c.r, c.g, c.b)
	}
}

// fuenteTinta da los colores de una fuente en una parte de una tinta.
type fuenteTinta struct {
	Fuente
	p *parteTinta
}

func (f fuenteTinta) Fila(y, x0, x1 int, out []float32) {
	f.Fuente.Fila(y, x0, x1, out)
	f.p.pasar(out)
}

// pasar lleva a p unos píxeles premultiplicados.
func (p *parteTinta) pasar(px []float32) {
	var ant, da [4]float32 // suele haber muchos seguidos iguales
	for i := 0; i+3 < len(px); i += 4 {
		q := (*[4]float32)(px[i:])
		a := q[3]
		if a <= 0 {
			continue
		}
		if *q != ant {
			ant = *q
			r, g, b := p.de(q[0]/a, q[1]/a, q[2]/a)
			da = [4]float32{r * a, g * a, b * a, a}
		}
		*q = da
	}
}

// juntarPixeles pasa a RGB los píxeles de las dos partes, y los deja en a.
func (t *tinta) juntarPixeles(a, b []float32) {
	if _, ok := t.esp.(esCMYK); ok && hayJuntarN && len(a) >= 4 {
		_ = b[len(a)/4*4-1]
		juntarTintasN(&a[0], &b[0], len(a)/4, tablaDeJuntar(), &tablaSRGB[0])
		return
	}
	t.juntarUnoAUno(a, b)
}

// tablaJuntar: por tinta, los dos números de gananciaPunto de cada canal; y mezclaTintas como en tablasTintas.
type tablaJuntar struct {
	ganancia    [4][2][4]float32
	base, negro [8][4]float32
	pasos       [4]float32
}

var tablaDeJuntar = sync.OnceValue(func() *tablaJuntar {
	t := &tablaJuntar{pasos: [4]float32{pasosSRGB, pasosSRGB, pasosSRGB, pasosSRGB}}
	for q := range 3 {
		for j := range 4 {
			t.ganancia[j][0][q], t.ganancia[j][1][q] = gananciaPunto[q][j][0], gananciaPunto[q][j][1]
		}
		for i := range 8 {
			t.base[i][q], t.negro[i][q] = mezclaTintas[q][2*i], mezclaTintas[q][2*i+1]-mezclaTintas[q][2*i]
		}
	}
	return t
})

func (t *tinta) juntarUnoAUno(a, b []float32) {
	var antA, antB, da [4]float32
	c := make([]float64, 4)
	for i := 0; i+3 < len(a); i += 4 {
		p, q := (*[4]float32)(a[i:]), (*[4]float32)(b[i:])
		o := p[3]
		if o <= 0 {
			continue
		}
		if *p != antA || *q != antB {
			antA, antB = *p, *q
			for k := range 3 {
				c[k] = recortar(float64(1-p[k]/o), 0, 1)
			}
			c[3] = 0
			if q[3] > 0 {
				c[3] = recortar(float64(1-q[0]/q[3]), 0, 1)
			}
			r, g, bb := t.esp.RGB(c)
			da = [4]float32{r * o, g * o, bb * o, o}
		}
		*p = da
	}
}

// juntar pasa a RGB lo dibujado de cada parte, y lo deja en la primera.
func (t *tinta) juntar(l []*Lienzo) *Lienzo {
	if len(l) == 1 {
		return l[0]
	}
	a, b := l[0], l[1]
	paralelo(0, len(a.P)/4, len(a.P)/2, func(ya, yb int) { t.juntarPixeles(a.P[4*ya:4*yb], b.P[4*ya:4*yb]) })
	b.Liberar()
	return a
}

// grupoEnTinta dibuja en el espacio t (nil, RGB) un grupo aislado que se mezcla en uno distinto del de fuera, y lo compone.
func (it *Interprete) grupoEnTinta(t *tinta, ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye bool) {
	partes := []*parteTinta{nil}
	if t != nil {
		partes = t.partes
	}
	it.aplazaPatrones(recursos)
	comunes := it.comunes
	if comunes == nil {
		comunes = nuevasMascarasComunes(t)
	}
	var l []*Lienzo
	for _, p := range partes {
		g := NuevoLienzo(lim)
		g.ko = excluye
		gs := it.estadoGrupo(ctm, it.gs.Rec)
		if it.parte != nil {
			// El color que se hereda está en las tintas de fuera, y de una parte sola no se puede sacar.
			n := estadoInicial(ctm, nil)
			gs.Relleno, gs.Trazo = n.Relleno, n.Trazo
		}
		h := it.subinterprete(g, gs, recursos)
		h.parte, h.comunes = p, comunes
		h.gs.colores(p)
		h.borde, h.soloAlfa, h.baseFija = it.borde, it.soloAlfa, &ctm
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		h.vaciarPend()
		g.vaciarCola()
		l = append(l, g)
	}
	g := l[0]
	if t != nil {
		g = t.juntar(l)
	}
	g.ko = false
	if p := it.parte; p != nil {
		paralelo(0, len(g.P)/4, len(g.P)/2, func(a, b int) { p.pasar(g.P[4*a : 4*b]) })
	}
	if it.puntos > 0 && it.dest.grab == nil && !it.dest.ko && !g.R.Vacio() {
		it.dest.componerPuntos(g, Matriz{1, 0, 0, 1, -float64(g.R.X0), -float64(g.R.Y0)}, it.gs.AlfaR, it.gs.Modo, it.gs.Mascara, lim.Interseca(it.dest.R))
	} else {
		it.dest.ComponerLienzo(g, it.gs.AlfaR, it.gs.Modo, it.gs.Mascara, lim)
	}
	g.Liberar()
}

// tintaPagina: el espacio en el que se mezcla la página, que es siempre un grupo aislado (11.4.7); nil si es RGB o da igual.
func (c *Caches) tintaPagina(d *pdf.Doc, p *pdf.Pagina, recursos pdf.Dict) *tinta {
	g := d.Dic(p.Dict["Group"])
	if g == nil || g["CS"] == nil || d.Nombre(g["S"]) != "Transparency" {
		return nil
	}
	return (&Interprete{doc: d, c: c, recursos: recursos}).espacioMezcla(g, recursos)
}

// dibujarEnTinta es DibujarPagina para una página que se mezcla en t.
func dibujarEnTinta(t *tinta, d *pdf.Doc, p *pdf.Pagina, wpx, hpx int, m Matriz, borde [2]float64, recursos pdf.Dict, c *Caches) []byte {
	r := IRect{0, 0, wpx, hpx}
	contenido, _ := d.Contenido(p)
	c.adelantarImagenes(d, func() []byte { return contenido }, recursos, m, r, t)
	base := m
	l := make([]*Lienzo, len(t.partes))
	comunes := nuevasMascarasComunes(t)
	var wg sync.WaitGroup
	for i, q := range t.partes {
		l[i] = NuevoLienzo(r)
		l[i].bordes = !sinBordes
		wg.Go(func() {
			it := nuevoInterprete(d, l[i], m, nil, recursos, c, r)
			it.parte, it.comunes = q, comunes
			it.gs.colores(q)
			it.borde, it.baseFija = borde, &base
			it.Ejecutar(contenido)
			it.vaciarPend()
			l[i].vaciarCola()
		})
	}
	wg.Wait()
	if p.Dict["Annots"] == nil && len(l) == 2 {
		// Todo de una pasada: se juntan, y el papel lo pone la conversión.
		out := c.tomarSalida(3 * wpx * hpx)
		a, b := l[0], l[1]
		paralelo(0, hpx, wpx*hpx, func(ya, yb int) {
			for y := ya; y < yb; y++ {
				i, j := 4*wpx*y, 4*wpx*(y+1)
				t.juntarPixeles(a.P[i:j], b.P[i:j])
				convertirRGB(a.P[i:j], out[3*wpx*y:3*wpx*(y+1)])
			}
		})
		a.Liberar()
		b.Liberar()
		return out
	}
	g := t.juntar(l)
	g.ponerPapel()
	if p.Dict["Annots"] != nil {
		ia := nuevoInterprete(d, g, m, nil, recursos, c, r)
		ia.borde, ia.baseFija = borde, &base
		ia.anotaciones(p)
	}
	out := c.tomarSalida(3 * wpx * hpx)
	g.vaciarYConvertir(out)
	g.Liberar()
	return out
}
