package render

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// Cobertura de los rellenos no nulos de piezas finísimas que se pisan. La suma de áreas de cada píxel (s) se sabe exacta,
// pero cuenta varias veces lo pisado. Lo que cubren juntas (u) se mide en unas pocas líneas horizontales por píxel, con
// la longitud exacta de la unión; como son pocas, solas darían ruido. Pero en la misma línea se mide también s, y lo que
// u se aparta de lo que daría s si las piezas cayesen al azar, 1-e^-s, varía mucho menos que u: eso es lo que se toma
// de las líneas, promediado con los píxeles vecinos de densidad parecida, y se añade a 1-e^-s con la s exacta.

const (
	// maxSinSolape: parte cubierta entre suma de lo que cubre cada pieza a partir de la que no hay solape.
	maxSinSolape = 0.97

	lineasPixel  = 2
	bandaLineas  = 16    // filas de píxeles que hace cada hilo de una vez
	lineasAfinar = 8     // por píxel, donde la media de los vecinos no vale (ver afinarPixeles)
	minParecidos = 2.5   // vecinos de densidad parecida, contando el propio píxel, para fiarse de su media
	maxError     = 0.015 // y error típico de esa media
	parecido     = 0.05  // desviación típica, relativa, de lo que se tiene por densidad parecida
)

// corteLinea es un corte de una línea con un borde: su x en coma fija y, en el bit bajo, si el borde suma una vuelta.
// Así ordenar los cortes es ordenar enteros.
type corteLinea uint32

// corregirSolapes cambia dens, la cobertura de ps calculada como densidad (ver modoDensidad), por la que tienen de
// verdad. Las piezas de ps tienen que estar todas orientadas igual.
func corregirSolapes(ps []Polilinea, dens *Cobertura) {
	// Las líneas de medida son horizontales: a piezas casi horizontales las cortan muy al sesgo, o no las cortan. Si casi todo
	// va así, se mide con los ejes cambiados.
	if tumbadas(ps) {
		q, c := traspuestas(ps), traspuesta(dens)
		corregirSolapesAsi(q, c)
		copy(dens.A, traspuesta(c).A)
		return
	}
	corregirSolapesAsi(ps, dens)
}

func tumbadas(ps []Polilinea) bool {
	dx, dy := 0.0, 0.0
	for _, p := range ps {
		n := len(p.P)
		for k := 0; k+1 < n; k += 2 {
			if j := k + 2; !p.Sueltas || k&2 == 0 {
				if j >= n {
					j = 0
				}
				dx += math.Abs(p.P[j] - p.P[k])
				dy += math.Abs(p.P[j+1] - p.P[k+1])
			}
		}
	}
	return dx > 2*dy
}

// traspuestas cambia x por y, y el sentido de cada pieza para que siga dando las vueltas hacia el mismo lado.
func traspuestas(ps []Polilinea) []Polilinea {
	r := make([]Polilinea, len(ps))
	for i, p := range ps {
		r[i] = p
		n := len(p.P) &^ 1
		q := make([]float64, n)
		for k := 0; k < n; k += 2 {
			q[n-2-k], q[n-1-k] = p.P[k+1], p.P[k]
		}
		r[i].P = q
	}
	return r
}

func traspuesta(c *Cobertura) *Cobertura {
	w, h := c.R.W(), c.R.H()
	r := &Cobertura{R: IRect{c.R.Y0, c.R.X0, c.R.Y1, c.R.X1}, A: make([]float32, w*h)}
	paralelo(0, h, w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			for x := range w {
				r.A[x*h+y] = c.A[y*w+x]
			}
		}
	})
	return r
}

