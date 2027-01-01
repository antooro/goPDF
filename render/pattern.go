package render

import (
	"cmp"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"gopdf/pdf"
)

// Patron es un /Pattern leído de los recursos, con la matriz base del contenido que lo usa.
type Patron struct {
	Tipo     int
	St       *pdf.Stream
	Dict     pdf.Dict
	M        Matriz // patrón -> espacio por defecto del contenido padre
	Base     Matriz // espacio por defecto del padre -> dispositivo
	Recursos pdf.Dict
	Sh       *Sombreado
	Estado   pdf.Dict // el /ExtGState de un sombreado
}

func (it *Interprete) patron(nombre pdf.Name) *Patron {
	d := it.doc
	o := d.Dic(it.recursos["Pattern"])[nombre]
	if o == nil {
		return nil
	}
	st := d.Str(o)
	dic := d.Dic(o)
	if dic == nil {
		return nil
	}
	p := &Patron{St: st, Dict: dic, M: Identidad, Base: it.base()}
	p.Tipo, _ = pdf.Int(d.Resolver(dic["PatternType"]))
	if v := d.Nums(dic["Matrix"]); len(v) == 6 {
		p.M = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
	}
	p.Recursos = d.Dic(dic["Resources"])
	if p.Tipo == 1 && st != nil && !it.nadaFalta(st) {
		p.Recursos = it.completar(st, it.c.contenido(d, st), p.Recursos)
	}
	if p.Recursos == nil {
		p.Recursos = pdf.Dict{}
	}
	if p.Tipo == 2 {
		p.Sh = it.leerSombreado(dic["Shading"])
		if p.Sh == nil {
			return nil
		}
		p.Estado = d.Dic(dic["ExtGState"])
	} else if p.Tipo != 1 || st == nil {
		return nil
	}
	return p
}

// patronesEn: el dispositivo pasa a ser el de antes por m, y los patrones que se heredan se quedan donde estaban.
func (gs *Estado) patronesEn(m Matriz) {
	for _, col := range []*Color{&gs.Relleno, &gs.Trazo} {
		if col.Patron != nil {
			p := *col.Patron
			p.Base = p.Base.Mul(m)
			col.Patron = &p
		}
	}
}

// heredaPatron: lo que se dibuje con el estado actual puede usar un patrón de fuera, que no se mueve con el dibujo: no vale
// hacerlo una vez y copiarlo en otros sitios.
func (it *Interprete) heredaPatron() bool {
	return it.gs.Relleno.Patron != nil || it.gs.Trazo.Patron != nil
}

// formaPatron: qué es la opacidad de lo que pinta p (nil, un color).
func (it *Interprete) formaPatron(p *Patron) formaFuente {
	if p != nil && p.Tipo == 1 && (it.dest.ko || it.soloForma) && (it.usaOpacidad(p.Recursos) || it.usaMascaras(p.Recursos)) {
		return formaDondeToca
	}
	return alfaEsForma
}

// teselas cacheadas: un patrón dibujado una vez a la escala del dispositivo.
type teselaClave struct {
	s          *pdf.Stream
	a, b, c, d int64
	r, g, bb   int32
	exacta     Matriz     // ver claveExacta
	color      [3]float32 // lo mismo
	tinta      *parteTinta
	fondo      fondoTesela
}

// fondoTesela: el color, con su alfa ya multiplicado, sobre el que se dibuja una celda que se funde con lo de debajo.
type fondoTesela struct {
	si bool
	c  [4]float32
}

type tesela struct {
	usada
	w, h  int
	px    []float32 // RGBA premultiplicado
	paso  int       // de la filtrada: a cuántos texeles está cada uno del siguiente (ver filtrar)
	media [4]float32

	mu   sync.Mutex
	alin map[claveAlineada]*teselaAlineada

	unaFina sync.Once
	fina    *tesela // filtrada (ver filtrar)
}

// fuentePatron devuelve la fuente de color de un patrón para pintar dentro de r, o nil si hay que dibujarlo directamente.
func (it *Interprete) fuentePatron(p *Patron, col *Color, r IRect) Fuente {
	return it.fuentePatronSobre(p, col, r, fondoTesela{})
}

func (it *Interprete) fuentePatronSobre(p *Patron, col *Color, r IRect, fondo fondoTesela) Fuente {
	D := p.M.Mul(p.Base)
	inv, ok := D.Inversa()
	if !ok || !D.Finita() {
		return nil
	}
	if p.Tipo == 2 {
		sh := p.Sh
		var f Fuente
		switch sh.Tipo {
		case 1, 2, 3:
			f = it.fuenteSombreado(sh, D)
		default:
			if l := it.mallaEnLienzo(sh, D, it.limite()); l != nil {
				f = &fuenteLienzo{l: l}
			}
		}
		if n := sh.Esp.N(); n > 0 && len(sh.Fondo) >= n {
			// /Background: el color de lo que el sombreado no cubre (solo cuando se usa como patrón).
			r, g, b := sh.Esp.RGB(sh.Fondo[:n])
			f = &fuenteConFondo{f: f, r: r, g: g, b: b}
		}
		if f != nil && len(sh.Caja) >= 4 {
			f = &fuenteRecortada{f: f, inv: inv, x0: min(sh.Caja[0], sh.Caja[2]), y0: min(sh.Caja[1], sh.Caja[3]),
				x1: max(sh.Caja[0], sh.Caja[2]), y1: max(sh.Caja[1], sh.Caja[3])}
		}
		return f
	}
	d := it.doc
	caja := d.Nums(p.Dict["BBox"])
	xs, _ := d.Num(p.Dict["XStep"])
	ys, _ := d.Num(p.Dict["YStep"])
	if len(caja) < 4 || xs == 0 || ys == 0 {
		return nil
	}
	xs, ys = math.Abs(xs), math.Abs(ys)
	bx0, by0 := min(caja[0], caja[2]), min(caja[1], caja[3])
	// Tamaño de la celda en el dispositivo.
	sx := math.Hypot(D[0], D[1]) * xs
	sy := math.Hypot(D[2], D[3]) * ys
	if celdaEnorme(sx, sy) {
		zona := r
		if it.enBandas != nil {
			zona = it.pagina // todas las bandas tienen que hacer lo mismo
		}
		if !demasiadasCeldas(D, caja, xs, ys, zona) || !(sx*sy < 1e300) {
			return nil // demasiado grande: se dibuja celda a celda
		}
		// Larguísima y muy sesgada: asoman miles. Va con una tesela de menos detalle por ese lado.
		sx, sy = min(sx, 2048), min(sy, 2048)
		if a := sx * sy; a > 1<<21 {
			sx, sy = sx*math.Sqrt((1<<21)/a), sy*math.Sqrt((1<<21)/a)
		}
	}
	t := it.teselaPatron(p, D, col, bx0, by0, xs, ys, sx, sy, fondo)
	if t == nil {
		return nil
	}
	if (sx < 1) != (sy < 1) {
		// Más estrecha que un píxel por un lado solo: en ese eje la tesela lleva ya su media (ver aplastar), así que da igual
		// cuántas celdas se cuenten como una.
		if sx < 1 {
			xs *= math.Ceil(1 / sx)
		} else {
			ys *= math.Ceil(1 / sy)
		}
	} else if sx < 1 {
		// Celdas menores que un píxel: el color medio.
		m := t.media
		if m[3] <= 0 {
			return &fuenteVacia{}
		}
		return &fuenteMedia{r: m[0] / m[3], g: m[1] / m[3], b: m[2] / m[3], a: m[3]}
	}
	f := &fuenteTesela{t: t, inv: inv, bx0: bx0, by0: by0, xs: xs, ys: ys}
	f.alinear()
	if l := math.Sqrt(math.Abs(inv.Det()) / (xs * ys) * float64(t.w) * float64(t.h)); f.al == nil && l > 1.5 {
		f.n = muestrasTesela(l)
		// Las pequeñas, casi siempre: cuesta poco y el patrón se suele usar muchas veces.
		if q := r.W() * r.H(); q > t.w*t.h/16 || q > t.w*t.h/128 && t.w*t.h*f.n*f.n <= 1<<21 || it.enBandas != nil { // r es lo de la banda, y todas tienen que hacer lo mismo
			f.filtrada = f.filtrar()
			f.columnas(r.X0, r.X1)
		}
	}
	return f
}

// fuenteRecortada deja otra fuente en la /BBox de su sombreado.
type fuenteRecortada struct {
	f              Fuente
	inv            Matriz
	x0, y0, x1, y1 float64
}

func (f *fuenteRecortada) Fila(y, x0, x1 int, out []float32) {
	f.f.Fila(y, x0, x1, out)
	for x := x0; x < x1; x++ {
		if u, v := f.inv.Aplicar(float64(x)+0.5, float64(y)+0.5); u < f.x0 || u > f.x1 || v < f.y0 || v > f.y1 {
			clear(out[4*(x-x0) : 4*(x-x0)+4])
		}
	}
}

// fuenteConFondo pone un color opaco detrás de otra fuente (que puede ser nil).
type fuenteConFondo struct {
	f       Fuente
	r, g, b float32
}

func (f *fuenteConFondo) Fila(y, x0, x1 int, out []float32) {
	if f.f != nil {
		f.f.Fila(y, x0, x1, out)
	}
	for i := 0; i+3 < len(out); i += 4 {
		o := out[i : i+4 : i+4]
		var a float32
		if f.f != nil {
			a = o[3]
		}
		if a <= 0 {
			o[0], o[1], o[2] = f.r, f.g, f.b
		} else if a < 1 {
			o[0], o[1], o[2] = o[0]*a+f.r*(1-a), o[1]*a+f.g*(1-a), o[2]*a+f.b*(1-a)
		}
		o[3] = 1
	}
}

