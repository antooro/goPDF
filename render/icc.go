package render

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"sync"

	"gopdf/pdf"
)

// Perfiles ICC (8.6.5.5): los de matriz y curvas (RGB), los de una curva (gris) y los de tabla (CMYK sobre todo), hacia
// sRGB. Un perfil que ya es sRGB se queda en esRGB, que es lo que más se ve y va por los caminos rápidos.

type esICC struct {
	n      int
	curvas [4]*curvaICC // a la entrada
	matriz [9]float32   // RGB: a sRGB lineal
	tabla  []float32    // tabla de colores ya en sRGB, si va por tabla; el último componente es el que más corre
	lados  [4]int

	otros *otrosICC // para los demás propósitos; nil si dan lo mismo
}

// Propósitos del color (8.6.5.8). Sin decir ninguno, el colorimétrico relativo.
const (
	intentoRelativo = iota
	intentoPerceptual
	intentoSaturacion
	intentoAbsoluto
)

func leerIntento(n pdf.Name) uint8 {
	switch n {
	case "Perceptual":
		return intentoPerceptual
	case "Saturation":
		return intentoSaturacion
	case "AbsoluteColorimetric":
		return intentoAbsoluto
	}
	return intentoRelativo
}

// tablasICC: la tabla de cada propósito y, si no está, las que valen en su lugar.
var tablasICC = [4][]string{{"A2B1", "A2B0"}, {"A2B0", "A2B1"}, {"A2B2", "A2B0", "A2B1"}, {"A2B1", "A2B0"}}

// otrosICC: un perfil con tablas distintas para los demás propósitos, que se leen si hacen falta.
type otrosICC struct {
	b   []byte
	una [4]sync.Once
	e   [4]EspacioColor
}

func cambiaConIntento(e EspacioColor) bool {
	switch v := e.(type) {
	case enTinta:
		return cambiaConIntento(v.EspacioColor)
	case *esICC:
		return v.otros != nil
	case *esIndexado:
		return cambiaConIntento(v.base)
	case *esSeparacion:
		return cambiaConIntento(v.alt)
	}
	return false
}

// conIntento da el espacio e como se ve con el propósito i: solo cambian los perfiles con una tabla para cada uno.
func conIntento(e EspacioColor, i uint8) EspacioColor {
	if i == 0 {
		return e
	}
	switch v := e.(type) {
	case *esICC:
		if o := v.otros; o != nil {
			o.una[i].Do(func() {
				o.e[i] = e
				t := func(i uint8) []byte {
					for _, n := range tablasICC[i] {
						if t := etiquetaICC(o.b, n); t != nil {
							return t
						}
					}
					return nil
				}
				if i != intentoAbsoluto && bytes.Equal(t(i), t(intentoRelativo)) {
					return
				}
				if p := leerICCCon(o.b, v.n, i); p != nil {
					o.e[i] = p
				}
			})
			return o.e[i]
		}
	case enTinta:
		return enTinta{conIntento(v.EspacioColor, i), v.p}
	case *esIndexado:
		if b := conIntento(v.base, i); b != v.base {
			c := *v
			c.base = b
			return &c
		}
	case *esSeparacion:
		if a := conIntento(v.alt, i); a != v.alt {
			c := *v
			c.alt = a
			return &c
		}
	}
	return e
}

// curvaICC: una curva muestreada en [0, 1].
type curvaICC [pasosICC + 1]float32

const pasosICC = 4096

func (c *curvaICC) en(v float32) float32 {
	v = min(max(v, 0), 1) * pasosICC
	i := min(int(v), pasosICC-1)
	return c[i] + (c[i+1]-c[i])*(v-float32(i))
}

// aSRGB: de luz lineal a sRGB.
var aSRGB = sync.OnceValue(func() *[1<<14 + 1]float32 {
	t := new([1<<14 + 1]float32)
	for i := range t {
		t[i] = gammaSRGB(float64(i) / (1 << 14))
	}
	return t
})

