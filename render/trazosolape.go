package render

import (
	"os"
	"slices"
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

// escalaCortes: la coma fija de corteLinea con w píxeles de ancho.
func escalaCortes(w int) float32 {
	escala := float32(1)
	for float64(w+1)*float64(escala)*2 < 1<<31 {
		escala *= 2
	}
	return escala
}

// quitarPisado le quita a cov, la cobertura de ps con las áreas sumadas, lo que cuenta de más donde ps se pisa.
func quitarPisado(ps []Polilinea, cov *Cobertura) {
	r := cov.R
	w, h := r.W(), r.H()
	escala := escalaCortes(w)
	bandas := (h + bandaLineas - 1) / bandaLineas
	paralelo(0, bandas, len(ps[0].P)*lineasTrazo, func(ba, bb int) {
		cortes := make([][]corteLinea, bandaLineas*lineasTrazo)
		var aux []corteLinea
		union, suma := make([]float32, w+1), make([]float32, w+1)
		for b := ba; b < bb; b++ {
			ya, yb := b*bandaLineas, min((b+1)*bandaLineas, h)
			cortarLineas(ps, r, ya, (yb-ya)*lineasTrazo, lineasTrazo, escala, cortes)
			for y := ya; y < yb; y++ {
				clear(union)
				clear(suma)
				for _, c := range cortes[(y-ya)*lineasTrazo : (y-ya+1)*lineasTrazo] {
					if len(aux) < len(c) {
						aux = make([]corteLinea, 2*len(c))
					}
					unirLinea(ordenarCortes(c, aux), escala, union, suma)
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
