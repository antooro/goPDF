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
	c0, c1, c2, c3 := cubierto(0, c[0]), cubierto(1, c[1]), cubierto(2, c[2]), cubierto(3, c[3])
	return fundirTintas(&c0, &c1, &c2, &c3)
}

// cubierto: qué parte del papel cubre la tinta j cuando se pide v, por canal. El punto impreso ocupa más que el pedido
// (ganancia de punto).
func cubierto(j int, v float64) (a [3]float32) {
	t := float32(recortar(v, 0, 1))
	for q := range a {
		g := &gananciaPunto[q][j]
		a[q] = t + t*(1-t)*(g[0]+g[1]*(1-2*t))
	}
	return
}

// fundirTintas: ecuaciones de Neugebauer, la media, en luz lineal, de los colores de las 16 combinaciones de tintas
// llenas, cada una con el peso de la parte del papel que cubre.
func fundirTintas(c, m, y, k *[3]float32) (float32, float32, float32) {
	var rgb [3]float32
	for q := range rgb {
		t := &mezclaTintas[q] // C M Y K en binario: se funde de la última a la primera
		var s [4]float32
		for i := range s {
			a := t[4*i] + (t[4*i+1]-t[4*i])*k[q]
			b := t[4*i+2] + (t[4*i+3]-t[4*i+2])*k[q]
			s[i] = a + (b-a)*y[q]
		}
		a, b := s[0]+(s[1]-s[0])*m[q], s[2]+(s[3]-s[2])*m[q]
		rgb[q] = luzASRGB(a + (b-a)*c[q])
	}
	return rgb[0], rgb[1], rgb[2]
}

// mezclaTintas: por canal, la luz lineal que devuelve cada combinación de tintas al 100% en offset sobre papel estucado
// (SWOP); el índice es C M Y K en binario. Las negativas son colores que sRGB no alcanza: el cian agota el rojo antes de
// llegar al 100%. gananciaPunto: por canal y tinta, cuánto más cubre un tono que su valor. Ajustadas por mínimos
// cuadrados a cómo se ven los tonos de imprenta en los lectores que usan un perfil.
var mezclaTintas = [3][16]float32{
	{1, 0.0163, 1.0134, 0.0109, 0.8439, 0.0122, 0.8672, 0.0109, -0.1925, -0.0155, -0.0911, -0.0160, 0.0291, -0.0034, 0.0397, -0.0057},
	{1, 0.0135, 0.8704, 0.0095, 0.0002, -0.0130, 0.0114, -0.0071, 0.4232, 0.0032, 0.3994, 0.0040, 0.0290, -0.0091, 0.0372, -0.0065},
	{1, 0.0136, 0.0001, -0.0070, 0.2601, -0.0045, 0.0199, -0.0077, 0.8575, 0.0152, 0.0841, -0.0042, 0.2916, 0, 0.0432, -0.0073},
}

var gananciaPunto = [3][4][2]float32{
	{{0.7327, 0.1939}, {0.5078, 0.1062}, {0.3701, 0.7212}, {0.7979, 0.1801}},
	{{0.5559, 0.2329}, {0.6465, 0.1462}, {0.7020, -0.1692}, {0.7479, 0.1417}},
	{{0.5163, -0.1211}, {0.5048, 0.1311}, {0.6715, 0.0362}, {0.7174, 0.1132}},
}

// luzASRGB es gammaSRGB con una tabla. Va por la raíz cuadrada: la curva es muy empinada cerca de cero.
func luzASRGB(v float32) float32 {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 1
	}
	x := float32(math.Sqrt(float64(v))) * pasosSRGB
	i := int(x)
	f := x - float32(i)
	return tablaSRGB[i] + (tablaSRGB[i+1]-tablaSRGB[i])*f
}

const pasosSRGB = 1024

