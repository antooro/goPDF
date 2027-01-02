package render

import (
	"cmp"
	"math"
	"math/bits"
	"os"
	"slices"
	"sync"
	"sync/atomic"
)

// Rellenos que se cruzan o se pisan consigo mismos. El rasterizador suma en cada píxel el área con signo de todos los
// lados, y eso es lo cubierto solo si en él todo da las mismas vueltas: donde se pisan dos piezas del mismo sentido el
// borde cuenta doble, y donde se cruzan dos de sentido contrario se anulan. Aquí se mide, en unas líneas por píxel, lo
// que da esa suma y lo que de verdad cubre la regla, y se corrige la diferencia. Lo demás queda como estaba, exacto.

const (
	lineasBuscar     = 16      // en todo el relleno, para saber si se pisa
	minPisado        = 1. / 16 // píxeles, entre todas ellas: con menos son redondeos de piezas contiguas
	maxSegsPisado    = 1 << 15 // con más, mirarlo cuesta demasiado
	maxPisadosPagina = 1 << 24 // filas que cruzan los lados de los corregidos en toda la página
	modoPisado       = 1 << 4  // en elemCola.modo: hay que corregirlo
)

var sinSolapeRelleno = os.Getenv("GOPDF_SINSOLAPERELLENO") != ""

// cuentaPisados: lo gastado en la página en corregir trazos (ver trazosolape.go) y rellenos.
type cuentaPisados struct {
	atomic.Int64
	rellenos atomic.Int64
}

// simple: un solo triángulo, o un cuadrilátero que gira siempre al mismo lado. Son casi todos los rellenos.
func simple(ps []Polilinea) bool {
	if len(ps) != 1 {
		return len(ps) == 0
	}
	p := ps[0].P
	n := len(p) / 2
	if n > 3 && p[0] == p[2*n-2] && p[1] == p[2*n-1] {
		n--
	}
	if n != 4 {
		return n < 4
	}
	mas, menos := false, false
	for i := range n {
		j, k := (i+1)&3, (i+2)&3
		v := (p[2*j]-p[2*i])*(p[2*k+1]-p[2*j+1]) - (p[2*j+1]-p[2*i+1])*(p[2*k]-p[2*j])
		mas, menos = mas || v > 0, menos || v < 0
	}
	return !(mas && menos)
}

// cortesBuscar y memoriasRegla: cada letra Type 3 tiene su intérprete, y pedir esta memoria en cada uno cuesta más que usarla.
var (
	cortesBuscar  = sync.Pool{New: func() any { return new([lineasBuscar][]corteLinea) }}
	memoriasRegla = sync.Pool{New: func() any { return new(memoriaRegla) }}
)

// cortarBusca es cortarLineas para rellenoPisado: unas pocas líneas en toda la caja r y miles de tramos, que casi nunca
// cruzan ninguna. Los tramos van seguidos, y la línea en la que acaba uno sirve para el siguiente.
func cortarBusca(segs []float64, r IRect, escala float32, cortes *[lineasBuscar][]corteLinea) {
	for i := range cortes {
		cortes[i] = cortes[i][:0]
	}
	ox, oy, xmax, e := float64(r.X0), float64(r.Y0), float64(r.W()), float64(escala)
	porFila := lineasBuscar / float64(r.H())
	// linea es la primera que queda por debajo de la altura y.
	linea := func(y float64) int { return min(max(int((y-oy)*porFila+0.5), 0), lineasBuscar) }
	px, py, ka := math.NaN(), 0.0, 0
	for ; len(segs) >= 4; segs = segs[4:] {
		ax, ay, bx, by := segs[0], segs[1], segs[2], segs[3]
		if ax != px || ay != py {
			ka = linea(ay)
		}
		kb := linea(by)
		if ka != kb {
			lo, hi, d := ka, kb, corteLinea(1)
			if kb < ka {
				lo, hi, d = kb, ka, 0
			}
			x, y := ax-ox, (ay-oy)*porFila-0.5
			m := (bx - ax) / ((by - ay) * porFila)
			for k := lo; k < hi; k++ {
				cortes[k] = append(cortes[k], corteLinea(max(0, min(x+m*(float64(k)-y), xmax))*e)<<1|d)
			}
		}
		px, py, ka = bx, by, kb
	}
}

