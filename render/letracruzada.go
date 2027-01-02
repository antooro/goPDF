package render

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"
)

// Letras y recortes que se cruzan o se pisan consigo mismos: lo mismo que rellenosolape.go hace con los rellenos. Una fuente
// repite sus letras, así que si una se cruza se mira una sola vez, en su contorno, y no cada vez que se pinta.

const (
	lineasLetra  = 32      // las que se echan por el contorno para mirarlo
	ladoLetra    = 256     // a qué tamaño, en píxeles
	minCruzado   = 0.5     // píxeles de más entre todas las líneas: con menos, a tamaños normales no se ve
	maxPtosLetra = 1 << 15 // con más, no se mira
)

// Lo que se sabe de un contorno, en Trazado.cruce.
const (
	cruceSinMirar = iota
	cruceNo
	cruceSi
)

// seCruza dice si el contorno de una letra da en algún sitio más de una vuelta, o unas a un lado y otras al otro. tr no
// cambia ya: lo comparten varios hilos.
func (tr *Trazado) seCruza() bool {
	if c := atomic.LoadUint32(&tr.cruce); c != cruceSinMirar {
		return c == cruceSi
	}
	c := uint32(cruceNo)
	if !sinSolapeRelleno && tr.mirarCruce() {
		c = cruceSi
	}
	atomic.StoreUint32(&tr.cruce, c)
	return c == cruceSi
}

