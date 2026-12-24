package render

import (
	"math"

	"gopdf/pdf"
)

// EspacioColor convierte componentes de un espacio de color a RGB.
type EspacioColor interface {
	N() int
	RGB(c []float64) (float32, float32, float32)
	Inicial() []float64
}

type esGray struct{}
type esRGB struct{}
type esCMYK struct{}

func (esGray) N() int { return 1 }
func (esGray) RGB(c []float64) (float32, float32, float32) {
	v := float32(recortar(c[0], 0, 1))
	return v, v, v
}
func (esGray) Inicial() []float64 { return []float64{0} }

func (esRGB) N() int { return 3 }
func (esRGB) RGB(c []float64) (float32, float32, float32) {
	return float32(recortar(c[0], 0, 1)), float32(recortar(c[1], 0, 1)), float32(recortar(c[2], 0, 1))
}
func (esRGB) Inicial() []float64 { return []float64{0, 0, 0} }

func (esCMYK) N() int { return 4 }
func (esCMYK) RGB(c []float64) (float32, float32, float32) {
	// Ecuaciones de Neugebauer: la media de los colores de las 16 combinaciones de tintas llenas, cada una con el peso
	// de la parte del papel que cubre.
	cc, m, y, k := float32(recortar(c[0], 0, 1)), float32(recortar(c[1], 0, 1)), float32(recortar(c[2], 0, 1)), float32(recortar(c[3], 0, 1))
	var r, g, b float32
	for i := range tintasLlenas {
		p := float32(1)
		if i&8 != 0 {
			p = cc
		} else {
			p = 1 - cc
		}
		if i&4 != 0 {
			p *= m
		} else {
			p *= 1 - m
		}
		if i&2 != 0 {
			p *= y
		} else {
			p *= 1 - y
		}
		if i&1 != 0 {
			p *= k
		} else {
			p *= 1 - k
		}
		t := &tintasLlenas[i]
		r += p * t[0]
		g += p * t[1]
		b += p * t[2]
	}
	return min(r/255, 1), min(g/255, 1), min(b/255, 1)
}

// tintasLlenas: color (sRGB) de cada combinación de tintas al 100% en offset sobre papel estucado (SWOP); el índice es
// C M Y K en binario.
var tintasLlenas = [16][3]float32{
	{255, 255, 255}, {35, 31, 32}, {255, 242, 0}, {28, 26, 0},
	{236, 0, 140}, {36, 0, 0}, {237, 28, 36}, {34, 0, 0},
	{0, 174, 239}, {0, 15, 36}, {0, 166, 80}, {0, 19, 0},
	{46, 49, 146}, {0, 0, 2}, {54, 54, 57}, {0, 0, 0},
}

// claveCal: los parámetros de un espacio calibrado, para no volver a hacer sus tablas.
type claveCal struct {
	n     int
	gamma [3]float64
	m     [9]float64
	w     [3]float64
}

// leerCal: gris y RGB calibrados (8.6.5.2 y 8.6.5.3). Son como un perfil ICC de curvas y matriz, con el blanco llevado
// al de sRGB; si dan lo mismo que sRGB, se quedan en él.
func leerCal(d *pdf.Doc, o any, n int) EspacioColor {
	var plano EspacioColor = esRGB{}
	if n == 1 {
		plano = esGray{}
	}
	p := d.Dic(o)
	if len(p) == 0 {
		return plano
	}
	k := claveCal{n: n, gamma: [3]float64{1, 1, 1}, m: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}, w: [3]float64{0.9505, 1, 1.089}}
	if n == 1 {
		if g, ok := pdf.Num(d.Resolver(p["Gamma"])); ok {
			k.gamma[0] = g
		}
	} else {
		if g := d.Nums(p["Gamma"]); len(g) >= 3 {
			copy(k.gamma[:], g)
		}
		if a := d.Nums(p["Matrix"]); len(a) >= 9 {
			copy(k.m[:], a)
		}
		if w := d.Nums(p["WhitePoint"]); len(w) >= 3 && min(w[0], w[1], w[2]) > 0 {
			copy(k.w[:], w)
		}
	}
	for _, g := range k.gamma {
		if !(g > 0) {
			return plano
		}
	}
	if v, ok := d.Aparte.Load(k); ok {
		return v.(EspacioColor)
	}
	e := &esICC{n: n}
	for i := range n {
		c := new(curvaICC)
		for x := range c {
			c[x] = float32(math.Pow(float64(x)/pasosICC, k.gamma[i]))
		}
		e.curvas[i] = c
	}
	// A XYZ, el blanco al de sRGB, y de ahí a sRGB lineal.
	aSRGB := [9]float64{3.2406, -1.5372, -0.4986, -0.9689, 1.8758, 0.0415, 0.0557, -0.2040, 1.0570}
	esc := [3]float64{0.9505 / k.w[0], 1 / k.w[1], 1.089 / k.w[2]}
	for i := range 3 {
		for j := range 3 {
			v := 0.0
			for q := range 3 {
				v += aSRGB[3*i+q] * esc[q] * k.m[3*j+q]
			}
			e.matriz[3*i+j] = float32(v)
		}
	}
	r := e.simple()
	d.Aparte.Store(k, r)
	return r
}

