package render

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"gopdf/pdf"
)

// Sombreado ya leído.
type Sombreado struct {
	Tipo  int
	Esp   EspacioColor
	F     Funcion
	Dict  pdf.Dict
	St    *pdf.Stream
	Caja  []float64
	Fondo []float64
}

func (it *Interprete) leerSombreado(o any) *Sombreado {
	d := it.doc
	var dic pdf.Dict
	st := d.Str(o)
	if st != nil {
		dic = st.Dict
	} else {
		dic = d.Dic(o)
	}
	if dic == nil {
		return nil
	}
	t, _ := pdf.Int(d.Resolver(dic["ShadingType"]))
	s := &Sombreado{Tipo: t, Dict: dic, St: st}
	s.Esp = conIntento(it.c.espacioFijo(d, dic["ColorSpace"], it.recursos), it.gs.Intento)
	if s.Esp == nil || s.Esp.N() == 0 {
		s.Esp = esRGB{}
	}
	if it.parte != nil {
		s.Esp = it.c.envuelto(s.Esp, it.parte)
	}
	if fo := dic["Function"]; fo != nil {
		if s.F = it.c.funcion(d, fo); s.F == nil || !salidasDe(s.F, s.Esp.N()) {
			return nil
		}
		// Una función de tantas entradas como haga falta para el tipo; si no, el sombreado no vale.
		entradas := 1
		if t == 1 {
			entradas = 2
		}
		if m, ok := s.F.(*funcMuestreada); ok && len(m.tam) != entradas {
			return nil
		}
	}
	s.Caja = d.Nums(dic["BBox"])
	s.Fondo = d.Nums(dic["Background"])
	return s
}

// salidasDe dice si f da los n componentes de un color: ella sola, o una lista de n funciones de una salida.
func salidasDe(f Funcion, n int) bool {
	if l, ok := f.(*funcArray); ok {
		for _, g := range l.fs {
			if g.NumSalidas() != 1 {
				return false
			}
		}
	}
	return f.NumSalidas() == n
}

// sombreado ejecuta el operador sh: pinta el sombreado en toda la zona recortada.
func (it *Interprete) sombreado(nombre pdf.Name) {
	d := it.doc
	o := d.Dic(it.recursos["Shading"])[nombre]
	sh := it.leerSombreado(o)
	if sh == nil {
		return
	}
	lim := it.limite()
	if len(sh.Caja) >= 4 {
		r := Rect{min(sh.Caja[0], sh.Caja[2]), min(sh.Caja[1], sh.Caja[3]), max(sh.Caja[0], sh.Caja[2]), max(sh.Caja[1], sh.Caja[3])}
		lim = lim.Interseca(r.Transformar(it.gs.CTM).Pixeles())
		if m := it.gs.CTM; !lim.Vacio() && (m[1] != 0 || m[2] != 0) && (m[0] != 0 || m[3] != 0) {
			// Girada, la caja no es un rectángulo de píxeles: recorta como un trazado.
			it = it.subinterprete(it.dest, it.gs, it.recursos)
			it.recortarCaja(sh.Caja)
			lim = lim.Interseca(it.limite())
		}
	}
	if lim.Vacio() {
		return
	}
	var cov *Cobertura
	if !it.gs.Rec.esRect() {
		cov = it.gs.Rec.cobertura().comoMascara()
	}
	it.pintarSombreado(sh, it.gs.CTM, lim, cov, it.gs.AlfaR, false)
}

// pintarSombreado pinta sh (en el espacio que da ctm) dentro de lim y la cobertura cov (nil = todo).
// conFondo: para patrones de sombreado, pintar /Background fuera de la forma.
func (it *Interprete) pintarSombreado(sh *Sombreado, ctm Matriz, lim IRect, cov *Cobertura, alfa float32, conFondo bool) {
	switch sh.Tipo {
	case 1, 2, 3:
		zona := lim.Interseca(it.dest.R)
		if cov != nil {
			zona = zona.Interseca(cov.R)
		}
		if zona.Vacio() {
			return
		}
		f := it.fuenteSombreadoEn(sh, ctm, muestrasFuncion(zona.W()*zona.H()))
		if f == nil {
			return
		}
		if t := it.transfiere(alfa); t != nil {
			f = fuenteTransferida{f, t, it.parte}
		}
		it.dest.Componer(cov, lim, Pintura{Fuente: f, Alfa: alfa, Modo: it.gs.Modo, Mascara: it.gs.Mascara, Forma: alfaEsForma})
	case 4, 5, 6, 7:
		l := it.mallaEnLienzo(sh, ctm, lim)
		if l == nil {
			return
		}
		if t := it.transfiere(alfa); t != nil {
			l = &Lienzo{R: l.R, P: append([]float32(nil), l.P...)}
			t.pasar(l.P, it.parte)
		}
		if cov != nil && it.gs.Mascara == nil && !it.dest.ko { // en exclusión el recorte es forma, y la máscara no
			it.dest.ComponerLienzo(l, alfa, it.gs.Modo, cov, lim)
			return
		}
		if cov != nil {
			// El lienzo está en la caché: se trabaja sobre una copia.
			l = &Lienzo{R: l.R, P: append([]float32(nil), l.P...)}
			aplicarCoberturaLienzo(l, cov)
		}
		it.dest.ComponerLienzo(l, alfa, it.gs.Modo, it.gs.Mascara, lim)
	}
}

// aplicarCoberturaLienzo multiplica un lienzo premultiplicado por una cobertura.
func aplicarCoberturaLienzo(l *Lienzo, cov *Cobertura) {
	for y := l.R.Y0; y < l.R.Y1; y++ {
		for x := l.R.X0; x < l.R.X1; x++ {
			var c float32
			if y >= cov.R.Y0 && y < cov.R.Y1 && x >= cov.R.X0 && x < cov.R.X1 {
				c = cov.A[(y-cov.R.Y0)*cov.R.W()+(x-cov.R.X0)]
			}
			p := l.P[4*((y-l.R.Y0)*l.R.W()+(x-l.R.X0)):]
			p[0] *= c
			p[1] *= c
			p[2] *= c
			p[3] *= c
		}
	}
}

// fuenteSombreado da una fuente de color para los sombreados 1, 2 y 3.
func (it *Interprete) fuenteSombreado(sh *Sombreado, ctm Matriz) Fuente {
	return it.fuenteSombreadoEn(sh, ctm, 1)
}

// fuenteSombreadoEn: con n > 1, un sombreado de función da en cada píxel la media de n x n muestras.
func (it *Interprete) fuenteSombreadoEn(sh *Sombreado, ctm Matriz, n int) Fuente {
	d := it.doc
	switch sh.Tipo {
	case 1:
		if sh.F == nil {
			return nil
		}
		dom := d.Nums(sh.Dict["Domain"])
		if len(dom) < 4 {
			dom = []float64{0, 1, 0, 1}
		}
		m := Identidad
		if v := d.Nums(sh.Dict["Matrix"]); len(v) == 6 {
			m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
		}
		inv, ok := m.Mul(ctm).Inversa()
		if !ok {
			return nil
		}
		if n > 1 {
			f := 1 / float64(n)
			inv = Matriz{f, 0, 0, f, 0, 0}.Mul(inv)
		}
		return &fuenteFuncion{n: n, inv: inv, dom: [4]float64{dom[0], dom[1], dom[2], dom[3]}, f: sh.F, esp: sh.Esp}
	case 2, 3:
		if sh.F == nil {
			return nil
		}
		coords := d.Nums(sh.Dict["Coords"])
		dom := d.Nums(sh.Dict["Domain"])
		if len(dom) < 2 {
			dom = []float64{0, 1}
		}
		ext := [2]bool{}
		if e := d.Arr(sh.Dict["Extend"]); len(e) >= 2 {
			ext[0], _ = d.Resolver(e[0]).(bool)
			ext[1], _ = d.Resolver(e[1]).(bool)
		}
		inv, ok := ctm.Inversa()
		if !ok {
			return nil
		}
		f := &fuenteGradiente{inv: inv, tipo: sh.Tipo, t0: dom[0], t1: dom[1], ext: ext}
		if sh.Tipo == 2 {
			if len(coords) < 4 {
				return nil
			}
			copy(f.c[:4], coords)
			if f.c[0] == f.c[2] && f.c[1] == f.c[3] {
				return nil // sin eje no pinta nada (8.7.4.5.3)
			}
		} else {
			if len(coords) < 6 {
				return nil
			}
			copy(f.c[:], coords)
			if f.c[0] == f.c[3] && f.c[1] == f.c[4] && f.c[2] == f.c[5] {
				return nil // ni con los dos círculos iguales (8.7.4.5.4)
			}
		}
		f.lut = it.c.degradado(sh.F, sh.Esp, f.t0, f.t1)
		return f
	}
	return nil
}

