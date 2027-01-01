package render

import (
	"math"
	"math/bits"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

	"gopdf/pdf"
)

// Lienzo es un trozo de dispositivo con color RGBA premultiplicado en float32.
type Lienzo struct {
	usada             // en las cachés de grupos y mallas
	recursos pdf.Dict // en la de grupos, para que su dirección no la use otro (ver estadoHeredado)
	R        IRect
	P        []float32
	q        *colaFranjas // pintura pendiente (ver cola.go)
	// serie: llenar y pintar la cola en el hilo que llama (las bandas de una página ya van en paralelo,
	// ver dibujarPorBandas: más hilos dentro de cada una solo compiten por los mismos núcleos).
	serie bool
	// Cola que se está pintando en otro hilo (ver vaciarColaAsinc) y la que quedó libre de la vez anterior.
	vuelo  chan struct{}
	qVuelo []*colaFranjas
	// Colas adoptadas (ver adoptarCola) que esperan a pintarse, antes que q.
	qLista     []*colaFranjas
	panicVuelo any
	// grab: lienzo que no pinta sino que graba lo que se le pinta, en orden, para repetirlo después en
	// otro (ver interpar.go). retenido: lo usa una grabación, no se libera.
	grab     *grabacion
	retenido bool
	// ko: lienzo de un grupo de exclusión, con su fondo inicial baseKO (nil: transparente). Ver grupos.go.
	ko     bool
	baseKO []float32
	// bordes: el de una página (o de una banda), donde se cuidan los bordes de los recortes (ver bordes.go).
	bordes bool
	// tinta: por filas, lo que recuerdan los píxeles de las marcas menudas que llevan (ver menudas.go). nil, nada. Lo de
	// otra vez no vale.
	tinta [][]tintaPix
	vez   uint32
	// ultimo: el lado del último relleno con una fuente, si no se ha pintado nada después (ver pegados.go).
	ultimo *ladoRelleno
	// La copia reducida a la mitad, si se ha pedido (ver reducido).
	unaMitad sync.Once
	mitad    *Lienzo
}

func NuevoLienzo(r IRect) *Lienzo {
	return &Lienzo{R: r, P: tomarPix(4*r.W()*r.H(), true)}
}

// Píxeles reutilizables. Los lienzos de paso (grupos de transparencia, copias remuestreadas, máscaras)
// se devuelven con Liberar en cuanto se han compuesto: así el siguiente reutiliza memoria ya tocada en
// vez de pedir páginas nuevas al sistema (un fallo de página cada 16 KB), que en una página con cientos
// de grupos cuesta tanto como dibujarlos.
var poolPix almacenPix

// almacenPix guarda búferes por tamaños. No es un sync.Pool: ese se vacía en cada recolección, que aquí son muchas por
// página, y da uno cualquiera aunque no baste.
type almacenPix struct {
	mu    sync.Mutex
	libre [48][][]float32 // por clase k: capacidad 2^k
	total int             // float32 guardados
}

// tomar da un búfer de n, con lo que tuviera, o nil si no hay.
func (a *almacenPix) tomar(n int) []float32 {
	k := bits.Len(uint(n - 1))
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.libre[k]
	if len(l) == 0 {
		return nil
	}
	b := l[len(l)-1]
	a.libre[k] = l[:len(l)-1]
	a.total -= cap(b)
	return b[:n]
}

// guardar se queda b si es de los suyos y cabe.
func (a *almacenPix) guardar(b []float32) {
	n := cap(b)
	if n < minPoolPix || n&(n-1) != 0 {
		return
	}
	k := bits.Len(uint(n - 1))
	a.mu.Lock()
	if a.total+n <= maxPoolPix {
		a.libre[k] = append(a.libre[k], b[:0])
		a.total += n
	}
	a.mu.Unlock()
}

const (
	minPoolPix = 1 << 12  // los más pequeños, al recolector
	maxPoolPix = 64 << 20 // float32 guardados como mucho (256 MB)
)