type fuenteVacia struct{}

func (fuenteVacia) Fila(y, x0, x1 int, out []float32) {
	for i := 3; i < len(out); i += 4 {
		out[i] = 0
	}
}

type fuenteMedia struct{ r, g, b, a float32 }

func (f *fuenteMedia) Fila(y, x0, x1 int, out []float32) {
	for i := 0; i < len(out); i += 4 {
		out[i], out[i+1], out[i+2], out[i+3] = f.r, f.g, f.b, f.a
	}
}

// maxCopiasCelda: celdas que se dibujan como mucho para hacer una, cuando la /BBox se sale mucho de su paso.
const maxCopiasCelda = 1 << 11

// ladoMirarCopias: celdas, y texeles, del lado del dibujo en pequeño que dice qué copias pintan algo en la celda.
const ladoMirarCopias = 1 << 10

// celdasCerca: las ocho celdas de [a, b) más cercanas a la que tiene el origen, o las que haya.
func celdasCerca(a, b, origen float64) (float64, float64) {
	o := min(max(math.Round(origen), a), b-1)
	a = max(a, min(o-4, b-8))
	return a, min(b, a+8)
}

// teselaPatron dibuja (o recupera) una celda del patrón.
func (it *Interprete) teselaPatron(p *Patron, D Matriz, col *Color, bx0, by0, xs, ys, sx, sy float64, fondo fondoTesela) *tesela {
	k := teselaClave{s: p.St, a: cuantizar(D[0]), b: cuantizar(D[1]), c: cuantizar(D[2]), d: cuantizar(D[3]), exacta: it.claveExacta(Matriz{D[0], D[1], D[2], D[3]}), tinta: it.parte, fondo: fondo}
	pt, _ := pdf.Int(it.doc.Resolver(p.Dict["PaintType"]))
	if pt == 2 {
		k.r, k.g, k.bb = int32(col.r*1e4), int32(col.g*1e4), int32(col.b*1e4)
		if it.enBandas != nil {
			k.color = [3]float32{col.r, col.g, col.b}
		}
	}
	it.c.mu.Lock()
	t, ok := it.c.teselas[k]
	if ok {
		t.pag = it.c.pag
	}
	it.c.mu.Unlock()
	if ok {
		return t
	}
	if !it.entrar(p.St) {
		return nil
	}
	defer it.salir()
	return copiaBandas(it, it.c.teselas, k, func() *tesela {
		return it.dibujarTesela(p, col, pt, bx0, by0, xs, ys, sx, sy, fondo)
	}, func(t *tesela) {
		if t.pag == 0 {
			it.c.guardada(t)
		}
		t.pag = it.c.pag
	})
}

// maxPesoTeselas: con miles de patrones distintos en una página las teselas pasarían de varios gigas.
const maxPesoTeselas = 1 << 29

// guardada cuenta una tesela nueva, con c.mu cogido. Si ya ocupan demasiado se sueltan todas: se harán otra vez las que
// hagan falta.
func (c *Caches) guardada(t *tesela) {
	n := 2 * 4 * cap(t.px) // con la filtrada
	if c.pesoTes += n; c.pesoTes > maxPesoTeselas {
		clear(c.teselas)
		c.pesoTes = n
	}
}

// medidaTesela da el tamaño de la tesela de una celda de sx x sy píxeles y la matriz que lleva el patrón a ella.
func medidaTesela(D Matriz, bx0, by0, xs, ys, sx, sy float64) (w, h int, T Matriz) {
	f := escalaTesela(sx, sy, rejillaEntera(D, sx, sy))
	const minimo = 8
	w, h = max(int(math.Ceil(sx*f)), minimo), max(int(math.Ceil(sy*f)), minimo)
	return w, h, Matriz{float64(w) / xs, 0, 0, float64(h) / ys, -bx0 * float64(w) / xs, -by0 * float64(h) / ys}
}

func (it *Interprete) dibujarTesela(p *Patron, col *Color, pt int, bx0, by0, xs, ys, sx, sy float64, fondo fondoTesela) *tesela {
	w, h, T := medidaTesela(p.M.Mul(p.Base), bx0, by0, xs, ys, sx, sy)
	l := NuevoLienzo(IRect{0, 0, w, h})
	if fondo.si {
		for i := 0; i < len(l.P); i += 4 {
			copy(l.P[i:], fondo.c[:])
		}
	}
	caja := it.doc.Nums(p.Dict["BBox"])
	contenido := it.c.contenido(it.doc, p.St)
	// Copias desplazadas por si la caja se sale de la celda.
	cb := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	i0, i1 := math.Floor((bx0-cb.X1)/xs), math.Ceil((bx0+xs-cb.X0)/xs)
	j0, j1 := math.Floor((by0-cb.Y1)/ys), math.Ceil((by0+ys-cb.Y0)/ys)
	var conTinta []bool // las copias que pintan algo en la celda, si son tantas que vale la pena mirarlo
	alto := int(min(j1-j0, 1<<20))
	copia := func(i, j float64, l *Lienzo, T Matriz, fundido *cuentaFundido) {
		ctm := Matriz{1, 0, 0, 1, i * xs, j * ys}.Mul(T)
		gs := estadoInicial(ctm, nil)
		if pt == 2 {
			gs.Relleno = Color{Esp: esRGB{}, C: []float64{float64(col.r), float64(col.g), float64(col.b)}}
			gs.Relleno.actualizar(it.gs.Intento)
			gs.Trazo = gs.Relleno
		}
		h := it.subinterprete(l, gs, p.Recursos)
		h.baseFija = &ctm
		h.enCopia, h.fundido = true, fundido
		h.sinTrans = false    // la copia vale para todos sus usos, y cada uno la pasa por la suya
		h.colorFijo = pt == 2 // solo da la forma (8.7.3.3)
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
	}
	n := (i1 - i0) * (j1 - j0)
	ancho := int(min(i1-i0, 1<<20))
	if n > 64 && n <= maxCeldasCaja {
		// La caja entera en pequeño, con cada celda en un número entero de texeles, o al revés: dice qué copias hacen falta.
		kx, ky := max(1, min(8, ladoMirarCopias/ancho)), max(1, min(8, ladoMirarCopias/alto))
		cx, cy := (ancho+ladoMirarCopias-1)/ladoMirarCopias, (alto+ladoMirarCopias-1)/ladoMirarCopias // celdas por texel
		m := NuevoLienzo(IRect{0, 0, (ancho*kx + cx - 1) / cx, (alto*ky + cy - 1) / cy})
		ex, ey := float64(kx)/(xs*float64(cx)), float64(ky)/(ys*float64(cy))
		copia(0, 0, m, Matriz{ex, 0, 0, ey, ((i1-1)*xs - bx0) * ex, ((j1-1)*ys - by0) * ey}, fundidoCopia())
		m.vaciarCola()
		conTinta = make([]bool, ancho*alto)
		n = 0
		for q := 3; q < len(m.P); q += 4 {
			if m.P[q] > 0 {
				x, y := q/4%m.R.W()*cx/kx, q/4/m.R.W()*cy/ky
				for x1 := min(x+cx, ancho); x < x1; x++ {
					for y := y; y < min(q/4/m.R.W()*cy/ky+cy, alto); y++ {
						if c := &conTinta[(ancho-1-x)*alto+alto-1-y]; !*c {
							*c = true
							n++
						}
					}
				}
			}
		}
		m.Liberar()
	}
	if !(n <= 64 || n <= maxCopiasCelda && it.gastar(int64(n)*int64(len(contenido)+64))) {
		if total := float64(w*h) * float64(ancho) * float64(alto); conTinta != nil && !fondo.si && total > pixCajaPlegada {
			// Con tantas celdas, dos texeles por píxel: con más se tarda mucho y no se nota.
			q := math.Sqrt(pixCajaPlegada / total)
			w, h = min(w, max(int(float64(w)*q), int(math.Ceil(2*sx)), 8)), min(h, max(int(float64(h)*q), int(math.Ceil(2*sy)), 8))
			T = Matriz{float64(w) / xs, 0, 0, float64(h) / ys, -bx0 * float64(w) / xs, -by0 * float64(h) / ys}
			l.Liberar()
			l = NuevoLienzo(IRect{0, 0, w, h})
		}
		if conTinta != nil && !fondo.si && it.plegarCaja(l, conTinta, ancho, alto, len(contenido), func(i int, l *Lienzo) {
			// La caja entera, con la celda de la copia i a la izquierda.
			copia(0, 0, l, T.Mul(Matriz{1, 0, 0, 1, float64(i) * float64(w), (j1 - 1) * float64(h)}), fundidoCopia())
		}, int(i1)) {
			i1 = i0
		} else {
			conTinta = nil
			// Una caja muchísimo mayor que el paso: solo las celdas más cercanas al origen del patrón.
			i0, i1 = celdasCerca(i0, i1, bx0/xs)
			j0, j1 = celdasCerca(j0, j1, by0/ys)
		}
	}
	fundido := fundidoCopia()
	for i := i0; i < i1; i++ {
		for j := j0; j < j1; j++ {
			if conTinta == nil || conTinta[int(i-i0)*alto+int(j-j0)] {
				copia(i, j, l, T, fundido)
			}
		}
	}
	t := &tesela{w: w, h: h, px: l.P}
	if (sx < 1) != (sy < 1) {
		t.aplastar(sx < 1)
	} else if sx < 1 { // es lo único que se usa (ver fuentePatron)
		var s [4]float64
		for i := 0; i < len(l.P); i += 4 {
			for c := range s {
				s[c] += float64(l.P[i+c])
			}
		}
		for c := range s {
			t.media[c] = float32(s[c] / float64(w*h))
		}
	}
	return t
}

