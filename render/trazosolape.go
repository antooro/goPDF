package render

import (
	"math"
	"os"
	"slices"
	"sync"
)

// Trazos que se cruzan consigo mismos. El rasterizador suma el área de los cuadriláteros de cada tramo y recorta la suma
// a 1: donde un trazo de menos de un píxel pasa dos veces, la tinta cuenta doble. Aquí se mide, en unas líneas por
// píxel, lo que suma y lo que de verdad cubre, y se le quita la diferencia a la cobertura, que es exacta donde no se pisa.

const (
	// maxSinSolapeVisto es maxSinSolape con una pluma muy grande: pisarse en un solo sitio ya se ve, y es poco del total.
	maxSinSolapeVisto = 0.9999

	minSegsSolape = 256     // segmentos: con menos, un trazo casi nunca se pisa tanto como para que se note
	maxSegsCorto  = 2048    // con menos se corrige al pintarlo, si hace falta (ver modoTrazo)
	maxCortesFila = 64      // de media; con más, tampoco
	maxSegsSolape = 1 << 18 // y con más, medirlo cuesta demasiado
	lineasTrazo   = 8       // por píxel
	lineasMirar   = 32      // en todo el trazo, para saber si se pisa
	maxLadoSolape = 1 << 14 // píxeles
	maxSegsPagina = 4 << 20 // segmentos corregidos en toda la página: la que más usa, de 2.800, no llega a la mitad
)

var sinSolapeTrazo = os.Getenv("GOPDF_SINSOLAPETRAZO") != ""

// trazoPisado dice si las líneas de un trazo se pisan bastante, y las da como polilínea de segmentos sueltos.
func trazoPisado(l *Lineas) ([]Polilinea, bool) {
	if n := len(l.S) / 4; sinSolapeTrazo || l.largo() < minSegsSolape || n > maxSegsSolape || len(l.Trozos) > 0 {
		return nil, false
	}
	ps := []Polilinea{{P: l.S, Sueltas: true}}
	c := l.Caja()
	if l.recortada {
		c.Y0, c.Y1 = max(c.Y0, l.vy0), min(c.Y1, l.vy1) // por fuera no se sabe
	}
	r := c.Pixeles()
	w, h := r.W(), r.H()
	if w <= 0 || h <= 0 || w > maxLadoSolape || h > maxLadoSolape {
		return nil, false
	}
	escala := escalaCortes(w)
	cortes := make([][]corteLinea, lineasMirar)
	cortarLineas(ps, r, 0, lineasMirar, lineasMirar/float64(h), escala, cortes)
	union, suma := make([]float32, w+1), make([]float32, w+1)
	for _, c := range cortes {
		slices.Sort(c)
		unirLinea(c, escala, union, suma)
	}
	u, t := float32(0), float32(0)
	for x := range union {
		u += union[x]
		t += suma[x]
	}
	if l.recortada {
		return ps, u < maxSinSolapeVisto*t
	}
	return ps, u < maxSinSolape*t
}

// puedePisarse dice si alguna de las líneas ps, trazada con radio hw, puede pasar dos veces por el mismo sitio sin contar las
// esquinas, que ya van bien (ver trazocontorno.go). Seguro que no si siempre avanza hacia el mismo lado, o si es un contorno
// cerrado y convexo; y si tiene pocos tramos, se miran por parejas.
func puedePisarse(ps []Polilinea, hw float64) bool {
	var cajas [8]Rect
	n, tramos, todas := 0, 0, true
	for _, p := range ps {
		if len(p.P) < 4 {
			continue
		}
		if n == len(cajas) {
			return true
		}
		c := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for i := 0; i+1 < len(p.P); i += 2 {
			c.X0, c.X1 = min(c.X0, p.P[i]), max(c.X1, p.P[i])
			c.Y0, c.Y1 = min(c.Y0, p.P[i+1]), max(c.Y1, p.P[i+1])
		}
		for _, o := range cajas[:n] {
			if c.X0-2*hw < o.X1 && o.X0-2*hw < c.X1 && c.Y0-2*hw < o.Y1 && o.Y0-2*hw < c.Y1 {
				return true
			}
		}
		cajas[n] = c
		n++
		if !avanza(p) && !(p.Cerrada && convexa(p.P)) {
			if tramos += len(p.P) / 2; tramos > maxParejas {
				return true
			}
			todas = false
		}
	}
	if todas {
		return false
	}
	for _, p := range ps {
		if len(p.P) >= 4 && !avanza(p) && !(p.Cerrada && convexa(p.P)) && seAcerca(p, 2*hw) {
			return true
		}
	}
	return false
}