// cabe dice si un relleno es de los que se miran: ni tan simple que no puede pisarse, ni tan grande que no compensa.
func (cuenta *cuentaPisados) cabe(l *Lineas) bool {
	n := len(l.S) / 4
	if cuenta == nil || sinSolapeRelleno || n < 4 || n > maxSegsPisado || len(l.Trozos) > 0 {
		return false
	}
	r := l.Caja().Pixeles()
	return r.W() > 0 && r.H() > 0 && r.W() <= maxLadoSolape && r.H() <= maxLadoSolape
}

// mirarPisados mira qué rellenos de las colas se pisan: al pintarlas, entre varios hilos, y no al leer la página.
func mirarPisados(qs []*colaFranjas) {
	for _, q := range qs {
		if len(q.porVer) == 0 {
			continue
		}
		paralelo(0, len(q.porVer), 2*len(q.segs), func(a, b int) {
			for _, k := range q.porVer[a:b] {
				e := &q.elems[k]
				if q.pisados.rellenoPisado(q.segs[e.s0:e.s1], IRect{int(e.r.x0), int(e.r.y0), int(e.r.x1), int(e.r.y1)}) {
					e.modo |= modoPisado
				}
			}
		})
		q.porVer = q.porVer[:0]
	}
}

// rellenoPisado dice si en los tramos segs de un relleno, que se va a pintar en lim, hay algo que dé más de una vuelta, o unas
// a un lado y otras al otro.
func (cuenta *cuentaPisados) rellenoPisado(segs []float64, lim IRect) bool {
	if cuenta.rellenos.Load() > maxPisadosPagina {
		return false
	}
	c := Rect{segs[0], segs[1], segs[0], segs[1]}
	for s := segs; len(s) >= 4; s = s[4:] {
		c.X0, c.X1 = min(c.X0, s[0], s[2]), max(c.X1, s[0], s[2])
		c.Y0, c.Y1 = min(c.Y0, s[1], s[3]), max(c.Y1, s[1], s[3])
	}
	r := c.Pixeles()
	w := r.W()
	mem := cortesBuscar.Get().(*[lineasBuscar][]corteLinea)
	defer cortesBuscar.Put(mem)
	escala := escalaCortes(w)
	cortarBusca(segs, r, escala, mem)
	mas, menos, varias := uint64(0), uint64(0), uint64(0)
	tope := minPisado * float64(escala)
	for _, c := range mem {
		if float64(varias+min(mas, menos)) > tope {
			break // ya se sabe
		}
		if len(c) == 2 && (c[0]^c[1])&1 != 0 { // lo normal: entra y sale
			d := uint64(c[1]>>1) - uint64(c[0]>>1)
			if c[1]>>1 < c[0]>>1 {
				d = -d
			}
			if (c[0]&1 != 0) == (c[0]>>1 <= c[1]>>1) {
				mas += d
			} else {
				menos += d
			}
			continue
		}
		slices.Sort(c)
		v, ant := 0, corteLinea(0)
		for _, e := range c {
			d := uint64(e>>1 - ant)
			switch {
			case v > 1 || v < -1:
				varias += d
			case v > 0:
				mas += d
			case v < 0:
				menos += d
			}
			ant = e >> 1
			v += int(e&1)*2 - 1
		}
	}
	if float64(varias+min(mas, menos)) <= tope {
		return false
	}
	alto := 0.0
	y0, y1 := float64(lim.Y0), float64(lim.Y1)
	for s := segs; len(s) >= 4; s = s[4:] {
		alto += math.Abs(clampf(s[3], y0, y1) - clampf(s[1], y0, y1))
	}
	cuenta.rellenos.Add(int64(alto) + int64(len(segs)/4))
	return true
}