// pixCajaPlegada: los de la caja entera, si se puede con menos detalle (ver plegarCaja).
const pixCajaPlegada = 1 << 24

// maxCeldasCaja: celdas de la /BBox entre las que se busca cuáles pintan algo.
const maxCeldasCaja = 1 << 26

// plegarCaja hace la celda l de una vez, si las copias que hacen falta son muchas: dibuja la caja entera, por tiras de
// columnas, y pone unas celdas encima de otras en el orden de las copias. dibujar pone en un lienzo la caja, movida hasta que la
// celda de la copia i queda la primera.
func (it *Interprete) plegarCaja(l *Lienzo, conTinta []bool, ancho, alto, largo int, dibujar func(i int, l *Lienzo), i1 int) bool {
	const maxPix, maxTiras = 1 << 21, 256
	w, h := l.R.W(), l.R.H()
	if alto*h > maxPix/w {
		return false
	}
	por := min(ancho, maxPix/(w*h*alto))
	hay := make([]bool, (ancho+por-1)/por)
	tiras := 0
	for i := range ancho {
		if t := i / por; !hay[t] && slices.Contains(conTinta[i*alto:(i+1)*alto], true) {
			hay[t] = true
			tiras++
		}
	}
	if tiras > maxTiras || !it.gastar(int64(tiras)*int64(largo+64)) {
		return false
	}
	i0 := i1 - ancho
	for t, si := range hay {
		if !si {
			continue
		}
		// Las copias de a a b: la última es la celda de la izquierda.
		a, b := t*por, min((t+1)*por, ancho)
		g := NuevoLienzo(IRect{0, 0, (b - a) * w, alto * h})
		dibujar(i0+b-1, g)
		g.vaciarCola()
		for i := a; i < b; i++ {
			for j := range alto {
				if !conTinta[i*alto+j] {
					continue
				}
				for y := range h {
					de := g.P[4*(((alto-1-j)*h+y)*g.R.W()+(b-1-i)*w):][:4*w]
					en := l.P[4*y*w:][:4*w]
					for x := 0; x < len(de); x += 4 {
						if q := 1 - de[x+3]; q < 1 {
							en[x], en[x+1], en[x+2], en[x+3] = de[x]+q*en[x], de[x+1]+q*en[x+1], de[x+2]+q*en[x+2], de[x+3]+q*en[x+3]
						}
					}
				}
			}
		}
		g.Liberar()
	}
	return true
}

// aplastar pone en cada texel la media de su fila, o la de su columna.
func (t *tesela) aplastar(filas bool) {
	n, m, paso, otro := t.h, t.w, 4, 4*t.w
	if !filas {
		n, m, paso, otro = t.w, t.h, 4*t.w, 4
	}
	for i := range n {
		var s [4]float64
		for j := range m {
			for c, v := range t.px[i*otro+j*paso:][:4] {
				s[c] += float64(v)
			}
		}
		for j := range m {
			for c := range s {
				t.px[i*otro+j*paso+c] = float32(s[c] / float64(m))
			}
		}
	}
}

// mejorDirecto: las celdas del patrón son grandes, no caen sobre los píxeles (la tesela habría que remuestrearla, y
// con tantos píxeles no cabe dibujarla con más detalle) y la zona r a pintar no es mucho menor que una. Entonces se
// dibujan en su sitio, como las enormes: salen nítidas y son pocas.
func (it *Interprete) mejorDirecto(p *Patron, r IRect) bool {
	if p.Tipo != 1 || it.directas == nil {
		return false
	}
	D := p.M.Mul(p.Base)
	xs, _ := it.doc.Num(p.Dict["XStep"])
	ys, _ := it.doc.Num(p.Dict["YStep"])
	sx, sy := math.Hypot(D[0], D[1])*math.Abs(xs), math.Hypot(D[2], D[3])*math.Abs(ys)
	if !celdaDirecta(D, sx, sy) || demasiadasCeldas(D, it.doc.Nums(p.Dict["BBox"]), math.Abs(xs), math.Abs(ys), it.pagina) {
		return false
	}
	celdas := float64(r.W()) * float64(r.H()) / (sx * sy)
	hechas := it.directas[p.St]
	entera := rejillaEntera(D, sx, sy)
	if entera { // en una tesela tampoco salen mal: el cupo es entre todos los patrones, que pueden ir unos dentro de otros
		hechas = max(hechas, it.directas[nil])
	}
	if it.enBandas != nil {
		// r es lo que cae en la banda, y todas tienen que decidir lo mismo: por las celdas que caben en la página. Si
		// una llega al cupo, la página entera.
		if it.enBandas.pixeles/(sx*sy)+1 > maxDirectas {
			return false
		}
		if hechas+celdas+1 > maxDirectas {
			it.salirDeBandas()
		}
	} else if celdas < 0.25 || hechas+celdas+1 > maxDirectas {
		return false
	}
	it.directas[p.St] += celdas + 1
	if entera {
		it.directas[nil] += celdas + 1
	}
	return true
}

// celdaDirecta: las celdas de sx x sy píxeles salen mejor dibujadas en su sitio.
func celdaDirecta(D Matriz, sx, sy float64) bool {
	return sx*sy > maxEnTesela && (sx*sy*4 > 1<<21 || !rejillaEntera(D, sx, sy)) // sin más detalle no vale de copia
}

// celdaEnorme: no cabe en una tesela.
func celdaEnorme(sx, sy float64) bool { return sx > 2048 || sy > 2048 || sx*sy > 1<<21 }

// maxDirectas: celdas de un patrón que se dibujan en su sitio por página. Pasado el cupo se usa la tesela, que se
// dibuja una vez: así un patrón pintado mil veces, o patrones dentro de patrones, no multiplican el trabajo.
const maxDirectas = 24

// texelesTesela: lo que ocupa como mucho una tesela dibujada con más de dos texeles por píxel.
const texelesTesela = 1 << 20

// maxEnTesela: píxeles de la celda más grande que cabe en una tesela con mucho detalle.
const maxEnTesela = 1 << 15

// rejillaEntera: la celda no está girada y mide un número entero de píxeles.
func rejillaEntera(D Matriz, sx, sy float64) bool {
	entero := func(v float64) bool { return math.Abs(v-math.Round(v)) < 1e-6*v }
	return D[1] == 0 && D[2] == 0 && entero(sx) && entero(sy)
}

// escalaTesela: texeles por píxel con que se dibuja una celda de sx x sy píxeles. Hasta ocho, mientras no pase de
// texelesTesela: con dos queda borrosa si hay que remuestrearla, y aunque la rejilla caiga justo sobre los píxeles (ver
// alinear) lo que se funde dentro de la celda se funde ya promediado. Las grandes, con dos o con uno.
//
// Si la rejilla no cae sobre los píxeles, siete en vez de ocho: hay que filtrarla (ver filtrar), que cuesta como la cuarta
// potencia, y no se nota.
func escalaTesela(sx, sy float64, entera bool) float64 {
	switch {
	case sx*sy*64 <= texelesTesela && !entera:
		return 7
	case sx*sy*64 <= texelesTesela:
		return 8
	case sx*sy*16 <= texelesTesela:
		return 4
	}
	if sx*sy*4 > 1<<21 {
		return 1
	}
	return 2
}

type fuenteTesela struct {
	t        *tesela
	inv      Matriz
	bx0, by0 float64
	xs, ys   float64

	// Rejilla alineada (ver alinear): cada píxel es un elemento de al, ya mezclado.
	al       *teselaAlineada
	ai0, aj0 int // elemento de al del píxel (0, 0)
	ajPaso   int // +1 o -1: sentido de las filas de al al bajar una fila de píxeles

	// Rejilla sin alinear: muestras por eje de cada píxel, y la tesela ya filtrada con ellas (ver filaFina).
	n        int
	filtrada *tesela

	// Si la celda no está girada, los texeles y los pesos de cada columna desde colX0 valen para todas las filas (ver
	// filaRecta).
	colX0    int
	colDesde []int32
	colPesos [][4]float32
}

// teselaAlineada guarda, para una tesela dibujada a doble resolución, la media de cada bloque de 2x2
// texeles (con la paridad y el sentido vertical dados), ya en el formato de salida de Fila: es lo que
// dan las cuatro submuestras bilineales cuando caen justo en los centros de los texeles.
type teselaAlineada struct {
	w, h int
	px   []float32
}

type claveAlineada struct{ pi, pj, dir int }

// alinear mira si la rejilla de la tesela cae exactamente sobre los píxeles: sin giro, con dos texeles
// por píxel en cada eje y las submuestras en los centros de los texeles. Entonces la fila es una copia.
func (f *fuenteTesela) alinear() {
	t := f.t
	if t.w%2 != 0 || t.h%2 != 0 {
		return
	}
	W, H := float64(t.w), float64(t.h)
	m := f.inv
	// Texel (sin el desplazamiento de medio texel) en función del píxel: tu = a*x + b*y + c, tv = d*x + e*y + g.
	a, b, c := m[0]/f.xs*W, m[2]/f.xs*W, (m[4]-f.bx0)/f.xs*W
	d, e, g := m[1]/f.ys*H, m[3]/f.ys*H, (m[5]-f.by0)/f.ys*H
	const tol = 1e-7 // en texeles por píxel: menos de 1e-3 texeles de deriva en 10^4 píxeles
	if math.Abs(a-2) > tol || math.Abs(b) > tol || math.Abs(d) > tol || math.Abs(math.Abs(e)-2) > tol {
		return
	}
	// La submuestra (x+0.25, y+0.25) cae en el texel tu-0.5 = 2x + c, que tiene que ser entero.
	ci, gi := math.Round(c), 0.0
	dir := 1
	if e < 0 {
		dir = -1
		gi = math.Round(g - 1) // tv-0.5 = -2y - 1 + g en la submuestra de arriba
	} else {
		gi = math.Round(g)
	}
	if math.Abs(c-ci) > 1e-4 || (dir > 0 && math.Abs(g-gi) > 1e-4) || (dir < 0 && math.Abs(g-1-gi) > 1e-4) {
		return
	}
	if math.Abs(ci) > 1<<40 || math.Abs(gi) > 1<<40 {
		return
	}
	I0, J0 := modEntero(int64(ci), t.w), modEntero(int64(gi), t.h)
	f.al = t.alineada(claveAlineada{I0 & 1, J0 & 1, dir})
	f.ai0, f.aj0, f.ajPaso = I0>>1, J0>>1, dir
}

