package render

import (
	"math"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
)

// Con la regla no nula, lo que se dibuja varias veces en un mismo trazado es lo mismo que dibujado una, y un tramo que
// se recorre de ida y de vuelta no encierra nada. En geometría muy fina importa, porque la cobertura sale de sumar
// áreas (ver modoDensidad): las piezas repetidas contarían tantas veces como vengan.

// arista: el lado que sale del punto k de la polilínea p, con la huella de sus dos extremos sin mirar el sentido.
type arista struct {
	h    uint64
	p, k int32 // k negativo (^k): recorrida del extremo mayor al menor
}

func huellaPunto(x, y float64) uint64 {
	a, b := math.Float64bits(x+0)^0x9E3779B97F4A7C15, math.Float64bits(y+0)^0xD1B54A32D192ED03
	hi, lo := bits.Mul64(a, b|1)
	h := (hi ^ lo ^ bits.RotateLeft64(b, 23)) * 0xBF58476D1CE4E5B9
	h = (h ^ h>>29 ^ a) * 0x94D049BB133111EB
	return h ^ h>>32
}

// simplificarAristas quita de ps (los subtrayectos de un relleno no nulo) las aristas que se anulan y deja en una las
// repetidas. Devuelve los segmentos sueltos, o ps si apenas hay nada que quitar. Que las repeticiones formen contornos
// enteros se comprueba en los vértices: si en alguno no salen tantas aristas como entran, solo se quitan las anuladas.
func simplificarAristas(ps []Polilinea) []Polilinea {
	total := 0
	for _, p := range ps {
		total += len(p.P) / 2
	}
	if total < 1<<10 {
		return ps
	}
	const nPartes = 64
	nh := runtime.NumCPU()
	// Trozos de trabajo: polilíneas enteras o partes de una larga.
	type trozo struct{ p, a, b int }
	var trozos []trozo
	for i, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		for a := 0; a < n; a += 1 << 14 {
			trozos = append(trozos, trozo{i, a, min(a+1<<14, n)})
		}
	}
	enParalelo := func(n int, f func(k int)) {
		var sig atomic.Int64
		var wg sync.WaitGroup
		for range min(nh, n) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					k := int(sig.Add(1)) - 1
					if k >= n {
						return
					}
					f(k)
				}
			}()
		}
		wg.Wait()
	}
	// recorrer da las aristas de un trozo.
	recorrer := func(t trozo, f func(arista)) {
		q := ps[t.p].P
		n := len(q) / 2
		ha := huellaPunto(q[2*t.a], q[2*t.a+1])
		for k := t.a; k < t.b; k++ {
			j := k + 1
			if j == n {
				j = 0
			}
			hb := huellaPunto(q[2*j], q[2*j+1])
			switch {
			case ha < hb:
				f(arista{bits.RotateLeft64(ha, 17)*0x9FB21C651E98DF25 ^ hb, int32(t.p), int32(k)})
			case ha > hb:
				f(arista{bits.RotateLeft64(hb, 17)*0x9FB21C651E98DF25 ^ ha, int32(t.p), ^int32(k)})
			}
			ha = hb
		}
	}
	// Una muestra por contenido (todas las copias de una arista caen en ella o ninguna) dice si compensa.
	muestras := make([][]uint64, len(trozos))
	enParalelo(len(trozos), func(i int) {
		recorrer(trozos[i], func(a arista) {
			if a.h&63 == 0 {
				muestras[i] = append(muestras[i], a.h)
			}
		})
	})
	vistas, vistasN := map[uint64]bool{}, 0
	for _, m := range muestras {
		for _, h := range m {
			vistas[h] = true
			vistasN++
		}
	}
	if vistasN-len(vistas) < vistasN/50+1 {
		return ps
	}
	// Por partes según la huella, para que cada una se cuente aparte.
	cubos := make([][nPartes][]arista, len(trozos))
	enParalelo(len(trozos), func(i int) {
		c := &cubos[i]
		cap0 := (trozos[i].b-trozos[i].a)/nPartes*5/4 + 8
		todas := make([]arista, nPartes*cap0)
		for k := range c {
			c[k] = todas[k*cap0 : k*cap0 : (k+1)*cap0]
		}
		recorrer(trozos[i], func(a arista) {
			k := a.h >> 58
			c[k] = append(c[k], a)
		})
	})
	type cuenta struct {
		a    arista
		neta int32
	}
	var cuentas [nPartes][]cuenta
	var saldo atomic.Uint64
	enParalelo(nPartes, func(k int) {
		n := 0
		for i := range cubos {
			n += len(cubos[i][k])
		}
		if n == 0 {
			return
		}
		tam := 1 << bits.Len(uint(2*n))
		tabla := make([]int32, tam) // índice + 1 en cs
		cs := make([]cuenta, 0, n)
		for i := range cubos {
			for _, a := range cubos[i][k] {
				d := int32(1)
				if a.k < 0 {
					d = -1
				}
				z := int(a.h) & (tam - 1)
				for tabla[z] != 0 && cs[tabla[z]-1].a.h != a.h {
					z = (z + 1) & (tam - 1)
				}
				if tabla[z] == 0 {
					cs = append(cs, cuenta{a: a})
					tabla[z] = int32(len(cs))
				}
				cs[tabla[z]-1].neta += d
			}
		}
		s := uint64(0)
		for _, c := range cs {
			if c.neta != 0 {
				ha, hb := extremosHuella(ps, c.a)
				if (c.neta < 0) != (c.a.k < 0) {
					ha, hb = hb, ha
				}
				s += hb - ha
			}
		}
		saldo.Add(s)
		cuentas[k] = cs
	})
	enteras := saldo.Load() == 0
	out := make([]Polilinea, nPartes)
	enParalelo(nPartes, func(k int) {
		n := 0
		for _, c := range cuentas[k] {
			if c.neta != 0 {
				n++
			}
		}
		q := make([]float64, 0, 4*n)
		for _, c := range cuentas[k] {
			veces := max(c.neta, -c.neta)
			if enteras {
				veces = min(veces, 1)
			}
			a, b := extremos(ps, c.a)
			if (c.neta < 0) != (c.a.k < 0) {
				a, b = b, a
			}
			for range veces {
				q = append(q, a[0], a[1], b[0], b[1])
			}
		}
		out[k] = Polilinea{P: q, Sueltas: true}
	})
	return out
}

func extremos(ps []Polilinea, a arista) (p, q [2]float64) {
	k := int(max(a.k, ^a.k))
	pt := ps[a.p].P
	j := k + 1
	if 2*j == len(pt) {
		j = 0
	}
	return [2]float64{pt[2*k], pt[2*k+1]}, [2]float64{pt[2*j], pt[2*j+1]}
}

func extremosHuella(ps []Polilinea, a arista) (uint64, uint64) {
	p, q := extremos(ps, a)
	return huellaPunto(p[0], p[1]), huellaPunto(q[0], q[1])
}