// tomarPix da n float32, a cero si limpiar (si no, con lo que hubiera: el que llama los escribe todos).
func tomarPix(n int, limpiar bool) []float32 {
	if n < minPoolPix {
		return make([]float32, n)
	}
	if b := poolPix.tomar(n); b != nil {
		if limpiar {
			clear(b)
		}
		return b
	}
	if tiempos {
		fallosPool.Add(1)
		bytesPool.Add(int64(4 * n))
	}
	return make([]float32, n, 1<<bits.Len(uint(n-1)))
}

var fallosPool, bytesPool atomic.Int64

// Liberar devuelve los píxeles del lienzo para reutilizarlos. El lienzo no se puede usar después, ni
// ninguna vista que comparta sus píxeles.
func (c *Lienzo) Liberar() {
	if c.retenido {
		return
	}
	c.esperarVuelo()
	b := c.P
	c.P = nil
	poolPix.guardar(b)
}

// Llenar pinta todo el lienzo de un color opaco.
//
// Por filas en paralelo: en un lienzo grande lo que cuesta es el primer toque de cada página de memoria.
func (c *Lienzo) Llenar(r, g, b float32) {
	w, h := c.R.W(), c.R.H()
	if 4*w*h != len(c.P) {
		w, h = 1, len(c.P)/4
	}
	llenar := func(ya, yb int) {
		p := c.P[4*ya*w : 4*yb*w]
		// Los primeros píxeles, uno a uno; los demás, copiándolos por bloques.
		const bloque = 4 * 512
		for i := 0; i < min(len(p), bloque); i += 4 {
			p[i], p[i+1], p[i+2], p[i+3] = r, g, b, 1
		}
		for i := bloque; i < len(p); i += bloque {
			copy(p[i:], p[:bloque])
		}
	}
	if c.serie {
		llenar(0, h)
		return
	}
	paralelo(0, h, w*h, llenar)
}

// Fusion es un modo de fusión de PDF.
type Fusion uint8

const (
	FNormal Fusion = iota
	FMultiply
	FScreen
	FOverlay
	FDarken
	FLighten
	FColorDodge
	FColorBurn
	FHardLight
	FSoftLight
	FDifference
	FExclusion
	FHue
	FSaturation
	FColor
	FLuminosity
)

var nombresFusion = map[string]Fusion{
	"Normal": FNormal, "Compatible": FNormal, "Multiply": FMultiply, "Screen": FScreen, "Overlay": FOverlay,
	"Darken": FDarken, "Lighten": FLighten, "ColorDodge": FColorDodge, "ColorBurn": FColorBurn,
	"HardLight": FHardLight, "SoftLight": FSoftLight, "Difference": FDifference, "Exclusion": FExclusion,
	"Hue": FHue, "Saturation": FSaturation, "Color": FColor, "Luminosity": FLuminosity,
}

// Fuente da el color de cada píxel de una fila: RGBA no premultiplicado (a es la opacidad propia de la
// fuente, p. ej. el alfa de una imagen). out tiene 4*(x1-x0) valores.
type Fuente interface {
	Fila(y, x0, x1 int, out []float32)
}

// Solida es un color plano.
type Solida struct{ R, G, B float32 }

func (s Solida) Fila(y, x0, x1 int, out []float32) {
	for i := 0; i < len(out); i += 4 {
		out[i], out[i+1], out[i+2], out[i+3] = s.R, s.G, s.B, 1
	}
}

// Pintura: qué se compone sobre el lienzo.
type Pintura struct {
	Fuente  Fuente
	Alfa    float32
	Modo    Fusion
	Mascara *Cobertura // máscara suave en coordenadas de dispositivo (nil: ninguna)
	Forma   formaFuente
}

// formaFuente dice qué es la opacidad propia de una fuente. Solo importa en un grupo de exclusión, donde lo transparente
// borra lo de debajo y lo que queda fuera de la forma no (11.6.4.2, ver grupos.go).
type formaFuente uint8