func modEntero(v int64, n int) int {
	r := int(v % int64(n))
	if r < 0 {
		r += n
	}
	return r
}

// alineada devuelve (y guarda) la tabla de bloques de 2x2 de la tesela con esa paridad y sentido.
func (t *tesela) alineada(k claveAlineada) *teselaAlineada {
	t.mu.Lock()
	defer t.mu.Unlock()
	if a, ok := t.alin[k]; ok {
		return a
	}
	w, h := t.w/2, t.h/2
	a := &teselaAlineada{w: w, h: h, px: make([]float32, 4*w*h)}
	for jj := 0; jj < h; jj++ {
		// Fila de texeles de las submuestras de arriba (y+0.25) y de abajo (y+0.75).
		j0 := 2*jj + k.pj
		j1 := j0 + k.dir
		j0, j1 = modEntero(int64(j0), t.h), modEntero(int64(j1), t.h)
		for ii := 0; ii < w; ii++ {
			i0 := 2*ii + k.pi
			i1 := (i0 + 1) % t.w
			i0 %= t.w
			// El mismo orden de sumas que Fila: (i0,j0), (i1,j0), (i0,j1), (i1,j1).
			var acc [4]float32
			for _, q := range [4][2]int{{i0, j0}, {i1, j0}, {i0, j1}, {i1, j1}} {
				p := t.px[4*(q[1]*t.w+q[0]):]
				acc[0] += p[0]
				acc[1] += p[1]
				acc[2] += p[2]
				acc[3] += p[3]
			}
			o := a.px[4*(jj*w+ii) : 4*(jj*w+ii)+4]
			al := acc[3] / 4
			if al <= 1e-6 {
				continue // o[3] = 0
			}
			o[0], o[1], o[2], o[3] = acc[0]/acc[3], acc[1]/acc[3], acc[2]/acc[3], min(al, 1)
		}
	}
	if t.alin == nil {
		t.alin = map[claveAlineada]*teselaAlineada{}
	}
	t.alin[k] = a
	return a
}

func (f *fuenteTesela) Fila(y, x0, x1 int, out []float32) {
	if a := f.al; a != nil {
		jj := modEntero(int64(f.aj0)+int64(f.ajPaso)*int64(y), a.h)
		fila := a.px[4*jj*a.w : 4*(jj+1)*a.w]
		ii := modEntero(int64(f.ai0)+int64(x0), a.w)
		o := out[:4*(x1-x0)]
		for len(o) > 0 {
			n := copy(o, fila[4*ii:])
			o = o[n:]
			ii = 0
		}
		return
	}
	t := f.t
	W, H := float64(t.w), float64(t.h)
	tw, th := t.w, t.h
	px := t.px
	// La transformación es afín: la posición en celdas de cada submuestra avanza de forma constante a lo
	// largo de la fila.
	m := f.inv
	dfu, dfv := m[0]/f.xs, m[1]/f.ys
	if f.n > 0 {
		f.filaFina(y, x0, x1, out)
		return
	}
	// Con más de dos texeles por píxel hacen falta más muestras para promediarlos todos.
	sub := subMuestras[:]
	if math.Hypot(m[0]/f.xs*W, m[1]/f.ys*H) > 2.5 || math.Hypot(m[2]/f.xs*W, m[3]/f.ys*H) > 2.5 {
		sub = subMuestras16[:]
	}
	nSub := float32(len(sub))
	var fu0, fv0 [16]float64
	for k, of := range sub {
		u, v := m.Aplicar(float64(x0)+of[0], float64(y)+of[1])
		fu0[k] = (u - f.bx0) / f.xs
		fv0[k] = (v - f.by0) / f.ys
	}
	n := x1 - x0
	out = out[:4*n]
	clear(out)
	// Si la fila sigue muchos píxeles dentro de una celda sin tocar su borde, esos van de una vez.
	du, dv := dfu*W, dfv*H
	largos := math.Abs(dfu) < 1.0/8 && math.Abs(dfv) < 1.0/8
	const margen = 1e-6 // el redondeo no puede sacarlos de la celda
	for k := range sub {
		for x := 0; x < n; x++ {
			dx := float64(x)
			fu := fu0[k] + dx*dfu
			fv := fv0[k] + dx*dfv
			tu := (fu-math.Floor(fu))*W - 0.5
			tv := (fv-math.Floor(fv))*H - 0.5
			if largos && tu >= margen && tv >= margen && tu < W-1-margen && tv < H-1-margen {
				u0, v0 := (fu0[k]-math.Floor(fu))*W-0.5, (fv0[k]-math.Floor(fv))*H-0.5
				_, xb := tramoDentro(u0, du, margen, W-1-margen, x, n)
				if _, xb = tramoDentro(v0, dv, margen, H-1-margen, x, xb); xb-x >= 3 {
					bilineal(out[4*x:4*xb], px, tw, u0, v0, du, dv, x, 1)
					x = xb - 1
					continue
				}
			}
			i0 := int(math.Floor(tu))
			j0 := int(math.Floor(tv))
			ax := float32(tu - float64(i0))
			ay := float32(tv - float64(j0))
			i1, j1 := i0+1, j0+1
			if i0 < 0 {
				i0 += tw
			}
			if j0 < 0 {
				j0 += th
			}
			if i1 >= tw {
				i1 -= tw
			}
			if j1 >= th {
				j1 -= th
			}
			p00 := px[4*(j0*tw+i0) : 4*(j0*tw+i0)+4 : 4*(j0*tw+i0)+4]
			p10 := px[4*(j0*tw+i1) : 4*(j0*tw+i1)+4 : 4*(j0*tw+i1)+4]
			p01 := px[4*(j1*tw+i0) : 4*(j1*tw+i0)+4 : 4*(j1*tw+i0)+4]
			p11 := px[4*(j1*tw+i1) : 4*(j1*tw+i1)+4 : 4*(j1*tw+i1)+4]
			w00 := (1 - ax) * (1 - ay)
			w10 := ax * (1 - ay)
			w01 := (1 - ax) * ay
			w11 := ax * ay
			acc := out[4*x : 4*x+4 : 4*x+4]
			acc[0] += p00[0]*w00 + p10[0]*w10 + p01[0]*w01 + p11[0]*w11
			acc[1] += p00[1]*w00 + p10[1]*w10 + p01[1]*w01 + p11[1]*w11
			acc[2] += p00[2]*w00 + p10[2]*w10 + p01[2]*w01 + p11[2]*w11
			acc[3] += p00[3]*w00 + p10[3]*w10 + p01[3]*w01 + p11[3]*w11
		}
	}
	for x := range n {
		o := out[4*x : 4*x+4 : 4*x+4]
		a := o[3] / nSub
		if a <= 1e-6 {
			o[3] = 0
			continue
		}
		o[0], o[1], o[2], o[3] = o[0]/o[3], o[1]/o[3], o[2]/o[3], min(a, 1)
	}
}

// muestrasTesela: por eje, para los texeles que abarca un píxel. Tienen que ser los mismos: así, si la celda cae justo
// sobre los píxeles, cada muestra da en el centro de un texel y no se emborrona nada; y si está girada cuentan todos.
func muestrasTesela(l float64) int { return min(max(int(math.Round(l)), 2), 8) }

// muestraTesela suma en s la media de n x n muestras interpoladas desde (u, v), en texeles, con pasos (du, dv) y (eu, ev).
func (t *tesela) muestraTesela(u, v, du, dv, eu, ev float64, n int) (s [4]float32) {
	tw, th, px := t.w, t.h, t.px
	for j := range n {
		su, sv := u+float64(j)*eu, v+float64(j)*ev
		for range n {
			fu, fv := math.Floor(su), math.Floor(sv)
			ax, ay := float32(su-fu), float32(sv-fv)
			a, b := int(fu), int(fv)
			for a < 0 {
				a += tw
			}
			for a >= tw {
				a -= tw
			}
			for b < 0 {
				b += th
			}
			for b >= th {
				b -= th
			}
			a1, b1 := a+1, b+1
			if a1 == tw {
				a1 = 0
			}
			if b1 == th {
				b1 = 0
			}
			p, q := px[4*b*tw:][:4*tw], px[4*b1*tw:][:4*tw]
			p0, p1, q0, q1 := p[4*a:][:4], p[4*a1:][:4], q[4*a:][:4], q[4*a1:][:4]
			w11 := ax * ay
			w10, w01 := ax-w11, ay-w11
			w00 := 1 - ax - w01
			s[0] += p0[0]*w00 + p1[0]*w10 + q0[0]*w01 + q1[0]*w11
			s[1] += p0[1]*w00 + p1[1]*w10 + q0[1]*w01 + q1[1]*w11
			s[2] += p0[2]*w00 + p1[2]*w10 + q0[2]*w01 + q1[2]*w11
			s[3] += p0[3]*w00 + p1[3]*w10 + q0[3]*w01 + q1[3]*w11
			su += du
			sv += dv
		}
	}
	inv := 1 / float32(n*n)
	for k := range s {
		s[k] *= inv
	}
	return s
}