// maxParejas: tramos que se miran por parejas en un trazo. Con más, tarda lo que corregirlo.
const maxParejas = 32

// seAcerca dice si dos tramos de p están a menos de ancho uno de otro. No cuentan los que se siguen girando menos de un cuarto
// de vuelta, que son la misma línea.
func seAcerca(p Polilinea, ancho float64) bool {
	var t [maxParejas + 1][4]float64
	n := 0
	poner := func(x0, y0, x1, y1 float64) {
		if x0 != x1 || y0 != y1 {
			t[n] = [4]float64{x0, y0, x1, y1}
			n++
		}
	}
	q := p.P
	for i := 0; i+3 < len(q); i += 2 {
		poner(q[i], q[i+1], q[i+2], q[i+3])
	}
	if p.Cerrada {
		poner(q[len(q)-2], q[len(q)-1], q[0], q[1])
	}
	sigue := func(a, b *[4]float64) bool { return (a[2]-a[0])*(b[2]-b[0])+(a[3]-a[1])*(b[3]-b[1]) > 0 }
	for i := range t[:n] {
		a := &t[i]
		// Los de al lado, por delante y, si da la vuelta, por detrás.
		j, fin := i+1, n
		for j < n && sigue(a, &t[j]) {
			j++
		}
		if j == i+1 {
			if j < n && vuelve(a, &t[j]) {
				return true
			}
			j++
		}
		if p.Cerrada {
			for k := i - 1 + n; k > i && k >= j && sigue(a, &t[k%n]); k-- {
				if k < n {
					fin = k
				}
			}
			if i == 0 && fin == n {
				if vuelve(&t[n-1], a) {
					return true
				}
				fin = n - 1
			}
		}
		x0, x1, y0, y1 := min(a[0], a[2])-ancho, max(a[0], a[2])+ancho, min(a[1], a[3])-ancho, max(a[1], a[3])+ancho
		for ; j < fin; j++ {
			b := &t[j]
			if min(b[0], b[2]) < x1 && max(b[0], b[2]) > x0 && min(b[1], b[3]) < y1 && max(b[1], b[3]) > y0 && tramosCerca(a, b, ancho) {
				return true
			}
		}
	}
	return false
}

// vuelve: b, que empieza donde acaba a, regresa casi por encima.
func vuelve(a, b *[4]float64) bool {
	ax, ay, bx, by := a[2]-a[0], a[3]-a[1], b[2]-b[0], b[3]-b[1]
	return ax*bx+ay*by < 0 && math.Abs(ax*by-ay*bx) < 1e-3*math.Hypot(ax, ay)*math.Hypot(bx, by)
}

// tramosCerca: los segmentos a y b se cruzan o distan menos de d.
func tramosCerca(a, b *[4]float64, d float64) bool {
	lado := func(s *[4]float64, x, y float64) float64 { return (s[2]-s[0])*(y-s[1]) - (s[3]-s[1])*(x-s[0]) }
	if lado(a, b[0], b[1])*lado(a, b[2], b[3]) <= 0 && lado(b, a[0], a[1])*lado(b, a[2], a[3]) <= 0 {
		return true
	}
	toca := func(s *[4]float64, x, y float64) bool {
		dx, dy := s[2]-s[0], s[3]-s[1]
		u := max(0, min(1, ((x-s[0])*dx+(y-s[1])*dy)/(dx*dx+dy*dy)))
		ex, ey := x-s[0]-u*dx, y-s[1]-u*dy
		return ex*ex+ey*ey < d*d
	}
	return toca(a, b[0], b[1]) || toca(a, b[2], b[3]) || toca(b, a[0], a[1]) || toca(b, a[2], a[3])
}