// muestrasFuncion: muestras por eje y píxel de un sombreado de función que ocupa esos píxeles. Una función puede oscilar
// más deprisa que los píxeles, y con una muestra por píxel sale un color cualquiera de los que hay en él; en una zona
// pequeña (que suele ser una copia reducida que se repite mucho, y con ella su error) cuesta poco hacer la media.
func muestrasFuncion(pixeles int) int {
	return max(1, min(4, int(math.Sqrt(maxMuestrasFuncion/float64(max(1, pixeles))))))
}

const maxMuestrasFuncion = 16 << 10

type fuenteFuncion struct {
	n   int // muestras por eje y píxel (0: 1); inv va de muestras al espacio del sombreado
	inv Matriz
	dom [4]float64
	f   Funcion
	esp EspacioColor
}

// FuncionLote evalúa muchos puntos a la vez.
type FuncionLote interface {
	EvalLote(ins, outs [][]float64, n int)
}

// filasMedia: Filas con s.n x s.n muestras por píxel.
func (s *fuenteFuncion) filasMedia(ya, yb, x0, x1 int, out []float32) {
	n, w := s.n, x1-x0
	una := *s
	una.n = 1
	fino := make([]float32, 4*n*n*w*(yb-ya))
	una.Filas(ya*n, yb*n, x0*n, x1*n, fino)
	for i := 0; i < w*(yb-ya); i++ {
		var r, g, b, a float32
		for sy := range n {
			f := fino[4*n*((i/w*n+sy)*w+i%w):][:4*n]
			for ; len(f) >= 4; f = f[4:] {
				if f[3] != 0 {
					r, g, b, a = r+f[0], g+f[1], b+f[2], a+1
				}
			}
		}
		o := out[4*i : 4*i+4]
		o[3] = a / float32(n*n)
		if a > 0 {
			o[0], o[1], o[2] = r/a, g/a, b/a
		}
	}
}

func (s *fuenteFuncion) Fila(y, x0, x1 int, out []float32) {
	if s.n > 1 {
		s.filasMedia(y, y+1, x0, x1, out)
		return
	}
	if fl, ok := s.f.(FuncionLote); ok {
		s.filaLote(fl, y, x0, x1, out)
		return
	}
	n := s.esp.N()
	var in [2]float64
	var res [16]float64
	nf := max(n, s.f.NumSalidas())
	if nf > 16 {
		nf = 16
	}
	py := float64(y) + 0.5
	for x := x0; x < x1; x++ {
		u, v := s.inv.Aplicar(float64(x)+0.5, py)
		o := out[4*(x-x0) : 4*(x-x0)+4]
		if u < s.dom[0] || u > s.dom[1] || v < s.dom[2] || v > s.dom[3] {
			o[3] = 0
			continue
		}
		in[0], in[1] = u, v
		s.f.Eval(in[:], res[:nf])
		o[0], o[1], o[2] = s.esp.RGB(res[:n])
		o[3] = 1
	}
}

type fuenteGradiente struct {
	inv    Matriz
	tipo   int
	c      [6]float64
	t0, t1 float64
	ext    [2]bool
	lut    *tablaDegradado
}

// tablaDegradado: los colores de un degradado, de un extremo al otro.
type tablaDegradado [3 * 1024]float32

type claveDegradado struct {
	f      Funcion
	esp    EspacioColor
	t0, t1 float64
}

// maxDegradados: cuántas tablas de degradado se guardan (12 KB cada una).
const maxDegradados = 1024

// degradado da la tabla de colores de f en esp entre t0 y t1. Se guarda: un dibujo puede usar el mismo degradado en miles
// de sitios.
func (c *Caches) degradado(f Funcion, esp EspacioColor, t0, t1 float64) *tablaDegradado {
	k := claveDegradado{f, esp, t0, t1}
	guardar := reflect.TypeOf(f).Comparable() && reflect.TypeOf(esp).Comparable() && t0 == t0 && t1 == t1
	if guardar {
		c.mu.Lock()
		t := c.degradados[k]
		c.mu.Unlock()
		if t != nil {
			return t
		}
	}
	t := new(tablaDegradado)
	var in [1]float64
	n, pasos := esp.N(), len(t)/3
	out := make([]float64, max(8, n, f.NumSalidas()))
	previos := evalSeguidos(f, t0, t1, pasos)
	for k := range pasos {
		in[0] = t0 + (t1-t0)*float64(k)/float64(pasos-1)
		if previos != nil {
			clear(out)
			copy(out, previos[k*f.NumSalidas():][:f.NumSalidas()])
		} else {
			f.Eval(in[:], out[:max(n, f.NumSalidas())])
		}
		t[3*k], t[3*k+1], t[3*k+2] = esp.RGB(out[:n])
	}
	if guardar {
		c.mu.Lock()
		if len(c.degradados) >= maxDegradados {
			clear(c.degradados)
		}
		c.degradados[k] = t
		c.mu.Unlock()
	}
	return t
}

// evalSeguidos evalúa f en pasos puntos de t0 a t1, por lotes y entre varios hilos, si es un programa PostScript de una
// entrada (los hay de varios megas); si no, nil.
func evalSeguidos(f Funcion, t0, t1 float64, pasos int) []float64 {
	ps, ok := f.(*funcionPS)
	if !ok || ps.nIn != 1 || ps.nOut == 0 {
		return nil
	}
	res := make([]float64, pasos*ps.nOut)
	eval := func(a, b int) {
		in := make([]float64, b-a)
		for i := range in {
			in[i] = t0 + (t1-t0)*float64(a+i)/float64(pasos-1)
		}
		outs := make([][]float64, ps.nOut)
		for k := range outs {
			outs[k] = make([]float64, b-a)
		}
		ps.EvalLote([][]float64{in}, outs, b-a)
		for k, o := range outs {
			for i, v := range o {
				res[(a+i)*ps.nOut+k] = v
			}
		}
	}
	const lote = 32
	ini := time.Now()
	eval(0, min(lote, pasos))
	hilos := 1
	if time.Since(ini) > 100*time.Microsecond {
		hilos = runtime.GOMAXPROCS(0)
	}
	var sig atomic.Int64
	var wg sync.WaitGroup
	seguir := func() {
		for k := int(sig.Add(lote)); k < pasos; k = int(sig.Add(lote)) {
			eval(k, min(k+lote, pasos))
		}
	}
	for range hilos - 1 {
		wg.Go(seguir)
	}
	seguir()
	wg.Wait()
	return res
}