// columnas prepara filaRecta para las columnas [x0, x1).
func (f *fuenteTesela) columnas(x0, x1 int) {
	m, t := f.inv, f.filtrada
	if !hayCubicaN || m[1] != 0 || m[2] != 0 || x1 <= x0 || 4*(x1-x0) < t.w || t.w < 4 || t.h < 4 {
		return
	}
	medio := 0.5
	if f.n%2 == 0 {
		medio = 1
	}
	f.colX0, f.colDesde, f.colPesos = x0, make([]int32, x1-x0), make([][4]float32, x1-x0)
	for i := range f.colDesde {
		u, _ := m.Aplicar(float64(x0+i)+0.5, 0)
		u = (u - f.bx0) / f.xs
		u = (u-math.Floor(u))*float64(t.w) - medio
		fu := math.Floor(u)
		f.colPesos[i] = cubica(float32(u - fu))
		f.colDesde[i] = int32(16 * modEntero(int64(fu)-1, t.w))
	}
}

var poolLinea sync.Pool // *[]float32: filas mezcladas (ver filaRecta)

// filaRecta es filaFina con la tesela filtrada y sin girar: todos los píxeles de la fila mezclan las mismas cuatro filas
// de texeles con los mismos pesos, así que se mezclan antes y a cada uno le quedan cuatro texeles en vez de dieciséis.
func (f *fuenteTesela) filaRecta(y, x0, x1 int, medio float64, out []float32) bool {
	t := f.filtrada
	i, n := x0-f.colX0, x1-x0
	if f.colDesde == nil || i < 0 || x1-f.colX0 > len(f.colDesde) || 4*n < t.w {
		return false
	}
	_, v := f.inv.Aplicar(0, float64(y)+0.5)
	v = (v - f.by0) / f.ys
	v = (v-math.Floor(v))*float64(t.h) - medio
	fv := math.Floor(v)
	cv := cubica(float32(v - fv))
	var filas [4][]float32
	for j := range filas {
		filas[j] = t.px[4*t.w*modEntero(int64(fv)-1+int64(j), t.h):][:4*t.w]
	}
	b, _ := poolLinea.Get().(*[]float32)
	if b == nil || cap(*b) < 4*(t.w+3) {
		b = new([]float32)
		*b = make([]float32, 4*(t.w+3))
	}
	l := (*b)[:4*(t.w+3)]
	mezclarFilasN(&l[0], &filas[0][0], &filas[1][0], &filas[2][0], &filas[3][0], &cv, t.w)
	copy(l[4*t.w:], l[:12]) // la celda se repite
	out = out[:4*n]
	filaCubicaN(&out[0], &l[0], &f.colDesde[i], &f.colPesos[i], n, 1e-6)
	poolLinea.Put(b)
	return true
}

// filaFina es Fila para una rejilla que no cae sobre los píxeles. Si f.filtrada, con una sola muestra de la tesela ya
// filtrada (ver filtrar).
func (f *fuenteTesela) filaFina(y, x0, x1 int, out []float32) {
	t, m, n := f.t, f.inv, f.n
	W, H := float64(t.w), float64(t.h)
	du, dv := m[0]/f.xs*W/float64(n), m[1]/f.ys*H/float64(n)
	eu, ev := m[2]/f.xs*W/float64(n), m[3]/f.ys*H/float64(n)
	// Con una matriz muy sesgada de una muestra a otra pasan muchas teselas; como se repite, basta con lo que sobra.
	if max(math.Abs(du), math.Abs(eu)) >= W || max(math.Abs(dv), math.Abs(ev)) >= H {
		du, dv, eu, ev = math.Remainder(du, W), math.Remainder(dv, H), math.Remainder(eu, W), math.Remainder(ev, H)
	}
	c, medio := 0.5/float64(n), 0.5
	if f.filtrada != nil {
		if n%2 == 0 {
			medio = 1
		}
		t, n, c = f.filtrada, 1, 0.5
		if f.filaRecta(y, x0, x1, medio, out) {
			return
		}
	}
	out = out[:4*(x1-x0)]
	for x := x0; x < x1; x++ {
		u, v := m.Aplicar(float64(x)+c, float64(y)+c)
		u, v = (u-f.bx0)/f.xs, (v-f.by0)/f.ys
		u, v = (u-math.Floor(u))*W-medio, (v-math.Floor(v))*H-medio
		var s [4]float32
		if f.filtrada != nil {
			s = t.muestraCubica(u, v)
		} else {
			s = t.muestraTesela(u, v, du, dv, eu, ev, n)
		}
		o := out[4*(x-x0):][:4]
		if a := s[3]; a > 1e-6 {
			o[0], o[1], o[2], o[3] = s[0]/a, s[1]/a, s[2]/a, min(a, 1)
		} else {
			o[3] = 0
		}
	}
}

// filtrar da la tesela con la media de las muestras de un píxel centrado en cada texel o, si n es par, en su esquina: es
// donde caen los centros de los píxeles cuando la rejilla coincide, y ahí no hay que interpolar. Son las mismas para todos
// los píxeles, así que sale a cuenta si se van a pintar más píxeles que texeles tiene.
func (f *fuenteTesela) filtrar() *tesela {
	t, m, n := f.t, f.inv, f.n
	t.unaFina.Do(func() {
		W, H := float64(t.w), float64(t.h)
		du, dv := m[0]/f.xs*W/float64(n), m[1]/f.ys*H/float64(n)
		eu, ev := m[2]/f.xs*W/float64(n), m[3]/f.ys*H/float64(n)
		c := float64(n-1) / 2
		medio := 0.0
		if n%2 == 0 {
			medio = 0.5
		}
		// La tesela lleva un margen que la repite, para no mirar los bordes en cada muestra.
		// Si pasa de una tesela, las muestras se llevan a la de al lado.
		margen := func(d float64, n int) (int, bool) {
			if !(d <= float64(n)) {
				return n/2 + 3, true
			}
			return int(math.Ceil(d)) + 3, false
		}
		mx, lejosX := margen(c*(math.Abs(du)+math.Abs(eu)), t.w)
		my, lejosY := margen(c*(math.Abs(dv)+math.Abs(ev)), t.h)
		if !lejosX && !lejosY {
			mx = max(mx, my)
			my = mx
		}
		aw := t.w + 2*mx
		// Todas las muestras, interpoladas, son una sola suma con pesos de los texeles de alrededor.
		pesos := map[[2]int]float32{}
		for k := range n * n {
			ki, kj := float64(k%n)-c, float64(k/n)-c
			u, v := medio+ki*du+kj*eu, medio+ki*dv+kj*ev
			fu, fv := math.Floor(u), math.Floor(v)
			i, j, x, y := int(fu), int(fv), float32(u-fu), float32(v-fv)
			if lejosX {
				i = modEntero(int64(i)+int64(t.w/2), t.w) - t.w/2
			}
			if lejosY {
				j = modEntero(int64(j)+int64(t.h/2), t.h) - t.h/2
			}
			q := 1 / float32(n*n)
			pesos[[2]int{j, i}] += (1 - x) * (1 - y) * q
			pesos[[2]int{j, i + 1}] += x * (1 - y) * q
			pesos[[2]int{j + 1, i}] += (1 - x) * y * q
			pesos[[2]int{j + 1, i + 1}] += x * y * q
		}
		// Interpolar entre dos texeles, a una fracción q de uno, emborrona como una varianza de q(1-q) texeles². Las
		// muestras son las mismas en todos: se quita de una vez, restando esa parte de la segunda derivada.
		var bu, bv float64
		for k := range n * n {
			ki, kj := float64(k%n)-c, float64(k/n)-c
			u, v := medio+ki*du+kj*eu, medio+ki*dv+kj*ev
			u, v = u-math.Floor(u), v-math.Floor(v)
			bu, bv = bu+u*(1-u), bv+v*(1-v)
		}
		if ku, kv := float32(bu/float64(2*n*n)), float32(bv/float64(2*n*n)); ku >= 1e-4 || kv >= 1e-4 {
			sin := pesos
			pesos = make(map[[2]int]float32, 2*len(sin))
			for p, q := range sin {
				pesos[p] += q * (1 + 2*ku + 2*kv)
				pesos[[2]int{p[0], p[1] - 1}] -= q * ku
				pesos[[2]int{p[0], p[1] + 1}] -= q * ku
				pesos[[2]int{p[0] - 1, p[1]}] -= q * kv
				pesos[[2]int{p[0] + 1, p[1]}] -= q * kv
			}
		}
		tomas := make([]toma, 0, len(pesos))
		for p, q := range pesos {
			if q != 0 {
				tomas = append(tomas, toma{16 * (p[0]*aw + p[1]), q})
			}
		}
		// Siempre en el mismo orden: el redondeo no puede depender del de un mapa.
		slices.SortFunc(tomas, func(a, b toma) int { return a.dist - b.dist })
		r := &tesela{w: t.w, h: t.h, px: make([]float32, len(t.px))}
		// ampliar deja en amp las filas [y0, y0+n) con las de alrededor.
		ampliar := func(amp []float32, y0, n int) {
			for y := range n + 2*my {
				fila := t.px[4*modEntero(int64(y0+y-my), t.h)*t.w:][:4*t.w]
				o := amp[4*y*aw:][:4*aw]
				for x := modEntero(int64(-mx), t.w); len(o) > 0; x = 0 {
					o = o[copy(o, fila[4*x:]):]
				}
			}
		}
		// Por trozos que quepan en la caché, cada uno con sus filas de alrededor. Si con ellas ya es casi toda la tesela, una
		// ampliación para todos: cada hilo con la suya serían gigas.
		trozo := max(2*my, 32)
		var entera []float32
		if my > 32 && 8*my > t.h {
			entera = tomarPix(4*aw*(t.h+2*my), false)
			ampliar(entera, 0, t.h)
		}
		paralelo(0, t.h, t.w*t.h*len(tomas)/8, func(ya, yb int) {
			if entera != nil {
				for y := ya; y < yb; y++ {
					convolucionar(r.px[4*y*t.w:][:4*t.w], entera, 4*((y+my)*aw+mx), tomas)
				}
				return
			}
			amp := tomarPix(4*aw*(trozo+2*my), false)
			for ; ya < yb; ya += trozo {
				n := min(trozo, yb-ya)
				ampliar(amp, ya, n)
				for y := range n {
					convolucionar(r.px[4*(ya+y)*t.w:][:4*t.w], amp, 4*((y+my)*aw+mx), tomas)
				}
			}
			(&Lienzo{P: amp}).Liberar()
		})
		if entera != nil {
			(&Lienzo{P: entera}).Liberar()
		}
		t.mu.Lock()
		t.fina = r
		t.mu.Unlock()
	})
	return t.fina
}

