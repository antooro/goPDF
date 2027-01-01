package render

import (
	"cmp"
	"math"
	"slices"

	"gopdf/pdf"
)

// Funcion es una función PDF de m entradas y n salidas.
type Funcion interface {
	Eval(in []float64, out []float64)
	NumSalidas() int
}

// LeerFuncion construye la función de un objeto PDF (diccionario, stream o array de funciones).
func LeerFuncion(d *pdf.Doc, o any) Funcion {
	return leerFuncion(d, o, 0, &cuentaFunciones{quedan: maxFunciones})
}

// maxFunciones: funciones que puede juntar una, sumando todos los niveles. Una cosida o una lista puede contenerse a sí
// misma, o repetir la misma muchas veces en cada nivel.
const maxFunciones = 1 << 20

// maxProfFuncion: unas dentro de otras. La norma no pone tope.
const maxProfFuncion = 1 << 10

// cuentaFunciones: las que se pueden leer aún, y las de streams ya leídas, que se pueden repetir en muchos tramos.
type cuentaFunciones struct {
	quedan int
	hechas map[*pdf.Stream]Funcion
}

func leerFuncion(d *pdf.Doc, o any, prof int, c *cuentaFunciones) (leida Funcion) {
	if c.quedan--; prof > maxProfFuncion || c.quedan < 0 {
		return nil
	}
	o = d.Resolver(o)
	if arr, ok := o.(pdf.Array); ok {
		if len(arr) == 1 {
			return leerFuncion(d, arr[0], prof+1, c)
		}
		if prof > 0 {
			c.quedan -= 64 * len(arr) // aquí no hacen falta, y se evalúan todas
		}
		fs := make([]Funcion, 0, len(arr))
		for _, x := range arr {
			f := leerFuncion(d, x, prof+1, c)
			if f == nil {
				return nil
			}
			fs = append(fs, f)
		}
		return &funcArray{fs}
	}
	var dic pdf.Dict
	var st *pdf.Stream
	switch v := o.(type) {
	case pdf.Dict:
		dic = v
	case *pdf.Stream:
		if f, ok := c.hechas[v]; ok {
			return f
		}
		defer func() {
			if c.hechas == nil {
				c.hechas = map[*pdf.Stream]Funcion{}
			}
			c.hechas[v] = leida
		}()
		dic = v.Dict
		st = v
		c.quedan -= len(v.Raw) / 64
	default:
		return nil
	}
	tipo, _ := pdf.Int(d.Resolver(dic["FunctionType"]))
	dom := d.Nums(dic["Domain"])
	rng := d.Nums(dic["Range"])
	if len(dom) < 2 {
		return nil // es obligatorio
	}
	switch tipo {
	case 0:
		if st == nil {
			return nil
		}
		return leerMuestreada(d, st, dom, rng)
	case 2:
		c0 := d.Nums(dic["C0"])
		c1 := d.Nums(dic["C1"])
		if len(c0) == 0 {
			c0 = []float64{0}
		}
		if len(c1) == 0 {
			c1 = []float64{1}
		}
		if len(c0) != len(c1) {
			return nil
		}
		n, _ := d.Num(dic["N"])
		return &funcExp{dom: dom, rng: rng, c0: c0, c1: c1, n: n}
	case 3:
		fs := []Funcion{}
		for _, x := range d.Arr(dic["Functions"]) {
			f := leerFuncion(d, x, prof+1, c)
			if f == nil {
				return nil
			}
			if len(fs) > 0 && f.NumSalidas() != fs[0].NumSalidas() {
				return nil
			}
			fs = append(fs, f)
		}
		limites, enc := d.Nums(dic["Bounds"]), d.Nums(dic["Encode"])
		if len(fs) == 0 || len(limites) != len(fs)-1 || len(enc) < 2*len(fs) || !slices.IsSorted(limites) {
			return nil
		}
		return &funcCosida{dom: dom, rng: rng, fs: fs, limites: limites, enc: enc}
	case 4:
		if st == nil || len(rng) < 2 {
			return nil
		}
		b, err := pdf.DecodificarAcotado(st, d)
		if err != nil {
			return nil
		}
		return CompilarPS(b, dom, rng)
	}
	return nil
}

type funcArray struct{ fs []Funcion }

