package render

import (
	"math"
	"math/bits"
)

// Marcas menudas: los puntos y cuadraditos de menos de un píxel con los que muchos planos rellenan una zona, cientos en
// cada píxel y pisándose. Compuestas una detrás de otra como si no tuvieran que ver, en el borde de la zona acaban tapando
// entero un píxel del que solo tocan una esquina. Aquí cada píxel recuerda qué puntos de una rejilla de 8 x 8 ha tapado ya
// el color con el que se está pintando, y una marca del mismo color solo añade lo suyo hasta donde llega la parte de
// puntos tapados. La primera, o una sola, deja lo mismo que siempre; en un píxel ya lleno las demás no hacen nada.

// tintaPix es lo que recuerda un píxel.
type tintaPix struct {
	puntos uint64  // los tapados, por filas
	cubre  float32 // la cobertura que llevan
	color  uint32  // con qué color (ver huellaColor)
	queda  uint32  // y cómo quedó el píxel: si ya no está así, lo ha pintado otro y no vale
	vez    uint32
}

func huellaPix(d []float32) uint32 {
	return huellaColor(d[0], d[1], d[2]) + math.Float32bits(d[3])*0x9E3779B1
}

func huellaColor(r, g, b float32) uint32 {
	h := uint64(math.Float32bits(r))*0x9E3779B97F4A7C15 ^ uint64(math.Float32bits(g))*0xC2B2AE3D27D4EB4F ^ uint64(math.Float32bits(b))*0x165667B19E3779F9
	return uint32(h>>32) ^ uint32(h) | 1
}

// tintaFila da lo que recuerdan los píxeles de la fila y de c, que solo puede estar pintando este hilo.
func (c *Lienzo) tintaFila(y int) []tintaPix {
	if c.tinta == nil {
		return nil
	}
	f := c.tinta[y-c.R.Y0]
	if len(f) < c.R.W() {
		f = make([]tintaPix, c.R.W())
		c.tinta[y-c.R.Y0] = f
	}
	return f
}

// marcaMenuda pinta en un píxel con col, de huella hc, una marca opaca que lo cubre en a y tapa m.
func marcaMenuda(d []float32, t *tintaPix, m uint64, a float32, col Solida, hc, vez uint32) {
	d = d[:4:4]
	antes := float32(0)
	if t.color == hc && t.vez == vez && t.queda == huellaPix(d) {
		// Entre las dos no tapan más que la suma ni, a la larga, más que la parte de puntos tapados. Lo que cae entre los
		// puntos, si aún no hay ninguno, no pasa de media rejilla.
		antes = t.cubre
		t.puntos |= m
		t.cubre = max(antes, min(antes+a, max(float32(bits.OnesCount64(t.puntos)), 4)/64))
		if t.cubre == antes {
			return
		}
	} else {
		*t = tintaPix{puntos: m, cubre: min(a, 1), color: hc, vez: vez}
	}
	if t.cubre >= 1 {
		d[0], d[1], d[2], d[3] = col.R, col.G, col.B, 1
	} else {
		a = (t.cubre - antes) / (1 - antes)
		k := 1 - a
		d[0], d[1], d[2], d[3] = d[0]*k+col.R*a, d[1]*k+col.G*a, d[2]*k+col.B*a, d[3]*k+a
	}
	t.queda = huellaPix(d)
}

// lleno: el píxel d ya lo tapa entero este color.
func (t *tintaPix) lleno(d []float32, hc, vez uint32) bool {
	return t.puntos == math.MaxUint64 && t.color == hc && t.vez == vez && t.queda == huellaPix(d)
}

// Cuadraditos: sus lados, desde la esquina de sus píxeles (2 x 2 como mucho), en 1/unPixel.
const unPixel = 1 << 14

// filasBytes: un octeto entero por cada bit.
var filasBytes = func() (t [256]uint64) {
	for i := range t {
		for k := range 8 {
			if i>>k&1 != 0 {
				t[i] |= 0xFF << (8 * k)
			}
		}
	}
	return t
}()

// puntosTramo da los de la rejilla, en dos píxeles, con el centro en [a, b).
func puntosTramo(a, b uint32) uint32 {
	const u = unPixel / 8
	return 1<<((b+u/2-1)/u) - 1<<((a+u/2-1)/u)
}

// encolarCuadrado guarda el rectángulo q, que cae en los píxeles r (2 x 2 como mucho).
func (c *Lienzo) encolarCuadrado(r IRect, q Rect, col Solida, alfa float32) bool {
	if sinCola || c.ko {
		return false
	}
	f := func(v float64) uint32 { return uint32(max(0, min(v, 2))*unPixel + 0.5) }
	x0, y0, x1, y1 := f(q.X0-float64(r.X0)), f(q.Y0-float64(r.Y0)), f(q.X1-float64(r.X0)), f(q.Y1-float64(r.Y0))
	l := c.cola()
	l.menudas = true
	l.elems = append(conSitio(l.elems, 1), elemCola{r: enCola(r), s0: int32(x0 | x1<<16), s1: int32(y0 | y1<<16), tipo: elemCuadrado, col: col, alfa: alfa, grupo: -1})
	l.coste += 24
	if l.coste > tope.costeCola {
		c.vaciarColaAsinc()
	}
	return true
}

// rectanguloDe dice si el polígono p es un rectángulo paralelo a los ejes.
func rectanguloDe(p []float64) (Rect, bool) {
	n := len(p)
	if n == 10 && p[0] == p[8] && p[1] == p[9] {
		n = 8
	}
	if n != 8 || !(p[0] == p[2] && p[3] == p[5] && p[4] == p[6] && p[7] == p[1] || p[1] == p[3] && p[2] == p[4] && p[5] == p[7] && p[6] == p[0]) {
		return Rect{}, false
	}
	return Rect{min(p[0], p[4]), min(p[1], p[5]), max(p[0], p[4]), max(p[1], p[5])}, true
}