func avanza(p Polilinea) bool {
	q, n := p.P, len(p.P)
	if p.Cerrada {
		return n == 4 // ida y vuelta: se traza una vez
	}
	if n == 4 {
		return true
	}
	dx, dy := q[n-2]-q[0], q[n-1]-q[1]
	for i := 0; i+3 < n; i += 2 {
		ex, ey := q[i+2]-q[i], q[i+3]-q[i+1]
		if !(ex*dx+ey*dy > 0) && (ex != 0 || ey != 0) {
			return false
		}
	}
	return true
}

// convexa: el polígono p gira siempre hacia el mismo lado y da una sola vuelta.
func convexa(p []float64) bool {
	n := len(p)
	if p[0] == p[n-2] && p[1] == p[n-1] {
		n -= 2
	}
	izq, der, cambios := false, false, 0
	ax, ay := p[0]-p[n-2], p[1]-p[n-1]
	for i := 0; i < n; i += 2 {
		j := i + 2
		if j == n {
			j = 0
		}
		bx, by := p[j]-p[i], p[j+1]-p[i+1]
		if bx == 0 && by == 0 {
			continue
		}
		c := ax*by - ay*bx
		izq, der = izq || c > 0, der || c < 0
		if c == 0 && ax*bx+ay*by < 0 {
			return false // vuelve por donde venía
		}
		// Una vuelta pasa dos veces de subir a bajar o al revés.
		if (ay > 0 || ay == 0 && ax > 0) != (by > 0 || by == 0 && bx > 0) {
			cambios++
		}
		ax, ay = bx, by
	}
	return izq != der && cambios <= 2
}

// guionesEnEsquina dice si dos guiones seguidos, a un lado y otro de una esquina o del cierre, pueden tocarse. enteras son las
// líneas sin cortar.
func guionesEnEsquina(enteras, guiones []Polilinea, ancho float64) bool {
	dobla := func(a, b []float64) bool { // de a, que acaba, a b, que empieza cerca
		n := len(a)
		if n < 4 || len(b) < 4 {
			return n >= 2 && len(b) >= 2 && math.Hypot(b[0]-a[n-2], b[1]-a[n-1]) < ancho
		}
		if math.Hypot(b[0]-a[n-2], b[1]-a[n-1]) >= ancho {
			return false
		}
		ax, ay, bx, by := a[n-2]-a[n-4], a[n-1]-a[n-3], b[2]-b[0], b[3]-b[1]
		c, d := ax*by-ay*bx, ax*bx+ay*by
		return d < 0 || c*c > 0.1*d*d
	}
	for i := 1; i < len(guiones); i++ {
		if dobla(guiones[i-1].P, guiones[i].P) {
			return true
		}
	}
	for _, p := range enteras {
		if !p.Cerrada || len(p.P) < 4 {
			continue
		}
		area, largo := 0.0, 0.0
		for i, n := 0, len(p.P); i < n; i += 2 {
			ax, ay, bx, by := p.P[i], p.P[i+1], p.P[(i+2)%n], p.P[(i+3)%n]
			area += (ax-p.P[0])*(by-p.P[1]) - (ay-p.P[1])*(bx-p.P[0])
			largo += math.Hypot(bx-ax, by-ay)
		}
		if math.Abs(area) <= ancho*largo {
			return true // ida y vuelta, o casi
		}
		// El que sale del principio y el que llega a él, si los hay.
		var sale, llega []float64
		for _, g := range guiones {
			q := g.P
			if q[0] == p.P[0] && q[1] == p.P[1] {
				sale = q
			}
			if sale != nil && math.Hypot(q[len(q)-2]-p.P[0], q[len(q)-1]-p.P[1]) < ancho {
				llega = q
			}
		}
		if sale != nil && llega != nil && dobla(llega, sale) {
			return true
		}
	}
	return false
}

// guionesPegados dice si los guiones de un trazo pueden tocarse unos a otros.
func guionesPegados(e Estilo, ancho float64) bool {
	n := len(e.Guiones)
	for k := 1; k < 2*n; k += 2 {
		if h := e.Guiones[k%n]; h <= 0 || e.Cap != 0 && h < ancho {
			return true
		}
		if n%2 == 0 && k+2 >= n+1 {
			break
		}
	}
	return false
}