var tablaSRGB = func() (t [pasosSRGB + 2]float32) {
	for i := range t {
		x := float64(i) / pasosSRGB
		t[i] = gammaSRGB(x * x)
	}
	return
}()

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
	aSRGB := blancoASRGB(k.w)
	for i := range 3 {
		for j := range 3 {
			v := 0.0
			for q := range 3 {
				v += aSRGB[3*i+q] * k.m[3*j+q]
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

// esLab: rango son los límites de L*, los de a* y los de b*, y aRGB lleva de XYZ, con el blanco del espacio en (1, 1, 1), a sRGB lineal.
type esLab struct {
	rango [6]float64
	aRGB  [9]float64
}

func leerLab(d *pdf.Doc, p pdf.Dict) esLab {
	e := esLab{rango: [6]float64{0, 100, -100, 100, -100, 100}}
	if r := d.Nums(p["Range"]); len(r) >= 4 {
		copy(e.rango[2:], []float64{min(r[0], r[1]), max(r[0], r[1]), min(r[2], r[3]), max(r[2], r[3])})
	}
	w := [3]float64{0.9642, 1, 0.8249}
	if v := d.Nums(p["WhitePoint"]); len(v) >= 3 && min(v[0], v[1], v[2]) > 0 {
		copy(w[:], v)
	}
	return e.conBlanco(w)
}

func (e esLab) conBlanco(w [3]float64) esLab {
	e.aRGB = blancoASRGB(w)
	for i := range e.aRGB {
		e.aRGB[i] *= w[i%3]
	}
	return e
}

// blancoASRGB: de XYZ con el blanco w a sRGB lineal, adaptando el blanco como los perfiles ICC (Bradford). Escalar X, Y y Z
// por separado, que es más sencillo, tuerce los colores vivos.
func blancoASRGB(w [3]float64) (m [9]float64) {
	brad := [9]float64{0.8951, 0.2664, -0.1614, -0.7502, 1.7135, 0.0367, 0.0389, -0.0685, 1.0296}
	inv := [9]float64{0.9869929, -0.1470543, 0.1599627, 0.4323053, 0.5183603, 0.0492912, -0.0085287, 0.0400428, 0.9684867}
	d65 := [3]float64{0.9505, 1, 1.089}
	var esc [9]float64
	for i := range 3 {
		var de, a float64
		for j := range 3 {
			de += brad[3*i+j] * w[j]
			a += brad[3*i+j] * d65[j]
		}
		if !(de > 0) {
			de, a = 1, 1
		}
		esc[4*i] = a / de
	}
	return por3(xyzASRGB, por3(inv, por3(esc, brad)))
}

var xyzASRGB = [9]float64{3.2406, -1.5372, -0.4986, -0.9689, 1.8758, 0.0415, 0.0557, -0.2040, 1.0570}

// por3 multiplica dos matrices de 3 x 3 por filas.
func por3(a, b [9]float64) (m [9]float64) {
	for i := range m {
		for k := range 3 {
			m[i] += a[i/3*3+k] * b[3*k+i%3]
		}
	}
	return
}

func (esLab) N() int { return 3 }
func (e esLab) RGB(c []float64) (float32, float32, float32) {
	// Lo que se sale del rango va al valor más cercano (8.6.5.4).
	l, a, b := e.enRango(c[0], c[1], c[2])
	fy := (l + 16) / 116
	fx := fy + a/500
	fz := fy - b/200
	g := func(t float64) float64 {
		if t > 6.0/29 {
			return t * t * t
		}
		return 3 * (6.0 / 29) * (6.0 / 29) * (t - 4.0/29)
	}
	x, y, z := g(fx), g(fy), g(fz)
	m := &e.aRGB
	return gammaSRGB(m[0]*x + m[1]*y + m[2]*z), gammaSRGB(m[3]*x + m[4]*y + m[5]*z), gammaSRGB(m[6]*x + m[7]*y + m[8]*z)
}

// Inicial: ceros o, si no están en el rango, lo más cercano (8.6.8).
func (e esLab) Inicial() []float64 {
	l, a, b := e.enRango(0, 0, 0)
	return []float64{l, a, b}
}

func (e *esLab) enRango(l, a, b float64) (float64, float64, float64) {
	r := &e.rango
	return recortar(l, r[0], r[1]), recortar(a, r[2], r[3]), recortar(b, r[4], r[5])
}

type esIndexado struct {
	base  EspacioColor
	hival int
	tabla []byte
}

func (esIndexado) N() int { return 1 }
func (e *esIndexado) RGB(c []float64) (float32, float32, float32) {
	i := max(0, min(int(c[0]+0.5), e.hival)) // un real se redondea (8.6.6.3)
	n := e.base.N()
	var buf [8]float64
	comp := buf[:]
	if n > len(comp) {
		comp = make([]float64, n)
	}
	for k := range n {
		p := i*n + k
		v := 0.0
		if p < len(e.tabla) {
			v = float64(e.tabla[p]) / 255
		}
		comp[k] = v
	}
	if l, ok := e.base.(esLab); ok {
		// Lab indexado: los bytes se escalan al rango.
		r := &l.rango
		for k := range 3 {
			comp[k] = r[2*k] + comp[k]*(r[2*k+1]-r[2*k])
		}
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
		if v == "G" || v == "RGB" || v == "CMYK" { // ver Caches.espacio
			if x, ok := d.Dic(recursos["ColorSpace"])[v]; ok {
				return leerEspacio(d, x, nil, prof+1)
			}
		}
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
		case "DeviceCMYK", "CMYK", "CalCMYK": // CalCMYK no llegó a definirse: es el de dispositivo (8.6.5.1)
			return esCMYK{}
		case "Lab":
			if len(v) > 1 {
				return leerLab(d, d.Dic(v[1]))
			}
			return leerLab(d, nil)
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
			base := espacioBase(d, v[1], recursos, prof+1)
			hi, _ := pdf.Int(d.Resolver(v[2]))
			var tabla []byte
			switch t := d.Resolver(v[3]).(type) {
			case pdf.String:
				tabla = []byte(t)
			case *pdf.Stream:
				tabla, _ = pdf.DecodificarAcotado(t, d)
			}
			return &esIndexado{base: base, hival: max(hi, 0), tabla: tabla}
		case "Separation":
			if len(v) < 4 {
				return esGray{}
			}
			e := &esSeparacion{n: 1, alt: espacioBase(d, v[2], recursos, prof+1), f: LeerFuncion(d, v[3])}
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
			e := &esSeparacion{n: n, alt: espacioBase(d, v[2], recursos, prof+1), f: LeerFuncion(d, v[3]), ninguno: true}
			for _, t := range d.Arr(v[1]) {
				e.ninguno = e.ninguno && d.Nombre(t) == "None"
			}
			e.ninguno = e.ninguno && len(d.Arr(v[1])) > 0
			return e
		case "Pattern":
			if len(v) > 1 {
				return esPatron{base: espacioBase(d, v[1], recursos, prof+1)}
			}
			return esPatron{}
		}
	}
	return esGray{}
}

// espacioValido dice si un operador puede elegir el espacio o: uno que no existe, o al que le falta algo, es un error y se queda
// el que había.
func espacioValido(d *pdf.Doc, o any, recursos pdf.Dict, e EspacioColor) bool {
	for range 10 {
		o = d.Resolver(o)
		n, ok := o.(pdf.Name)
		if !ok {
			break
		}
		x, hay := d.Dic(recursos["ColorSpace"])[n]
		switch n {
		case "DeviceGray", "DeviceRGB", "DeviceCMYK", "Pattern":
			return true
		case "G", "RGB", "CMYK":
			if !hay {
				return true
			}
		}
		if !hay {
			return false
		}
		o = x
	}
	a, _ := o.(pdf.Array)
	if len(a) == 0 {
		return false
	}
	switch d.Nombre(a[0]) {
	case "Separation", "DeviceN":
		s, ok := e.(*esSeparacion)
		return ok && (s.ninguno || s.f != nil && s.alt != nil && s.f.NumSalidas() >= s.alt.N())
	case "ICCBased":
		if len(a) < 2 || d.Str(a[1]) == nil {
			return false
		}
		n, _ := pdf.Int(d.Resolver(d.Str(a[1]).Dict["N"]))
		return n == 1 || n == 3 || n == 4
	case "Indexed", "I":
		return len(a) >= 4
	case "DeviceGray", "G", "DeviceRGB", "RGB", "DeviceCMYK", "CMYK", "CalGray", "CalRGB", "CalCMYK", "Lab", "Pattern":
		return true
	}
	return false
}

// espacioBienEscrito dice si o es un espacio de color bien escrito, también por dentro, para una imagen; leerEspacio, con los que no, hace lo que puede.
func espacioBienEscrito(d *pdf.Doc, o any, recursos pdf.Dict, prof int) bool {
	if prof > 10 {
		return false
	}
	switch v := d.Resolver(o).(type) {
	case pdf.Name:
		switch v {
		case "DeviceGray", "G", "CalGray", "DeviceRGB", "RGB", "CalRGB", "DeviceCMYK", "CMYK", "Pattern":
			return true
		}
		x, ok := d.Dic(recursos["ColorSpace"])[v]
		return ok && espacioBienEscrito(d, x, nil, prof+1)
	case pdf.Array:
		if len(v) == 0 {
			return false
		}
		switch d.Nombre(v[0]) {
		case "DeviceGray", "G", "DeviceRGB", "RGB", "DeviceCMYK", "CMYK", "Pattern":
			return true
		case "CalGray", "CalRGB", "Lab":
			return len(v) > 1 && d.Dic(v[1]) != nil
		case "ICCBased":
			if len(v) < 2 {
				return false
			}
			s := d.Str(v[1])
			if s == nil {
				return false
			}
			n, _ := pdf.Int(d.Resolver(s.Dict["N"]))
			return n == 1 || n == 3 || n == 4 || espacioBienEscrito(d, s.Dict["Alternate"], recursos, prof+1)
		case "Indexed", "I":
			return len(v) > 3 && espacioBienEscrito(d, v[1], recursos, prof+1)
		case "Separation", "DeviceN":
			return len(v) > 3
		}
	}
	return false
}

// espacioBase lee el espacio en el que se apoya otro. Si es de dispositivo y los recursos ponen uno en su lugar, es ese (8.6.5.6).
func espacioBase(d *pdf.Doc, o any, recursos pdf.Dict, prof int) EspacioColor {
	e := leerEspacio(d, o, recursos, prof)
	if recursos == nil {
		return e
	}
	o = d.Resolver(o)
	if a, ok := o.(pdf.Array); ok && len(a) == 1 {
		o = d.Resolver(a[0])
	}
	n, _ := o.(pdf.Name)
	nombre := map[pdf.Name]pdf.Name{"DeviceGray": "DefaultGray", "DeviceRGB": "DefaultRGB", "DeviceCMYK": "DefaultCMYK"}[n]
	x, ok := d.Dic(recursos["ColorSpace"])[nombre]
	if nombre == "" || !ok {
		return e
	}
	if s := leerEspacio(d, x, nil, prof+1); s.N() == e.N() {
		return s
	}
	return e
}

// funcInversa: 1 - x (para la separación /All).
type funcInversa struct{}

func (funcInversa) NumSalidas() int        { return 1 }
func (funcInversa) Eval(in, out []float64) { out[0] = 1 - in[0] }
