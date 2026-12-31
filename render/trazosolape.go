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
	minSegsSolape = 256     // segmentos: con menos, un trazo casi nunca se pisa tanto como para que se note
	maxSegsSolape = 1 << 18 // y con más, medirlo cuesta demasiado
	lineasTrazo   = 8       // por píxel
	lineasMirar   = 32      // en todo el trazo, para saber si se pisa
	maxLadoSolape = 1 << 14 // píxeles
	maxSegsPagina = 4 << 20 // segmentos corregidos en toda la página: la que más usa, de 2.800, no llega a la mitad
)

var sinSolapeTrazo = os.Getenv("GOPDF_SINSOLAPETRAZO") != ""

// trazoPisado dice si las líneas de un trazo se pisan bastante, y las da como polilínea de segmentos sueltos.
func trazoPisado(l *Lineas) ([]Polilinea, bool) {
	if n := len(l.S) / 4; sinSolapeTrazo || n < minSegsSolape || n > maxSegsSolape || len(l.Trozos) > 0 {
		return nil, false
	}
	ps := []Polilinea{{P: l.S, Sueltas: true}}
	r := l.Caja().Pixeles()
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
	return ps, u < maxSinSolape*t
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
	if n/4 < minSegsSolape || sinSolapeTrazo {
		return nil
	}
	trozos := append([][]float64{l.S}, l.Trozos...)
	alto, y0, y1 := 0., math.Inf(1), math.Inf(-1)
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

// memoriaPisado: la de corregirPisado. En una página con miles de trazos, pedirla en cada uno costaba más que dibujarlos.
type memoriaPisado struct {
	cortes      [bandaLineas * lineasTrazo][]corteLinea
	aux         []corteLinea
	union, suma []float32
}

var memoriasPisado = sync.Pool{New: func() any { return new(memoriaPisado) }}

func corregirPisado(ps []Polilinea, cov *Cobertura, hondo bool) {
	r := cov.R
	w, h := r.W(), r.H()
	escala := escalaCortes(w)
	bandas := (h + bandaLineas - 1) / bandaLineas
	paralelo(0, bandas, len(ps[0].P)*lineasTrazo, func(ba, bb int) {
		m := memoriasPisado.Get().(*memoriaPisado)
		defer memoriasPisado.Put(m)
		if len(m.union) <= w {
			m.union, m.suma = make([]float32, 2*(w+1)), make([]float32, 2*(w+1))
		}
		cortes, union, suma := m.cortes[:], m.union[:w+1], m.suma[:w+1]
		for b := ba; b < bb; b++ {
			ya, yb := b*bandaLineas, min((b+1)*bandaLineas, h)
			cortarLineas(ps, r, ya, (yb-ya)*lineasTrazo, lineasTrazo, escala, cortes)
			for y := ya; y < yb; y++ {
				clear(union)
				clear(suma)
				for _, c := range cortes[(y-ya)*lineasTrazo : (y-ya+1)*lineasTrazo] {
					if len(m.aux) < len(c) {
						m.aux = make([]corteLinea, 2*len(c))
					}
					unirLinea(ordenarCortes(c, m.aux), escala, union, suma)
				}
				if hondo {
					for x := range w {
						cov.A[y*w+x] = min(union[x]/lineasTrazo, 1)
					}
					continue
				}
				for x, a := range cov.A[y*w:][:w] {
					u, s := union[x]/lineasTrazo, suma[x]/lineasTrazo
					if a > 0 && s-u > 1.0/1024 {
						cov.A[y*w+x] = max(0, min(a, a-min(s, 1)+u))
					}
				}
			}
		}
	})
}