// modoTrazo es la regla con que se pinta un trazo corto, ya en l.
func (it *Interprete) modoTrazo(l *Lineas, lim IRect) int {
	n := l.largo()
	if !l.pisa || sinSolapeTrazo || n >= maxSegsCorto || len(l.Trozos) > 0 {
		return modoNoNulo
	}
	// Aquí no vale un tope por página como el de los trazos grandes: con el contenido repartido en hilos, lo que se corrige
	// dependería de quién llegue antes. Los muy apretados cuestan más y quedan llenos de todas formas.
	filas := 0.0
	for i := 0; i+3 < len(l.S); i += 4 {
		y0, y1 := min(l.S[i+1], l.S[i+3]), max(l.S[i+1], l.S[i+3])
		filas += max(0, min(y1, float64(lim.Y1))-max(y0, float64(lim.Y0)))
	}
	if r := cajaLineas(l).Interseca(lim); filas > maxCortesFila*float64(max(1, r.H())) {
		return modoNoNulo
	}
	return modoTrazoPisado
}

// coberturaPisada es lo que cubre un trazo corto que se pinta con ese modo.
func (it *Interprete) coberturaPisada(l *Lineas, lim IRect, modo int) *Cobertura {
	cov := RasterizarModo(l, lim, modo)
	if modo == modoTrazoPisado && cov != nil {
		if len(cov.A) < 1<<14 {
			m := memoriasRegla.Get().(*memoriaRegla)
			m.corregirRegla(l.S, cov.A, cov.R.X0, cov.R.Y0, cov.R.W(), cov.R.H(), false)
			memoriasRegla.Put(m)
		} else {
			quitarPisado([]Polilinea{{P: l.S, Sueltas: true}}, cov)
		}
	}
	return cov
}

// trabajoPisado: memoria para quitar lo pisado en una franja.
type trabajoPisado struct {
	cortes      [][]corteLinea
	aux         []corteLinea
	union, suma []float32
}

func (t *trabajoPisado) preparar(w int) {
	if len(t.cortes) == 0 {
		t.cortes = make([][]corteLinea, bandaLineas*lineasTrazo)
	}
	if len(t.union) < w+1 {
		t.union, t.suma = make([]float32, 2*(w+1)), make([]float32, 2*(w+1))
	}
}

// trazoPisado: como la función, mientras la página no haya gastado ya lo que puede costar.
func (it *Interprete) trazoPisado(l *Lineas) ([]Polilinea, bool) {
	if it.pisados != nil && it.pisados.Load() > maxSegsPagina {
		return nil, false
	}
	ps, si := trazoPisado(l)
	if si && it.pisados != nil {
		it.pisados.Add(int64(len(l.S) / 4))
	}
	return ps, si
}

const (
	pasadasHondo = 128      // de media por fila, a partir de las que un trazo es hondo
	maxAltoHondo = 16 << 20 // píxeles que suben y bajan sus segmentos: con más, cuesta demasiado
)

// trazoHondo dice si un trazo se repasa tantas veces que la suma de sus áreas, en float32, ya no se anula donde debe: quedan
// rayas a los lados. Entonces las da como polilíneas de segmentos sueltos, y hay que rehacer la cobertura (ver cubrirHondo).
func (it *Interprete) trazoHondo(l *Lineas) []Polilinea {
	n := len(l.S)
	for _, t := range l.Trozos {
		n += len(t)
	}
	if n/4+l.resumidos < minSegsSolape || sinSolapeTrazo {
		return nil
	}
	trozos := append([][]float64{l.S}, l.Trozos...)
	alto, y0, y1 := 0., math.Inf(1), math.Inf(-1)
	if l.resumidos > 0 {
		alto, y0, y1 = l.altoResumido, l.yRes0, l.yRes1
	}
	for _, s := range trozos {
		for i := 0; i+3 < len(s); i += 4 {
			alto += math.Abs(s[i+3] - s[i+1])
			y0, y1 = min(y0, s[i+1], s[i+3]), max(y1, s[i+1], s[i+3])
		}
	}
	if !(alto > 2*pasadasHondo*(y1-y0+1)) || alto > maxAltoHondo || y1-y0 > maxLadoSolape {
		return nil
	}
	if it.pisados != nil && (it.pisados.Load() > maxSegsPagina || it.pisados.Add(int64(alto)/8) < 0) {
		return nil
	}
	var ps []Polilinea
	for _, s := range trozos {
		ps = append(ps, Polilinea{P: s, Sueltas: true})
	}
	return ps
}