func corregirSolapesAsi(ps []Polilinea, dens *Cobertura) {
	r := dens.R
	w, h := r.W(), r.H()
	if muchosCortes(ps, r) && corregirDensos(ps, dens) {
		return
	}
	// Coma fija: los bits que deja libres el ancho.
	escala := float32(1)
	for float64(w+1)*float64(escala)*2 < 1<<31 {
		escala *= 2
	}
	desvio := make([]float32, w*h)
	var sig atomic.Int64
	var wg sync.WaitGroup
	nb := (h + bandaLineas - 1) / bandaLineas
	for range min(runtime.NumCPU(), nb) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cortes := make([][]corteLinea, bandaLineas*lineasPixel)
			var aux []corteLinea
			union, suma := make([]float32, w+1), make([]float32, w+1)
			for {
				b := int(sig.Add(1)) - 1
				if b >= nb {
					return
				}
				ya, yb := b*bandaLineas, min((b+1)*bandaLineas, h)
				cortarLineas(ps, r, ya, (yb-ya)*lineasPixel, lineasPixel, escala, cortes)
				for y := ya; y < yb; y++ {
					clear(union)
					clear(suma)
					for k := range lineasPixel {
						c := cortes[(y-ya)*lineasPixel+k]
						if len(aux) < len(c) {
							aux = make([]corteLinea, 2*len(c))
						}
						unirLinea(ordenarCortes(c, aux), escala, union, suma)
					}
					fila := desvio[y*w:][:w]
					for x := range fila {
						if s := suma[x]; s > 0 {
							fila[x] = union[x]/lineasPixel - 1 + float32(math.Exp(-float64(s)/lineasPixel))
						}
					}
				}
			}
		}()
	}
	wg.Wait()

	// Área de cada píxel, que se recupera de la densidad.
	area := make([]float32, w*h)
	paralelo(0, h, w*h, func(ya, yb int) {
		for i := ya * w; i < yb*w; i++ {
			if a := dens.A[i]; a > 0 {
				area[i] = float32(-math.Log1p(-float64(min(a, 1-1e-6))))
			}
		}
	})
	afinar := make([]bool, w*h)
	paralelo(0, h, 9*w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			for x := range w {
				i := y*w + x
				a := area[i]
				if dens.A[i] >= 1 {
					// Llena si las piezas cayesen al azar; muchas casi iguales, una encima de otra, pueden dejar hueco.
					afinar[i] = desvio[i] < -maxError
					continue
				}
				if a <= 0 {
					continue
				}
				k := 1 / (parecido * (a + 0.1))
				num, den, cuad := float32(0), float32(0), float32(0)
				for yy := max(y-1, 0); yy <= min(y+1, h-1); yy++ {
					for j := yy*w + max(x-1, 0); j <= yy*w+min(x+1, w-1); j++ {
						if d := (area[j] - a) * k; d < 4 && d > -4 {
							p := float32(1)
							if j != i {
								p = float32(math.Exp(-float64(d*d) / 2))
							}
							num += p * desvio[j]
							cuad += p * desvio[j] * desvio[j]
							den += p
						}
					}
				}
				m := num / den
				// Pocos vecinos parecidos, o que no dicen lo mismo: ahí la media no vale.
				if den < minParecidos || cuad/den-m*m > maxError*maxError*den {
					afinar[i] = true
					continue
				}
				dens.A[i] = max(0, min(dens.A[i]+m, 1))
			}
		}
	})
	afinarPixeles(ps, dens, afinar)
}

// tramosFila son los tramos de píxeles marcados de una fila. sig dice, para cada píxel, el tramo que lo contiene o, si no
// está marcado, el siguiente (el número de tramos si no queda ninguno).
type tramosFila struct {
	ini []int32
	sig []int32
}