func (f *funcArray) NumSalidas() int { return len(f.fs) }
func (f *funcArray) Eval(in, out []float64) {
	var buf [8]float64
	for k, g := range f.fs {
		tmp := buf[:]
		if n := g.NumSalidas(); n > len(tmp) {
			tmp = make([]float64, n)
		}
		g.Eval(in, tmp[:g.NumSalidas()])
		if k < len(out) {
			out[k] = tmp[0]
		}
	}
}

func recortar(x, a, b float64) float64 {
	if !(x >= a) { // también lo que no es un número
		return a
	}
	if x > b {
		return b
	}
	return x
}

type funcExp struct {
	dom, rng []float64
	c0, c1   []float64
	n        float64
}

func (f *funcExp) NumSalidas() int { return len(f.c0) }
func (f *funcExp) Eval(in, out []float64) {
	x := in[0]
	if len(f.dom) >= 2 {
		x = recortar(x, f.dom[0], f.dom[1])
	}
	var p float64
	switch f.n {
	case 1:
		p = x
	default:
		p = math.Pow(x, f.n)
	}
	for k := range f.c0 {
		if k >= len(out) {
			break
		}
		c1 := 1.0
		if k < len(f.c1) {
			c1 = f.c1[k]
		}
		v := f.c0[k] + p*(c1-f.c0[k])
		if 2*k+1 < len(f.rng) {
			v = recortar(v, f.rng[2*k], f.rng[2*k+1])
		}
		out[k] = v
	}
}

type funcCosida struct {
	dom, rng     []float64
	fs           []Funcion
	limites, enc []float64
}

func (f *funcCosida) NumSalidas() int { return f.fs[0].NumSalidas() }
func (f *funcCosida) Eval(in, out []float64) {
	x := in[0]
	d0, d1 := 0.0, 1.0
	if len(f.dom) >= 2 {
		d0, d1 = f.dom[0], f.dom[1]
	}
	x = recortar(x, d0, d1)
	k := 0
	for k < len(f.limites) && k < len(f.fs)-1 && x >= f.limites[k] {
		k++
	}
	a, b := d0, d1
	if k > 0 && k-1 < len(f.limites) {
		a = f.limites[k-1]
	}
	if k < len(f.limites) {
		b = f.limites[k]
	}
	e0, e1 := 0.0, 1.0
	if 2*k+1 < len(f.enc) {
		e0, e1 = f.enc[2*k], f.enc[2*k+1]
	}
	t := e0
	if b != a {
		t = e0 + (x-a)*(e1-e0)/(b-a)
	}
	f.fs[k].Eval([]float64{t}, out)
	for i := range out {
		if 2*i+1 < len(f.rng) {
			out[i] = recortar(out[i], f.rng[2*i], f.rng[2*i+1])
		}
	}
}

type funcMuestreada struct {
	dom, rng, enc, dec []float64
	tam                []int
	bps                int
	n                  int
	muestras           []float64
}

// maxMuestras de una función de tipo 0, y maxMuestrasVacias: las que puede tener si le faltan datos.
const maxMuestras, maxMuestrasVacias = 1 << 26, 1 << 20

func leerMuestreada(d *pdf.Doc, st *pdf.Stream, dom, rng []float64) Funcion {
	dic := st.Dict
	tam := []int{}
	for _, v := range d.Nums(dic["Size"]) {
		tam = append(tam, int(v))
	}
	m := len(dom) / 2
	n := len(rng) / 2
	if m == 0 || n == 0 || len(tam) < m {
		return nil
	}
	bps, _ := pdf.Int(d.Resolver(dic["BitsPerSample"]))
	if !bitsValidos(bps, 1, 32) {
		return nil
	}
	enc := d.Nums(dic["Encode"])
	if len(enc) < 2*m {
		enc = nil
		for _, t := range tam[:m] {
			enc = append(enc, 0, float64(t-1))
		}
	}
	dec := d.Nums(dic["Decode"])
	if len(dec) < 2*n {
		dec = rng
	}
	datos, err := pdf.DecodificarAcotado(st, d)
	if err != nil {
		return nil
	}
	total := n
	for _, t := range tam[:m] {
		if t <= 0 || t > maxMuestras/total {
			return nil
		}
		total *= t
	}
	if total > maxMuestrasVacias && total*bps > 8*len(datos) {
		return nil // casi todo sería relleno
	}
	mu := make([]float64, total)
	maxv := math.Pow(2, float64(bps)) - 1
	pos := 0
	for i := 0; i < total; i++ {
		var v uint64
		for b := 0; b < bps; b++ {
			byteI := pos >> 3
			bit := uint64(0)
			if byteI < len(datos) {
				bit = uint64(datos[byteI]>>(7-uint(pos&7))) & 1
			}
			v = v<<1 | bit
			pos++
		}
		mu[i] = float64(v) / maxv
	}
	return &funcMuestreada{dom: dom, rng: rng, enc: enc, dec: dec, tam: tam[:m], bps: bps, n: n, muestras: mu}
}