// memoriaRegla: la de corregirRegla, que cada hilo reutiliza. regla y neta están a cero entre una fila y otra.
type memoriaRegla struct {
	cortes      [][]corteLinea
	aux         []corteLinea
	regla, neta []float32
	tocados     []uint64 // un bit por columna
	verticales  []ladoVertical
	ordenados   []ladoVertical
	claves      [2][]uint64
	deBanda     []uint64  // en corregirVerticales, las columnas tocadas en alguna fila de la banda
	netaBanda   []float32 // y lo que ponen en neta los lados que la cruzan entera, igual en todas
	filas       filasLimpias
}

// corregirRegla corrige cov, de w x h píxeles desde (x0, y0), que es la cobertura de los segmentos segs con las áreas
// sumadas.
func (m *memoriaRegla) corregirRegla(segs []float64, cov []float32, x0, y0, w, h int, parImpar bool) {
	if len(m.regla) < w+2 {
		m.regla, m.neta, m.tocados = make([]float32, w+2), make([]float32, w+2), make([]uint64, (w+2+63)/64)
	}
	if soloVerticales(segs) {
		m.corregirVerticales(segs, cov, x0, y0, w, h, parImpar)
		return
	}
	if m.cortes == nil {
		m.cortes = make([][]corteLinea, bandaLineas*lineasTrazo)
	}
	ps := [1]Polilinea{{P: segs, Sueltas: true}}
	escala := escalaCortes(w)
	for ya := 0; ya < h; ya += bandaLineas {
		yb := min(ya+bandaLineas, h)
		k := ya % filasMirar
		if k == 0 {
			m.filas.mirar(segs, float64(x0), float64(y0+ya), w, min(filasMirar, h-ya))
		}
		limpias := m.filas.limpias[k : k+yb-ya]
		if !slices.Contains(limpias, false) {
			continue
		}
		cortarLineas(ps[:], IRect{x0, y0, x0 + w, y0 + h}, ya, (yb-ya)*lineasTrazo, lineasTrazo, escala, m.cortes)
		for y := ya; y < yb; y++ {
			if limpias[y-ya] {
				continue
			}
			if c := m.cortes[(y-ya)*lineasTrazo : (y-ya+1)*lineasTrazo]; m.ordenar(c) {
				m.corregirFila(c, cov[y*w:][:w], 1/escala, parImpar)
			}
		}
	}
}

// ladoVertical es un lado vertical de un relleno en una banda: las líneas de medir que cruza y dónde.
type ladoVertical struct {
	x      corteLinea // como en los cortes: el sitio y, en el último bit, el sentido
	ka, kb int32
	c      int32 // columna, y lo que le toca a ella (d0) y a la siguiente (d1) por línea
	d0, d1 float32
	// Lo que suman a las vueltas los lados que iban detrás y se han quitado (ver quitarSeguros).
	salto uint64
}

// ordenarVerticales da l por x, por dígitos si son muchos; el resultado puede quedar en memoria de m.
func (m *memoriaRegla) ordenarVerticales(l []ladoVertical) []ladoVertical {
	if len(l) < 256 {
		slices.SortStableFunc(l, func(a, b ladoVertical) int { return cmp.Compare(a.x, b.x) })
		return l
	}
	const bits = 11
	var n [3][1 << bits]int32
	a, b := slices.Grow(m.claves[0][:0], len(l))[:len(l)], slices.Grow(m.claves[1][:0], len(l))[:len(l)]
	m.claves = [2][]uint64{a, b}
	for i := range l {
		v := l[i].x
		a[i] = uint64(v)<<32 | uint64(i)
		n[0][v&(1<<bits-1)]++
		n[1][v>>bits&(1<<bits-1)]++
		n[2][v>>(2*bits)]++
	}
	for d := range n {
		t := int32(0)
		for i, k := range n[d] {
			n[d][i] = t
			t += k
		}
		s := uint(32 + d*bits)
		for _, v := range a {
			i := v >> s & (1<<bits - 1)
			b[n[d][i]] = v
			n[d][i]++
		}
		a, b = b, a
	}
	o := slices.Grow(m.ordenados[:0], len(l))[:len(l)]
	m.ordenados = o
	for i, v := range a {
		o[i] = l[uint32(v)]
	}
	return o
}