// afinarPixeles corrige los píxeles marcados, cada uno por su cuenta, con lineasAfinar líneas. De los demás solo hace falta
// saber cuántas vueltas dan los bordes que quedan a la izquierda, y casi todos cruzan la fila entera: se cuentan una vez.
func afinarPixeles(ps []Polilinea, dens *Cobertura, marcado []bool) {
	const L = lineasAfinar
	r := dens.R
	w, h := r.W(), r.H()
	// Coma fija, como en corregirSolapes.
	escala := 1.0
	for float64(w+1)*escala*2 < 1<<31 {
		escala *= 2
	}
	inv := float32(1 / escala)
	var sig atomic.Int64
	var wg sync.WaitGroup
	nb := (h + bandaLineas - 1) / bandaLineas
	for range min(runtime.NumCPU(), nb) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var filas [bandaLineas]tramosFila
			var cortes [bandaLineas * L][][]corteLinea // por línea y tramo
			var base [bandaLineas * L][]int32          // vueltas que se suman al entrar en cada tramo, por línea
			var aux []corteLinea
			var baseFila [bandaLineas][]int32 // y las de toda la fila
			for {
				b := int(sig.Add(1)) - 1
				if b >= nb {
					return
				}
				ya, yb := b*bandaLineas, min((b+1)*bandaLineas, h)
				hay := false
				for y := ya; y < yb; y++ {
					f := &filas[y-ya]
					f.ini = f.ini[:0]
					if f.sig == nil {
						f.sig = make([]int32, w+1)
					}
					m := marcado[y*w:][:w]
					for x := range m {
						if m[x] && (x == 0 || !m[x-1]) {
							f.ini = append(f.ini, int32(x))
						}
					}
					n := int32(len(f.ini))
					f.sig[w] = n
					for x := w - 1; x >= 0; x-- {
						f.sig[x] = n
						if m[x] {
							f.sig[x] = n - 1
							if x == 0 || !m[x-1] {
								n--
							}
						}
					}
					hay = hay || len(f.ini) > 0
					baseFila[y-ya] = aCero(baseFila[y-ya], len(f.ini)+1)
					for k := (y - ya) * L; k < (y-ya+1)*L; k++ {
						base[k] = aCero(base[k], len(f.ini)+1)
						for len(cortes[k]) < len(f.ini) {
							cortes[k] = append(cortes[k], nil)
						}
						for t := range cortes[k] {
							cortes[k][t] = cortes[k][t][:0]
						}
					}
				}
				if !hay {
					continue
				}
				ox, oy, xmax := float64(r.X0), float64(r.Y0+ya), float64(w)
				alto := float64(yb - ya)
				for _, p := range ps {
					n := len(p.P) / 2
					if n < 2 {
						continue
					}
					ax, ay := p.P[2*n-2]-ox, p.P[2*n-1]-oy
					for i := range n {
						bx, by := p.P[2*i]-ox, p.P[2*i+1]-oy
						x0, y0, x1, y1, d := ax, ay, bx, by, int32(1)
						ax, ay = bx, by
						if p.Sueltas && i&1 == 0 {
							continue
						}
						if y1 < y0 {
							x0, y0, x1, y1, d = x1, y1, x0, y0, -1
						}
						if y1 <= 0 || y0 >= alto || y0 == y1 {
							continue
						}
						m := (x1 - x0) / (y1 - y0)
						for y := max(0, int(y0)); y < yb-ya && float64(y) < y1; y++ {
							f := &filas[y]
							if len(f.ini) == 0 {
								continue
							}
							xa := max(0, min(x0+m*(float64(y)-y0), xmax))
							xb := max(0, min(x0+m*(float64(y+1)-y0), xmax))
							entera := y0 <= float64(y) && y1 >= float64(y+1)
							if entera {
								ia, ib := int(min(xa, xb)), int(max(xa, xb))
								t := f.sig[ia]
								if t == f.sig[ib] && (int(t) == len(f.ini) || ib < int(f.ini[t])) {
									baseFila[y][t] += d
									continue
								}
							}
							ka, kb := 0, L
							if y0 > float64(y) {
								ka = int(math.Ceil((y0-float64(y))*L - 0.5))
							}
							if y1 < float64(y+1) {
								kb = min(L, int(math.Ceil((y1-float64(y))*L-0.5)))
							}
							for k := ka; k < kb; k++ {
								x := max(0, min(x0+m*(float64(y)+(float64(k)+0.5)/L-y0), xmax))
								t := f.sig[int(x)]
								if int(t) == len(f.ini) {
									continue
								}
								if x < float64(f.ini[t]) {
									base[y*L+k][t] += d
								} else {
									cortes[y*L+k][t] = append(cortes[y*L+k][t], corteLinea(x*escala)<<1|corteLinea(d+1)>>1)
								}
							}
						}
					}
				}
				for y := ya; y < yb; y++ {
					f := &filas[y-ya]
					if len(f.ini) == 0 {
						continue
					}
					m := marcado[y*w:][:w]
					fila := dens.A[y*w:][:w]
					union, suma := make([]float32, w+1), make([]float32, w+1)
					for k := (y - ya) * L; k < (y-ya+1)*L; k++ {
						v := int32(0)
						for t, ini := range f.ini {
							v += baseFila[y-ya][t] + base[k][t]
							fin := ini
							for int(fin) < w && m[fin] {
								fin++
							}
							c := cortes[k][t]
							if len(aux) < len(c) {
								aux = make([]corteLinea, 2*len(c))
							}
							c = ordenarCortes(c, aux)
							ant := float32(ini)
							for i := 0; i <= len(c); i++ {
								x, d := float32(fin), int32(0)
								if i < len(c) {
									x, d = float32(c[i]>>1)*inv, int32(c[i]&1)*2-1
								}
								if v != 0 && x > ant {
									n := float32(max(v, -v))
									for j := int(ant); ant < x; j++ {
										q := min(x, float32(j+1))
										union[j] += q - ant
										suma[j] += n * (q - ant)
										ant = q
									}
								}
								ant = x
								v += d
							}
						}
					}
					for x := range m {
						if m[x] {
							fila[x] = max(0, min(fila[x]+union[x]/L-1+float32(math.Exp(-float64(suma[x])/L)), 1))
						}
					}
				}
			}
		}()
	}
	wg.Wait()
}

