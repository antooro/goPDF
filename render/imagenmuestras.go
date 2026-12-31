package render

import "sort"

// muestrasImagen: cómo se leen las muestras de una imagen que no es de octetos RGB o grises, una a una.
type muestrasImagen struct {
	n, bpc     int
	esp        EspacioColor
	dmin, dmax []float64
	maxv       float64
	tabla      [][3]float32 // con un solo componente, el color de cada valor
	claves     []uint32
	pesos      *pesosMascara
	w, h       int
}

// colorVisto: el último color que se ha calculado de los que caen en ese sitio.
type colorVisto struct {
	clave uint64
	lleno bool
	c     [3]float32
}

const coloresVistos = 1 << 10

// pasoMuestras: lo que usa un trozo de muestrasImagen.reducir.
type pasoMuestras struct {
	fila      []byte
	comp      []float64
	acc, acc2 []float64
	vistos    []colorVisto
	de        *muestrasImagen // de quién son los colores vistos
}

// loteColores calcula de una vez los colores distintos de unas cuantas muestras seguidas: hay fórmulas de tinta que por lotes
// cuestan la décima parte que una a una.
type loteColores struct {
	e       *esSeparacion
	f       FuncionLote
	ins     [][]float64
	outs    [][]float64
	claves  []uint64
	color   [loteMuestras][3]float32
	de      [loteMuestras]int32 // de cada muestra, cuál de los pendientes es el suyo; o -1 y ya está en color
	alt     []float64
	propios map[uint64]int32
}

const loteMuestras = 256

func nuevoLoteColores(esp EspacioColor, n int) *loteColores {
	e, ok := esp.(*esSeparacion)
	if !ok || e.ninguno || e.f == nil || e.alt == nil {
		return nil
	}
	f, ok := e.f.(FuncionLote)
	if !ok {
		return nil
	}
	l := &loteColores{e: e, f: f, alt: make([]float64, max(e.alt.N(), e.f.NumSalidas())), propios: map[uint64]int32{}}
	for range n {
		l.ins = append(l.ins, make([]float64, loteMuestras))
	}
	for range l.alt {
		l.outs = append(l.outs, make([]float64, loteMuestras))
	}
	return l
}

// hacer deja en color los de las muestras [x0, x1) de la fila.
func (l *loteColores) hacer(m *muestrasImagen, fila []byte, x0, x1 int, vistos []colorVisto) {
	l.claves = l.claves[:0]
	clear(l.propios)
	for x := x0; x < x1; x++ {
		k := claveMuestra(fila[x*m.n : (x+1)*m.n])
		if q := &vistos[sitioVisto(k)]; q.lleno && q.clave == k {
			l.de[x-x0], l.color[x-x0] = -1, q.c
			continue
		}
		j, ok := l.propios[k]
		if !ok {
			j = int32(len(l.claves))
			l.propios[k] = j
			l.claves = append(l.claves, k)
			for c := range l.ins {
				l.ins[c][j] = m.dmin[c] + float64(fila[x*m.n+c])*(m.dmax[c]-m.dmin[c])/m.maxv
			}
		}
		l.de[x-x0] = j
	}
	if len(l.claves) == 0 {
		return
	}
	l.f.EvalLote(l.ins, l.outs[:l.e.f.NumSalidas()], len(l.claves))
	for x := range x1 - x0 {
		j := l.de[x]
		if j < 0 {
			continue
		}
		q := &vistos[sitioVisto(l.claves[j])]
		if !q.lleno || q.clave != l.claves[j] {
			for k, o := range l.outs {
				l.alt[k] = o[j]
			}
			r, g, b := l.e.alt.RGB(l.alt[:l.e.alt.N()])
			*q = colorVisto{l.claves[j], true, [3]float32{r, g, b}}
		}
		l.color[x] = q.c
	}
}

func claveMuestra(v []byte) (k uint64) {
	for _, v := range v {
		k = k<<8 | uint64(v)
	}
	return k
}

func sitioVisto(k uint64) uint64 { return k * 0x9E3779B97F4A7C15 >> 54 % coloresVistos }

var pasosMuestras prestados[pasoMuestras]