// cubica: los pesos de Catmull-Rom para una fracción q. No emborrona, como sí hace la interpolación lineal.
func cubica(q float32) [4]float32 {
	return [4]float32{q * (-0.5 + q*(1-0.5*q)), 1 + q*q*(-2.5+1.5*q), q * (0.5 + q*(2-1.5*q)), q * q * (-0.5 + 0.5*q)}
}

// muestraCubica lee la tesela, repetida, en (u, v) texeles.
func (t *tesela) muestraCubica(u, v float64) (s [4]float32) {
	fu, fv := math.Floor(u), math.Floor(v)
	cu, cv := cubica(float32(u-fu)), cubica(float32(v-fv))
	a, b := int(fu)-1, int(fv)-1
	if a < 0 || a >= t.w {
		a = modEntero(int64(a), t.w)
	}
	if b < 0 || b >= t.h {
		b = modEntero(int64(b), t.h)
	}
	if hayCubicaN && a+4 <= t.w && b+4 <= t.h {
		_ = t.px[4*((b+3)*t.w+a+4)-1]
		cubicaN(&t.px[4*(b*t.w+a)], 16*t.w, &cu, &cv, &s)
		return s
	}
	var col [4]int
	for i := range col {
		col[i] = 4 * a
		if a++; a == t.w {
			a = 0
		}
	}
	for j := range cv {
		fila := t.px[4*b*t.w:][:4*t.w]
		for i, x := range col {
			p, k := fila[x:][:4], cu[i]*cv[j]
			s[0], s[1], s[2], s[3] = s[0]+k*p[0], s[1]+k*p[1], s[2]+k*p[2], s[3]+k*p[3]
		}
		if b++; b == t.h {
			b = 0
		}
	}
	for i := range s {
		s[i] = max(s[i], 0)
	}
	return s
}

var subMuestras = [4][2]float64{{0.25, 0.25}, {0.75, 0.25}, {0.25, 0.75}, {0.75, 0.75}}

// subMuestras16: rejilla de 4x4.
var subMuestras16 = func() (s [16][2]float64) {
	for k := range s {
		s[k] = [2]float64{(float64(k%4) + 0.5) / 4, (float64(k/4) + 0.5) / 4}
	}
	return
}()

// fuenteLienzo lee los colores de un lienzo ya dibujado (premultiplicado).
type fuenteLienzo struct{ l *Lienzo }

func (f *fuenteLienzo) Fila(y, x0, x1 int, out []float32) {
	l := f.l
	for x := x0; x < x1; x++ {
		o := out[4*(x-x0) : 4*(x-x0)+4]
		if y < l.R.Y0 || y >= l.R.Y1 || x < l.R.X0 || x >= l.R.X1 {
			o[3] = 0
			continue
		}
		s := l.P[4*((y-l.R.Y0)*l.R.W()+(x-l.R.X0)):]
		a := s[3]
		if a <= 0 {
			o[3] = 0
			continue
		}
		o[0], o[1], o[2], o[3] = s[0]/a, s[1]/a, s[2]/a, a
	}
}

// caja añade el contorno de r transformado por m.
func (l *Lineas) caja(r Rect, m Matriz) {
	x := [5]float64{r.X0, r.X1, r.X1, r.X0, r.X0}
	y := [5]float64{r.Y0, r.Y0, r.Y1, r.Y1, r.Y0}
	for k := range 4 {
		ax, ay := m.Aplicar(x[k], y[k])
		bx, by := m.Aplicar(x[k+1], y[k+1])
		l.Add(ax, ay, bx, by)
	}
}

// junta es la parte c de un píxel de l que toca a una celda, y dentro el píxel más cercano de la celda sin borde, o un
// número negativo si cae fuera de lo que se pinta.
type junta struct {
	pix, dentro int32
	c           float32
}

// otraFila en junta.dentro: cae por encima o por debajo de lo que se pinta, y en una banda puede ser de la de al lado.
const otraFila = -2

// juntasCelda añade los píxeles de zona que cruza el borde de la celda caja (en el espacio de m).
func juntasCelda(js []junta, l *Lienzo, zona IRect, caja Rect, m, inv Matriz) []junta {
	r := caja.Transformar(m).Pixeles().Interseca(zona)
	if r.Vacio() {
		return js
	}
	px, py := math.Hypot(m[0], m[1]), math.Hypot(m[2], m[3])
	d := Rect{caja.X0 + 1.5/px, caja.Y0 + 1.5/py, caja.X1 - 1.5/px, caja.Y1 - 1.5/py}
	if d.Vacio() {
		return js
	}
	var q [8]float64
	q[0], q[1] = m.Aplicar(caja.X0, caja.Y0)
	q[2], q[3] = m.Aplicar(caja.X1, caja.Y0)
	q[4], q[5] = m.Aplicar(caja.X1, caja.Y1)
	q[6], q[7] = m.Aplicar(caja.X0, caja.Y1)
	// Los píxeles que cruza cada lado; en las esquinas se repiten.
	var pix [][2]int32
	for k := 0; k < 8; k += 2 {
		ax, ay, bx, by := q[k], q[k+1], q[(k+2)&7], q[(k+3)&7]
		if ay > by {
			ax, ay, bx, by = bx, by, ax, ay
		}
		for y := max(int(math.Floor(ay)), r.Y0); y < r.Y1 && float64(y) <= by; y++ {
			u, v := ax, bx
			if by > ay {
				u = ax + (bx-ax)*(max(float64(y), ay)-ay)/(by-ay)
				v = ax + (bx-ax)*(min(float64(y+1), by)-ay)/(by-ay)
			}
			for x := max(int(math.Floor(min(u, v))), r.X0); x < r.X1 && float64(x) <= max(u, v); x++ {
				pix = append(pix, [2]int32{int32(y), int32(x)})
			}
		}
	}
	slices.SortFunc(pix, func(a, b [2]int32) int { return cmp.Or(int(a[0]-b[0]), int(a[1]-b[1])) })
	w := l.R.W()
	entera := caja.Transformar(m).Pixeles()
	var t1, t2 [32]float64
	for _, e := range slices.Compact(pix) {
		y, x := int(e[0]), int(e[1])
		c, _ := areaEnCelda(q[:], entera, x, y, t1[:], t2[:])
		if c <= 0 || c >= 1 {
			continue
		}
		u, v := inv.Aplicar(float64(x)+0.5, float64(y)+0.5)
		u, v = m.Aplicar(max(d.X0, min(u, d.X1)), max(d.Y0, min(v, d.Y1)))
		i, j := int(math.Floor(u)), int(math.Floor(v))
		dentro := int32(-1)
		if i >= zona.X0 && i < zona.X1 && j >= zona.Y0 && j < zona.Y1 {
			dentro = int32((j-l.R.Y0)*w + i - l.R.X0)
		} else if j < zona.Y0 || j >= zona.Y1 {
			dentro = otraFila
		}
		js = append(js, junta{int32((y-l.R.Y0)*w + x - l.R.X0), dentro, c})
	}
	return js
}

// unirJuntas arregla los píxeles que se reparten dos celdas pegadas. Como cada una se recorta y se suaviza por su
// cuenta, y lo suyo suele acabar en el mismo borde, entre las dos asoma lo de detrás: ahí van los colores de dentro de
// cada celda, según lo que ocupa. fondo es lo que había en cada junta; donde no se ha pintado nada, no se toca.
func (l *Lienzo) unirJuntas(js []junta, fondo [][4]float32) {
	l.vaciarCola()
	l.ultimo = nil
	nuevos := make([][4]float32, len(js))
	for i := 0; i < len(js); {
		k, total, visto := i, float32(0), float32(0)
		var o [4]float32
		for ; k < len(js) && js[k].pix == js[i].pix; k++ {
			c := js[k].c
			total += c
			if js[k].dentro < 0 {
				continue
			}
			for q, v := range l.P[4*int(js[k].dentro):][:4] {
				o[q] += c * v
			}
			visto += c
		}
		if actual := [4]float32(l.P[4*int(js[i].pix):]); total > 0.99 && total < 1.01 && visto > 0 && actual != fondo[i] {
			if visto < total {
				// En el borde de lo que se pinta: con las celdas que se ven.
				for q := range o {
					o[q] *= total / visto
				}
			}
			nuevos[i] = o
		} else {
			nuevos[i] = actual
		}
		i = k
	}
	for i := range js {
		if i == 0 || js[i].pix != js[i-1].pix {
			copy(l.P[4*int(js[i].pix):], nuevos[i][:])
		}
	}
}