// escalaCortes: la coma fija de corteLinea con w píxeles de ancho.
func escalaCortes(w int) float32 {
	escala := float32(1)
	for float64(w+1)*float64(escala)*2 < 1<<31 {
		escala *= 2
	}
	return escala
}

// quitarPisado le quita a cov, la cobertura de ps con las áreas sumadas, lo que cuenta de más donde ps se pisa.
func quitarPisado(ps []Polilinea, cov *Cobertura) { corregirPisado(ps, cov, false) }

// cubrirHondo pone en cov lo que cubre ps, medido en esas líneas y nada más.
func cubrirHondo(ps []Polilinea, cov *Cobertura) { corregirPisado(ps, cov, true) }

// memoriasPisado: en una página con miles de trazos, pedirlas en cada uno costaba más que dibujarlos.
var memoriasPisado = sync.Pool{New: func() any { return new(trabajoPisado) }}

func corregirPisado(ps []Polilinea, cov *Cobertura, hondo bool) {
	r := cov.R
	w, h := r.W(), r.H()
	escala := escalaCortes(w)
	bandas := (h + bandaLineas - 1) / bandaLineas
	paralelo(0, bandas, len(ps[0].P)*lineasTrazo, func(ba, bb int) {
		m := memoriasPisado.Get().(*trabajoPisado)
		m.preparar(w)
		m.aux = corregirFilas(ps, r, ba*bandaLineas, min(bb*bandaLineas, h), escala, m.cortes, m.aux, m.union[:w+1], m.suma[:w+1], cov.A, hondo)
		memoriasPisado.Put(m)
	})
}

// pasaDeUna dice si la línea c, ya ordenada, da más de una vuelta en algún sitio.
func pasaDeUna(c []corteLinea) bool {
	v := int32(0)
	for _, e := range c {
		if v += int32(e&1)*2 - 1; v > 1 || v < -1 {
			return true
		}
	}
	return false
}

// corregirFilas corrige las filas de fa a fb de A, la cobertura de r. Lo demás es memoria de trabajo; devuelve aux, que puede
// haber crecido.
func corregirFilas(ps []Polilinea, r IRect, fa, fb int, escala float32, cortes [][]corteLinea, aux []corteLinea, union, suma, A []float32, hondo bool) []corteLinea {
	w := r.W()
	for ya := fa; ya < fb; ya += bandaLineas {
		yb := min(ya+bandaLineas, fb)
		cortarLineas(ps, r, ya, (yb-ya)*lineasTrazo, lineasTrazo, escala, cortes)
		for y := ya; y < yb; y++ {
			lineas := cortes[(y-ya)*lineasTrazo : (y-ya+1)*lineasTrazo]
			doble := hondo
			for k, c := range lineas {
				if len(aux) < len(c) {
					aux = make([]corteLinea, 2*len(c))
				}
				lineas[k] = ordenarCortes(c, aux)
				if len(c) >= 512 && &lineas[k][0] == &aux[0] { // la ordenada se queda aux: hace falta otro
					aux = nil
				}
				doble = doble || pasaDeUna(lineas[k])
			}
			if !doble {
				continue // nada pisado en toda la fila
			}
			clear(union)
			clear(suma)
			for _, c := range lineas {
				unirLinea(c, escala, union, suma)
			}
			if hondo {
				for x := range w {
					A[y*w+x] = min(union[x]/lineasTrazo, 1)
				}
				continue
			}
			fila, us, ss := A[y*w:][:w], union[:w], suma[:w]
			for x, u := range us {
				s := ss[x]
				if u == lineasTrazo || s-u <= lineasTrazo/1024.0 { // lleno o sin pisar
					continue
				}
				if a := fila[x]; a > 0 {
					fila[x] = max(0, min(a, a-min(s/lineasTrazo, 1)+u/lineasTrazo))
				}
			}
		}
	}
	return aux
}
