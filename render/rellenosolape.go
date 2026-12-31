package render

import (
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

// rellenoPisado dice si en las líneas de un relleno, que se va a pintar en lim, hay algo que dé más de una vuelta, o unas
// a un lado y otras al otro.
func (it *Interprete) rellenoPisado(l *Lineas, lim IRect) bool {
	n := len(l.S) / 4
	if sinSolapeRelleno || n < 4 || n > maxSegsPisado || len(l.Trozos) > 0 || it.pisados != nil && it.pisados.rellenos.Load() > maxPisadosPagina {
		return false
	}
	r := l.Caja().Pixeles()
	w, h := r.W(), r.H()
	if w <= 0 || h <= 0 || w > maxLadoSolape || h > maxLadoSolape {
		return false
	}
	mem := cortesBuscar.Get().(*[lineasBuscar][]corteLinea)
	defer cortesBuscar.Put(mem)
	cortes := mem[:]
	escala := escalaCortes(w)
	cortarLineas([]Polilinea{{P: l.S, Sueltas: true}}, r, 0, lineasBuscar, lineasBuscar/float64(h), escala, cortes)
	mas, menos, varias := uint64(0), uint64(0), uint64(0)
	for _, c := range cortes {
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
	if float64(varias+min(mas, menos)) <= minPisado*float64(escala) {
		return false
	}
	if it.pisados != nil {
		alto := 0.0
		y0, y1 := float64(lim.Y0), float64(lim.Y1)
		for s := l.S; len(s) >= 4; s = s[4:] {
			alto += math.Abs(clampf(s[3], y0, y1) - clampf(s[1], y0, y1))
		}
		it.pisados.rellenos.Add(int64(alto) + int64(n))
	}
	return true
}

// memoriaRegla: la de corregirRegla, que cada hilo reutiliza. regla y neta están a cero entre una fila y otra.
type memoriaRegla struct {
	cortes      [][]corteLinea
	aux         []corteLinea
	regla, neta []float32
	tocados     []uint64 // un bit por columna
}

// corregirRegla corrige cov, de w x h píxeles desde (x0, y0), que es la cobertura de los segmentos segs con las áreas
// sumadas.
func (m *memoriaRegla) corregirRegla(segs []float64, cov []float32, x0, y0, w, h int, parImpar bool) {
	if len(m.regla) < w+2 {
		m.regla, m.neta, m.tocados = make([]float32, w+2), make([]float32, w+2), make([]uint64, (w+2+63)/64)
	}
	if m.cortes == nil {
		m.cortes = make([][]corteLinea, bandaLineas*lineasTrazo)
	}
	ps := [1]Polilinea{{P: segs, Sueltas: true}}
	escala := escalaCortes(w)
	for ya := 0; ya < h; ya += bandaLineas {
		yb := min(ya+bandaLineas, h)
		cortarLineas(ps[:], IRect{x0, y0, x0 + w, y0 + h}, ya, (yb-ya)*lineasTrazo, lineasTrazo, escala, m.cortes)
		for y := ya; y < yb; y++ {
			if c := m.cortes[(y-ya)*lineasTrazo : (y-ya+1)*lineasTrazo]; m.ordenar(c) {
				m.corregirFila(c, cov[y*w:][:w], 1/escala, parImpar)
			}
		}
	}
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
		v := 0
		dentro := false
		for _, e := range l {
			x := float32(e>>1) * inv
			i := int(x)
			f := x - float32(i)
			d := int(e&1)*2 - 1
			v += d
			m.neta[i] += float32(d) * (1 - f)
			m.neta[i+1] += float32(d) * f
			if q := v != 0 && !(parImpar && v&1 == 0); q != dentro {
				dentro = q
				u := float32(-1)
				if q {
					u = 1
				}
				m.regla[i] += u * (1 - f)
				m.regla[i+1] += u * f
			}
			m.tocados[i>>6] |= 1 << (i & 63)
			m.tocados[(i+1)>>6] |= 1 << ((i + 1) & 63)
		}
	}
	// Donde hay de más, lo cubierto es una parte de la suma, que en los lados tumbados es más exacta que estas líneas: d < 0
	// y f, por cuánto se multiplica. Si no (o si la suma pasa de un píxel y no se sabe cuánto era), se suma d.
	regla, neta, d, f, sig := float32(0), float32(0), float32(0), float32(0), 0
	corregir := func(l []float32) {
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
			f = -1
			if s < 1 && s > 0 {
				f = regla / lineasTrazo / s
			}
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
