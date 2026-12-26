package render

import (
	"os"
	"sort"
)

// Rellenos pegados.
//
// Dos rellenos seguidos que comparten un lado inclinado se reparten sus píxeles: uno cubre a y el otro 1-a. Componiendo el
// segundo sobre el primero asoma a·(1-a) del fondo, una rendija que no está en el dibujo. Si las dos coberturas suman 1,
// el segundo cubre justo lo que el primero dejó del fondo B, y pintar con él es ir hacia D + a·(c-B), no a D + a·(c-D).
//
// La misma figura pintada dos veces con el borde a medio píxel también suma 1: por eso se mira además hacia dónde crece la
// cobertura de cada uno, que en un lado compartido es hacia lados contrarios.
//
// Se hace con los rellenos de patrones (los que pasan por Componer con una fuente), que son pocos y grandes.

// sinPegados: no buscar rellenos pegados (para comparar).
var sinPegados = os.Getenv("GOPDF_SINPEGADOS") != ""

// tolPegados: lo que puede faltar o sobrar para que dos coberturas sumen 1.
const tolPegados = 1.0 / 256

// ladoRelleno: los píxeles que un relleno cubrió en parte, por filas, y lo que había en ellos.
type ladoRelleno struct {
	y0  int
	ini []int32 // los de la fila f son [ini[f], ini[f+1])
	x   []int32
	a   []float32
	g   [][2]float32 // hacia dónde crece la cobertura
	b   [][4]float32
}

// buscar da el índice del píxel (x, y), o -1.
func (l *ladoRelleno) buscar(x, y int) int {
	if f := y - l.y0; f >= 0 && f+1 < len(l.ini) {
		i, z := int(l.ini[f]), int(l.ini[f+1])
		i += sort.Search(z-i, func(j int) bool { return int(l.x[i+j]) >= x })
		if i < z && int(l.x[i]) == x {
			return i
		}
	}
	return -1
}

// apuntarLado guarda los píxeles que cov cubre en parte dentro de r, antes de pintarlos.
func (c *Lienzo) apuntarLado(cov *Cobertura, r IRect) *ladoRelleno {
	const alto = 32
	n := (r.H() + alto - 1) / alto
	if n < 2 || c.serie || r.W()*r.H() < umbralParalelo {
		return c.apuntarFilas(cov, r)
	}
	// Por franjas, que luego se juntan.
	partes := make([]*ladoRelleno, n)
	paralelo(0, n, r.W()*r.H(), func(a, b int) {
		for i := a; i < b; i++ {
			y := r.Y0 + i*alto
			partes[i] = c.apuntarFilas(cov, IRect{r.X0, y, r.X1, min(y+alto, r.Y1)})
		}
	})
	t := 0
	for _, p := range partes {
		t += len(p.x)
	}
	l := &ladoRelleno{y0: r.Y0, ini: make([]int32, 1, r.H()+1), x: make([]int32, 0, t), a: make([]float32, 0, t),
		g: make([][2]float32, 0, t), b: make([][4]float32, 0, t)}
	for _, p := range partes {
		k := int32(len(l.x))
		for _, i := range p.ini[1:] {
			l.ini = append(l.ini, k+i)
		}
		l.x, l.a, l.g, l.b = append(l.x, p.x...), append(l.a, p.a...), append(l.g, p.g...), append(l.b, p.b...)
	}
	return l
}

func (c *Lienzo) apuntarFilas(cov *Cobertura, r IRect) *ladoRelleno {
	l := &ladoRelleno{y0: r.Y0, ini: make([]int32, r.H()+1)}
	w := cov.R.W()
	for y := r.Y0; y < r.Y1; y++ {
		x0, x1 := r.X0, r.X1
		if cov.Fil != nil {
			f := 2 * (y - cov.R.Y0)
			x0, x1 = max(x0, cov.R.X0+int(cov.Fil[f])), min(x1, cov.R.X0+int(cov.Fil[f+1])+1)
		}
		if x0 < x1 {
			d := c.P[4*((y-c.R.Y0)*c.R.W()+x0-c.R.X0):]
			o := (y-cov.R.Y0)*w + x0 - cov.R.X0
			for i, a := range cov.A[o:][:x1-x0] {
				if a > 0 && a < 1 {
					k, x := o+i, x0+i-cov.R.X0
					iz, de, ar, ab := a, a, a, a
					if x > 0 {
						iz = cov.A[k-1]
					}
					if x+1 < w {
						de = cov.A[k+1]
					}
					if k >= w {
						ar = cov.A[k-w]
					}
					if k+w < len(cov.A) {
						ab = cov.A[k+w]
					} else if k < w {
						// Una sola fila. Si es porque el lienzo se acaba ahí (una banda), la figura sigue por ese lado, y
						// por el otro no hay nada.
						if y+1 == c.R.Y1 && y > c.R.Y0 {
							ar = 0
						} else if y == c.R.Y0 && y+1 < c.R.Y1 {
							ab = 0
						}
					}
					l.g = append(l.g, [2]float32{de - iz, ab - ar})
					l.x = append(l.x, int32(x0+i))
					l.a = append(l.a, a)
					l.b = append(l.b, [4]float32(d[4*i:]))
				}
			}
		}
		l.ini[y-r.Y0+1] = int32(len(l.x))
	}
	return l
}

// completa dice si el píxel i de n es lo que le falta al j de u.
func (n *ladoRelleno) completa(i int32, u *ladoRelleno, j int) bool {
	s := u.a[j] + n.a[i]
	return s >= 1-tolPegados && s <= 1+tolPegados && u.g[j][0]*n.g[i][0]+u.g[j][1]*n.g[i][1] < 0
}

// pegadoA dice si n y u comparten un lado: casi todos los píxeles que los dos cubren en parte se completan. Alguno
// suelto puede hacerlo por casualidad.
func (n *ladoRelleno) pegadoA(u *ladoRelleno) bool {
	comunes, bien := 0, 0
	for f := range len(n.ini) - 1 {
		for i := n.ini[f]; i < n.ini[f+1]; i++ {
			if j := u.buscar(int(n.x[i]), n.y0+f); j >= 0 {
				comunes++
				if n.completa(i, u, j) {
					bien++
				}
			}
		}
	}
	return bien >= 4 && 4*bien >= 3*comunes
}

// antesDePegado apunta en l lo que hay que sumar a la fila y tras componerla con la fuente src (desde la columna x0): los
// píxeles de n, el relleno que se pinta, que completan los de u, el anterior.
func (c *Lienzo) antesDePegado(u, n *ladoRelleno, y, x0, x1 int, alfa float32, src []float32, l []arregloBorde) []arregloBorde {
	f := y - n.y0
	for i := n.ini[f]; i < n.ini[f+1]; i++ {
		x := int(n.x[i])
		if x < x0 || x >= x1 {
			continue
		}
		j := u.buscar(x, y)
		if j < 0 || !n.completa(i, u, j) {
			continue
		}
		q := n.a[i] * alfa
		if src != nil {
			q *= src[4*(x-x0)+3]
		}
		p := (*[4]float32)(c.P[4*((y-c.R.Y0)*c.R.W()+x-c.R.X0):])
		b := &u.b[j]
		l = append(l, arregloBorde{p, [4]float32{q * (p[0] - b[0]), q * (p[1] - b[1]), q * (p[2] - b[2]), q * (p[3] - b[3])}})
	}
	return l
}