// maxCeldasDirectas: celdas que se dibujan una a una como mucho.
const maxCeldasDirectas = 4096

// maxCeldasFundidas: y de las que se funden con el fondo, que no valen hechas aparte. Su tope de verdad es lo que cuestan (ver
// patronConFondo).
const maxCeldasFundidas = 1 << 16

// celdasVisibles da entre qué celdas, por cada eje, se puede ver algo en r. cb es la /BBox.
func celdasVisibles(inv Matriz, cb Rect, xs, ys float64, r IRect) (i0, i1, j0, j1 float64) {
	vis := Rect{float64(r.X0), float64(r.Y0), float64(r.X1), float64(r.Y1)}.Transformar(inv)
	return math.Floor((vis.X0 - cb.X1) / xs), math.Ceil((vis.X1 - cb.X0) / xs), math.Floor((vis.Y0 - cb.Y1) / ys), math.Ceil((vis.Y1 - cb.Y0) / ys)
}

// demasiadasCeldas dice si en r asoman más de las que se dibujan una a una.
func demasiadasCeldas(D Matriz, caja []float64, xs, ys float64, r IRect) bool {
	return masCeldas(D, caja, xs, ys, r, maxCeldasDirectas)
}

func masCeldas(D Matriz, caja []float64, xs, ys float64, r IRect, tope float64) bool {
	inv, ok := D.Inversa()
	if !ok || len(caja) < 4 {
		return false
	}
	cb := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	i0, i1, j0, j1 := celdasVisibles(inv, cb, xs, ys, r)
	return (i1-i0)*(j1-j0) > tope
}

// celdasSueltas: las celdas de un patrón que asoman en una zona, para dibujarlas una a una.
type celdasSueltas struct {
	p              *Patron
	col            Color // una copia: en un trozo se dibujan cuando ya puede haber otro
	pt             int
	D, inv         Matriz
	caja           []float64
	cb             Rect
	xs, ys         float64
	i0, i1, j0, j1 int
	contenido      []byte
	contiguas      bool // cada una acaba donde empieza la siguiente
}

// celdasDe da las celdas de p que asoman en r, o nil si no hay o son demasiadas.
func (it *Interprete) celdasDe(p *Patron, col *Color, r IRect, tope float64) *celdasSueltas {
	d := it.doc
	D := p.M.Mul(p.Base)
	inv, ok := D.Inversa()
	if !ok {
		return nil
	}
	caja := d.Nums(p.Dict["BBox"])
	xs, _ := d.Num(p.Dict["XStep"])
	ys, _ := d.Num(p.Dict["YStep"])
	if len(caja) < 4 || xs == 0 || ys == 0 {
		return nil
	}
	xs, ys = math.Abs(xs), math.Abs(ys)
	cb := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	i0, i1, j0, j1 := celdasVisibles(inv, cb, xs, ys, r)
	if !((i1-i0)*(j1-j0) <= tope) || i1 < i0 || j1 < j0 {
		return nil
	}
	if max(-i0, i1, -j0, j1) > 1<<52 { // tan lejos del origen que contar celdas no avanza
		return nil
	}
	pt, _ := pdf.Int(d.Resolver(p.Dict["PaintType"]))
	px, py := math.Hypot(D[0], D[1]), math.Hypot(D[2], D[3]) // píxeles por unidad
	return &celdasSueltas{p: p, col: *col, pt: pt, D: D, inv: inv, caja: caja, cb: cb, xs: xs, ys: ys, i0: int(i0), i1: int(i1), j0: int(j0), j1: int(j1),
		contenido: it.c.contenido(d, p.St), contiguas: math.Abs(cb.X1-cb.X0-xs)*px < 0.01 && math.Abs(cb.Y1-cb.Y0-ys)*py < 0.01}
}

// dibujar ejecuta las celdas en dest, dentro de r.
func (c *celdasSueltas) dibujar(it *Interprete, dest *Lienzo, r IRect) {
	var js []junta
	var fondo [][4]float32
	if c.contiguas {
		dest.vaciarCola()
		for i := c.i0; i <= c.i1; i++ {
			for j := c.j0; j <= c.j1; j++ {
				js = juntasCelda(js, dest, r, c.cb.mover(float64(i)*c.xs, float64(j)*c.ys), c.D, c.inv)
			}
		}
		slices.SortStableFunc(js, func(a, b junta) int { return int(a.pix) - int(b.pix) })
		fondo = make([][4]float32, len(js))
		for i, e := range js {
			if e.dentro == otraFila {
				it.salirDeBandas()
			}
			fondo[i] = [4]float32(dest.P[4*int(e.pix):])
		}
	}
	for i := c.i0; i <= c.i1; i++ {
		for j := c.j0; j <= c.j1; j++ {
			ctm := Matriz{1, 0, 0, 1, float64(i) * c.xs, float64(j) * c.ys}.Mul(c.D)
			// Solo sus píxeles: recortar cada una de miles en toda la zona cuesta más que dibujarlas.
			suya := c.cb.Transformar(ctm).Pixeles().Interseca(r)
			if suya.Vacio() {
				continue
			}
			gs := estadoInicial(ctm, &Recorte{R: suya})
			gs.Trans = it.gs.Trans
			if c.pt == 2 {
				gs.Relleno = Color{Esp: esRGB{}, C: []float64{float64(c.col.r), float64(c.col.g), float64(c.col.b)}}
				gs.Relleno.actualizar(it.gs.Intento)
				gs.Trazo = gs.Relleno
			}
			h := it.subinterprete(dest, gs, c.p.Recursos)
			h.colorFijo = c.pt == 2
			h.baseFija, h.soloAlfa = &ctm, it.soloAlfa
			h.recortarCaja(c.caja)
			if h.limite().Vacio() {
				continue
			}
			h.Ejecutar(c.contenido)
		}
	}
	if c.contiguas {
		dest.unirJuntas(js, fondo)
	}
}

// pintarPatronDirecto dibuja un patrón de celdas enormes celda a celda, dentro de la cobertura.
func (it *Interprete) pintarPatronDirecto(cov *Cobertura, p *Patron, col *Color, alfa float32) {
	if p.Tipo != 1 || !it.entrar(p.St) {
		return
	}
	defer it.salir()
	c := it.celdasDe(p, col, cov.R, maxCeldasDirectas)
	if c == nil {
		return
	}
	// Si la zona es un rectángulo cubierto del todo (lo normal: "re f") y se pinta opaco y en modo normal,
	// las celdas van directas al destino con un recorte rectangular: sin lienzo intermedio. Pintar encima
	// en orden es lo mismo que componer el lienzo intermedio, que es opaco donde se pintó.
	if (!c.contiguas || it.dest.grab == nil) && alfa >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil && coberturaLlena(cov) {
		c.dibujar(it, it.dest, cov.R)
		return
	}
	dest := NuevoLienzo(cov.R)
	c.dibujar(it, dest, cov.R)
	dest.vaciarCola()
	if it.dest.grab != nil {
		dest.retenido = true
	}
	pt2 := Pintura{Fuente: &fuenteLienzo{dest}, Alfa: alfa, Modo: it.gs.Modo, Mascara: it.gs.Mascara, Forma: it.formaPatron(p)}
	if it.soloForma && pt2.Forma == formaDondeToca {
		pt2.Fuente = fuenteForma{pt2.Fuente, pt2.Forma}
	}
	it.dest.Componer(cov, cov.R, pt2)
	dest.Liberar()
}

// patronConFondo: las celdas tienen modos de fusión, y se funden también con lo que hay debajo de lo que se pinta: un patrón
// es un grupo no aislado (11.6.7). Si son demasiadas, se hace una tesela por cada color que haya debajo.
func (it *Interprete) patronConFondo(p *Patron, r IRect) modoFondo {
	if p.Tipo != 1 || r.Vacio() || it.soloAlfa || it.soloForma || it.dest.ko || !it.usaFusion(p.Recursos) {
		return noSeFunde
	}
	xs, _ := it.doc.Num(p.Dict["XStep"])
	ys, _ := it.doc.Num(p.Dict["YStep"])
	D, caja := p.M.Mul(p.Base), it.doc.Nums(p.Dict["BBox"])
	xs, ys = math.Abs(xs), math.Abs(ys)
	celda := math.Abs(D.Det()) * xs * ys
	if !(celda > 0) || len(caja) < 4 {
		return noSeFunde
	}
	if masCeldas(D, caja, xs, ys, it.pagina, maxCeldasFundidas) {
		return porFondos
	}
	// Lo que cuesta, en milmillonésimas de segundo.
	k := float64(it.finuraConFondo())
	if it.gs.Modo != FNormal {
		k *= 1.5 // se dibuja dos veces
	}
	pix, veces := float64(r.W())*float64(r.H()), max(1, math.Abs((caja[2]-caja[0])*(caja[3]-caja[1]))/(xs*ys))
	gasto := pix*k*k*40*veces + (pix/celda+1)*veces*(5e4+100*float64(len(it.c.contenido(it.doc, p.St))+it.pesoDentro(p.Recursos)))
	if !it.fundido.gastar(gasto) {
		it.salirDeBandas()
		return porFondos
	}
	return celdaACelda
}

// modoFondo: cómo se pinta un patrón que se funde con lo de debajo.
type modoFondo int

