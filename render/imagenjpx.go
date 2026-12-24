package render

import (
	"math"

	"gopdf/jpx"
	"gopdf/pdf"
)

// Imágenes JPEG 2000 (filtro JPXDecode, ISO 32000 7.4.9).

// imagenJPX son las muestras de 8 bits de una, ya en el orden del espacio de color.
type imagenJPX struct {
	w, h, n int
	px      []byte
	alfa    []byte // si el PDF pide usar la opacidad que lleva dentro
	esp     EspacioColor
	g       rejilla
}

// margenJPX: muestras por píxel que se dejan, como poco, al saltarse niveles de resolución; el resto de la reducción
// se hace promediando.
const margenJPX = 2

// leerJPX decodifica raw a la resolución que hace falta para g. esp es el espacio de color del PDF, o nil si no lo da
// y vale el del fichero. opacidad es la clave /SMaskInData, y mate, el color con que ya va mezclada la imagen si vale 2.
func leerJPX(raw []byte, esp EspacioColor, g rejilla, opacidad int, mate ...float64) *imagenJPX {
	im, err := jpx.Abrir(raw)
	if err != nil {
		return nil
	}
	reducir := 0
	for reducir < im.Niveles() {
		k := float64(int(1) << (reducir + 1))
		if g.nx > 0 {
			if float64(im.W)/k*math.Abs(g.bx) < margenJPX || float64(im.H)/k*math.Abs(g.by) < margenJPX {
				break
			}
		} else if float64(g.rx)/k < margenJPX || float64(g.ry)/k < margenJPX {
			break
		}
		reducir++
	}
	for reducir < im.Niveles() && !im.Cabe(reducir) {
		reducir++
	}
	planos, err := im.Decodificar(reducir)
	if err != nil {
		return nil
	}
	o := &imagenJPX{w: planos[0].W, h: planos[0].H, g: g}
	for _, p := range planos { // con submuestreo manda el más grande
		o.w, o.h = max(o.w, p.W), max(o.h, p.H)
	}
	if g.nx == 0 {
		o.g.rx, o.g.ry = max(1, g.rx>>uint(reducir)), max(1, g.ry>>uint(reducir))
	}
	_, indexado := esp.(*esIndexado)
	canales := canalesJPX(im, planos, indexado)

	// Qué canal es cada color y cuál la opacidad.
	var color []int
	alfa, premult := -1, false
	for i := range canales {
		tipo, asoc := 0, i+1
		for _, c := range im.Canales {
			if c.Indice == i {
				tipo, asoc = c.Tipo, c.Asoc
			}
		}
		switch {
		case tipo == 0 && asoc >= 1 && asoc <= len(canales):
			for len(color) < asoc {
				color = append(color, -1)
			}
			color[asoc-1] = i
		case tipo == 1 || tipo == 2:
			if alfa < 0 {
				alfa, premult = i, tipo == 2
			}
		}
	}
	for i, c := range color {
		if c < 0 {
			color[i] = min(i, len(canales)-1)
		}
	}
	if len(color) == 0 {
		color = []int{0}
	}
	ycc := false
	if esp == nil || esp.N() > len(color) {
		switch {
		case len(color) < 3:
			esp = esGray{}
		case len(color) == 3 || im.Color == jpx.ColorRGB || im.Color == jpx.ColorYCC:
			esp, ycc = esRGB{}, im.Color == jpx.ColorYCC
		default:
			esp = esCMYK{}
		}
	}
	o.esp, o.n = esp, esp.N()
	color = color[:o.n]
	if opacidad == 0 {
		alfa = -1
	}
	o.px = make([]byte, o.w*o.h*o.n)
	if alfa >= 0 {
		o.alfa = make([]byte, o.w*o.h)
	}
	paralelo(0, o.h, len(o.px), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			for c, k := range color {
				canales[k].fila(y, o.w, o.h, o.px[y*o.w*o.n+c:], o.n, !indexado)
			}
			f := o.px[y*o.w*o.n : (y+1)*o.w*o.n]
			if ycc {
				for i := 0; i+2 < len(f); i += 3 {
					l, u, v := float32(f[i]), float32(f[i+1])-128, float32(f[i+2])-128
					f[i], f[i+1], f[i+2] = octeto(l+1.402*v), octeto(l-0.344136*u-0.714136*v), octeto(l+1.772*u)
				}
			}
			if alfa >= 0 {
				a := o.alfa[y*o.w : (y+1)*o.w]
				canales[alfa].fila(y, o.w, o.h, a, 1, true)
				if premult || opacidad == 2 {
					for i := range f {
						if q := a[i/o.n]; q > 0 {
							m := float32(0)
							if len(mate) == o.n {
								m = float32(mate[i%o.n]) * 255
							}
							f[i] = octeto(m + (float32(f[i])-m)*255/float32(q))
						}
					}
				}
			}
		}
	})
	return o
}