const (
	opacidadSola   formaFuente = iota // toda la cobertura es forma: la /SMask de una imagen
	alfaEsForma                       // un esténcil, una /Mask, un degradado que no se extiende
	formaDondeToca                    // las dos cosas, sin separar: un patrón con partes a medio transparente
)

// fuenteForma es la forma de una fuente, sin su opacidad (ver Interprete.soloForma).
type fuenteForma struct {
	Fuente
	que formaFuente
}

func (f fuenteForma) Fila(y, x0, x1 int, out []float32) {
	f.Fuente.Fila(y, x0, x1, out)
	for i := 3; i < len(out); i += 4 {
		if f.que == opacidadSola || out[i] > 0 {
			out[i] = 1
		}
	}
}

// Componer pinta la fuente donde dice la cobertura (nil = todo lim).
func (c *Lienzo) Componer(cov *Cobertura, lim IRect, p Pintura) {
	if c.grab != nil {
		cov.retener()
		p.Mascara.retener()
		c.directo(func(d *Lienzo) { d.Componer(cov, lim, p) })
		return
	}
	c.vaciarCola()
	r := c.R.Interseca(lim)
	if cov != nil {
		r = r.Interseca(cov.R)
	}
	if p.Mascara != nil && !c.ko {
		r = r.Interseca(p.Mascara.R)
	}
	if r.Vacio() || p.Alfa <= 0 && !c.ko { // en un grupo de exclusión, lo transparente también borra
		return
	}
	if c.ko {
		c.ultimo = nil
		c.componerExcluyente(cov, r, p)
		return
	}
	solida, esSolida := p.Fuente.(Solida)
	ff, esFilas := p.Fuente.(FuenteFilas)
	esFilas = esFilas && !sinFilas
	var previo, lado *ladoRelleno
	if !esSolida && cov != nil && p.Mascara == nil && p.Modo == FNormal && !sinPegados {
		lado = c.apuntarLado(cov, r)
		if u := c.ultimo; u != nil && lado.pegadoA(u) {
			previo = u
		}
	}
	c.ultimo = lado
	conBordes := c.bordes && cov != nil && cov.rec != nil && p.Modo == FNormal
	// Una foto opaca que lo tapa todo se escribe tal cual.
	directa := false
	if f, ok := p.Fuente.(*fuenteImagen); ok && f.img.opaca && !f.img.mascara {
		directa = cov == nil && p.Mascara == nil && p.Modo == FNormal && p.Alfa == 1
	}
	filas := func(ya, yb int) {
		var src, bloque []float32
		var prestado *[]float32
		var arreglos []arregloBorde
		if directa {
			for y := ya; y < yb; y++ {
				o := 4 * ((y-c.R.Y0)*c.R.W() + (r.X0 - c.R.X0))
				p.Fuente.Fila(y, r.X0, r.X1, c.P[o:o+4*r.W()])
			}
			return
		}
		if !esSolida {
			if esFilas {
				b, _ := poolFilaColor.Get().(*[]float32)
				if b == nil {
					b = new([]float32)
				}
				ff.Filas(ya, yb, r.X0, r.X1, aCeros(b, 4*r.W()*(yb-ya)))
				bloque, prestado = *b, b
			} else {
				b, _ := poolFilaColor.Get().(*[]float32)
				if b == nil || cap(*b) < 4*r.W() {
					b = new([]float32)
					*b = make([]float32, 4*r.W())
				}
				defer poolFilaColor.Put(b)
				src = (*b)[:4*r.W()]
			}
		}
		for y := ya; y < yb; y++ {
			// Columnas de esta fila: las de r, o solo las que la cobertura puede tener distintas de cero.
			x0, x1 := r.X0, r.X1
			if cov != nil && cov.Fil != nil {
				f := 2 * (y - cov.R.Y0)
				if cov.Fil[f] > cov.Fil[f+1] {
					continue
				}
				x0 = max(x0, cov.R.X0+int(cov.Fil[f]))
				x1 = min(x1, cov.R.X0+int(cov.Fil[f+1])+1)
				if x0 >= x1 {
					continue
				}
			}
			dst := c.P[4*((y-c.R.Y0)*c.R.W()+(x0-c.R.X0)):]
			var cv []float32
			if cov != nil {
				cv = cov.A[(y-cov.R.Y0)*cov.R.W()+(x0-cov.R.X0):]
			}
			var mk []float32
			if p.Mascara != nil {
				m := p.Mascara
				mk = m.A[(y-m.R.Y0)*m.R.W()+(x0-m.R.X0):]
			}
			if bloque != nil {
				o := 4 * ((y-ya)*r.W() + (x0 - r.X0))
				src = bloque[o : o+4*(x1-x0)]
			} else if !esSolida {
				p.Fuente.Fila(y, x0, x1, src[:4*(x1-x0)])
			}
			w := x1 - x0
			arreglos = arreglos[:0]
			if previo != nil {
				arreglos = c.antesDePegado(previo, lado, y, x0, x1, p.Alfa, src, arreglos)
			}
			if conBordes {
				alfas := src
				if esSolida {
					alfas = nil
				}
				arreglos = c.antesDeBorde(cov.rec, y, x0, cv[:w], p.Alfa, alfas, mk, arreglos)
			}
			if esSolida && p.Modo == FNormal && cv != nil && mk == nil {
				componerSolidaCob(dst[:4*w], cv[:w], solida, p.Alfa)
				sumarArreglos(arreglos)
				continue
			}
			if esSolida && p.Modo == FNormal {
				sr, sg, sb := solida.R, solida.G, solida.B
				for x := 0; x < w; x++ {
					a := p.Alfa
					if cv != nil {
						a *= cv[x]
					}
					if mk != nil {
						a *= mk[x]
					}
					if a <= 0 {
						continue
					}
					d := dst[4*x : 4*x+4 : 4*x+4]
					if a >= 1 {
						d[0], d[1], d[2], d[3] = sr, sg, sb, 1
						continue
					}
					k := 1 - a
					d[0] = d[0]*k + sr*a
					d[1] = d[1]*k + sg*a
					d[2] = d[2]*k + sb*a
					d[3] = d[3]*k + a
				}
				sumarArreglos(arreglos)
				continue
			}
			if !esSolida && p.Modo == FNormal && mk == nil {
				componerFilaNormal(dst[:4*w], src[:4*w], cv, p.Alfa)
				sumarArreglos(arreglos)
				continue
			}
			var ant repetido
			for x := 0; x < w; x++ {
				a := p.Alfa
				if cv != nil {
					a *= cv[x]
				}
				if mk != nil {
					a *= mk[x]
				}
				var cs [3]float32
				if esSolida {
					cs = [3]float32{solida.R, solida.G, solida.B}
				} else {
					s := src[4*x : 4*x+4]
					a *= s[3]
					cs = [3]float32{s[0], s[1], s[2]}
				}
				if a <= 0 {
					continue
				}
				d := dst[4*x : 4*x+4 : 4*x+4]
				ant.mezclar(d, cs, a, p.Modo)
			}
			sumarArreglos(arreglos)
		}
		if prestado != nil {
			poolFilaColor.Put(prestado)
		}
	}
	trabajo := r.W() * r.H()
	if cov != nil && cov.Fil != nil {
		trabajo = min(trabajo, cov.Util())
	}
	if f, ok := p.Fuente.(*fuenteTesela); ok && f.n > 0 {
		trabajo *= 4 // cada píxel lee varios texeles
	}
	if tiempos {
		cuentaComponer.Add(1)
		pixComponer.Add(int64(trabajo))
	}
	if c.serie {
		filas(r.Y0, r.Y1) // las demás bandas ya ocupan los otros núcleos
		return
	}
	paralelo(r.Y0, r.Y1, trabajo, filas)
}

