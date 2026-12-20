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
	cc, m, y, k := recortar(c[0], 0, 1), recortar(c[1], 0, 1), recortar(c[2], 0, 1), recortar(c[3], 0, 1)
	return float32((1 - cc) * (1 - k)), float32((1 - m) * (1 - k)), float32((1 - y) * (1 - k))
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
	xw, yw, zw := 0.9505, 1.0, 1.089
	if len(e.wp) >= 3 {
		xw, yw, zw = e.wp[0], e.wp[1], e.wp[2]
	}
	x, y, z := xw*g(fx), yw*g(fy), zw*g(fz)
	r := 3.2406*x - 1.5372*y - 0.4986*z
	gg := -0.9689*x + 1.8758*y + 0.0415*z
	bb := 0.0557*x - 0.2040*y + 1.0570*z
	gam := func(v float64) float32 {
		v = recortar(v, 0, 1)
		if v <= 0.0031308 {
			return float32(12.92 * v)
		}
		return float32(1.055*math.Pow(v, 1/2.4) - 0.055)
	}
	return gam(r), gam(gg), gam(bb)
}
func (esLab) Inicial() []float64 { return []float64{0, 0, 0} }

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
		r := l.rango
		if len(r) < 4 {
			r = []float64{-100, 100, -100, 100}
		}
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

func (e *esSeparacion) N() int { return e.n }
func (e *esSeparacion) RGB(c []float64) (float32, float32, float32) {
	if e.ninguno {
		return 1, 1, 1
	}
	if e.f == nil || e.alt == nil {
		v := float32(1 - recortar(c[0], 0, 1))
		return v, v, v
	}
	var out [8]float64
	e.f.Eval(c, out[:e.alt.N()])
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
		case "DeviceGray", "CalGray", "G":
			return esGray{}
		case "DeviceRGB", "CalRGB", "RGB":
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
					if alt := s.Dict["Alternate"]; alt != nil {
						return leerEspacio(d, alt, recursos, prof+1)
					}
					n, _ := pdf.Int(d.Resolver(s.Dict["N"]))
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
			return &esSeparacion{n: n, alt: leerEspacio(d, v[2], recursos, prof+1), f: LeerFuncion(d, v[3])}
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