// filaRadial es Fila para lo más corriente de un radial: un círculo dentro del otro (a < 0), que da un s y solo uno con r >= 0
// en cada punto. Las cuentas son las de parametro.
func (g *fuenteGradiente) filaRadial(py float64, x0, x1, n int, out []float32) bool {
	r0 := g.c[2]
	cdx, cdy, dr := g.c[3]-g.c[0], g.c[4]-g.c[1], g.c[5]-r0
	a := cdx*cdx + cdy*cdy - dr*dr
	if math.Abs(a) < 1e-12*(cdx*cdx+cdy*cdy+dr*dr) || !(a < 0) {
		return false
	}
	m, m4, m5 := g.inv, py*g.inv[2], py*g.inv[3]
	fn := float64(n)
	for x := x0; x < x1; x++ {
		px := float64(x) + 0.5
		o := out[4*(x-x0):][:4]
		pdx, pdy := px*m[0]+m4+m[4]-g.c[0], px*m[1]+m5+m[5]-g.c[1]
		b := pdx*cdx + pdy*cdy + r0*dr
		disc := b*b - a*(pdx*pdx+pdy*pdy-r0*r0)
		if !(disc >= 0) {
			o[3] = 0
			continue
		}
		sq := math.Sqrt(disc)
		s, s2 := (b-sq)/a, (b+sq)/a // a < 0: el primero es el mayor
		if r0+s*dr < 0 || s > 1 && !g.ext[1] || s < 0 && !g.ext[0] {
			if s = s2; r0+s*dr < 0 || s > 1 && !g.ext[1] || s < 0 && !g.ext[0] {
				o[3] = 0
				continue
			}
		}
		c := g.lut[3*int(min(max(s, 0), 1)*fn+0.5):][:3]
		o[0], o[1], o[2], o[3] = c[0], c[1], c[2], 1
	}
	return true
}

func (g *fuenteGradiente) Fila(y, x0, x1 int, out []float32) {
	py := float64(y) + 0.5
	n := len(g.lut)/3 - 1
	if g.tipo == 3 && g.filaRadial(py, x0, x1, n, out) {
		return
	}
	for x := x0; x < x1; x++ {
		u, v := g.inv.Aplicar(float64(x)+0.5, py)
		o := out[4*(x-x0) : 4*(x-x0)+4]
		s, ok := g.parametro(u, v)
		if !ok {
			o[3] = 0
			continue
		}
		k := int(s*float64(n) + 0.5)
		if k < 0 {
			k = 0
		}
		if k > n {
			k = n
		}
		o[0], o[1], o[2], o[3] = g.lut[3*k], g.lut[3*k+1], g.lut[3*k+2], 1
	}
}

// parametro devuelve la posición normalizada [0,1] del punto en el gradiente.
func (g *fuenteGradiente) parametro(u, v float64) (float64, bool) {
	if g.tipo == 2 {
		dx, dy := g.c[2]-g.c[0], g.c[3]-g.c[1]
		den := dx*dx + dy*dy
		var t float64
		if den > 0 {
			t = ((u-g.c[0])*dx + (v-g.c[1])*dy) / den
		}
		if t < 0 {
			if !g.ext[0] {
				return 0, false
			}
			t = 0
		}
		if t > 1 {
			if !g.ext[1] {
				return 0, false
			}
			t = 1
		}
		return t, true
	}
	// Radial: buscar el mayor s con |p - c(s)| = r(s), r(s) >= 0.
	x0, y0, r0, x1, y1, r1 := g.c[0], g.c[1], g.c[2], g.c[3], g.c[4], g.c[5]
	cdx, cdy, dr := x1-x0, y1-y0, r1-r0
	pdx, pdy := u-x0, v-y0
	a := cdx*cdx + cdy*cdy - dr*dr
	b := pdx*cdx + pdy*cdy + r0*dr
	c := pdx*pdx + pdy*pdy - r0*r0
	var cand [2]float64
	nc := 0
	if math.Abs(a) < 1e-12*(cdx*cdx+cdy*cdy+dr*dr) {
		if b != 0 {
			cand[0] = c / (2 * b)
			nc = 1
		}
	} else {
		disc := b*b - a*c
		if disc < 0 {
			return 0, false
		}
		sq := math.Sqrt(disc)
		s1, s2 := (b+sq)/a, (b-sq)/a
		if s1 < s2 {
			s1, s2 = s2, s1
		}
		cand[0], cand[1] = s1, s2
		nc = 2
	}
	for k := 0; k < nc; k++ {
		s := cand[k]
		if r0+s*dr < 0 {
			continue
		}
		if s > 1 {
			if !g.ext[1] {
				continue
			}
			return 1, true
		}
		if s < 0 {
			if !g.ext[0] {
				continue
			}
			return 0, true
		}
		return s, true
	}
	return 0, false
}

// ---------------------------------------------------------------- mallas

// bitsValidos: las medidas que admite la norma en mallas y tablas, entre a y b (tablas 38 y 81 a 84). Con
// otras los datos no se pueden interpretar.
func bitsValidos(n, a, b int) bool {
	switch n {
	case 1, 2, 4, 8, 12, 16, 24, 32:
		return a <= n && n <= b
	}
	return false
}

// lectorBits lee enteros de n bits de un stream de malla.
type lectorBits struct {
	b   []byte
	pos int // en bits
}

func (l *lectorBits) leer(n int) (uint64, bool) {
	if n <= 0 {
		return 0, true
	}
	if n > 8*len(l.b)-l.pos {
		return 0, false
	}
	if n == 8 && l.pos&7 == 0 {
		v := uint64(l.b[l.pos>>3])
		l.pos += 8
		return v, true
	}
	if n == 16 && l.pos&7 == 0 {
		i := l.pos >> 3
		v := uint64(l.b[i])<<8 | uint64(l.b[i+1])
		l.pos += 16
		return v, true
	}
	if i := l.pos >> 3; n <= 56 && i+8 <= len(l.b) {
		v := binary.BigEndian.Uint64(l.b[i:]) << (l.pos & 7) >> (64 - n)
		l.pos += n
		return v, true
	}
	var v uint64
	for k := 0; k < n; k++ {
		i := l.pos >> 3
		bit := (l.b[i] >> (7 - uint(l.pos&7))) & 1
		v = v<<1 | uint64(bit)
		l.pos++
	}
	return v, true
}

func (l *lectorBits) alinear() { l.pos = (l.pos + 7) &^ 7 }

type vertice struct {
	x, y float64
	c    [8]float64
	mas  []float64 // los componentes que no caben en c
}

// maxTintas: los componentes que puede tener un espacio (DeviceN, anexo C).
const maxTintas = 32

func (v *vertice) comp(k int) *float64 {
	if k < len(v.c) {
		return &v.c[k]
	}
	return &v.mas[k-len(v.c)]
}

// mallaEnLienzo dibuja los triángulos de una malla en un lienzo del tamaño de lim (premultiplicado).
func (it *Interprete) mallaEnLienzo(sh *Sombreado, ctm Matriz, lim IRect) *Lienzo {
	if sh.St == nil {
		return nil
	}
	k := mallaClave{sh.St, ctm, lim, it.parte, it.gs.Intento}
	it.c.mu.Lock()
	l, ok := it.c.mallas[k]
	if ok && l != nil {
		l.pag = it.c.pag
	}
	it.c.mu.Unlock()
	if ok {
		return l
	}
	l = it.mallaEnLienzoSin(sh, ctm, lim)
	it.c.mu.Lock()
	if l != nil {
		l.pag = it.c.pag
	}
	it.c.mallas[k] = l
	it.c.mu.Unlock()
	return l
}

type mallaClave struct {
	s   *pdf.Stream
	ctm Matriz
	lim IRect

	parte   *parteTinta
	intento uint8
}