var poolFilaColor sync.Pool // *[]float32: la fila de una fuente (ver Componer)

// paralelo reparte filas [ya, yb) entre goroutines si el trabajo lo merece. Los trozos son pequeños y
// se reparten a demanda: las filas caras no dejan a los demás hilos esperando.
func paralelo(ya, yb, trabajo int, f func(a, b int)) {
	n := runtime.NumCPU()
	h := yb - ya
	if trabajo < umbralParalelo || h < 2 || n == 1 {
		f(ya, yb)
		return
	}
	// Tantos hilos como trozos de umbralParalelo píxeles (despertar un hilo cuesta: con trabajos pequeños
	// y diez hilos siempre, el planificador se lleva más tiempo que el dibujo). El que llama también trabaja.
	n = min(n, h, max(2, trabajo/umbralParalelo))
	paso := max(1, h/(n*16))
	var sig atomic.Int64
	sig.Store(int64(ya))
	trabajar := func() {
		for {
			a := int(sig.Add(int64(paso))) - paso
			if a >= yb {
				return
			}
			f(a, min(a+paso, yb))
		}
	}
	var wg sync.WaitGroup
	for g := 1; g < n; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			trabajar()
		}()
	}
	trabajar()
	wg.Wait()
}

// mezclar compone el color cs con opacidad as sobre el píxel premultiplicado d.
func mezclar(d []float32, cs [3]float32, as float32, modo Fusion) {
	ab := d[3]
	if modo == FNormal || ab <= 0 {
		k := 1 - as
		d[0] = d[0]*k + cs[0]*as
		d[1] = d[1]*k + cs[1]*as
		d[2] = d[2]*k + cs[2]*as
		d[3] = ab*k + as
		return
	}
	inv := 1 / ab
	cb := [3]float32{d[0] * inv, d[1] * inv, d[2] * inv}
	bl := fundir(cb, cs, modo)
	k := 1 - as
	for i := 0; i < 3; i++ {
		d[i] = k*d[i] + as*(1-ab)*cs[i] + as*ab*bl[i]
	}
	d[3] = ab + as - ab*as
}