func codificarSRGB(t *[1<<14 + 1]float32, v float32) float32 {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 1
	}
	v *= 1 << 14
	i := int(v)
	return t[i] + (t[i+1]-t[i])*(v-float32(i))
}

func (e *esICC) N() int             { return e.n }
func (e *esICC) Inicial() []float64 { return make([]float64, e.n) } // también con tintas (8.6.8)

func (e *esICC) RGB(c []float64) (float32, float32, float32) {
	var v [4]float32
	for i := 0; i < e.n; i++ {
		v[i] = float32(c[i])
	}
	return e.aplicar(aSRGB(), v)
}

func (e *esICC) aplicar(t *[1<<14 + 1]float32, v [4]float32) (float32, float32, float32) {
	for i := 0; i < e.n; i++ {
		v[i] = e.curvas[i].en(v[i])
	}
	switch {
	case e.tabla != nil:
		return e.buscar(v)
	case e.n == 1:
		g := codificarSRGB(t, v[0])
		return g, g, g
	}
	m := &e.matriz
	return codificarSRGB(t, m[0]*v[0]+m[1]*v[1]+m[2]*v[2]), codificarSRGB(t, m[3]*v[0]+m[4]*v[1]+m[5]*v[2]),
		codificarSRGB(t, m[6]*v[0]+m[7]*v[1]+m[8]*v[2])
}

// buscar interpola en la tabla.
func (e *esICC) buscar(v [4]float32) (float32, float32, float32) {
	var idx [16]int
	var peso [16]float32
	k := 1
	peso[0] = 1
	for d := 0; d < e.n; d++ {
		l := e.lados[d]
		x := v[d] * float32(l-1)
		i := min(int(x), l-2)
		f := x - float32(i)
		for j := 0; j < k; j++ {
			b := (idx[j] + i) // el índice hasta esta dimensión
			p := peso[j]
			idx[j], peso[j] = b, p*(1-f)
			idx[j+k], peso[j+k] = b+1, p*f
		}
		k *= 2
		if d+1 < e.n {
			for j := 0; j < k; j++ {
				idx[j] *= e.lados[d+1]
			}
		}
	}
	var r, g, b float32
	for j := 0; j < k; j++ {
		if p := peso[j]; p != 0 {
			q := e.tabla[3*idx[j] : 3*idx[j]+3 : 3*idx[j]+3]
			r += p * q[0]
			g += p * q[1]
			b += p * q[2]
		}
	}
	return r, g, b
}

// convertir pasa a sRGB los píxeles (RGBA sin premultiplicar) de una imagen reducida con sus valores tal cual.
func (e *esICC) convertir(px []float32) {
	paralelo(0, len(px)/4, len(px)/4*8, func(a, b int) { e.convertirFila(px[4*a : 4*b]) })
}

// convertirFila es convertir, en este hilo.
func (e *esICC) convertirFila(p []float32) {
	t := aSRGB()
	for i := 0; i+3 < len(p); i += 4 {
		if p[i+3] > 0 {
			p[i], p[i+1], p[i+2] = e.aplicar(t, [4]float32{p[i], p[i+1], p[i+2]})
		}
	}
}

// espacioICC lee el perfil de s, con n componentes. nil si no se entiende: entonces vale el espacio alternativo.
func espacioICC(d *pdf.Doc, s *pdf.Stream, n int) EspacioColor {
	if v, ok := d.Aparte.Load(s); ok {
		e, _ := v.(EspacioColor)
		return e
	}
	var e EspacioColor
	if b, _ := pdf.DecodificarAcotado(s, d); len(b) > 132 {
		if n == 3 && string(b[16:20]) == "Lab " && string(b[36:40]) == "acsp" {
			e = labICC(d, s)
		} else if p := leerICC(b, n); p != nil {
			e = p.simple()
		}
	}
	if e == nil {
		d.Aparte.Store(s, false)
		return nil
	}
	d.Aparte.Store(s, e)
	return e
}