// reducir promedia las h primeras filas de f en las salidas de img.
func (m *muestrasImagen) reducir(img *imagenDec, f *filasImagen, h int) {
	cx, cy, ow := img.cx, img.cy, img.w
	f.porTrozos(img.h, 8*m.w*h, func(oa, ob int) {
		b := pasosMuestras.tomar()
		defer pasosMuestras.devolver(b)
		dar, fila := f.nueva(), aCeros(&b.fila, f.octetos(m.w))
		var opacidades func(int) []byte
		if m.pesos != nil {
			opacidades = m.pesos.lector(m.w, m.h)
		}
		comp := aCeros(&b.comp, m.n)
		var vistos []colorVisto
		var lote *loteColores
		if m.tabla == nil && m.bpc == 8 && m.n <= 8 {
			if b.de != m {
				aCeros(&b.vistos, coloresVistos)
				b.de = m
			}
			vistos = b.vistos
			lote = nuevoLoteColores(m.esp, m.n)
		}
		// Filas de salida en curso: la de la fila que se lee y la siguiente (una fila puede repartirse entre dos).
		acc, acc2 := aCeros(&b.acc, 5*ow), aCeros(&b.acc2, 5*ow)
		oy := oa
		volcar := func() {
			o := img.px[4*oy*ow : 4*(oy+1)*ow]
			for x := range ow {
				a, c := acc[5*x+3], acc[5*x+4]
				if c == 0 || a <= 0 {
					continue
				}
				o[4*x] = float32(acc[5*x] / a)
				o[4*x+1] = float32(acc[5*x+1] / a)
				o[4*x+2] = float32(acc[5*x+2] / a)
				o[4*x+3] = float32(a / c)
			}
			clear(acc)
			acc, acc2 = acc2, acc
			oy++
		}
		color := func(x int) [3]float32 {
			for c := range comp {
				comp[c] = m.dmin[c] + float64(leerMuestra(fila, x*m.n+c, m.bpc))*(m.dmax[c]-m.dmin[c])/m.maxv
			}
			r, g, b := m.esp.RGB(comp)
			return [3]float32{r, g, b}
		}
		// sumar reparte la fila y con los pesos p, en acc, y ps, en acc2.
		sumar := func(y int, p, ps int32) {
			if p == 0 && ps == 0 {
				return
			}
			dar(y, fila)
			var opacidad []byte
			if opacidades != nil {
				opacidad = opacidades(y)
			}
			fy, fy2 := float64(p)/unCorte, float64(ps)/unCorte
			for x := range m.w {
				var t [3]float32
				switch {
				case m.tabla != nil:
					t = m.tabla[leerMuestra(fila, x, m.bpc)]
				case lote != nil:
					if x%loteMuestras == 0 {
						lote.hacer(m, fila, x, min(x+loteMuestras, m.w), vistos)
					}
					t = lote.color[x%loteMuestras]
				case vistos != nil:
					k := claveMuestra(fila[x*m.n : (x+1)*m.n])
					q := &vistos[sitioVisto(k)]
					if !q.lleno || q.clave != k {
						*q = colorVisto{k, true, color(x)}
					}
					t = q.c
				default:
					t = color(x)
				}
				ca := float32(1)
				if m.claves != nil && m.esClave(fila, x) {
					ca = 0
				}
				if opacidad != nil {
					q := float32(opacidad[x]) / 255
					t[0], t[1], t[2] = t[0]*q, t[1]*q, t[2]*q
				}
				v := [5]float64{float64(t[0] * ca), float64(t[1] * ca), float64(t[2] * ca), float64(ca), 1}
				o := int(cx.de[x])
				repartirMuestra(acc, acc2, o, &v, float64(cx.p[x])/unCorte, fy, fy2)
				if cx.p[x] < unCorte {
					if q := cx.siguiente(x); q > 0 {
						repartirMuestra(acc, acc2, o+1, &v, float64(q)/unCorte, fy, fy2)
					}
				}
			}
		}
		y := sort.Search(h, func(y int) bool { return int(cy.de[y]) >= oa })
		if y > 0 && int(cy.de[y-1]) == oa-1 {
			sumar(y-1, cy.siguiente(y-1), 0) // también da a la primera de este trozo
		}
		for ; y < h && int(cy.de[y]) < ob && !f.acabada; y++ {
			for int(cy.de[y]) > oy {
				volcar()
			}
			ps := cy.siguiente(y)
			if oy+1 >= ob {
				ps = 0 // es de otro trozo
			}
			sumar(y, cy.p[y], ps)
		}
		for oy < ob {
			volcar()
		}
	})
}

func repartirMuestra(acc, acc2 []float64, o int, v *[5]float64, f, fy, fy2 float64) {
	a := acc[5*o : 5*o+5 : 5*o+5]
	for k, q := range v {
		a[k] += q * f * fy
	}
	if fy2 > 0 {
		a = acc2[5*o : 5*o+5 : 5*o+5]
		for k, q := range v {
			a[k] += q * f * fy2
		}
	}
}

// esClave dice si la muestra x es de las que no se pintan (máscara por clave de color).
func (m *muestrasImagen) esClave(fila []byte, x int) bool {
	for c := range m.n {
		if v := leerMuestra(fila, x*m.n+c, m.bpc); v < m.claves[2*c] || v > m.claves[2*c+1] {
			return false
		}
	}
	return true
}

// filasDePaleta da las filas de una imagen de un componente ya en RGB, con el color de cada valor redondeado a octetos: así
// se suman como las demás. Nil si algún color no es un número.
func filasDePaleta(f *filasImagen, tabla [][3]float32, w, bpc int) *filasImagen {
	pal := make([][3]byte, len(tabla), 256)
	for i, c := range tabla {
		for k, v := range c {
			if v != v {
				return nil
			}
			pal[i][k] = aByte(v)
		}
	}
	for len(pal) < 256 {
		pal = append(pal, [3]byte{}) // un índice de menos de 8 bits no llega
	}
	return &filasImagen{n: 3, nueva: func() func(int, []byte) {
		dar, fila := f.nueva(), make([]byte, f.octetos(w))
		pal := (*[256][3]byte)(pal)
		return func(y int, dst []byte) {
			dar(y, fila)
			if bpc == 8 && len(fila) >= w {
				dst := dst[:3*w]
				for x, v := range fila[:w] {
					p := &pal[v]
					q := dst[3*x : 3*x+3 : 3*x+3]
					q[0], q[1], q[2] = p[0], p[1], p[2]
				}
				return
			}
			for x := range w {
				*(*[3]byte)(dst[3*x:]) = pal[leerMuestra(fila, x, bpc)&255]
			}
		}
	}}
}
