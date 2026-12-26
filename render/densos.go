package render

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Los píxeles dudosos de un amontonamiento (ver corregirDensos) son sobre todo su contorno, donde la densidad cambia de
// golpe y la media de los vecinos no vale. Se miden uno a uno, pero cada línea los cruza por cientos de bordes: en vez de
// guardarlos y ordenarlos, cada borde suma su vuelta en la casilla del píxel donde cae, y basta recorrerlas una vez.

const (
	lineasDensas = 4       // por píxel
	casillasPix  = 128     // en que se parte cada píxel de una línea
	bandaDensa   = 32      // filas de cada tarea; múltiplo de filasJuntas
	filasJuntas  = 8       // las que un borde puede pasar de una vez
	maxCasillas  = 1 << 22 // de una banda; con más, se queda la media
)

// destino dice dónde suma un borde que cruza una columna: en un píxel dudoso, en la casilla en la que cae (escala, las que
// hay por unidad); en otro, en la primera del dudoso siguiente, que así empieza con las vueltas que tocan.
type destino struct {
	casilla int32
	escala  float32
}

// afinarDensos deja en sale lo que cubren las piezas de ps en los píxeles marcados. dens es su densidad.
func afinarDensos(ps []Polilinea, dens *Cobertura, marcado []bool, sale []float32) {
	const (
		L = lineasDensas
		G = L * filasJuntas // líneas que se pasan de una vez
	)
	r := dens.R
	w, h := r.W(), r.H()
	var sig atomic.Int64
	var wg sync.WaitGroup
	nb := (h + bandaDensa - 1) / bandaDensa
	for range min(runtime.NumCPU(), nb) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dest := make([]destino, bandaDensa*(w+1))
			// Los huecos: columnas seguidas sin nada marcado en filasJuntas filas; -1, ninguno.
			hueco := make([]int32, bandaDensa/filasJuntas*(w+1))
			var vueltas [bandaDensa / filasJuntas][]int32 // las de los bordes que las cruzan todas por cada hueco
			var primera, ancho [bandaDensa]int            // casillas de cada fila: dónde empiezan y cuántas tiene una línea
			var cas []int32
			for {
				b := int(sig.Add(1)) - 1
				if b >= nb {
					return
				}
				ya, yb := b*bandaDensa, min((b+1)*bandaDensa, h)
				total := 0
				for y := ya; y < yb; y++ {
					n := 0
					for _, v := range marcado[y*w:][:w] {
						if v {
							n++
						}
					}
					// Una más al final, para lo que cae detrás del último.
					primera[y-ya], ancho[y-ya] = total, n*casillasPix+1
					total += L * ancho[y-ya]
				}
				if total == (yb-ya)*L || total > maxCasillas {
					continue
				}
				cas = aCero(cas, total)
				for y := ya; y < yb; y++ {
					d, k := dest[(y-ya)*(w+1):][:w+1], int32(0)
					for x, v := range marcado[y*w:][:w] {
						d[x] = destino{k, 0}
						if v {
							d[x].escala = casillasPix
							k += casillasPix
						}
					}
					d[w] = destino{k, 0}
				}
				for g := range vueltas {
					o := hueco[g*(w+1):][:w+1]
					clear(o)
					for y := ya + g*filasJuntas; y < min(ya+(g+1)*filasJuntas, yb); y++ {
						for x, v := range marcado[y*w:][:w] {
							if v {
								o[x] = -1
							}
						}
					}
					n := int32(0)
					for x := range o {
						if o[x] == 0 {
							o[x] = n
						} else if x > 0 && o[x-1] >= 0 {
							n++
						}
					}
					vueltas[g] = aCero(vueltas[g], int(n)+1)
				}
				ox, oy, xmax := float64(r.X0), float64(r.Y0+ya), float64(w)
				nl := (yb - ya) * L
				for _, p := range ps {
					n := len(p.P) / 2
					if n < 2 {
						continue
					}
					ax, ay := p.P[2*n-2]-ox, (p.P[2*n-1]-oy)*L-0.5
					for i := range n {
						bx, by := p.P[2*i]-ox, (p.P[2*i+1]-oy)*L-0.5
						x0, y0, x1, y1, d := ax, ay, bx, by, int32(1)
						ax, ay = bx, by
						if y1 < y0 {
							x0, y0, x1, y1, d = x1, y1, x0, y0, -1
						}
						// Las líneas k con y0 <= k < y1.
						if !(y1 > 0 && y0 <= float64(nl-1)) || p.Sueltas && i&1 == 0 {
							continue
						}
						ka, kb := 0, nl
						if y0 > 0 {
							ka = int(math.Ceil(y0))
						}
						if y1 < float64(nl) {
							kb = int(math.Ceil(y1))
						}
						if ka >= kb {
							continue
						}
						m := (x1 - x0) / (y1 - y0)
						for k := ka; k < kb; {
							fin := min(k-k%G+G, kb)
							xa := max(0, min(x0+m*(float64(k)-y0), xmax))
							if fin-k == G {
								xb := max(0, min(x0+m*(float64(fin-1)-y0), xmax))
								o := hueco[k/G*(w+1):][:w+1]
								if q := o[int(xa)]; q >= 0 && q == o[int(xb)] {
									vueltas[k/G][q] += d
									k = fin
									continue
								}
							}
							for ; k < fin; k++ {
								x := max(0, min(x0+m*(float64(k)-y0), xmax))
								y, j := k/L, int(x)
								q := dest[y*(w+1)+j]
								cas[primera[y]+k%L*ancho[y]+int(q.casilla)+int(float32(x-float64(j))*q.escala)] += d
							}
						}
					}
				}
				for y := ya; y < yb; y++ {
					if ancho[y-ya] == 1 {
						continue
					}
					var c [L][]int32
					for l := range c {
						c[l] = cas[primera[y-ya]+l*ancho[y-ya]:][:ancho[y-ya]]
					}
					o, vg := hueco[(y-ya)/filasJuntas*(w+1):][:w+1], vueltas[(y-ya)/filasJuntas]
					var v [L]int32
					k := 0
					for x, si := range marcado[y*w:][:w] {
						if o[x] >= 0 && (x == 0 || o[x-1] < 0) {
							for l := range v {
								v[l] += vg[o[x]]
							}
						}
						if !si {
							continue
						}
						union, suma := int32(0), int32(0)
						for l := range c {
							u, t := contarCasillas(c[l][k:][:casillasPix], &v[l])
							union, suma = union+u, suma+t
						}
						k += casillasPix
						const n = L * casillasPix
						i := y*w + x
						sale[i] = max(0, min(dens.A[i]+float32(union)/n-1+float32(math.Exp(-float64(suma)/n)), 1))
					}
				}
			}
		}()
	}
	wg.Wait()
}

// contarCasillas recorre las de un píxel con v vueltas al entrar: cuántas tienen alguna y cuántas vueltas suman.
func contarCasillas(c []int32, v *int32) (union, suma int32) {
	vl := *v
	for _, d := range c {
		vl += d
		a := max(vl, -vl)
		suma += a
		union += min(a, 1)
	}
	*v = vl
	return union, suma
}