// labICC: un perfil cuyos valores son ya L*a*b*. Sin /Range, los suyos: el de 0 a 1 de los demás lo
// dejaría todo negro.
func labICC(d *pdf.Doc, s *pdf.Stream) EspacioColor {
	e := esLab{rango: [6]float64{0, 100, -128, 127, -128, 127}}
	if r := d.Nums(s.Dict["Range"]); len(r) >= 6 {
		copy(e.rango[:], r)
	}
	return e.conBlanco([3]float64{0.9642, 1, 0.8249})
}

// simple devuelve esRGB o esGray si el perfil da lo mismo que ellos, o el propio perfil.
func (e *esICC) simple() EspacioColor {
	const m = 6
	if e.n == 4 {
		return e
	}
	t := aSRGB()
	otros := m
	if e.n == 1 {
		otros = 1
	}
	for i := range m * otros * otros {
		v := [4]float32{float32(i%m) / (m - 1), float32(i/m%m) / (m - 1), float32(i/m/m) / (m - 1)}
		q := v
		if e.n == 1 {
			q[1], q[2] = q[0], q[0]
		}
		r, g, b := e.aplicar(t, v)
		if max(absF(r-q[0]), absF(g-q[1]), absF(b-q[2])) > 1.6/255 {
			return e
		}
	}
	if e.n == 1 {
		return esGray{}
	}
	return esRGB{}
}

func absF(v float32) float32 { return max(v, -v) }

// d50ASRGB: de XYZ con el blanco D50 (el de los perfiles) a sRGB lineal.
var d50ASRGB = [9]float64{3.1338561, -1.6168667, -0.4906146, -0.9787684, 1.9161415, 0.0334540, 0.0719453, -0.2289914, 1.4052427}

func etiquetaICC(b []byte, nombre string) []byte {
	be := binary.BigEndian
	nt := int(min(be.Uint32(b[128:]), 200))
	for i := 0; i < nt && 144+12*i <= len(b); i++ {
		t := b[132+12*i:]
		if string(t[:4]) == nombre {
			o, l := uint64(be.Uint32(t[4:])), uint64(be.Uint32(t[8:]))
			if o+l > uint64(len(b)) || l < 12 {
				return nil
			}
			return b[o : o+l]
		}
	}
	return nil
}

func leerICC(b []byte, n int) *esICC { return leerICCCon(b, n, intentoRelativo) }