func fundir(cb, cs [3]float32, modo Fusion) [3]float32 {
	var r [3]float32
	if modo >= FHue {
		switch modo {
		case FHue:
			return setLum(setSat(cs, sat(cb)), lum(cb))
		case FSaturation:
			return setLum(setSat(cb, sat(cs)), lum(cb))
		case FColor:
			return setLum(cs, lum(cb))
		case FLuminosity:
			return setLum(cb, lum(cs))
		}
	}
	for i := 0; i < 3; i++ {
		b, s := cb[i], cs[i]
		var v float32
		switch modo {
		case FMultiply:
			v = b * s
		case FScreen:
			v = b + s - b*s
		case FOverlay:
			v = hardLight(s, b)
		case FDarken:
			v = min(b, s)
		case FLighten:
			v = max(b, s)
		case FColorDodge:
			if b <= 1e-6 { // el negro, aunque le quede algo del redondeo
				v = 0
			} else if s >= 1 {
				v = 1
			} else {
				v = min(1, b/(1-s))
			}
		case FColorBurn:
			if b >= 1-1e-6 { // el blanco, aunque se haya quedado corto al quitarle la opacidad
				v = 1
			} else if s <= 0 {
				v = 0
			} else {
				v = 1 - min(1, (1-b)/s)
			}
		case FHardLight:
			v = hardLight(b, s)
		case FSoftLight:
			if s <= 0.5 {
				v = b - (1-2*s)*b*(1-b)
			} else {
				var dd float32
				if b <= 0.25 {
					dd = ((16*b-12)*b + 4) * b
				} else {
					dd = float32(math.Sqrt(float64(b)))
				}
				v = b + (2*s-1)*(dd-b)
			}
		case FDifference:
			v = b - s
			if v < 0 {
				v = -v
			}
		case FExclusion:
			v = b + s - 2*b*s
		default:
			v = s
		}
		r[i] = v
	}
	return r
}