func gammaSRGB(v float64) float32 {
	v = recortar(v, 0, 1)
	if v <= 0.0031308 {
		return float32(12.92 * v)
	}
	return float32(1.055*math.Pow(v, 1/2.4) - 0.055)
}
func (esCMYK) Inicial() []float64 { return []float64{0, 0, 0, 1} }

type esLab struct{ wp, rango []float64 }

func (esLab) N() int { return 3 }
func (e esLab) RGB(c []float64) (float32, float32, float32) {
	l, a, b := c[0], c[1], c[2]
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	g := func(t float64) float64 {
		if t > 6.0/29 {
			return t * t * t
		}
		return 3 * (6.0 / 29) * (6.0 / 29) * (t - 4.0/29)
	}
	// El blanco del espacio es el blanco de sRGB (adaptación en XYZ).
	x, y, z := 0.9505*g(fx), g(fy), 1.089*g(fz)
	r := 3.2406*x - 1.5372*y - 0.4986*z
	gg := -0.9689*x + 1.8758*y + 0.0415*z
	bb := 0.0557*x - 0.2040*y + 1.0570*z
	return gammaSRGB(r), gammaSRGB(gg), gammaSRGB(bb)
}
func (esLab) Inicial() []float64 { return []float64{0, 0, 0} }

// rangos: el de a* y el de b*.
func (e esLab) rangos() []float64 {
	if len(e.rango) >= 4 {
		return e.rango
	}
	return []float64{-100, 100, -100, 100}
}

type esIndexado struct {
	base  EspacioColor
	hival int
	tabla []byte
}

func (esIndexado) N() int { return 1 }
func (e *esIndexado) RGB(c []float64) (float32, float32, float32) {
	i := int(c[0])
	if i < 0 {
		i = 0
	}
	if i > e.hival {
		i = e.hival
	}
	n := e.base.N()
	var comp [8]float64
	for k := 0; k < n && k < 8; k++ {
		p := i*n + k
		v := 0.0
		if p < len(e.tabla) {
			v = float64(e.tabla[p]) / 255
		}
		comp[k] = v
	}
	if l, ok := e.base.(esLab); ok {
		// Lab indexado: los bytes se escalan al rango.
		r := l.rangos()
		comp[0] *= 100
		comp[1] = r[0] + comp[1]*(r[1]-r[0])
		comp[2] = r[2] + comp[2]*(r[3]-r[2])
	}
	return e.base.RGB(comp[:n])
}
func (esIndexado) Inicial() []float64 { return []float64{0} }

type esSeparacion struct {
	n       int
	alt     EspacioColor
	f       Funcion
	ninguno bool
}

// sinColor dice si pintar con el espacio e no deja nada: una separación /None (8.6.6.4), o /Pattern sin patrón.
func sinColor(e EspacioColor) bool {
	switch e := e.(type) {
	case esPatron:
		return true
	case *esSeparacion:
		return e.ninguno
	}
	return false
}

func (e *esSeparacion) N() int { return e.n }
func (e *esSeparacion) RGB(c []float64) (float32, float32, float32) {
	if e.ninguno {
		return 1, 1, 1
	}
	if e.f == nil || e.alt == nil {
		v := float32(1 - recortar(c[0], 0, 1))
		return v, v, v
	}
	var buf [16]float64
	n := max(e.alt.N(), e.f.NumSalidas())
	out := buf[:]
	if n > len(out) {
		out = make([]float64, n)
	}
	e.f.Eval(c, out[:n])
	return e.alt.RGB(out[:e.alt.N()])
}
func (e *esSeparacion) Inicial() []float64 {
	r := make([]float64, e.n)
	for i := range r {
		r[i] = 1
	}
	return r
}

// esPatron marca el espacio /Pattern (con espacio base opcional para patrones sin color).
type esPatron struct{ base EspacioColor }

func (esPatron) N() int                                      { return 0 }
func (esPatron) RGB(c []float64) (float32, float32, float32) { return 0, 0, 0 }
func (esPatron) Inicial() []float64                          { return nil }