func (it *Interprete) mallaEnLienzoSin(sh *Sombreado, ctm Matriz, lim IRect) *Lienzo {
	d := it.doc
	t0 := time.Now()
	datos, err := pdf.DecodificarAcotado(sh.St, d)
	if err != nil {
		return nil
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "malla: inflar", len(datos)>>20, "MB en", time.Since(t0))
		defer func() { fmt.Fprintln(os.Stderr, "malla: total", time.Since(t0)) }()
	}
	dic := sh.Dict
	bpc, _ := pdf.Int(d.Resolver(dic["BitsPerCoordinate"]))
	bpcomp, _ := pdf.Int(d.Resolver(dic["BitsPerComponent"]))
	bpf, _ := pdf.Int(d.Resolver(dic["BitsPerFlag"]))
	dec := d.Nums(dic["Decode"])
	ncomp := sh.Esp.N()
	if sh.F != nil {
		ncomp = 1
	}
	if !bitsValidos(bpc, 1, 32) || !bitsValidos(bpcomp, 1, 16) || sh.Tipo != 5 && !bitsValidos(bpf, 2, 8) {
		return nil
	}
	if len(dec) < 4+2*ncomp || ncomp > maxTintas || sh.Esp.N() > maxTintas || sh.F != nil && sh.F.NumSalidas() > maxTintas {
		return nil
	}
	maxC := math.Pow(2, float64(bpc)) - 1
	maxK := math.Pow(2, float64(bpcomp)) - 1
	lb := &lectorBits{b: datos}
	leerV := func(v *vertice) bool {
		xr, ok1 := lb.leer(bpc)
		yr, ok2 := lb.leer(bpc)
		if !ok1 || !ok2 {
			return false
		}
		x := dec[0] + float64(xr)*(dec[1]-dec[0])/maxC
		y := dec[2] + float64(yr)*(dec[3]-dec[2])/maxC
		v.x, v.y = ctm.Aplicar(x, y)
		if v.mas = nil; ncomp > len(v.c) {
			v.mas = make([]float64, ncomp-len(v.c))
		}
		for k := 0; k < ncomp; k++ {
			cr, ok := lb.leer(bpcomp)
			if !ok {
				return false
			}
			*v.comp(k) = dec[4+2*k] + float64(cr)*(dec[5+2*k]-dec[4+2*k])/maxK
		}
		return true
	}
	l := NuevoLienzo(lim)
	ras := &rasTri{l: l, sh: sh, ncomp: ncomp}
	switch sh.Tipo {
	case 4:
		// Cada vértice ocupa octetos enteros (8.7.4.5.5).
		leerV := func(v *vertice) bool {
			ok := leerV(v)
			lb.alinear()
			return ok
		}
		lote := &loteTri{ras: ras}
		defer lote.pintar()
		var a, b, c, nuevo vertice
		hay := false
		for {
			f, ok := lb.leer(bpf)
			if !ok || !leerV(&nuevo) {
				break
			}
			switch f &= 3; { // solo cuentan los dos bits bajos (8.7.4.5.5)
			case f == 0:
				a = nuevo
				// Los dos siguientes son del mismo triángulo.
				var v2, v3 vertice
				if _, ok := lb.leer(bpf); !ok || !leerV(&v2) {
					continue
				}
				if _, ok := lb.leer(bpf); !ok || !leerV(&v3) {
					continue
				}
				b, c, hay = v2, v3, true
			case !hay || f == 3:
				continue
			case f == 1:
				a, b, c = b, c, nuevo
			default:
				b, c = c, nuevo
			}
			lote.tri(&a, &b, &c)
		}
	case 5:
		bitsV := (2*bpc + ncomp*bpcomp + 7) &^ 7 // también aquí cada vértice ocupa octetos enteros
		vpr, _ := pdf.Int(d.Resolver(dic["VerticesPerRow"]))
		// Hacen falta dos filas enteras: con menos datos no hay ningún triángulo, y el número de vértices por fila es
		// lo que diga el fichero.
		if vpr < 2 || vpr > len(datos)*8/(2*max(1, bitsV)) {
			return nil
		}
		if ncomp <= 8 && vpr >= 64 && len(datos) > 1<<20 {
			if mallaReticulaParalela(l, sh, datos, vpr, bpc, bpcomp, ncomp, dec, ctm) {
				return l
			}
		}
		lote := &loteTri{ras: ras}
		defer lote.pintar()
		prev := make([]vertice, vpr)
		cur := make([]vertice, vpr)
		fila := 0
		for {
			ok := true
			for k := 0; k < vpr; k++ {
				if !leerV(&cur[k]) {
					ok = false
					break
				}
				lb.alinear()
			}
			if !ok {
				break
			}
			if fila > 0 {
				for k := 0; k+1 < vpr; k++ {
					lote.tri(&prev[k], &prev[k+1], &cur[k])
					lote.tri(&prev[k+1], &cur[k+1], &cur[k])
				}
			}
			prev, cur = cur, prev
			fila++
		}
	case 6, 7:
		it.parches(sh, lb, bpf, ctm, ras)
	}
	return l
}

// rasTri pinta triángulos de Gouraud muestreando el centro de cada píxel. Los posteriores tapan a los
// anteriores, como manda la especificación.
type rasTri struct {
	l        *Lienzo
	sh       *Sombreado
	ncomp    int
	col, out [maxTintas]float64
	y0, y1   int // franja de filas que se puede escribir (si no está vacía)
	libres   *pixelesLibres
	lote     *loteMalla // si los colores salen de una fórmula
}

// pixelesLibres: los que quedan por pintar de una franja. Con ellos los triángulos se pintan del último al primero y cada
// píxel solo una vez: en una malla que se pisa mucho, casi todo lo que hay debajo no cuesta nada.
type pixelesLibres struct {
	w, y0  int
	filas  [][]int32 // por fila, el siguiente libre desde cada x; w es ninguno. Nula: están todos
	quedan int
}

func nuevosLibres(w, y0, y1 int) *pixelesLibres {
	return &pixelesLibres{w: w, y0: y0, filas: make([][]int32, y1-y0), quedan: w * (y1 - y0)}
}

func (l *pixelesLibres) fila(y int) []int32 {
	f := l.filas[y-l.y0]
	if f == nil {
		f = make([]int32, l.w+1)
		for x := range f {
			f[x] = int32(x)
		}
		l.filas[y-l.y0] = f
	}
	return f
}

// alguno dice si en el rectángulo, de columnas contadas desde el borde de la franja, queda alguno.
func (l *pixelesLibres) alguno(x0, y0, x1, y1 int) bool {
	x0, x1 = max(x0, 0), min(x1, l.w)
	y0, y1 = max(y0, l.y0), min(y1, l.y0+len(l.filas))
	if x0 >= x1 {
		return false
	}
	for y := y0; y < y1; y++ {
		if f := l.filas[y-l.y0]; f == nil || int(siguienteLibre(f, int32(x0))) < x1 {
			return true
		}
	}
	return false
}

// siguienteLibre es el primero que queda desde x.
func siguienteLibre(f []int32, x int32) int32 {
	for f[x] != x {
		f[x] = f[f[x]]
		x = f[x]
	}
	return x
}

// loteTri junta triángulos y los pinta de una vez, repartiendo las filas entre los hilos.
type loteTri struct {
	ras  *rasTri
	t    [][3]vertice
	area int // píxeles de sus cajas
	tope int // cuántos se juntan; cero, maxLoteTri
}

const maxLoteTri = 1 << 14

// Si lo de una tanda tapa muchas veces el lienzo, las siguientes se hacen más grandes: de cada una, lo tapado no cuesta nada,
// y cada tanda vuelve a pintarlo todo. Las de una malla corriente se quedan pequeñas, que gastan menos memoria.
const (
	vecesTapado = 4
	tandaTapada = 16 // cuántas veces más grande
)

func (l *loteTri) tri(a, b, c *vertice) {
	x0, y0, x1, y1 := l.ras.caja(a, b, c)
	if x0 > x1 || y0 > y1 {
		return
	}
	l.area += (x1 - x0 + 1) * (y1 - y0 + 1)
	if l.t = append(l.t, [3]vertice{*a, *b, *c}); len(l.t) >= max(l.tope, maxLoteTri) {
		l.pintar()
	}
}

func (l *loteTri) pintar() {
	R := l.ras.l.R
	alto := max(16, (R.H()+4*runtime.NumCPU()-1)/(4*runtime.NumCPU()))
	paralelo(0, (R.H()+alto-1)/alto, l.area, func(fa, fb int) {
		ya, yb := R.Y0+fa*alto, min(R.Y0+fb*alto, R.Y1)
		r := &rasTri{l: l.ras.l, sh: l.ras.sh, ncomp: l.ras.ncomp, y0: ya, y1: yb, libres: nuevosLibres(R.W(), ya, yb)}
		defer r.colorearPorLotes()()
		for i := len(l.t) - 1; i >= 0 && r.libres.quedan > 0; i-- {
			r.tri(&l.t[i][0], &l.t[i][1], &l.t[i][2])
		}
	})
	if l.area > vecesTapado*R.W()*R.H() && len(l.t) >= maxLoteTri {
		l.tope = tandaTapada * maxLoteTri
	}
	l.t, l.area = l.t[:0], 0
}