func aCero(s []int32, n int) []int32 {
	if cap(s) < n {
		return make([]int32, n)
	}
	s = s[:n]
	clear(s)
	return s
}

const (
	muchos     = 64 // cortes por píxel y línea a partir de los que se mide en menos líneas (ver corregirDensos)
	cadaFilas  = 4
	radioDenso = 4 // vecinos que cuentan, en filas y columnas
	anchoDenso = 2
	maxDudosos = 0.05
	bitsDigito = 12
)

// muchosCortes dice si cada línea tiene de media más de muchos cortes por píxel.
func muchosCortes(ps []Polilinea, r IRect) bool {
	y0, y1 := float64(r.Y0), float64(r.Y1)
	largo, tope := 0.0, muchos*float64(r.W())*float64(r.H())
	for _, p := range ps {
		n := len(p.P) / 2
		for i := 1; i < n; i++ {
			if p.Sueltas && i&1 == 0 {
				continue
			}
			largo += math.Abs(max(y0, min(p.P[2*i+1], y1)) - max(y0, min(p.P[2*i-1], y1)))
		}
		if largo > tope {
			return true
		}
	}
	return false
}

// corregirDensos es corregirSolapes con tantas piezas que cada línea ya cruza muchísimas en cada píxel: lo que mide da
// muy poco ruido y cambia despacio de un píxel a otro. Basta una línea cada cadaFilas filas, y los vecinos de densidad
// parecida. Si en bastantes píxeles esos vecinos no dicen lo mismo (un filo, y no un amontonamiento al azar), no toca nada
// y devuelve false.
func corregirDensos(ps []Polilinea, dens *Cobertura) bool {
	r := dens.R
	w, h := r.W(), r.H()
	// Los cortes, en 2·bitsDigito bits: se ordenan en dos pasadas.
	escala := float32(1)
	for float64(w+1)*float64(escala)*2 < 1<<(2*bitsDigito-1) {
		escala *= 2
	}
	nl := (h + cadaFilas - 1) / cadaFilas
	desvio := make([]float32, w*nl)
	const porBanda = 8
	nb := (nl + porBanda - 1) / porBanda
	var sig atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), nb) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cortes := make([][]corteLinea, porBanda)
			var aux []corteLinea
			union, suma := make([]float32, w+1), make([]float32, w+1)
			for {
				b := int(sig.Add(1)) - 1
				if b >= nb {
					return
				}
				la, lb := b*porBanda, min((b+1)*porBanda, nl)
				cortarLineas(ps, r, la*cadaFilas, lb-la, 1/float64(cadaFilas), escala, cortes)
				for l := la; l < lb; l++ {
					clear(union)
					clear(suma)
					c := cortes[l-la]
					if len(aux) < len(c) {
						aux = make([]corteLinea, len(c)+len(c)/4)
					}
					unirLinea(ordenarEnDos(c, aux), escala, union, suma)
					for x, s := range suma[:w] {
						if s > 0 {
							desvio[l*w+x] = union[x] - 1 + float32(math.Exp(-float64(s)))
						}
					}
				}
			}
		}()
	}
	wg.Wait()
	area := make([]float32, w*h)
	paralelo(0, h, w*h, func(ya, yb int) {
		for i := ya * w; i < yb*w; i++ {
			if a := dens.A[i]; a > 0 {
				area[i] = float32(-math.Log1p(-float64(min(a, 1-1e-6))))
			}
		}
	})
	corregida := make([]float32, w*h)
	copy(corregida, dens.A)
	dudoso := make([]bool, w*h)
	var pintados, dudosos atomic.Int64
	paralelo(0, h, 9*w*h, func(ya, yb int) {
		pint, dud := 0, 0
		defer func() {
			pintados.Add(int64(pint))
			dudosos.Add(int64(dud))
		}()
		for y := ya; y < yb; y++ {
			la, lb := max(0, (y-radioDenso+cadaFilas-1)/cadaFilas), min(nl-1, (y+radioDenso)/cadaFilas)
			for x := range w {
				i := y*w + x
				a := area[i]
				if dens.A[i] >= 1 { // como en corregirSolapes
					if desvio[min(y/cadaFilas, nl-1)*w+x] < -maxError {
						pint++
						dud++
						dudoso[i] = true
					}
					continue
				}
				if a <= 0 {
					continue
				}
				k := 1 / (parecido * (a + 0.1))
				num, den, cuad := float32(0), float32(0), float32(0)
				for l := la; l <= lb; l++ {
					// La línea pasa por el medio de sus filas.
					fila := min(l*cadaFilas+cadaFilas/2, h-1)
					for xx := max(x-anchoDenso, 0); xx <= min(x+anchoDenso, w-1); xx++ {
						d := (area[fila*w+xx] - a) * k
						p := float32(math.Exp(-float64(d*d)/2)) + 1e-6
						e := desvio[l*w+xx]
						num += p * e
						cuad += p * e * e
						den += p
					}
				}
				m := num / den
				pint++
				if den < minParecidos || cuad/den-m*m > maxError*maxError*den {
					dud++
					dudoso[i] = true
				}
				corregida[i] = max(0, min(dens.A[i]+m, 1))
			}
		}
	})
	if tiempos {
		fmt.Fprintln(os.Stderr, "  densos: dudosos", dudosos.Load(), "de", pintados.Load())
	}
	if float64(dudosos.Load()) > maxDudosos*float64(pintados.Load()) {
		return false
	}
	afinarDensos(ps, dens, dudoso, corregida)
	copy(dens.A, corregida)
	return true
}