// soloVerticales dice si los tramos son todos verticales o tumbados, y tan pocos que las vueltas caben en 16 bits.
func soloVerticales(segs []float64) bool {
	if len(segs)/4 >= 1<<15 {
		return false
	}
	for ; len(segs) >= 4; segs = segs[4:] {
		if segs[0] != segs[2] && segs[1] != segs[3] {
			return false
		}
	}
	return true
}

// Las vueltas de las lineasTrazo líneas de una fila van juntas, de 16 en 16 bits, con ceroVueltas sumado.
const (
	unoVueltas  = 0x0001000100010001
	ceroVueltas = 0x8000 * unoVueltas
)

// tramoLineas[a][b] tiene un uno en las líneas de a a b.
var tramoLineas = func() (t [lineasTrazo + 1][lineasTrazo + 1][2]uint64) {
	for a := range t {
		for b := a; b <= lineasTrazo; b++ {
			for k := a; k < b; k++ {
				t[a][b][k/4] |= 1 << (k % 4 * 16)
			}
		}
	}
	return t
}()

// corregirVerticales es corregirRegla para los rellenos de rectángulos derechos: todas las líneas de una fila cortan cada lado
// en el mismo sitio, así que basta ordenar los lados una vez y llevar todas las líneas a la vez.
func (m *memoriaRegla) corregirVerticales(segs []float64, cov []float32, x0, y0, w, h int, parImpar bool) {
	escala := escalaCortes(w)
	inv := 1 / escala
	ox, xmax := float64(x0), float64(w)
	for ya := 0; ya < h; ya += bandaLineas {
		yb := min(ya+bandaLineas, h)
		oy, total := float64(y0+ya), float64((yb-ya)*lineasTrazo)
		bajo := float64(y0 + yb)
		l := m.verticales[:0]
		for s := segs; len(s) >= 4; s = s[4:] {
			if s[1] == s[3] || s[1] <= oy && s[3] <= oy || s[1] >= bajo && s[3] >= bajo {
				continue
			}
			lo, hi, d := (s[1]-oy)*lineasTrazo-0.5, (s[3]-oy)*lineasTrazo-0.5, corteLinea(1)
			if hi < lo {
				lo, hi, d = hi, lo, 0
			}
			ka, kb := int32(math.Ceil(max(0, min(lo, total)))), int32(math.Ceil(max(0, min(hi, total))))
			if ka < kb {
				l = append(l, ladoVertical{x: corteLinea(max(0, min(s[0]-ox, xmax))*float64(escala))<<1 | d, ka: ka, kb: kb})
			}
		}
		m.verticales = l
		l = m.ordenarVerticales(l)
		if len(m.netaBanda) < len(m.neta) {
			m.deBanda, m.netaBanda = make([]uint64, len(m.tocados)), make([]float32, len(m.neta))
		}
		clear(m.deBanda)
		clear(m.netaBanda)
		for i := range l {
			e := &l[i]
			x := float32(e.x>>1) * inv
			c := int(x)
			f := x - float32(c)
			e.c, e.d0, e.d1 = int32(c), 1-f, f
			m.deBanda[c>>6] |= 1 << (c & 63)
			m.deBanda[(c+1)>>6] |= 1 << ((c + 1) & 63)
			if e.ka == 0 && e.kb == int32(total) {
				n := float32(lineasTrazo)
				if e.x&1 == 0 {
					n = -n
				}
				m.netaBanda[c] += n * e.d0
				m.netaBanda[c+1] += n * e.d1
			}
		}
		if !parImpar {
			l = quitarSeguros(l, int32(total))
		}
		for y := ya; y < yb; y++ {
			copy(m.tocados, m.deBanda[:(w+2+63)/64])
			copy(m.neta, m.netaBanda[:w+2])
			m.filaVerticales(l, int32((y-ya)*lineasTrazo), int32(total), parImpar)
			m.barrer(cov[y*w:][:w], parImpar)
		}
	}
}