func hardLight(b, s float32) float32 {
	if s <= 0.5 {
		return b * 2 * s
	}
	t := 2*s - 1
	return b + t - b*t
}

func lum(c [3]float32) float32 { return 0.3*c[0] + 0.59*c[1] + 0.11*c[2] }

func clipColor(c [3]float32) [3]float32 {
	l := lum(c)
	n := min(c[0], c[1], c[2])
	x := max(c[0], c[1], c[2])
	if n < 0 && l-n != 0 {
		for i := range c {
			c[i] = l + (c[i]-l)*l/(l-n)
		}
	}
	if x > 1 && x-l != 0 {
		for i := range c {
			c[i] = l + (c[i]-l)*(1-l)/(x-l)
		}
	}
	return c
}

func setLum(c [3]float32, l float32) [3]float32 {
	d := l - lum(c)
	return clipColor([3]float32{c[0] + d, c[1] + d, c[2] + d})
}

func sat(c [3]float32) float32 { return max(c[0], c[1], c[2]) - min(c[0], c[1], c[2]) }

func setSat(c [3]float32, s float32) [3]float32 {
	// Índices de máximo, medio y mínimo.
	i0, i1, i2 := 0, 1, 2
	if c[i0] > c[i1] {
		i0, i1 = i1, i0
	}
	if c[i1] > c[i2] {
		i1, i2 = i2, i1
	}
	if c[i0] > c[i1] {
		i0, i1 = i1, i0
	}
	var r [3]float32
	if c[i2] > c[i0]+1e-5 { // un gris al que el redondeo ha dado algo de color sigue siendo gris
		r[i1] = (c[i1] - c[i0]) * s / (c[i2] - c[i0])
		r[i2] = s
	}
	r[i0] = 0
	return r
}

// ComponerLienzo compone un grupo (lienzo premultiplicado) sobre c.
func (c *Lienzo) ComponerLienzo(g *Lienzo, alfa float32, modo Fusion, mascara *Cobertura, lim IRect) {
	if c.grab != nil {
		g.vaciarCola()
		g.retenido = true
		mascara.retener()
		c.directo(func(d *Lienzo) { d.ComponerLienzo(g, alfa, modo, mascara, lim) })
		return
	}
	c.vaciarCola()
	c.ultimo = nil
	g.vaciarCola()
	r := c.R.Interseca(g.R).Interseca(lim)
	if mascara != nil {
		if c.ko && r.Interseca(mascara.R) != r {
			mascara = mascara.hasta(r) // fuera de la máscara también se borra lo de debajo
		}
		r = r.Interseca(mascara.R)
	}
	if r.Vacio() {
		return
	}
	if tiempos {
		cuentaLienzo.Add(1)
		pixLienzo.Add(int64(r.W() * r.H()))
	}
	conBordes := c.bordes && !c.ko && mascara != nil && mascara.rec != nil && mascara.rec.fb != nil && modo == FNormal
	paralelo(r.Y0, r.Y1, r.W()*r.H(), func(ya, yb int) {
		var arreglos []arregloBorde
		for y := ya; y < yb; y++ {
			dst := c.P[4*((y-c.R.Y0)*c.R.W()+(r.X0-c.R.X0)):]
			src := g.P[4*((y-g.R.Y0)*g.R.W()+(r.X0-g.R.X0)):]
			var mk []float32
			if mascara != nil {
				mk = mascara.A[(y-mascara.R.Y0)*mascara.R.W()+(r.X0-mascara.R.X0):]
			}
			if conBordes {
				arreglos = c.antesDeBorde(mascara.rec, y, r.X0, mk[:r.W()], alfa, src, nil, arreglos[:0])
			}
			if modo == FNormal && !c.ko && alfa == 1 && mk == nil {
				componerPremul(dst, src[:4*r.W()])
				continue
			}
			x := 0
			if modo == FNormal && !c.ko && hayJuntarN && r.W() >= 16 {
				x = r.W() &^ 3
				_, _ = dst[4*x-1], src[4*x-1]
				var m *float32
				if mk != nil {
					_, m = mk[x-1], &mk[0]
				}
				componerOpacoN(&dst[0], &src[0], m, x/4, alfa)
			}
			var ant repetido
			for ; x < r.W(); x++ {
				s := src[4*x : 4*x+4 : 4*x+4]
				ag := s[3]
				if ag <= 0 {
					continue
				}
				a := ag * alfa
				if mk != nil {
					a *= mk[x]
				}
				if a <= 0 && !c.ko {
					continue
				}
				if c.ko {
					inv := 1 / ag
					c.excluir(r.X0+x, y, [3]float32{s[0] * inv, s[1] * inv, s[2] * inv}, ag, a*inv, modo)
					continue
				}
				d := dst[4*x : 4*x+4 : 4*x+4]
				if modo == FNormal {
					// Premultiplicado: d = s*k + d*(1-a), con k = a/ag.
					k := a / ag
					q := 1 - a
					d[0] = d[0]*q + s[0]*k
					d[1] = d[1]*q + s[1]*k
					d[2] = d[2]*q + s[2]*k
					d[3] = d[3]*q + a
					continue
				}
				inv := 1 / ag
				ant.mezclar(d, [3]float32{s[0] * inv, s[1] * inv, s[2] * inv}, a, modo)
			}
			sumarArreglos(arreglos)
		}
	})
}