func leerICCCon(b []byte, n int, intento uint8) *esICC {
	if string(b[36:40]) != "acsp" {
		return nil
	}
	be := binary.BigEndian
	etiqueta := func(nombre string) []byte { return etiquetaICC(b, nombre) }
	e := &esICC{n: n}
	datos, pcs := string(b[16:20]), string(b[20:24])
	if pcs != "XYZ " && pcs != "Lab " {
		return nil
	}
	if datos != map[int]string{1: "GRAY", 3: "RGB ", 4: "CMYK"}[n] {
		return nil
	}
	if e.curvas[0], _ = leerCurvaICC(etiqueta("kTRC")); n == 1 && e.curvas[0] != nil {
		e.curvas[0].sinNegro()
		if pcs == "Lab " { // la curva da L*
			for i, v := range e.curvas[0] {
				_, y, _ := labAXYZ(100*float64(v), 0, 0)
				e.curvas[0][i] = float32(y)
			}
		}
		return e
	}
	// El absoluto enseña el papel: su blanco no se lleva al de la pantalla, ni su negro. El de una pantalla de la versión 2 no
	// cuenta: lo suyo ya está adaptado a él.
	papel := [3]float64{1, 1, 1}
	if w := etiqueta("wtpt"); len(w) >= 20 && (b[8] >= 4 || string(b[12:16]) != "mntr") {
		for i, v := range [3]float64{0.9642, 1, 0.8249} {
			papel[i] = recortar(float64(int32(be.Uint32(w[8+4*i:])))/65536/v, 0, 2)
		}
	}
	var absoluto *[3]float64
	if intento == intentoAbsoluto {
		absoluto = &papel
	}
	for _, nombre := range tablasICC[intento] {
		if t := etiqueta(nombre); t != nil {
			if e.leerTabla(t, etiqueta("B2A0"), pcs == "Lab ", absoluto) {
				if intento == intentoRelativo {
					e.otros = &otrosICC{b: b}
				}
				return e
			}
			*e = esICC{n: n}
		}
	}
	if n != 3 || pcs != "XYZ " || intento != intentoRelativo {
		return nil
	}
	var m [9]float64
	for i, c := range []string{"r", "g", "b"} {
		x := etiqueta(c + "XYZ")
		if e.curvas[i], _ = leerCurvaICC(etiqueta(c + "TRC")); e.curvas[i] == nil || len(x) < 20 {
			return nil
		}
		e.curvas[i].sinNegro()
		for j := range 3 {
			m[3*j+i] = float64(int32(be.Uint32(x[8+4*j:]))) / 65536
		}
	}
	for i := range 3 {
		for j := range 3 {
			e.matriz[3*i+j] = float32(d50ASRGB[3*i]*m[j] + d50ASRGB[3*i+1]*m[3+j] + d50ASRGB[3*i+2]*m[6+j])
		}
	}
	return e
}

// leerCurvaICC lee una curva (curv o para) y dice cuántos bytes ocupa.
func leerCurvaICC(b []byte) (*curvaICC, int) {
	if len(b) < 12 {
		return nil, 0
	}
	be := binary.BigEndian
	c := new(curvaICC)
	poner := func(f func(x float64) float64) {
		for i := range c {
			v := f(float64(i) / pasosICC)
			if !(v > 0) {
				v = 0
			}
			c[i] = float32(min(v, 1))
		}
	}
	switch string(b[:4]) {
	case "curv":
		n := int(be.Uint32(b[8:]))
		if n < 0 || n > (len(b)-12)/2 {
			return nil, 0
		}
		switch n {
		case 0:
			poner(func(x float64) float64 { return x })
		case 1:
			g := float64(be.Uint16(b[12:])) / 256
			poner(func(x float64) float64 { return math.Pow(x, g) })
		default:
			poner(func(x float64) float64 {
				x *= float64(n - 1)
				i := min(int(x), n-2)
				p, q := float64(be.Uint16(b[12+2*i:])), float64(be.Uint16(b[14+2*i:]))
				return (p + (q-p)*(x-float64(i))) / 65535
			})
		}
		return c, 12 + 2*n
	case "para":
		tipo := int(be.Uint16(b[8:]))
		if tipo > 4 {
			return nil, 0
		}
		np := []int{1, 3, 4, 5, 7}[tipo]
		if len(b) < 12+4*np {
			return nil, 0
		}
		var p [7]float64 // g a b c d e f
		for i := range np {
			p[i] = float64(int32(be.Uint32(b[12+4*i:]))) / 65536
		}
		g, a, bb, cc, dd, ee, ff := p[0], p[1], p[2], p[3], p[4], p[5], p[6]
		poner(func(x float64) float64 {
			switch tipo {
			case 0:
				return math.Pow(x, g)
			case 1:
				if a*x+bb < 0 {
					return 0
				}
				return math.Pow(a*x+bb, g)
			case 2:
				if a*x+bb < 0 {
					return cc
				}
				return math.Pow(a*x+bb, g) + cc
			}
			if x < dd {
				return cc*x + ff
			}
			return math.Pow(a*x+bb, g) + ee
		})
		return c, 12 + 4*np
	}
	return nil, 0
}