// filaVerticales pone en regla y neta los lados l en la fila cuya primera línea es k0.
func (m *memoriaRegla) filaVerticales(l []ladoVertical, k0, total int32, parImpar bool) {
	v0, v1, d0, d1, dentro := uint64(ceroVueltas), uint64(ceroVueltas), uint64(0), uint64(0), 0
	neta, regla := m.neta, m.regla
	for i := range l {
		e := &l[i]
		a, b := max(e.ka-k0, 0), min(e.kb-k0, lineasTrazo)
		if a >= b {
			v0, v1 = v0+e.salto, v1+e.salto
			continue
		}
		t, n := &tramoLineas[a][b], float32(b-a)
		if e.x&1 != 0 {
			v0, v1 = v0+t[0], v1+t[1]
		} else {
			v0, v1, n = v0-t[0], v1-t[1], -n
		}
		if b-a != lineasTrazo || e.ka != 0 || e.kb != total { // si no, ya está
			ne := (*[2]float32)(neta[e.c:])
			ne[0] += n * e.d0
			ne[1] += n * e.d1
		}
		q0, q1 := v0, v1
		if !parImpar { // un uno donde no es cero
			q0 ^= ceroVueltas
			q1 ^= ceroVueltas
			q0 = (q0&^ceroVueltas + (ceroVueltas - unoVueltas) | q0) >> 15
			q1 = (q1&^ceroVueltas + (ceroVueltas - unoVueltas) | q1) >> 15
		}
		q0, q1 = q0&unoVueltas, q1&unoVueltas
		if (q0^d0)|(q1^d1) != 0 {
			d0, d1 = q0, q1
			k := int((q0 + q1) * unoVueltas >> 48) // cuántas
			u := float32(k - dentro)
			dentro = k
			re := (*[2]float32)(regla[e.c:])
			re[0] += u * e.d0
			re[1] += u * e.d1
		}
		v0, v1 = v0+e.salto, v1+e.salto
	}
}

// quitarSeguros quita de l, en orden, los lados que cruzan la banda entera (de total líneas) y caen donde hay tantas vueltas que
// los demás, los que no la cruzan, no pueden dejarlas en cero: ahí está todo cubierto en cada fila. Lo que sumaban pasa al
// salto del lado anterior.
func quitarSeguros(l []ladoVertical, total int32) []ladoVertical {
	parciales := 0
	for i := range l {
		if l[i].ka != 0 || l[i].kb != total {
			parciales++
		}
	}
	q, v := l[:0], 0
	for _, e := range l {
		if e.ka != 0 || e.kb != total {
			q = append(q, e)
			continue
		}
		d := int(e.x&1)*2 - 1
		antes := v
		v += d
		// Seguro antes y después: ni lo destapa él ni lo tapa.
		if (antes > parciales && v > parciales || antes < -parciales && v < -parciales) && len(q) > 0 {
			if d > 0 {
				q[len(q)-1].salto += unoVueltas
			} else {
				q[len(q)-1].salto -= unoVueltas
			}
			continue
		}
		q = append(q, e)
	}
	return q
}