func octeto(v float32) byte { return byte(max(0, min(v+0.5, 255))) }

// canalJPX es un plano, quizá a través de una columna de la paleta.
type canalJPX struct {
	p    *jpx.Plano
	bits int
	pal  []int32 // valores de la columna, o nil
}

func canalesJPX(im *jpx.Imagen, planos []jpx.Plano, indexado bool) (cs []canalJPX) {
	if q := im.Paleta; q != nil && !indexado {
		for i, c := range q.Comp {
			if c >= len(planos) || q.Col[i] >= q.N {
				continue
			}
			k := canalJPX{p: &planos[c], bits: planos[c].Bits}
			if col := q.Col[i]; col >= 0 {
				k.bits = q.Bits[col]
				for j := col; j < len(q.Valores); j += q.N {
					k.pal = append(k.pal, q.Valores[j])
				}
			}
			cs = append(cs, k)
		}
		if len(cs) > 0 {
			return cs
		}
	}
	for i := range planos {
		cs = append(cs, canalJPX{p: &planos[i], bits: planos[i].Bits})
	}
	return cs
}

// fila escribe la fila y de una imagen de w x h en o, una muestra cada paso octetos. Con escalar, los valores se llevan
// a 0-255; si no (índices), van tal cual.
func (c *canalJPX) fila(y, w, h int, o []byte, paso int, escalar bool) {
	p := c.p
	f := p.V[y*p.H/h*p.W:][:p.W]
	mas := int32(0)
	if p.Signo && c.pal == nil {
		mas = 1 << uint(p.Bits-1)
	}
	tope := int64(1)<<uint(c.bits) - 1
	if p.W == w && c.pal == nil && mas == 0 && (c.bits == 8 || !escalar) {
		for x, v := range f {
			o[x*paso] = byte(v)
		}
		return
	}
	for x := 0; x < w; x++ {
		v := f[x*p.W/w] + mas
		if c.pal != nil {
			v = c.pal[max(0, min(int(v), len(c.pal)-1))]
		}
		if escalar {
			o[x*paso] = byte((int64(v)*255 + tope/2) / tope)
		} else {
			o[x*paso] = byte(v)
		}
	}
}

// mascara pasa a máscara la opacidad de una imagen.
func (o *imagenJPX) mascara() *imagenDec {
	m := &imagenDec{w: o.w, h: o.h, px: make([]float32, 4*o.w*o.h)}
	for i, a := range o.alfa {
		m.px[4*i] = float32(a) / 255
	}
	return m
}

// espacioJPX: el espacio de color que da el PDF, o nil si no da ninguno.
func espacioJPX(cso any, esp EspacioColor) EspacioColor {
	if cso == nil {
		return nil
	}
	return esp
}

func opacidadJPX(d *pdf.Doc, dic pdf.Dict) int {
	v, _ := pdf.Int(d.Resolver(dic["SMaskInData"]))
	return v
}