// loteMalla junta los píxeles de una malla cuyo color sale de una fórmula (una tinta plana, o /Function): por lotes, el código
// nativo cuesta muchas veces menos que píxel a píxel.
type loteMalla struct {
	f         *funcionPS
	alt       EspacioColor
	ins, outs [][]float64
	donde     []int32
	c         []float64
}

const pixLoteMalla = 512

// colorearPorLotes hace que r ponga los colores por lotes, si se puede. Al acabar hay que llamar a lo que devuelve.
func (r *rasTri) colorearPorLotes() func() {
	var f Funcion
	n, alt := r.ncomp, r.sh.Esp
	if r.sh.F != nil {
		f, n = r.sh.F, 1
	} else if e, ok := alt.(*esSeparacion); ok && !e.ninguno && e.alt != nil {
		f, alt = e.f, e.alt
	}
	ps, ok := f.(*funcionPS)
	if !ok || len(r.l.P) > math.MaxInt32 || ps.nOut < alt.N() {
		return func() {}
	}
	l := &loteMalla{f: ps, alt: alt, c: make([]float64, alt.N()), donde: make([]int32, 0, pixLoteMalla)}
	m := make([]float64, pixLoteMalla*(n+ps.nOut))
	for k := range n + ps.nOut {
		v := m[k*pixLoteMalla:][:pixLoteMalla:pixLoteMalla]
		if k < n {
			l.ins = append(l.ins, v)
		} else {
			l.outs = append(l.outs, v)
		}
	}
	r.lote = l
	return func() { l.pintar(r.l.P) }
}

func (l *loteMalla) poner(r *rasTri, col *[maxTintas]float64, donde int) {
	i := len(l.donde)
	for k := range l.ins {
		l.ins[k][i] = col[k]
	}
	if l.donde = append(l.donde, int32(donde)); len(l.donde) == pixLoteMalla {
		l.pintar(r.l.P)
	}
}

func (l *loteMalla) pintar(P []float32) {
	l.f.EvalLote(l.ins, l.outs, len(l.donde))
	for i, d := range l.donde {
		for k := range l.c {
			l.c[k] = l.outs[k][i]
		}
		p := P[d:][:4]
		p[0], p[1], p[2] = l.alt.RGB(l.c)
		p[3] = 1
	}
	l.donde = l.donde[:0]
}

func (r *rasTri) color(c []float64) (float32, float32, float32) {
	if r.sh.F != nil {
		n := r.sh.Esp.N()
		r.sh.F.Eval(c[:1], r.out[:max(n, r.sh.F.NumSalidas())])
		return r.sh.Esp.RGB(r.out[:n])
	}
	return r.sh.Esp.RGB(c[:r.ncomp])
}

// caja: los píxeles cuyo centro puede caer en el triángulo, con los dos extremos dentro. Vacía si x0 > x1 o y0 > y1.
func (r *rasTri) caja(a, b, c *vertice) (x0, y0, x1, y1 int) {
	R := r.l.R
	miny := min(a.y, b.y, c.y)
	maxy := max(a.y, b.y, c.y)
	if r.y1 > r.y0 && (maxy < float64(r.y0) || miny > float64(r.y1)) {
		return 0, 0, -1, -1
	}
	minx := min(a.x, b.x, c.x)
	maxx := max(a.x, b.x, c.x)
	// Centros de píxel dentro de la caja: x + 0.5 en [minx, maxx].
	x0 = int(math.Ceil(minx - 0.5))
	x1 = int(math.Floor(maxx - 0.5))
	y0 = int(math.Ceil(miny - 0.5))
	y1 = int(math.Floor(maxy - 0.5))
	if x0 < R.X0 {
		x0 = R.X0
	}
	if y0 < R.Y0 {
		y0 = R.Y0
	}
	if x1 >= R.X1 {
		x1 = R.X1 - 1
	}
	if y1 >= R.Y1 {
		y1 = R.Y1 - 1
	}
	if r.y1 > r.y0 {
		y0 = max(y0, r.y0)
		y1 = min(y1, r.y1-1)
	}
	return x0, y0, x1, y1
}

func (r *rasTri) tri(a, b, c *vertice) {
	R := r.l.R
	x0, y0, x1, y1 := r.caja(a, b, c)
	if x0 > x1 || y0 > y1 {
		return
	}
	den := (b.y-c.y)*(a.x-c.x) + (c.x-b.x)*(a.y-c.y)
	if den == 0 {
		return
	}
	inv := 1 / den
	col := &r.col
	for y := y0; y <= y1; y++ {
		py := float64(y) + 0.5
		var libres []int32
		if r.libres != nil {
			libres = r.libres.fila(y)
		}
		dentro := false
		for x := x0; x <= x1; x++ {
			if libres != nil {
				if x = int(siguienteLibre(libres, int32(x-R.X0))) + R.X0; x > x1 {
					break
				}
			}
			px := float64(x) + 0.5
			w0 := ((b.y-c.y)*(px-c.x) + (c.x-b.x)*(py-c.y)) * inv
			w1 := ((c.y-a.y)*(px-c.x) + (a.x-c.x)*(py-c.y)) * inv
			w2 := 1 - w0 - w1
			const eps = -1e-9
			if w0 < eps || w1 < eps || w2 < eps {
				if dentro {
					break // es convexo: a la derecha ya no hay más
				}
				continue
			}
			dentro = true
			if libres != nil {
				libres[x-R.X0]++
				r.libres.quedan--
			}
			for k := 0; k < min(r.ncomp, 8); k++ {
				col[k] = w0*a.c[k] + w1*b.c[k] + w2*c.c[k]
			}
			for k := 8; k < r.ncomp; k++ {
				col[k] = w0*a.mas[k-8] + w1*b.mas[k-8] + w2*c.mas[k-8]
			}
			donde := 4 * ((y-R.Y0)*R.W() + (x - R.X0))
			if r.lote != nil {
				r.lote.poner(r, col, donde)
				continue
			}
			rr, gg, bb := r.color(col[:])
			p := r.l.P[donde:]
			p[0], p[1], p[2], p[3] = rr, gg, bb, 1
		}
	}
}

// parche: los puntos de control, ya en píxeles, y los colores de las esquinas.
type parche struct {
	p      [16]vertice2
	col    [4][maxTintas]float64
	n      int     // trozos por lado
	y0, y1 float64 // entre qué filas cae
	pix    IRect   // los píxeles de R que puede tocar
}

type vertice2 struct{ x, y float64 }

// loteParches: cuántos se leen antes de dibujarlos. Todos de una vez serían muchos megas en una malla enorme.
const loteParches = 2048

// lotesParches: una página puede tener cientos de mallas de un parche, y cada uno ocupa más de 1 KB.
var lotesParches = sync.Pool{New: func() any { l := make([]parche, 0, 64); return &l }}