// pintarCuadrado pinta las filas [y0, y1) de e.
func (c *Lienzo) pintarCuadrado(e *elemCola, y0, y1 int, vez uint32) {
	ax, bx, ay, by := uint32(e.s0)&0xFFFF, uint32(e.s0)>>16, uint32(e.s1)&0xFFFF, uint32(e.s1)>>16
	px, py := puntosTramo(ax, bx), puntosTramo(ay, by)
	W, hc := c.R.W(), huellaColor(e.col.R, e.col.G, e.col.B)
	for y := y0; y < y1; y++ {
		o := uint32(y) - uint32(e.r.y0)
		alto := float32(int32(min(by, (o+1)*unPixel))-int32(max(ay, o*unPixel))) / unPixel
		filas := filasBytes[py>>(8*o)&0xFF]
		x := int(e.r.x0) - c.R.X0
		d := c.P[4*((y-c.R.Y0)*W+x):]
		var tf []tintaPix
		if e.alfa >= 1 {
			tf = c.tintaFila(y)
		}
		for i := range uint32(e.r.x1 - e.r.x0) {
			a := alto * float32(int32(min(bx, (i+1)*unPixel))-int32(max(ax, i*unPixel))) / unPixel
			if a <= 0 {
				continue
			}
			if tf != nil {
				marcaMenuda(d[4*i:], &tf[x+int(i)], filas&(uint64(px>>(8*i)&0xFF)*0x0101010101010101), a, e.col, hc, vez)
				continue
			}
			sobre(d[4*i:], a*e.alfa, e.col)
		}
	}
}

func sobre(d []float32, a float32, col Solida) {
	d = d[:4:4]
	k := 1 - a
	d[0], d[1], d[2], d[3] = d[0]*k+col.R*a, d[1]*k+col.G*a, d[2]*k+col.B*a, d[3]*k+a
}

// Los puntos repetidos: su máscara solo depende de dónde cae el centro dentro del píxel, que se redondea a 1/pasosPunto.
const pasosPunto = 16

type mascarasPunto struct {
	forma *formaPunto
	hay   [pasosPunto * pasosPunto]bool
	m     [pasosPunto * pasosPunto][9]uint64 // en los 3 x 3 píxeles alrededor del centro
}

func (t *mascarasPunto) de(f *formaPunto, x, y float64) *[9]uint64 {
	if t.forma != f {
		t.forma = f
		clear(t.hay[:])
	}
	i, j := int((x-math.Floor(x))*pasosPunto)&(pasosPunto-1), int((y-math.Floor(y))*pasosPunto)&(pasosPunto-1)
	k := j*pasosPunto + i
	if !t.hay[k] {
		t.hay[k] = true
		m := &t.m[k]
		clear(m[:])
		cx, cy := (float64(i)+0.5)/pasosPunto+1, (float64(j)+0.5)/pasosPunto+1
		n := len(f.p)
		for fila := range 24 {
			v := (float64(fila)+0.5)/8 - cy
			// Es convexo: en cada fila, un tramo.
			a, b := math.Inf(1), math.Inf(-1)
			for q := 0; q+1 < n; q += 2 {
				x0, y0, x1, y1 := f.p[q], f.p[q+1], f.p[(q+2)%n], f.p[(q+3)%n]
				if y0 <= v == (y1 <= v) {
					continue
				}
				s := x0 + (x1-x0)*(v-y0)/(y1-y0)
				a, b = min(a, s), max(b, s)
			}
			if !(a < b) {
				continue
			}
			for c := range 24 {
				if u := (float64(c)+0.5)/8 - cx; u >= a && u < b {
					m[fila/8*3+c/8] |= 1 << (fila%8*8 + c%8)
				}
			}
		}
	}
	return &t.m[k]
}

// pintarMarca pinta las filas [y0, y1) del punto e, que ocupa 2 x 2 píxeles como mucho.
func (c *Lienzo) pintarMarca(q *colaFranjas, e *elemCola, f *formaPunto, y0, y1 int, t *trabajoFranja) bool {
	if c.tinta == nil {
		return false
	}
	x, y := q.segs[e.s0], q.segs[e.s0+1]
	m := t.mask.de(f, x, y)
	// El píxel del centro es el del medio de los 3 x 3.
	mx, my := int(e.r.x0)-int(math.Floor(x))+1, int(e.r.y0)-int(math.Floor(y))+1
	w, hc, vez := int(e.r.x1-e.r.x0), huellaColor(e.col.R, e.col.G, e.col.B), c.vez
	var cel [4]float32
	hay := false
	for fy := y0; fy < y1; fy++ {
		tf := c.tintaFila(fy)[int(e.r.x0)-c.R.X0:][:w]
		d := c.P[4*((fy-c.R.Y0)*c.R.W()+int(e.r.x0)-c.R.X0):]
		k := fy - int(e.r.y0)
		for i := range tf {
			if tf[i].lleno(d[4*i:], hc, vez) {
				continue
			}
			if !hay {
				hay = true
				if w == 1 && e.r.y1-e.r.y0 == 1 {
					cel[0] = min(f.area, 1)
				} else {
					var p [16]float64
					n := len(f.p)
					for j := 0; j+1 < n; j += 2 {
						p[j], p[j+1] = f.p[j]+x, f.p[j+1]+y
					}
					areasEnCeldas(p[:n], e.r.rect(), &cel)
				}
			}
			if a := cel[k*w+i]; a > 0 {
				marcaMenuda(d[4*i:], &tf[i], m[(my+k)*3+mx+i], a, e.col, hc, vez)
			}
		}
	}
	return true
}