func (tr *Trazado) mirarCruce() bool {
	r := tr.Caja(Identidad)
	lado := max(r.X1-r.X0, r.Y1-r.Y0)
	if len(tr.P) > maxPtosLetra || !(r.X1 > r.X0 && r.Y1 > r.Y0) || math.IsInf(lado, 0) {
		return false
	}
	// Cada eje a su escala: una letra muy tumbada se mira igual de bien.
	ex, ey := ladoLetra*escalaCruce/(r.X1-r.X0), lineasLetra/(r.Y1-r.Y0)
	if math.IsInf(ex, 0) || math.IsInf(ey, 0) {
		return false
	}
	mem := memoriasCruce.Get().(*memoriaCruce)
	defer memoriasCruce.Put(mem)
	for k := range mem.cortes {
		mem.cortes[k] = mem.cortes[k][:0]
	}
	// Las curvas, en dos cuerdas: sobra para saber si algo se pisa.
	var x, y, x0, y0 float64
	P := tr.P
	for _, op := range tr.Ops {
		switch op {
		case opMover:
			mem.cortar(x, y, x0, y0)
			x, y = (P[0]-r.X0)*ex, (P[1]-r.Y0)*ey
			x0, y0, P = x, y, P[2:]
		case opLinea:
			u, v := (P[0]-r.X0)*ex, (P[1]-r.Y0)*ey
			mem.cortar(x, y, u, v)
			x, y, P = u, v, P[2:]
		case opCurva:
			u, v := (P[4]-r.X0)*ex, (P[5]-r.Y0)*ey
			mx := (x + 3*((P[0]-r.X0)+(P[2]-r.X0))*ex + u) / 8
			my := (y + 3*((P[1]-r.Y0)+(P[3]-r.Y0))*ey + v) / 8
			mem.cortar(x, y, mx, my)
			mem.cortar(mx, my, u, v)
			x, y, P = u, v, P[6:]
		case opCerrar:
			mem.cortar(x, y, x0, y0)
			x, y = x0, y0
		}
	}
	mem.cortar(x, y, x0, y0)
	const tope = minCruzado * escalaCruce
	mas, menos, varias := uint64(0), uint64(0), uint64(0)
	for _, c := range &mem.cortes {
		if len(c) == 2 && (c[0]^c[1])&1 != 0 { // lo normal: entra y sale
			if d := uint64(absI(int(c[1]>>1) - int(c[0]>>1))); (c[0]&1 != 0) == (c[0]>>1 <= c[1]>>1) {
				mas += d
			} else {
				menos += d
			}
			continue
		}
		if len(c) <= 12 { // casi todas: a mano cuesta la mitad
			for i := 1; i < len(c); i++ {
				e, j := c[i], i
				for ; j > 0 && c[j-1] > e; j-- {
					c[j] = c[j-1]
				}
				c[j] = e
			}
		} else {
			slices.Sort(c)
		}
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
	return varias+min(mas, menos) > tope
}

const escalaCruce = 1 << 20 // de los cortes, por píxel

// memoriaCruce: la de mirarCruce, que se hace una vez por letra pero hay páginas con miles.
type memoriaCruce struct {
	cortes [lineasLetra][]corteLinea
}

var memoriasCruce = sync.Pool{New: func() any {
	m := new(memoriaCruce)
	b := make([]corteLinea, 8*lineasLetra) // lo corriente, de una vez
	for k := range m.cortes {
		m.cortes[k] = b[8*k : 8*k : 8*k+8]
	}
	return m
}}

// cortar apunta dónde corta un tramo las líneas, que están en las mitades de las filas.
func (m *memoriaCruce) cortar(ax, ay, bx, by float64) {
	// La primera línea que queda por debajo de cada punta.
	ka, kb, d := int(ay+0.5), int(by+0.5), corteLinea(1)
	if ka == kb {
		return
	}
	if kb < ka {
		ka, kb, d = kb, ka, 0
	}
	q := (bx - ax) / (by - ay)
	x := ax + (float64(ka)+0.5-ay)*q
	for k := max(ka, 0); k < min(kb, lineasLetra); k++ {
		m.cortes[k] = append(m.cortes[k], corteLinea(max(0, min(x, ladoLetra*escalaCruce)))<<1|d)
		x += q
	}
}

// rasterizarLetra es Rasterizar para las líneas l del contorno tr.
func rasterizarLetra(tr *Trazado, l *Lineas, lim IRect) *Cobertura {
	cov := Rasterizar(l, lim, false)
	if cov != nil && len(l.Trozos) == 0 && len(l.S)/4 <= maxSegsPisado && cov.R.W() <= maxLadoSolape && cov.R.H() <= maxLadoSolape && tr.seCruza() {
		corregirRegla(l.S, cov, false)
	}
	return cov
}

// modoLetra es el modo con el que se encolan las líneas l del contorno tr.
func modoLetra(tr *Trazado, l *Lineas) int {
	if c := l.Caja().Pixeles(); c.W() <= maxLadoSolape && c.H() <= maxLadoSolape && tr.seCruza() {
		return modoNoNulo | modoPisado
	}
	return modoNoNulo
}

// rasterizarRecorte es Rasterizar para un recorte de trazado ps, cuyas líneas son l.
func (cuenta *cuentaPisados) rasterizarRecorte(ps []Polilinea, l *Lineas, lim IRect, parImpar bool) *Cobertura {
	cov := Rasterizar(l, lim, parImpar)
	if cov != nil && !simple(ps) && cuenta.cabe(l) && cuenta.rellenoPisado(l.S, lim) {
		corregirRegla(l.S, cov, parImpar)
	}
	return cov
}

// areaDoble es el doble del área con signo que encierra el trazado, con sus curvas exactas.
func (tr *Trazado) areaDoble() (a float64) {
	var x, y, x0, y0 float64
	P := tr.P
	for _, op := range tr.Ops {
		switch op {
		case opMover:
			a += x*y0 - x0*y
			x, y, x0, y0, P = P[0], P[1], P[0], P[1], P[2:]
		case opLinea:
			a += x*P[1] - P[0]*y
			x, y, P = P[0], P[1], P[2:]
		case opCurva:
			x1, y1, x2, y2, x3, y3 := P[0], P[1], P[2], P[3], P[4], P[5]
			a += (6*(x*y1-x1*y) + 3*(x*y2-x2*y) + x*y3 - x3*y + 3*(x1*y2-x2*y1) + 3*(x1*y3-x3*y1) + 6*(x2*y3-x3*y2)) / 10
			x, y, P = x3, y3, P[6:]
		case opCerrar:
			a += x*y0 - x0*y
			x, y = x0, y0
		}
	}
	return a + x*y0 - x0*y
}