func (f *funcMuestreada) NumSalidas() int { return f.n }
func (f *funcMuestreada) Eval(in, out []float64) {
	m := len(f.tam)
	if m > maxMultilineal {
		f.evalSimplex(in, out)
		return
	}
	// Interpolación multilineal.
	var idx [maxMultilineal]int
	var frac [maxMultilineal]float64
	for i := 0; i < m; i++ {
		e := f.lugar(i, in)
		fl := math.Floor(e)
		idx[i] = int(fl)
		frac[i] = e - fl
		if idx[i] >= f.tam[i]-1 {
			idx[i] = f.tam[i] - 1
			frac[i] = 0
		}
	}
	for j := 0; j < f.n && j < len(out); j++ {
		out[j] = 0
	}
	esquinas := 1 << m
	for c := 0; c < esquinas; c++ {
		peso := 1.0
		off := 0
		mult := 1
		for i := 0; i < m; i++ {
			k := idx[i]
			if c>>i&1 == 1 {
				if frac[i] == 0 {
					peso = 0
					break
				}
				peso *= frac[i]
				k++
			} else {
				peso *= 1 - frac[i]
			}
			off += k * mult
			mult *= f.tam[i]
		}
		if peso == 0 {
			continue
		}
		for j := 0; j < f.n && j < len(out); j++ {
			out[j] += peso * f.muestras[off*f.n+j]
		}
	}
	for j := 0; j < f.n && j < len(out); j++ {
		v := f.dec[2*j] + out[j]*(f.dec[2*j+1]-f.dec[2*j])
		out[j] = recortar(v, f.rng[2*j], f.rng[2*j+1])
	}
}

// maxMultilineal: con más entradas, las esquinas del cubo son demasiadas para sumarlas todas en cada punto.
const maxMultilineal = 8

// lugar da por dónde cae la entrada i entre las muestras de su eje.
func (f *funcMuestreada) lugar(i int, in []float64) float64 {
	x := 0.0
	if i < len(in) {
		x = in[i]
	}
	x = recortar(x, f.dom[2*i], f.dom[2*i+1])
	e := f.enc[2*i]
	if f.dom[2*i+1] != f.dom[2*i] {
		e += (x - f.dom[2*i]) * (f.enc[2*i+1] - f.enc[2*i]) / (f.dom[2*i+1] - f.dom[2*i])
	}
	return recortar(e, 0, float64(f.tam[i]-1))
}

// evalSimplex interpola en el tetraedro (de m dimensiones) donde cae el punto, que solo tiene m+1 esquinas: se va de la
// primera a la última del cubo por los ejes de mayor a menor parte decimal.
func (f *funcMuestreada) evalSimplex(in, out []float64) {
	type eje struct {
		frac float64
		paso int
	}
	ejes := make([]eje, 0, len(f.tam))
	off, mult := 0, 1
	for i, t := range f.tam {
		e := f.lugar(i, in)
		k := min(int(e), max(t-2, 0))
		off += k * mult
		if r := e - float64(k); r > 0 {
			ejes = append(ejes, eje{r, mult})
		}
		mult *= t
	}
	slices.SortStableFunc(ejes, func(a, b eje) int { return cmp.Compare(b.frac, a.frac) })
	n := min(f.n, len(out))
	clear(out[:n])
	ant := 1.0
	for k := 0; k <= len(ejes); k++ {
		sig := 0.0
		if k < len(ejes) {
			sig = ejes[k].frac
		}
		for j := range n {
			out[j] += (ant - sig) * f.muestras[off*f.n+j]
		}
		if k < len(ejes) {
			off += ejes[k].paso
		}
		ant = sig
	}
	for j := range n {
		out[j] = recortar(f.dec[2*j]+out[j]*(f.dec[2*j+1]-f.dec[2*j]), f.rng[2*j], f.rng[2*j+1])
	}
}