// ordenarEnDos ordena c, de menos de 2·bitsDigito bits, por dígitos. aux tiene al menos su tamaño.
func ordenarEnDos(c, aux []corteLinea) []corteLinea {
	if len(c) <= 16 { // lo normal: a mano sale más barato que la llamada
		i := 1
		if len(c) >= 4 { // los cuatro primeros, sin saltos que adivinar
			q := (*[4]corteLinea)(c)
			a, b := min(q[0], q[1]), max(q[0], q[1])
			d, e := min(q[2], q[3]), max(q[2], q[3])
			f, g := max(a, d), min(b, e)
			q[0], q[1], q[2], q[3] = min(a, d), min(f, g), max(f, g), max(b, e)
			i = 4
		} else if len(c) == 2 {
			c[0], c[1] = min(c[0], c[1]), max(c[0], c[1])
			return c
		}
		for ; i < len(c); i++ {
			v, j := c[i], i
			for ; j > 0 && c[j-1] > v; j-- {
				c[j] = c[j-1]
			}
			c[j] = v
		}
		return c
	}
	if len(c) < 512 {
		slices.Sort(c)
		return c
	}
	const n = 1 << bitsDigito
	var na, nb [n]int32
	for _, v := range c {
		na[v&(n-1)]++
		nb[v>>bitsDigito&(n-1)]++
	}
	ta, tb := int32(0), int32(0)
	for i := range na {
		na[i], ta = ta, ta+na[i]
		nb[i], tb = tb, tb+nb[i]
	}
	aux = aux[:len(c)]
	for _, v := range c {
		i := v & (n - 1)
		aux[na[i]] = v
		na[i]++
	}
	for _, v := range aux {
		i := v >> bitsDigito & (n - 1)
		c[nb[i]] = v
		nb[i]++
	}
	return c
}