// LeerEspacio interpreta un espacio de color (nombre o array), mirando los recursos si hace falta.
func LeerEspacio(d *pdf.Doc, o any, recursos pdf.Dict) EspacioColor {
	return leerEspacio(d, o, recursos, 0)
}

func leerEspacio(d *pdf.Doc, o any, recursos pdf.Dict, prof int) EspacioColor {
	if prof > 10 {
		return esRGB{}
	}
	o = d.Resolver(o)
	switch v := o.(type) {
	case pdf.Name:
		switch v {
		case "DeviceGray", "G", "CalGray":
			return esGray{}
		case "DeviceRGB", "RGB", "CalRGB":
			return esRGB{}
		case "DeviceCMYK", "CMYK":
			return esCMYK{}
		case "Pattern":
			return esPatron{}
		case "Indexed", "I":
			return esGray{}
		}
		if recursos != nil {
			if cs := d.Dic(recursos["ColorSpace"]); cs != nil {
				if x, ok := cs[v]; ok {
					return leerEspacio(d, x, nil, prof+1)
				}
			}
		}
		return esGray{}
	case pdf.Array:
		if len(v) == 0 {
			return esGray{}
		}
		nombre := d.Nombre(v[0])
		switch nombre {
		case "DeviceGray", "G":
			return esGray{}
		case "CalGray":
			if len(v) > 1 {
				return leerCal(d, v[1], 1)
			}
			return esGray{}
		case "DeviceRGB", "RGB":
			return esRGB{}
		case "CalRGB":
			if len(v) > 1 {
				return leerCal(d, v[1], 3)
			}
			return esRGB{}
		case "DeviceCMYK", "CMYK":
			return esCMYK{}
		case "Lab":
			e := esLab{}
			if len(v) > 1 {
				p := d.Dic(v[1])
				e.wp = d.Nums(p["WhitePoint"])
				e.rango = d.Nums(p["Range"])
			}
			return e
		case "ICCBased":
			if len(v) > 1 {
				if s := d.Str(v[1]); s != nil {
					n, _ := pdf.Int(d.Resolver(s.Dict["N"]))
					if e := espacioICC(d, s, n); e != nil {
						return e
					}
					if alt := s.Dict["Alternate"]; alt != nil && !(prof > 0 && d.Nombre(alt) == "") {
						// Si no cuadra con /N (o se refiere a sí mismo), manda /N.
						if e := leerEspacio(d, alt, recursos, prof+1); e.N() == n || n != 1 && n != 3 && n != 4 {
							return e
						}
					}
					switch n {
					case 1:
						return esGray{}
					case 4:
						return esCMYK{}
					}
				}
			}
			return esRGB{}
		case "Indexed", "I":
			if len(v) < 4 {
				return esGray{}
			}
			base := leerEspacio(d, v[1], recursos, prof+1)
			hi, _ := pdf.Int(d.Resolver(v[2]))
			var tabla []byte
			switch t := d.Resolver(v[3]).(type) {
			case pdf.String:
				tabla = []byte(t)
			case *pdf.Stream:
				tabla, _ = pdf.Decodificar(t, d)
			}
			return &esIndexado{base: base, hival: hi, tabla: tabla}
		case "Separation":
			if len(v) < 4 {
				return esGray{}
			}
			e := &esSeparacion{n: 1, alt: leerEspacio(d, v[2], recursos, prof+1), f: LeerFuncion(d, v[3])}
			if d.Nombre(v[1]) == "None" {
				e.ninguno = true
			}
			if d.Nombre(v[1]) == "All" {
				e.alt = esGray{}
				e.f = &funcInversa{}
			}
			return e
		case "DeviceN":
			if len(v) < 4 {
				return esGray{}
			}
			n := len(d.Arr(v[1]))
			if n == 0 {
				n = 1
			}
			e := &esSeparacion{n: n, alt: leerEspacio(d, v[2], recursos, prof+1), f: LeerFuncion(d, v[3]), ninguno: true}
			for _, t := range d.Arr(v[1]) {
				e.ninguno = e.ninguno && d.Nombre(t) == "None"
			}
			e.ninguno = e.ninguno && len(d.Arr(v[1])) > 0
			return e
		case "Pattern":
			if len(v) > 1 {
				return esPatron{base: leerEspacio(d, v[1], recursos, prof+1)}
			}
			return esPatron{}
		}
	}
	return esGray{}
}

// funcInversa: 1 - x (para la separación /All).
type funcInversa struct{}

func (funcInversa) NumSalidas() int        { return 1 }
func (funcInversa) Eval(in, out []float64) { out[0] = 1 - in[0] }