// afinarEje pone f pasos donde había uno en el eje de l nodos cuyos vecinos están a salto valores.
func afinarEje(v []float64, l, salto, f int) []float64 {
	r := make([]float64, 0, len(v)/l*((l-1)*f+1))
	for ; len(v) > 0; v = v[l*salto:] {
		for i := range (l-1)*f + 1 {
			k := min(i/f, l-2)
			p := float64(i-k*f) / float64(f)
			a, b := v[k*salto:(k+1)*salto], v[(k+1)*salto:(k+2)*salto]
			for j := range a {
				r = append(r, a[j]+(b[j]-a[j])*p)
			}
		}
	}
	return r
}

// sinNegro lleva a cero lo que da la curva sin luz: el negro del perfil, al de la pantalla, como en las tablas.
func (c *curvaICC) sinNegro() {
	if n := min(c[0], 0.2); n > 0 {
		for i, v := range c {
			c[i] = max(v-n, 0) / (1 - n)
		}
	}
}

func curvaRecta() *curvaICC {
	c := new(curvaICC)
	for i := range c {
		c[i] = float32(i) / pasosICC
	}
	return c
}

func labAXYZ(l, a, b float64) (x, y, z float64) {
	g := func(t float64) float64 {
		if t > 6.0/29 {
			return t * t * t
		}
		return 3 * (6.0 / 29) * (6.0 / 29) * (t - 4.0/29)
	}
	fy := (l + 16) / 116
	return 0.9642 * g(fy+a/500), g(fy), 0.8249 * g(fy-b/200)
}

// maxNodosICC: nodos de una tabla de colores como mucho.
const maxNodosICC = 1 << 21