// parches convierte los parches de Coons (6) y tensoriales (7) en triángulos.
func (it *Interprete) parches(sh *Sombreado, lb *lectorBits, bpf int, ctm Matriz, ras *rasTri) {
	npts := 12
	if sh.Tipo == 7 {
		npts = 16
	}
	l := nuevoLectorParches(it.doc, sh, lb, ctm, ras.ncomp)
	if l == nil {
		return
	}
	R := ras.l.R
	mem := lotesParches.Get().(*[]parche)
	lote := (*mem)[:0]
	tope, area := loteParches, 0.0
	dibujar := func() {
		puntos := 0
		for i := range lote {
			puntos += (lote[i].n + 1) * (lote[i].n + 1)
		}
		// Cada hilo, unas filas: dentro de ellas van en su orden, que es el que dice cuál tapa a cuál.
		alto := max(32, (R.H()+4*runtime.NumCPU()-1)/(4*runtime.NumCPU())) // cada parche se subdivide en todas las que toca
		paralelo(0, (R.H()+alto-1)/alto, 64*puntos, func(fa, fb int) {
			ya, yb := R.Y0+fa*alto, min(R.Y0+fb*alto, R.Y1)
			r := &rasTri{l: ras.l, sh: sh, ncomp: ras.ncomp, y0: ya, y1: yb, libres: nuevosLibres(R.W(), ya, yb)}
			defer r.colorearPorLotes()()
			var g []vertice
			for i := len(lote) - 1; i >= 0 && r.libres.quedan > 0; i-- {
				if q := &lote[i]; q.y1 >= float64(ya) && q.y0 <= float64(yb) && r.libres.alguno(q.pix.X0-R.X0, q.pix.Y0, q.pix.X1-R.X0, q.pix.Y1) {
					g = q.triangulos(r, g)
				}
			}
		})
		if area > vecesTapado*float64(R.W())*float64(R.H()) && len(lote) >= loteParches {
			tope = 2 * tandaTapada * loteParches
		}
		lote, area = lote[:0], 0
	}
	defer func() {
		dibujar()
		if cap(lote) <= loteParches {
			*mem = lote
			lotesParches.Put(mem)
		}
	}()
	var prev parche
	hay := false
	for {
		f, ok := lb.leer(bpf)
		if !ok {
			return
		}
		f &= 3
		var q parche
		ini, ncol := 0, 0
		if f != 0 && hay {
			// Comparte un borde con el parche anterior.
			var idx [4]int
			var cidx [2]int
			switch f {
			case 1:
				idx = [4]int{3, 4, 5, 6}
				cidx = [2]int{1, 2}
			case 2:
				idx = [4]int{6, 7, 8, 9}
				cidx = [2]int{2, 3}
			default:
				idx = [4]int{9, 10, 11, 0}
				cidx = [2]int{3, 0}
			}
			for k := 0; k < 4; k++ {
				q.p[k] = prev.p[idx[k]]
			}
			q.col[0] = prev.col[cidx[0]]
			q.col[1] = prev.col[cidx[1]]
			ini, ncol = 4, 2
		}
		// Las coordenadas van seguidas; los colores, al final.
		for k := ini; k < npts; k++ {
			if !l.punto(&q.p[k]) {
				return
			}
		}
		for k := ncol; k < 4; k++ {
			if !l.color(q.col[k][:]) {
				return
			}
		}
		prev, hay = q, true
		if sh.Tipo == 6 {
			interiores(&q.p)
		}
		if !q.medir(R) {
			continue
		}
		area += float64(q.pix.W()) * float64(q.pix.H())
		if lote = append(lote, q); len(lote) >= tope {
			dibujar()
		}
	}
}

// medir calcula en cuántos trozos se parte y dónde cae; falso si queda fuera de R (no se sale de sus puntos de control).
func (q *parche) medir(R IRect) bool {
	x0, y0, x1, y1 := q.p[0].x, q.p[0].y, q.p[0].x, q.p[0].y
	for _, v := range q.p[1:] {
		x0, x1 = min(x0, v.x), max(x1, v.x)
		y0, y1 = min(y0, v.y), max(y1, v.y)
	}
	if x1 < float64(R.X0) || x0 > float64(R.X1) || y1 < float64(R.Y0) || y0 > float64(R.Y1) {
		return false
	}
	q.y0, q.y1 = y0, y1
	q.pix = Rect{max(x0, float64(R.X0)), max(y0, float64(R.Y0)), min(x1, float64(R.X1)), min(y1, float64(R.Y1))}.Pixeles()
	q.n = trozosParche(&q.p)
	return true
}

// triangulos subdivide el parche en una rejilla y la pinta. g es memoria para ella, que devuelve para el siguiente.
func (q *parche) triangulos(ras *rasTri, g []vertice) []vertice {
	N := q.n
	if len(g) < (N+1)*(N+1) {
		g = make([]vertice, (N+1)*(N+1))
	}
	pesos := pesosBernstein(N)
	c00, c01, c11, c10 := &q.col[0], &q.col[1], &q.col[2], &q.col[3]
	for i := 0; i <= N; i++ {
		u, bu := float64(i)/float64(N), &pesos[i]
		var a [4]vertice2 // la curva por v que queda en esa u
		for j := range a {
			for k := range bu {
				p := &q.p[ordenTensorial[k][j]]
				a[j].x += bu[k] * p.x
				a[j].y += bu[k] * p.y
			}
		}
		for j := 0; j <= N; j++ {
			v, bv := float64(j)/float64(N), &pesos[j]
			r := &g[i*(N+1)+j]
			r.x = bv[0]*a[0].x + bv[1]*a[1].x + bv[2]*a[2].x + bv[3]*a[3].x
			r.y = bv[0]*a[0].y + bv[1]*a[1].y + bv[2]*a[2].y + bv[3]*a[3].y
			if r.mas = nil; ras.ncomp > len(r.c) {
				r.mas = make([]float64, ras.ncomp-len(r.c))
			}
			for k := 0; k < ras.ncomp; k++ {
				// Esquinas: 0 (0,0), 1 (0,1), 2 (1,1), 3 (1,0) según el orden del parche.
				*r.comp(k) = (1-u)*(1-v)*c00[k] + (1-u)*v*c01[k] + u*v*c11[k] + u*(1-v)*c10[k]
			}
		}
	}
	// Donde el parche se pliega queda encima lo de mayor v y, a igual v, lo de mayor u (8.7.4.5.7).
	// Se pinta de lo de encima a lo de debajo (ver pixelesLibres).
	for j := N - 1; j >= 0; j-- {
		for i := N - 1; i >= 0; i-- {
			a, b := g[i*(N+1)+j:], g[(i+1)*(N+1)+j:]
			ras.tri(&b[0], &b[1], &a[1])
			ras.tri(&a[0], &b[0], &a[1])
		}
	}
	return g
}

// pesosBernstein: los de los cuatro puntos de una cúbica en cada i/n.
func pesosBernstein(n int) [][4]float64 {
	if p := bernsteinHechos[n].Load(); p != nil {
		return *p
	}
	p := make([][4]float64, n+1)
	for i := range p {
		t := float64(i) / float64(n)
		s := 1 - t
		p[i] = [4]float64{s * s * s, 3 * s * s * t, 3 * s * t * t, t * t * t}
	}
	bernsteinHechos[n].Store(&p)
	return p
}

var bernsteinHechos [maxTrozosParche + 1]atomic.Pointer[[][4]float64]

// lectorParches lee los puntos y los colores, que van por separado.
type lectorParches struct {
	lb          *lectorBits
	ctm         Matriz
	bpc, bpcomp int
	ncomp       int
	dec         []float64
	maxC, maxK  float64
}

func nuevoLectorParches(d *pdf.Doc, sh *Sombreado, lb *lectorBits, ctm Matriz, ncomp int) *lectorParches {
	l := &lectorParches{lb: lb, ctm: ctm, ncomp: ncomp, dec: d.Nums(sh.Dict["Decode"])}
	l.bpc, _ = pdf.Int(d.Resolver(sh.Dict["BitsPerCoordinate"]))
	l.bpcomp, _ = pdf.Int(d.Resolver(sh.Dict["BitsPerComponent"]))
	l.maxC, l.maxK = math.Pow(2, float64(l.bpc))-1, math.Pow(2, float64(l.bpcomp))-1
	if len(l.dec) < 4+2*ncomp {
		return nil
	}
	return l
}

func (l *lectorParches) punto(v *vertice2) bool {
	xr, ok1 := l.lb.leer(l.bpc)
	yr, ok2 := l.lb.leer(l.bpc)
	if !ok1 || !ok2 {
		return false
	}
	x := l.dec[0] + float64(xr)*(l.dec[1]-l.dec[0])/l.maxC
	y := l.dec[2] + float64(yr)*(l.dec[3]-l.dec[2])/l.maxC
	v.x, v.y = l.ctm.Aplicar(x, y)
	return true
}

func (l *lectorParches) color(c []float64) bool {
	for k := 0; k < l.ncomp; k++ {
		cr, ok := l.lb.leer(l.bpcomp)
		if !ok {
			return false
		}
		c[k] = l.dec[4+2*k] + float64(cr)*(l.dec[5+2*k]-l.dec[4+2*k])/l.maxK
	}
	return true
}

