package render

import (
	"fmt"
	"os"
	"time"

	"gopdf/pdf"
)

// Caja de la página en puntos ya rotada y con /UserUnit aplicado.
func TamPagina(p *pdf.Pagina) (w, h float64) {
	b := cajaVisible(p)
	uu := p.UserUnit
	if uu <= 0 {
		uu = 1
	}
	w, h = (b[2]-b[0])*uu, (b[3]-b[1])*uu
	if r := rotacion(p); r == 90 || r == 270 {
		w, h = h, w
	}
	return
}

func rotacion(p *pdf.Pagina) int {
	r := p.Rotate % 360
	if r < 0 {
		r += 360
	}
	return (r / 90) * 90
}

func cajaVisible(p *pdf.Pagina) [4]float64 {
	m := norm(p.MediaBox)
	c := norm(p.CropBox)
	if c[2] > c[0] && c[3] > c[1] {
		x0, y0 := max(m[0], c[0]), max(m[1], c[1])
		x1, y1 := min(m[2], c[2]), min(m[3], c[3])
		if x1 > x0 && y1 > y0 {
			return [4]float64{x0, y0, x1, y1}
		}
	}
	if m[2] <= m[0] || m[3] <= m[1] {
		return [4]float64{0, 0, 612, 792}
	}
	return m
}

func norm(b [4]float64) [4]float64 {
	return [4]float64{min(b[0], b[2]), min(b[1], b[3]), max(b[0], b[2]), max(b[1], b[3])}
}

// Encajar da el tamaño en píxeles con el lado mayor a lado.
func Encajar(w, h float64, lado int) (int, int) {
	var wpx, hpx int
	if w >= h {
		wpx = lado
		hpx = int(float64(lado)*h/w + 0.5)
	} else {
		hpx = lado
		wpx = int(float64(lado)*w/h + 0.5)
	}
	return max(wpx, 1), max(hpx, 1)
}

// DibujarPagina dibuja la página en un lienzo de wpx x hpx y devuelve los píxeles RGB de 8 bits.
func DibujarPagina(d *pdf.Doc, p *pdf.Pagina, wpx, hpx int, c *Caches) []byte {
	b := cajaVisible(p)
	x0, y0, x1, y1 := b[0], b[1], b[2], b[3]
	var m Matriz
	switch rotacion(p) {
	case 90:
		kx, ky := float64(wpx)/(y1-y0), float64(hpx)/(x1-x0)
		m = Matriz{0, ky, kx, 0, -y0 * kx, -x0 * ky}
	case 180:
		kx, ky := float64(wpx)/(x1-x0), float64(hpx)/(y1-y0)
		m = Matriz{-kx, 0, 0, ky, x1 * kx, -y0 * ky}
	case 270:
		kx, ky := float64(wpx)/(y1-y0), float64(hpx)/(x1-x0)
		m = Matriz{0, -ky, -kx, 0, y1 * kx, x1 * ky}
	default:
		kx, ky := float64(wpx)/(x1-x0), float64(hpx)/(y1-y0)
		m = Matriz{kx, 0, 0, -ky, -x0 * kx, y1 * ky}
	}
	r := IRect{0, 0, wpx, hpx}
	t0 := time.Now()
	// Un contenido grande se empieza a ejecutar mientras se descomprime. Antes que el lienzo: así su búfer
	// (cientos de MB) se reserva antes de que el recolector deje páginas usadas libres en el montón, y Go no
	// tiene que ponerlo a cero entero (decenas de ms en los que no se hace nada más).
	var flujo *pdf.Flujo
	if !sinFlujo {
		flujo = d.ContenidoFlujo(p)
	}
	tl := time.Now()
	l := NuevoLienzo(r)
	l.Llenar(1, 1, 1)
	if tiempos {
		fmt.Fprintln(os.Stderr, "lienzo:", time.Since(tl))
	}
	var contenido []byte
	if flujo == nil {
		contenido, _ = d.Contenido(p)
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "contenido:", len(contenido)>>20, "MB en", time.Since(t0))
	}
	recursos := p.Recursos
	if recursos == nil {
		recursos = pdf.Dict{}
	}
	it := nuevoInterprete(d, l, m, nil, recursos, c, r)
	base := m
	it.baseFija = &base
	t1 := time.Now()
	if flujo != nil {
		it.EjecutarFlujo(flujo)
	} else {
		it.Ejecutar(contenido)
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "ejecutar:", time.Since(t1), "recortes:", tRecorte, "pasos PS:", cuentaPasos.Load(), "carriles:", cuentaCarriles.Load())
		fmt.Fprintf(os.Stderr, "componer: %d veces, %.1f Mpx; lienzos: %d veces, %.1f Mpx\n", cuentaComponer.Load(), float64(pixComponer.Load())/1e6, cuentaLienzo.Load(), float64(pixLienzo.Load())/1e6)
		fmt.Fprintf(os.Stderr, "píxeles nuevos: %d lienzos, %.1f MB\n", fallosPool.Load(), float64(bytesPool.Load())/1e6)
	}
	l.vaciarCola()
	t2 := time.Now()
	if tiempos {
		defer func() { fmt.Fprintln(os.Stderr, "convertir:", time.Since(t2)) }()
	}
	out := make([]byte, 3*wpx*hpx)
	paralelo(0, hpx, wpx*hpx, func(ya, yb int) {
		for i := ya * wpx; i < yb*wpx; i++ {
			a := l.P[4*i+3]
			for k := 0; k < 3; k++ {
				v := l.P[4*i+k] + (1 - a)
				out[3*i+k] = aByte(v)
			}
		}
	})
	return out
}

func aByte(v float32) byte {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return byte(v*255 + 0.5)
}

var tiempos = os.Getenv("GOPDF_TIEMPOS") != ""

// sinFlujo: descomprimir el contenido entero antes de ejecutarlo (para comparar).
var sinFlujo = os.Getenv("GOPDF_SINFLUJO") != ""