// cortarLineas deja en cortes, sin ordenar, dónde cruzan los bordes de ps las total primeras líneas desde la fila ya de
// r, con porFila en cada una.
func cortarLineas(ps []Polilinea, r IRect, ya, total int, porFila float64, escala float32, cortes [][]corteLinea) {
	for i := range cortes {
		cortes[i] = cortes[i][:0]
	}
	ox, oy, xmax := float64(r.X0), float64(r.Y0+ya), float64(r.W())
	for _, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		ax, ay := p.P[2*n-2]-ox, (p.P[2*n-1]-oy)*porFila-0.5
		for i := range n {
			bx, by := p.P[2*i]-ox, (p.P[2*i+1]-oy)*porFila-0.5
			if p.Sueltas && i&1 == 0 {
				ax, ay = bx, by
				continue
			}
			lo, hi, d := ay, by, corteLinea(1)
			if by < ay {
				lo, hi, d = by, ay, 0
			}
			// Las líneas k con lo <= k < hi.
			if hi > 0 && lo <= float64(total-1) {
				ka, kb := 0, total
				if lo > 0 {
					ka = int(math.Ceil(lo))
				}
				if hi < float64(total) {
					kb = int(math.Ceil(hi))
				}
				if ka < kb {
					m := (bx - ax) / (by - ay)
					for k := ka; k < kb; k++ {
						x := max(0, min(ax+m*(float64(k)-ay), xmax))
						cortes[k] = append(cortes[k], corteLinea(x*float64(escala))<<1|d)
					}
				}
			}
			ax, ay = bx, by
		}
	}
}

// ordenarCortes ordena c, por dígitos si son muchos. aux tiene al menos su tamaño; el resultado puede quedar en él.
func ordenarCortes(c, aux []corteLinea) []corteLinea {
	if len(c) <= 16 { // lo normal: a mano sale más barato que la llamada
		for i := 1; i < len(c); i++ {
			v, j := c[i], i
			for ; j > 0 && c[j-1] > v; j-- {
				c[j] = c[j-1]
			}
			c[j] = v
		}
		return c
	}
	if len(c) < 512 {
		slices.Sort(c)
		return c
	}
	const bits = 11
	var n [3][1 << bits]int32
	for _, v := range c {
		n[0][v&(1<<bits-1)]++
		n[1][v>>bits&(1<<bits-1)]++
		n[2][v>>(2*bits)]++
	}
	aux = aux[:len(c)]
	for d := range n {
		t := int32(0)
		for i, k := range n[d] {
			n[d][i] = t
			t += k
		}
		s := uint(d * bits)
		for _, v := range c {
			i := v >> s & (1<<bits - 1)
			aux[n[d][i]] = v
			n[d][i]++
		}
		c, aux = aux, c
	}
	return c
}

// unirLinea suma a union lo que cubre la línea en cada píxel y a suma lo mismo contando cada pieza por separado. c va
// ordenada; union y suma tienen un píxel de más.
func unirLinea(c []corteLinea, escala float32, union, suma []float32) {
	v, ant, inv := int32(0), float32(0), 1/escala
	for _, e := range c {
		x := float32(e>>1) * inv
		if v != 0 && x > ant {
			n := float32(max(v, -v))
			i, j := int(ant), int(x)
			if i < j {
				t := float32(i+1) - ant
				union[i] += t
				suma[i] += n * t
				u, s := union[i+1:j], suma[i+1:j]
				s = s[:len(u)]
				for k := range u {
					u[k]++
					s[k] += n
				}
				i, ant = j, float32(j)
			}
			union[i] += x - ant
			suma[i] += n * (x - ant)
		}
		ant = x
		v += int32(e&1)*2 - 1
	}
}