// interiores pone los cuatro puntos de control de dentro de un parche de Coons, que lo hacen tensorial (8.7.4.5.8).
func interiores(p *[16]vertice2) {
	poner := func(k, a, b, c, d, e, f, g, h int) {
		q := func(v func(int) float64) float64 {
			return (-4*v(a) + 6*(v(b)+v(c)) - 2*(v(d)+v(e)) + 3*(v(f)+v(g)) - v(h)) / 9
		}
		p[k].x, p[k].y = q(func(i int) float64 { return p[i].x }), q(func(i int) float64 { return p[i].y })
	}
	poner(12, 0, 1, 11, 3, 9, 8, 4, 6)
	poner(13, 3, 2, 4, 0, 6, 7, 11, 9)
	poner(15, 9, 8, 10, 6, 0, 1, 5, 3)
	poner(14, 6, 7, 5, 9, 3, 2, 10, 0)
}

// ordenTensorial: dónde está en el flujo el punto de control p[i][j], con i por u y j por v.
var ordenTensorial = [4][4]int{{0, 1, 2, 3}, {11, 12, 13, 4}, {10, 15, 14, 5}, {9, 8, 7, 6}}

// trozosParche: en cuántos trozos por lado se parte un parche, ya en píxeles, para que cada uno sea casi recto.
func trozosParche(p *[16]vertice2) int {
	d := 0.0
	for i := range 4 {
		for j := range 2 {
			for _, q := range [2][3]int{{ordenTensorial[i][j], ordenTensorial[i][j+1], ordenTensorial[i][j+2]},
				{ordenTensorial[j][i], ordenTensorial[j+1][i], ordenTensorial[j+2][i]}} {
				a, b, c := &p[q[0]], &p[q[1]], &p[q[2]]
				d = max(d, math.Hypot(a.x-2*b.x+c.x, a.y-2*b.y+c.y))
			}
		}
	}
	// La cuerda de un trozo de cúbica se aparta 6·d/(8·N²) como mucho: hasta un cuarto de píxel.
	return int(recortar(math.Ceil(math.Sqrt(3*d)), minTrozosParche, maxTrozosParche))
}

// minTrozosParche: también en los diminutos. Con menos, dos vecinos no siguen igual el borde que comparten y queda una rendija.
const minTrozosParche, maxTrozosParche = 8, 64

// FuenteFilas es una fuente que sabe calcular varias filas de una vez (más barato que fila a fila).
type FuenteFilas interface {
	Filas(ya, yb, x0, x1 int, out []float32)
}

// Filas evalúa las filas [ya, yb) como un solo lote: con funciones caras de duración muy desigual por
// píxel, un lote grande reparte mejor el coste fijo de cada paso entre los píxeles lentos.
func (s *fuenteFuncion) Filas(ya, yb, x0, x1 int, out []float32) {
	if s.n > 1 {
		s.filasMedia(ya, yb, x0, x1, out)
		return
	}
	fl, ok := s.f.(FuncionLote)
	if !ok {
		w := x1 - x0
		for y := ya; y < yb; y++ {
			s.Fila(y, x0, x1, out[4*w*(y-ya):4*w*(y-ya+1)])
		}
		return
	}
	w := x1 - x0
	total := w * (yb - ya)
	bf, _ := poolFilas.Get().(*bufFilas)
	if bf == nil {
		bf = &bufFilas{}
	}
	defer poolFilas.Put(bf)
	u, v, pos := bf.u[:0], bf.v[:0], bf.pos[:0]
	if cap(u) < total {
		u, v, pos = make([]float64, 0, total), make([]float64, 0, total), make([]int32, 0, total)
	}
	for y := ya; y < yb; y++ {
		py := float64(y) + 0.5
		for x := x0; x < x1; x++ {
			i := (y-ya)*w + (x - x0)
			a, b := s.inv.Aplicar(float64(x)+0.5, py)
			if a < s.dom[0] || a > s.dom[1] || b < s.dom[2] || b > s.dom[3] {
				out[4*i+3] = 0
				continue
			}
			u = append(u, a)
			v = append(v, b)
			pos = append(pos, int32(i))
		}
	}
	bf.u, bf.v, bf.pos = u, v, pos
	k := len(pos)
	if k == 0 {
		return
	}
	nf := max(s.esp.N(), s.f.NumSalidas())
	for len(bf.outs) < nf {
		bf.outs = append(bf.outs, nil)
	}
	outs := bf.outs[:nf]
	for i := range outs {
		if cap(outs[i]) < k {
			outs[i] = make([]float64, k)
		}
		outs[i] = outs[i][:k]
		if i >= s.f.NumSalidas() {
			clear(outs[i]) // salidas que la función no escribe
		}
	}
	fl.EvalLote([][]float64{u, v}, outs, k)
	n := s.esp.N()
	c := make([]float64, n)
	for i, p := range pos {
		for j := 0; j < n; j++ {
			c[j] = outs[j][i]
		}
		o := out[4*p : 4*p+4]
		o[0], o[1], o[2] = s.esp.RGB(c)
		o[3] = 1
	}
}

// bufFilas son los búferes de Filas, que se reutilizan de una llamada a otra.
type bufFilas struct {
	u, v []float64
	pos  []int32
	outs [][]float64
}

var poolFilas sync.Pool

func (s *fuenteFuncion) filaLote(fl FuncionLote, y, x0, x1 int, out []float32) {
	w := x1 - x0
	u := make([]float64, w)
	v := make([]float64, w)
	pos := make([]int32, 0, w)
	py := float64(y) + 0.5
	k := 0
	for x := x0; x < x1; x++ {
		a, b := s.inv.Aplicar(float64(x)+0.5, py)
		if a < s.dom[0] || a > s.dom[1] || b < s.dom[2] || b > s.dom[3] {
			out[4*(x-x0)+3] = 0
			continue
		}
		u[k], v[k] = a, b
		pos = append(pos, int32(x-x0))
		k++
	}
	if k == 0 {
		return
	}
	nf := max(s.esp.N(), s.f.NumSalidas())
	outs := make([][]float64, nf)
	for i := range outs {
		outs[i] = make([]float64, k)
	}
	fl.EvalLote([][]float64{u[:k], v[:k]}, outs, k)
	n := s.esp.N()
	c := make([]float64, n)
	for i, p := range pos {
		for j := 0; j < n; j++ {
			c[j] = outs[j][i]
		}
		o := out[4*p : 4*p+4]
		o[0], o[1], o[2] = s.esp.RGB(c)
		o[3] = 1
	}
}