const (
	noSeFunde modoFondo = iota // no se funde
	celdaACelda
	porFondos // ver pintarPorFondos
)

// maxFundido: lo que se gasta en una página, como mucho, en patrones que se funden con el fondo.
var maxFundido = 1e9

// cuentaFundido: lo gastado en ellos. Lo que se pinta no puede depender de qué hilo llega antes: cada banda tiene su parte y,
// si se pasa, se dibuja la página entera; cada trozo de un contenido lleva su cuenta, y si con lo de los anteriores se pasa,
// se repite en su orden (ver interpar.go); y cada copia para las cachés tiene la suya, que la hace quien antes la necesita.
type cuentaFundido struct {
	n     atomic.Int64
	tope  float64
	antes *cuentaFundido // en un trozo, la de los que ya se han pintado: si con ella se pasa, se va a repetir seguro
}

func (c *cuentaFundido) gastar(ns float64) bool {
	if !(ns <= c.tope) {
		return false
	}
	n := c.n.Add(int64(ns))
	if c.antes != nil {
		n += c.antes.n.Load()
	}
	return float64(n) <= c.tope
}

// fundidoCopia es la cuenta para dibujar una copia.
func fundidoCopia() *cuentaFundido { return &cuentaFundido{tope: maxFundido / 16} }

// aplazaPatrones se llama antes de dejar para luego el dibujo de algo con esos recursos. En un trozo, los patrones que se
// funden dentro no se contarían en su orden: ese trozo se repite.
func (it *Interprete) aplazaPatrones(recursos pdf.Dict) {
	if it.dest.grab != nil && it.patronesFundidos(recursos) {
		it.fundido.n.Add(int64(2 * maxFundido))
	}
}

// pintarPatronConFondo pinta p como el grupo no aislado que es, dentro de la cobertura.
func (it *Interprete) pintarPatronConFondo(cov *Cobertura, p *Patron, col *Color, alfa float32, modo modoFondo) {
	var c *celdasSueltas
	if modo == celdaACelda { // si no, entra teselaPatron
		if !it.entrar(p.St) {
			return
		}
		defer it.salir()
		if c = it.celdasDe(p, col, cov.R, maxCeldasFundidas); c == nil {
			return
		}
	}
	D := p.M.Mul(p.Base)
	masc := &Cobertura{R: cov.R, A: slices.Clone(cov.A)}
	if it.gs.Mascara != nil {
		if masc = multiplicar(masc, it.gs.Mascara); masc == nil {
			return
		}
	}
	gs := estadoInicial(D, &Recorte{R: masc.R})
	gs.AlfaR, gs.Modo, gs.Mascara, gs.Intento = alfa, it.gs.Modo, masc, it.gs.Intento
	gs.Trans = it.gs.Trans
	h := it.subinterprete(it.dest, gs, p.Recursos)
	k := it.finuraConFondo()
	pintar := func(h *Interprete) { c.dibujarFino(h, h.dest, k) }
	if c == nil {
		pintar = func(h *Interprete) { h.pintarPorFondos(h.dest, masc, p, col) }
	}
	if gs.Modo == FNormal {
		h.grupoSobreFondo(D, masc.R, p.Recursos, nil, nil, false, pintar)
	} else {
		h.grupoFundido(D, masc.R, p.Recursos, nil, nil, false, pintar)
	}
}

// maxFondos: colores distintos que puede haber debajo de un patrón para hacerle una tesela con cada uno.
const maxFondos = 32

// pintarPorFondos pinta en g, donde deja masc, un patrón de muchísimas celdas que se funde con lo que ya hay. Lo que sale en un
// píxel solo depende de lo que hay debajo de él: vale una tesela dibujada sobre ese color, sin repetir las celdas. Si los colores
// son demasiados, una que solo se funde consigo misma.
func (it *Interprete) pintarPorFondos(g *Lienzo, masc *Cobertura, p *Patron, col *Color) {
	g.vaciarCola()
	r := g.R.Interseca(masc.R)
	if r.Vacio() {
		return
	}
	var fondos [][4]float32
	de := make([]uint8, r.W()*r.H()) // qué fondo tiene cada píxel, desde 1
	ult := 0
	for i := range de {
		x, y := r.X0+i%r.W(), r.Y0+i/r.W()
		if masc.A[(y-masc.R.Y0)*masc.R.W()+x-masc.R.X0] <= 0 {
			continue
		}
		c := [4]float32(g.P[4*((y-g.R.Y0)*g.R.W()+x-g.R.X0):])
		if ult >= len(fondos) || fondos[ult] != c {
			if ult = slices.Index(fondos, c); ult < 0 {
				if len(fondos) == maxFondos {
					fondos = nil
					break
				}
				ult = len(fondos)
				fondos = append(fondos, c)
			}
		}
		de[i] = uint8(ult + 1)
	}
	fila := make([]float32, 4*r.W())
	if fondos == nil {
		it.salirDeBandas()
		f := it.fuentePatron(p, col, r)
		if f == nil {
			return
		}
		for y := r.Y0; y < r.Y1; y++ {
			f.Fila(y, r.X0, r.X1, fila)
			o := g.P[4*((y-g.R.Y0)*g.R.W()+r.X0-g.R.X0):]
			for i := 0; i < len(fila); i += 4 {
				a := fila[i+3]
				for c := range 3 {
					o[i+c] = fila[i+c]*a + o[i+c]*(1-a)
				}
				o[i+3] = a + o[i+3]*(1-a)
			}
		}
		return
	}
	for k, c := range fondos {
		f := it.fuentePatronSobre(p, col, r, fondoTesela{true, c})
		if f == nil {
			return
		}
		for y := r.Y0; y < r.Y1; y++ {
			suyos := de[(y-r.Y0)*r.W():][:r.W()]
			a := slices.Index(suyos, uint8(k+1))
			if a < 0 {
				continue
			}
			b := r.W()
			for suyos[b-1] != uint8(k+1) {
				b--
			}
			f.Fila(y, r.X0+a, r.X0+b, fila[:4*(b-a)])
			for x := a; x < b; x++ {
				if suyos[x] != uint8(k+1) {
					continue
				}
				t, o := fila[4*(x-a):][:4], g.P[4*((y-g.R.Y0)*g.R.W()+r.X0+x-g.R.X0):][:4]
				o[0], o[1], o[2], o[3] = t[0]*t[3], t[1]*t[3], t[2]*t[3], t[3]
			}
		}
	}
}

// finuraConFondo: cuántas veces más grandes se dibujan las celdas que se funden con el fondo. Suelen ser pequeñas, y fundir la
// media de un píxel no es la media de lo fundido. Sale de la página, para que todas las bandas hagan lo mismo.
func (it *Interprete) finuraConFondo() int {
	if it.alDoble {
		return 1
	}
	switch n := it.pagina.W() * it.pagina.H(); {
	case n <= 1<<18:
		return 4
	case n <= 1<<21:
		return 2
	}
	return 1
}

// dibujarFino ejecuta las celdas sobre lo que ya hay en g, a k veces su tamaño, y lo deja reducido en él.
func (c celdasSueltas) dibujarFino(it *Interprete, g *Lienzo, k int) {
	if k == 1 {
		c.dibujar(it, g, g.R)
		return
	}
	g.vaciarCola()
	m := Matriz{float64(k), 0, 0, float64(k), 0, 0}
	c.D = c.D.Mul(m)
	c.inv, _ = c.D.Inversa()
	w, h := g.R.W(), g.R.H()
	r := IRect{k * g.R.X0, k * g.R.Y0, k * g.R.X1, k * g.R.Y1}
	l := &Lienzo{R: r, P: tomarPix(4*k*k*w*h, false)}
	paralelo(0, h, k*k*w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := l.P[4*k*w*k*y:]
			for x := range w {
				p := g.P[4*(y*w+x):][:4]
				for i := range k {
					copy(fila[4*(k*x+i):][:4], p)
				}
			}
			for j := 1; j < k; j++ {
				copy(fila[4*k*w*j:][:4*k*w], fila[:4*k*w])
			}
		}
	})
	it.alDoble, it.sobre = true, float64(k)*max(it.sobre, 1)
	c.dibujar(it, l, r)
	l.vaciarCola()
	q := 1 / float32(k*k)
	paralelo(0, h, k*k*w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			for x := range w {
				var s [4]float32
				for j := range k {
					f := l.P[4*(k*w*(k*y+j)+k*x):][:4*k]
					for ; len(f) >= 4; f = f[4:] {
						s[0], s[1], s[2], s[3] = s[0]+f[0], s[1]+f[1], s[2]+f[2], s[3]+f[3]
					}
				}
				o := g.P[4*(y*w+x):][:4]
				o[0], o[1], o[2], o[3] = s[0]*q, s[1]*q, s[2]*q, s[3]*q
			}
		}
	})
	l.Liberar()
}

// coberturaLlena dice si la cobertura vale 1 en todo su rectángulo.
func coberturaLlena(c *Cobertura) bool {
	w := c.R.W()
	for y := 0; y < c.R.H(); y++ {
		if c.Fil != nil && (c.Fil[2*y] > 0 || int(c.Fil[2*y+1]) < w-1) {
			return false
		}
		for _, v := range c.A[y*w : (y+1)*w] {
			if v < 1 {
				return false
			}
		}
	}
	return true
}

// bytes: la memoria que ocupa la tesela con sus copias alineadas.
func (t *tesela) bytes() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := cap(t.px)
	if t.fina != nil {
		n += cap(t.fina.px)
	}
	for _, a := range t.alin {
		if a != nil {
			n += cap(a.px)
		}
	}
	return 4 * n
}