// leerTabla lee una etiqueta A2B (mft1, mft2 o mAB) y deja la tabla ya en sRGB. inversa es la B2A, si hay.
func (e *esICC) leerTabla(t, inversa []byte, lab bool, absoluto *[3]float64) bool {
	be := binary.BigEndian
	if len(t) < 32 || int(t[8]) != e.n || t[9] != 3 {
		return false
	}
	var valor func(i int) float64 // la salida i de la tabla
	var salida [3]*curvaICC
	var medio [3]*curvaICC
	var mat []float64
	nodos := 1
	lado := func(d, l int) bool {
		e.lados[d] = l
		nodos *= max(l, 1)
		return l >= 2 && nodos <= maxNodosICC
	}
	tipo := string(t[:4])
	switch tipo {
	case "mft1", "mft2":
		for d := range e.n {
			if !lado(d, int(t[10])) {
				return false
			}
		}
		ancho, ne, ns, o := 1, 256, 256, 48
		if tipo == "mft2" {
			if len(t) < 52 {
				return false
			}
			ancho, ne, ns, o = 2, int(be.Uint16(t[48:])), int(be.Uint16(t[50:])), 52
		}
		if ne < 2 || ns < 2 || o+ancho*(e.n*ne+3*nodos+3*ns) > len(t) {
			return false
		}
		leer := func(i int) float64 {
			if ancho == 1 {
				return float64(t[o+i]) / 255
			}
			return float64(be.Uint16(t[o+2*i:])) / 65535
		}
		curva := func(ini, n int) *curvaICC {
			c := new(curvaICC)
			for i := range c {
				x := float64(i) / pasosICC * float64(n-1)
				k := min(int(x), n-2)
				p, q := leer(ini+k), leer(ini+k+1)
				c[i] = float32(p + (q-p)*(x-float64(k)))
			}
			return c
		}
		for d := range e.n {
			e.curvas[d] = curva(d*ne, ne)
		}
		for d := range salida {
			salida[d] = curva(e.n*ne+3*nodos+d*ns, ns)
		}
		valor = func(i int) float64 { return leer(e.n*ne + i) }
	case "mAB ":
		oB, oMat, oM, oC, oA := be.Uint32(t[12:]), be.Uint32(t[16:]), be.Uint32(t[20:]), be.Uint32(t[24:]), be.Uint32(t[28:])
		curvas := func(o uint32, dst []*curvaICC) bool {
			for i := range dst {
				if uint64(o) >= uint64(len(t)) {
					return false
				}
				c, n := leerCurvaICC(t[o:])
				if c == nil {
					return false
				}
				dst[i] = c
				o += uint32(n+3) &^ 3
			}
			return true
		}
		if !curvas(oB, salida[:]) {
			return false
		}
		sinTabla := oC == 0 && e.n == 3
		if !sinTabla && (oC == 0 || oA == 0 || uint64(oC)+20 > uint64(len(t)) || !curvas(oA, e.curvas[:e.n])) {
			return false
		}
		if oM != 0 && !curvas(oM, medio[:]) {
			return false
		}
		if oMat != 0 {
			if uint64(oMat)+48 > uint64(len(t)) {
				return false
			}
			for i := range 12 {
				mat = append(mat, float64(int32(be.Uint32(t[int(oMat)+4*i:])))/65536)
			}
		}
		if sinTabla { // solo curvas y matriz: los nodos son los propios valores
			for d := range e.n {
				e.curvas[d] = curvaRecta()
				lado(d, 2)
			}
			valor = func(i int) float64 { return float64(i / 3 >> (2 - i%3) & 1) }
			break
		}
		for d := range e.n {
			if !lado(d, int(t[int(oC)+d])) {
				return false
			}
		}
		ancho, dat := int(t[oC+16]), t[oC+20:]
		if ancho != 1 && ancho != 2 || 3*nodos*ancho > len(dat) {
			return false
		}
		valor = func(i int) float64 {
			if ancho == 1 {
				return float64(dat[i]) / 255
			}
			return float64(be.Uint16(dat[2*i:])) / 65535
		}
	default:
		return false
	}
	// La tabla guarda colores ya de pantalla, e interpolar entre ellos solo se parece a hacerlo entre los suyos si los nodos están
	// cerca: una con muy pocos se afina antes.
	if fin, pocos := [5]int{1: 256, 3: 32, 4: 12}[e.n], [5]int{1: 128, 3: 9, 4: 5}[e.n]; slices.Max(e.lados[:e.n]) <= pocos {
		v := make([]float64, 3*nodos)
		for i := range v {
			v[i] = valor(i)
		}
		salto := 3
		for d := e.n - 1; d >= 0; d-- {
			l := e.lados[d]
			f := fin / (l - 1)
			v = afinarEje(v, l, salto, f)
			e.lados[d] = (l-1)*f + 1
			salto *= e.lados[d]
		}
		nodos = salto / 3
		valor = func(i int) float64 { return v[i] }
	}
	// Los nodos, a XYZ.
	xyz := make([]float64, 3*nodos)
	for k := range nodos {
		var v [3]float64
		for i := range v {
			v[i] = valor(3*k + i)
			if medio[i] != nil {
				v[i] = float64(medio[i].en(float32(v[i])))
			}
		}
		if mat != nil {
			v = [3]float64{mat[0]*v[0] + mat[1]*v[1] + mat[2]*v[2] + mat[9], mat[3]*v[0] + mat[4]*v[1] + mat[5]*v[2] + mat[10],
				mat[6]*v[0] + mat[7]*v[1] + mat[8]*v[2] + mat[11]}
		}
		for i := range v {
			v[i] = float64(salida[i].en(float32(v[i])))
		}
		x, y, z := v[0]*(1+32767.0/32768), v[1]*(1+32767.0/32768), v[2]*(1+32767.0/32768)
		if lab {
			f := 255.0
			if tipo == "mft2" { // la codificación de la versión 2
				f = 65535.0 / 256
				v[0] *= 65535.0 / 65280
			}
			x, y, z = labAXYZ(100*v[0], f*v[1]-128, f*v[2]-128)
		}
		xyz[3*k], xyz[3*k+1], xyz[3*k+2] = x, y, z
	}
	// Compensación del punto negro: la tinta más oscura del perfil va al negro de la pantalla.
	negro := 1.0
	for k := range nodos {
		negro = min(negro, xyz[3*k+1])
	}
	luz := func(tinta [4]float32) float64 {
		// La tabla, de momento, con la luminancia en vez del color.
		e.tabla = make([]float32, 3*nodos)
		for k := range nodos {
			e.tabla[3*k] = float32(xyz[3*k+1])
		}
		for i := range e.n {
			tinta[i] = e.curvas[i].en(tinta[i])
		}
		y, _, _ := e.buscar(tinta)
		return float64(y)
	}
	if e.n == 3 {
		negro = luz([4]float32{}) // con luces, el negro es no poner ninguna
	} else if q := negroICC(inversa, e.n, luz); q >= 0 {
		negro = q
	}
	negro = recortar(negro, 0, 0.2)
	if absoluto != nil {
		negro = 0
		for i := range xyz {
			xyz[i] *= absoluto[i%3]
		}
	}
	e.tabla = make([]float32, 3*nodos)
	blanco := [3]float64{0.9642, 1, 0.8249}
	for k := range nodos {
		var v [3]float64
		for i := range v {
			v[i] = (xyz[3*k+i] - negro*blanco[i]) / (1 - negro)
		}
		for i := range 3 {
			e.tabla[3*k+i] = gammaSRGB(d50ASRGB[3*i]*v[0] + d50ASRGB[3*i+1]*v[1] + d50ASRGB[3*i+2]*v[2])
		}
	}
	return true
}

