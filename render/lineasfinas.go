package render

import (
	"math"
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

	lineasPixel = 2
	bandaLineas = 16   // filas de píxeles que hace cada hilo de una vez
	parecido    = 0.05 // desviación típica, relativa, de lo que se tiene por densidad parecida
)

// corteLinea es un corte de una línea con un borde: su x en coma fija y, en el bit bajo, si el borde suma una vuelta.
// Así ordenar los cortes es ordenar enteros.
type corteLinea uint32

// corregirSolapes cambia dens, la cobertura de ps calculada como densidad (ver modoDensidad), por la que tienen de
// verdad. Las piezas de ps tienen que estar todas orientadas igual.
func corregirSolapes(ps []Polilinea, dens *Cobertura) {
	r := dens.R
	w, h := r.W(), r.H()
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
				cortarLineas(ps, r, ya, yb, escala, cortes)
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
	paralelo(0, h, 9*w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			for x := range w {
				i := y*w + x
				a := area[i]
				if a <= 0 || dens.A[i] >= 1 {
					continue
				}
				k := 1 / (parecido * (a + 0.1))
				num, den := float32(0), float32(0)
				for yy := max(y-1, 0); yy <= min(y+1, h-1); yy++ {
					for j := yy*w + max(x-1, 0); j <= yy*w+min(x+1, w-1); j++ {
						if d := (area[j] - a) * k; d < 4 && d > -4 {
							p := float32(1)
							if j != i {
								p = float32(math.Exp(-float64(d*d) / 2))
							}
							num += p * desvio[j]
							den += p
						}
					}
				}
				dens.A[i] = max(0, min(dens.A[i]+num/den, 1))
			}
		}
	})
}

// cortarLineas deja en cortes, sin ordenar, dónde cruzan los bordes de ps las líneas de las filas [ya, yb) de r.
func cortarLineas(ps []Polilinea, r IRect, ya, yb int, escala float32, cortes [][]corteLinea) {
	for i := range cortes {
		cortes[i] = cortes[i][:0]
	}
	total := (yb - ya) * lineasPixel
	ox, oy, xmax := float64(r.X0), float64(r.Y0+ya), float64(r.W())
	for _, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		ax, ay := p.P[2*n-2]-ox, (p.P[2*n-1]-oy)*lineasPixel-0.5
		for i := range n {
			bx, by := p.P[2*i]-ox, (p.P[2*i+1]-oy)*lineasPixel-0.5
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
			for ; i < j; i++ {
				t := float32(i+1) - ant
				union[i] += t
				suma[i] += n * t
				ant = float32(i + 1)
			}
			union[i] += x - ant
			suma[i] += n * (x - ant)
		}
		ant = x
		v += int32(e&1)*2 - 1
	}
}