// ordenar ordena los cortes de las líneas de una fila. Falso si en ellas todo da una vuelta como mucho y al mismo lado:
// no hay nada que corregir.
func (m *memoriaRegla) ordenar(c [][]corteLinea) bool {
	lo, hi := 0, 0
	for i, l := range c {
		if len(m.aux) < len(l) {
			m.aux = make([]corteLinea, 2*len(l))
		}
		if s := ordenarCortes(l, m.aux); len(l) > 0 && &s[0] != &l[0] {
			copy(l, s)
		}
		v := 0
		for _, e := range c[i] {
			v += int(e&1)*2 - 1
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	return hi-lo > 1
}

// corregirFila corrige una fila con los cortes de sus líneas. En regla y neta va lo que cambia, de una columna a la
// siguiente, lo cubierto y las vueltas: solo se mira donde cruza algún lado, que hasta el siguiente todo queda igual.
func (m *memoriaRegla) corregirFila(c [][]corteLinea, cov []float32, inv float32, parImpar bool) {
	for _, l := range c {
		v, dentro := 0, 0
		for _, e := range l {
			x := float32(e>>1) * inv
			i := int(x)
			f := x - float32(i)
			d := int(e&1)*2 - 1
			v += d
			q := v & 1
			if !parImpar {
				q = int(uint64(int64(v|-v)) >> 63) // 1 si v no es 0
			}
			// Sin saltos: si no cambia, se suma 0.
			u := float32(q - dentro)
			dentro = q
			ne, re := (*[2]float32)(m.neta[i:]), (*[2]float32)(m.regla[i:])
			ne[0] += float32(d) * (1 - f)
			ne[1] += float32(d) * f
			re[0] += u * (1 - f)
			re[1] += u * f
			m.tocados[i>>6] |= 1 << (i & 63)
			m.tocados[(i+1)>>6] |= 1 << ((i + 1) & 63)
		}
	}
	m.barrer(cov, parImpar)
}

// barrer corrige la fila con lo que hay en regla y neta, y las deja a cero.
func (m *memoriaRegla) barrer(cov []float32, parImpar bool) {
	// Donde hay de más, lo cubierto es una parte de la suma, que en los lados tumbados es más exacta que estas líneas: d < 0
	// y f, por cuánto se multiplica (parte es la suma). Si no (o si la suma pasa de un píxel y no se sabe cuánto era), se suma d.
	regla, neta, d, parte, sig := float32(0), float32(0), float32(0), float32(0), 0
	corregir := func(l []float32) {
		f := float32(-1)
		if d < 0 && parte < 1+1.0/1024 && parte > 0 {
			f = regla / lineasTrazo / parte
		}
		if d < 0 && regla < lineasTrazo/1024. { // ahí no se cubre nada
			clear(l)
			return
		}
		for i, a := range l {
			if d < 0 && f >= 0 && a < 1 {
				l[i] = a * f
			} else {
				l[i] = max(0, min(a+d, 1))
			}
		}
	}
	for k, b := range m.tocados[:(len(cov)+1)>>6+1] {
		m.tocados[k] = 0
		for ; b != 0; b &= b - 1 {
			x := k<<6 + bits.TrailingZeros64(b)
			if d != 0 && sig < len(cov) { // desde el último, todos como él
				corregir(cov[sig:min(x, len(cov))])
			}
			regla += m.regla[x]
			neta += m.neta[x]
			m.regla[x], m.neta[x] = 0, 0
			// Lo mismo que hace integrar con la suma.
			s := neta / lineasTrazo
			if s < 0 {
				s = -s
			}
			parte = s
			if parImpar {
				if s -= 2 * float32(math.Floor(float64(s/2))); s > 1 {
					s = 2 - s
				}
			} else {
				s = min(s, 1)
			}
			if d = regla/lineasTrazo - s; d < 1.0/1024 && d > -1.0/1024 {
				d = 0
			}
			sig = x
		}
	}
}

// corregirRegla es la del mismo nombre para una cobertura entera, entre varios hilos.
func corregirRegla(segs []float64, cov *Cobertura, parImpar bool) {
	r := cov.R
	w, h := r.W(), r.H()
	paralelo(0, (h+bandaLineas-1)/bandaLineas, len(segs)*lineasTrazo, func(ba, bb int) {
		m := memoriasRegla.Get().(*memoriaRegla)
		ya, yb := ba*bandaLineas, min(bb*bandaLineas, h)
		m.corregirRegla(segs, cov.A[ya*w:yb*w], r.X0, r.Y0+ya, w, yb-ya, parImpar)
		memoriasRegla.Put(m) // si algo ha fallado, no: no está a cero
	})
}