// negroICC: la luminancia del negro que se puede imprimir con un perfil de tinta: lo que da su tabla inversa (b2a, mft1 o
// mft2) para el negro absoluto, vuelto a leer con la directa. Es como lo calculan los gestores de color. Negativo si no
// se puede.
func negroICC(b2a []byte, n int, luz func(tinta [4]float32) float64) float64 {
	be := binary.BigEndian
	if len(b2a) < 52 || b2a[8] != 3 || int(b2a[9]) != n || n > 4 {
		return -1
	}
	g := int(b2a[10])
	ancho, ne, ns, o := 1, 256, 256, 48
	switch string(b2a[:4]) {
	case "mft1":
	case "mft2":
		ancho, ne, ns, o = 2, int(be.Uint16(b2a[48:])), int(be.Uint16(b2a[50:])), 52
	default:
		return -1
	}
	nodos := g * g * g
	if g < 2 || ne < 2 || ns < 2 || o+ancho*(3*ne+n*nodos+n*ns) > len(b2a) {
		return -1
	}
	leer := func(i int) float64 {
		if ancho == 1 {
			return float64(b2a[o+i]) / 255
		}
		return float64(be.Uint16(b2a[o+2*i:])) / 65535
	}
	curva := func(ini, n int, x float64) float64 {
		x = recortar(x, 0, 1) * float64(n-1)
		k := min(int(x), n-2)
		p, q := leer(ini+k), leer(ini+k+1)
		return p + (q-p)*(x-float64(k))
	}
	cero := 128.0 / 255
	if ancho == 2 {
		cero = 32768.0 / 65535
	}
	var i [3]int
	var f [3]float64
	for d, x := range [3]float64{0, cero, cero} { // L*, a*, b* del negro
		x = curva(d*ne, ne, x) * float64(g-1)
		i[d] = min(int(x), g-2)
		f[d] = x - float64(i[d])
	}
	var tinta [4]float32
	for c := range n {
		s := 0.0
		for e := range 8 {
			p, k := 1.0, 0
			for d := range 3 {
				b := e >> d & 1
				if b == 1 {
					p *= f[d]
				} else {
					p *= 1 - f[d]
				}
				k = k*g + i[d] + b
			}
			s += p * leer(3*ne+n*k+c)
		}
		tinta[c] = float32(curva(3*ne+n*nodos+c*ns, ns, s))
	}
	return luz(tinta)
}