var sinFilas = os.Getenv("GOPDF_SINFILAS") != ""

// umbralParalelo: trabajo (en píxeles) a partir del cual paralelo reparte entre hilos.
const umbralParalelo = 1 << 14

// componerSolidaCob compone un color liso con cobertura cv y opacidad alfa sobre d (modo normal). Es el caso
// más común (rellenos y trazos de un color): va aparte para que el bucle no tenga más comprobaciones.
func componerSolidaCob(d []float32, cv []float32, s Solida, alfa float32) {
	sr, sg, sb := s.R, s.G, s.B
	d = d[:4*len(cv)]
	if len(cv) >= minVarios {
		n := componerVarios(d, cv, s, alfa)
		d, cv = d[4*n:], cv[n:]
	}
	for x, c := range cv {
		a := alfa * c
		if a <= 0 {
			continue
		}
		q := d[4*x : 4*x+4 : 4*x+4]
		if a >= 1 {
			q[0], q[1], q[2], q[3] = sr, sg, sb, 1
			continue
		}
		k := 1 - a
		q[0] = q[0]*k + sr*a
		q[1] = q[1]*k + sg*a
		q[2] = q[2]*k + sb*a
		q[3] = q[3]*k + a
	}
}

// componerFilaNormal compone una fila de colores no premultiplicados src (alfa en src[3]) con cobertura cv
// (o nil) y opacidad alfa sobre d, en modo normal: las mismas cuentas que mezclar, sin la llamada.
func componerFilaNormal(d, src, cv []float32, alfa float32) {
	n := len(src) / 4
	d = d[:4*n]
	if cv != nil {
		cv = cv[:n]
	}
	x0 := 0
	if hayFilasN && n >= minFilasN && alfa > 0 {
		var c *float32
		if cv != nil {
			c = &cv[0]
		}
		componerFilaN(&d[0], &src[0], c, n/4, alfa)
		x0 = n / 4 * 4
	}
	for x := x0; x < n; x++ {
		a := alfa
		if cv != nil {
			a *= cv[x]
		}
		s := src[4*x : 4*x+4 : 4*x+4]
		a = float32(a * s[3])
		if a <= 0 {
			continue
		}
		q := d[4*x : 4*x+4 : 4*x+4]
		k := 1 - a
		q[0] = float32(q[0]*k) + float32(s[0]*a)
		q[1] = float32(q[1]*k) + float32(s[1]*a)
		q[2] = float32(q[2]*k) + float32(s[2]*a)
		q[3] = float32(q[3]*k) + a
	}
}

var cuentaComponer, pixComponer, cuentaLienzo, pixLienzo atomic.Int64