// mallaReticulaParalela pinta una malla en retícula (tipo 5) grande. Los vértices se decodifican una vez, en
// paralelo y por filas (cada fila ocupa un número fijo de bits); luego cada hilo pinta una franja horizontal
// del lienzo recorriendo todos los triángulos en orden (así se respeta que los posteriores tapen a los
// anteriores), saltándose las filas de la malla que no tocan su franja. Falso, sin pintar nada, si conviene más loteTri.
func mallaReticulaParalela(l *Lienzo, sh *Sombreado, datos []byte, vpr, bpc, bpcomp, ncomp int, dec []float64, ctm Matriz) bool {
	bitsV := (2*bpc + ncomp*bpcomp + 7) &^ 7
	bitsFila := bitsV * vpr
	filas := len(datos) * 8 / bitsFila
	if filas < 2 {
		return true
	}
	t0 := time.Now()
	maxC := math.Pow(2, float64(bpc)) - 1
	maxK := math.Pow(2, float64(bpcomp)) - 1
	ex, ey := (dec[1]-dec[0])/maxC, (dec[3]-dec[2])/maxC
	var ek [8]float64
	for c := 0; c < ncomp; c++ {
		ek[c] = (dec[5+2*c] - dec[4+2*c]) / maxK
	}
	// Lo habitual: coordenadas de 16 bits y componentes de 8, todo alineado a byte. Entonces el color de
	// cada vértice se lee de los datos cuando hace falta y solo se guardan las posiciones.
	rapido := bpc == 16 && bpcomp == 8
	bytesV := 4 + ncomp
	xy := make([]float64, 2*filas*vpr)
	var cols [][8]float64
	if !rapido {
		cols = make([][8]float64, filas*vpr)
	}
	// Caja vertical de cada fila de vértices.
	ymin := make([]float64, filas)
	ymax := make([]float64, filas)
	paralelo(0, filas, filas*vpr, func(fa, fb int) {
		for f := fa; f < fb; f++ {
			lo, hi := math.Inf(1), math.Inf(-1)
			if rapido {
				o := f * vpr * bytesV
				for k := 0; k < vpr; k++ {
					xr := int(datos[o])<<8 | int(datos[o+1])
					yr := int(datos[o+2])<<8 | int(datos[o+3])
					o += bytesV
					x, y := ctm.Aplicar(dec[0]+float64(xr)*ex, dec[2]+float64(yr)*ey)
					xy[2*(f*vpr+k)], xy[2*(f*vpr+k)+1] = x, y
					lo, hi = min(lo, y), max(hi, y)
				}
			} else {
				lb := &lectorBits{b: datos, pos: f * bitsFila}
				for k := 0; k < vpr; k++ {
					lb.alinear()
					xr, _ := lb.leer(bpc)
					yr, _ := lb.leer(bpc)
					x, y := ctm.Aplicar(dec[0]+float64(xr)*ex, dec[2]+float64(yr)*ey)
					xy[2*(f*vpr+k)], xy[2*(f*vpr+k)+1] = x, y
					for c := 0; c < ncomp; c++ {
						cr, _ := lb.leer(bpcomp)
						cols[f*vpr+k][c] = dec[4+2*c] + float64(cr)*ek[c]
					}
					lo, hi = min(lo, y), max(hi, y)
				}
			}
			ymin[f], ymax[f] = lo, hi
		}
	})
	if tiempos {
		fmt.Fprintln(os.Stderr, "malla: vértices", time.Since(t0))
		defer func() { fmt.Fprintln(os.Stderr, "malla: pintar", time.Since(t0)) }()
	}
	R := l.R
	W, H := R.W(), R.H()
	// Si los triángulos son grandes para tantos como hay, se pisan mucho y conviene ir del último al primero.
	const cadaTri = 61
	area, vistos := 0., 0
	for k := 0; k+vpr+1 < filas*vpr; k += cadaTri {
		a, b, c := xy[2*k:], xy[2*k+2:], xy[2*(k+vpr):]
		area += math.Abs((b[0]-a[0])*(c[1]-a[1])-(c[0]-a[0])*(b[1]-a[1])) / 2
		vistos++
	}
	if area*cadaTri > 64*float64(W*H) && area > 32*float64(vistos) {
		return false
	}
	// Paso 1: para cada centro de píxel, el último triángulo que lo cubre (índice + 1; 0 es ninguno). Los
	// triángulos se reparten por filas de la malla; el orden se respeta con un máximo atómico.
	gan := make([]uint32, W*H)
	ntri := filas - 1
	paralelo(0, ntri, ntri*vpr*4, func(fa, fb int) {
		for f := fa; f < fb; f++ {
			if max(ymax[f], ymax[f+1]) < float64(R.Y0)-1 || min(ymin[f], ymin[f+1]) > float64(R.Y1)+1 {
				continue
			}
			p := xy[2*f*vpr : 2*(f+1)*vpr]
			q := xy[2*(f+1)*vpr : 2*(f+2)*vpr]
			base := uint32(f*(vpr-1)) * 2
			for k := 0; k+1 < vpr; k++ {
				t := base + uint32(2*k)
				marcarTri(gan, R, p[2*k], p[2*k+1], p[2*k+2], p[2*k+3], q[2*k], q[2*k+1], t+1)
				marcarTri(gan, R, p[2*k+2], p[2*k+3], q[2*k+2], q[2*k+3], q[2*k], q[2*k+1], t+2)
			}
		}
	})
	// Paso 2: el color de cada píxel sale de su triángulo ganador, con las mismas cuentas que rasTri.
	paralelo(0, H, W*H, func(ya, yb int) {
		ras := &rasTri{l: l, sh: sh, ncomp: ncomp}
		var cv [3][8]float64
		color := func(v, slot int) *[8]float64 {
			if !rapido {
				return &cols[v]
			}
			o := v*bytesV + 4
			for c := 0; c < ncomp; c++ {
				cv[slot][c] = dec[4+2*c] + float64(datos[o+c])*ek[c]
			}
			return &cv[slot]
		}
		for y := ya; y < yb; y++ {
			py := float64(y+R.Y0) + 0.5
			for x := 0; x < W; x++ {
				g := gan[y*W+x]
				if g == 0 {
					continue
				}
				t := int(g - 1)
				f, k := t/2/(vpr-1), t/2%(vpr-1)
				var va, vb, vc int
				if t%2 == 0 {
					va, vb, vc = f*vpr+k, f*vpr+k+1, (f+1)*vpr+k
				} else {
					va, vb, vc = f*vpr+k+1, (f+1)*vpr+k+1, (f+1)*vpr+k
				}
				ax, ay := xy[2*va], xy[2*va+1]
				bx, by := xy[2*vb], xy[2*vb+1]
				cx, cy := xy[2*vc], xy[2*vc+1]
				ca, cb, cc := color(va, 0), color(vb, 1), color(vc, 2)
				den := (by-cy)*(ax-cx) + (cx-bx)*(ay-cy)
				inv := 1 / den
				px := float64(x+R.X0) + 0.5
				w0 := ((by-cy)*(px-cx) + (cx-bx)*(py-cy)) * inv
				w1 := ((cy-ay)*(px-cx) + (ax-cx)*(py-cy)) * inv
				w2 := 1 - w0 - w1
				for q := 0; q < ncomp; q++ {
					ras.col[q] = w0*ca[q] + w1*cb[q] + w2*cc[q]
				}
				rr, gg, bb := ras.color(ras.col[:])
				p := l.P[4*(y*W+x):]
				p[0], p[1], p[2], p[3] = rr, gg, bb, 1
			}
		}
	})
	return true
}

// marcarTri apunta el triángulo t en los centros de píxel que cubre, si es posterior al que ya había. La
// prueba de dentro es la misma que la de rasTri.tri, para que el resultado no cambie.
func marcarTri(gan []uint32, R IRect, ax, ay, bx, by, cx, cy float64, t uint32) {
	y0 := int(math.Ceil(min(ay, by, cy) - 0.5))
	y1 := int(math.Floor(max(ay, by, cy) - 0.5))
	y0, y1 = max(y0, R.Y0), min(y1, R.Y1-1)
	if y0 > y1 {
		return
	}
	x0 := int(math.Ceil(min(ax, bx, cx) - 0.5))
	x1 := int(math.Floor(max(ax, bx, cx) - 0.5))
	x0, x1 = max(x0, R.X0), min(x1, R.X1-1)
	if x0 > x1 {
		return
	}
	den := (by-cy)*(ax-cx) + (cx-bx)*(ay-cy)
	if den == 0 {
		return
	}
	// Coordenadas baricéntricas: w0 y w1 son lineales en x y en y.
	inv := 1 / den
	w0x, w0y := (by-cy)*inv, (cx-bx)*inv
	w1x, w1y := (cy-ay)*inv, (ax-cx)*inv
	W := R.W()
	dx := float64(x0) + 0.5 - cx
	for y := y0; y <= y1; y++ {
		dy := float64(y) + 0.5 - cy
		f0, f1 := w0y*dy, w1y*dy
		fila := gan[(y-R.Y0)*W+x0-R.X0:]
		fila = fila[:x1-x0+1]
		dentro := false
		for i := range fila {
			px := dx + float64(i)
			w0, w1 := w0x*px+f0, w1x*px+f1
			const eps = -1e-9
			if min(w0, w1, 1-w0-w1) < eps {
				if dentro {
					break // es convexo: a la derecha ya no hay más
				}
				continue
			}
			dentro = true
			p := &fila[i]
			for {
				v := atomic.LoadUint32(p)
				if v >= t || atomic.CompareAndSwapUint32(p, v, t) {
					break
				}
			}
		}
	}
}
