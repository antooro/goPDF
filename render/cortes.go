package render

import "math"

// Reducción de imágenes.
//
// Una imagen con más resolución que el dispositivo se promedia al leerla. Hay dos maneras de repartir sus muestras:
//
//   - Por bloques de rx x ry muestras: la imagen reducida se interpola después al pintarla. Sirve para cualquier
//     matriz, pero el segundo remuestreo emborrona y, como los bloques no coinciden con los píxeles, mete muaré.
//   - Exacta: si la imagen no está girada, cada columna (fila) del dispositivo es un intervalo de columnas (filas)
//     de la imagen. Se promedia justo ese intervalo, contando las muestras del borde por la parte que cae dentro,
//     y al pintar no hay nada que interpolar.
//
// Las dos son lo mismo para quien lee: una lista de cortes por eje.

// rejilla dice cómo reducir una imagen. Es comparable: forma parte de la clave de la caché.
type rejilla struct {
	rx, ry int // por bloques, si nx = 0
	// Exacta: nx x ny píxeles; el borde izquierdo de la columna i cae en la fracción ax + bx·i de la anchura (con la
	// fila 0 arriba, lo mismo en vertical).
	nx, ny         int
	ax, bx, ay, by float64
	// Por bloques, y con una máscara: muestras por lado que como mucho se notan en ella.
	mx, my int
	// porFilas: quien la pide solo la va a pintar. Si es de un bit no hace falta tenerla entera en píxeles: las filas se
	// sacan al pintarlas (ver filasBits).
	porFilas bool
	// prestada: quien la pide devuelve los píxeles a poolPix (una máscara, en cuanto se aplica).
	prestada bool
	// ven: solo esta parte de la imagen (ver asomar).
	ven ventana
	// tras: la imagen está girada un cuarto de vuelta. nx y ny van por sus ejes, no por los del dispositivo, y al acabar se
	// traspone.
	tras bool
}

// ladoExacta: lado mínimo en píxeles para reducir de forma exacta. Cada posición de la imagen necesita su propia
// reducción; las pequeñas suelen repetirse mucho (iconos), y así la comparten.
const ladoExacta = 160

// rejillaExacta: la reducción exacta de una imagen de w x h muestras con la matriz inversa inv sobre los píxeles r.
// Falso si está girada, si mide menos de lado píxeles o si no se reduce en los dos ejes.
func rejillaExacta(w, h int, ctm, inv Matriz, r IRect, lado float64) (rejilla, bool) {
	fw, fh := math.Abs(ctm[0]), math.Abs(ctm[3])
	if math.Abs(ctm[1]) > 1e-9*fw || math.Abs(ctm[2]) > 1e-9*fh || fw < lado || fh < lado ||
		float64(w) < 1.05*fw || float64(h) < 1.05*fh {
		return rejilla{}, false
	}
	g := rejilla{nx: r.W(), ny: r.H()}
	g.ax, g.bx = inv[0]*float64(r.X0)+inv[4], inv[0]
	g.ay, g.by = 1-(inv[3]*float64(r.Y0)+inv[5]), -inv[3]
	return g, true
}

// rejillaTraspuesta es rejillaExacta para una imagen girada un cuarto de vuelta: la misma, con los ejes del dispositivo
// cambiados uno por otro.
func rejillaTraspuesta(w, h int, ctm Matriz, r IRect, lado float64) (rejilla, bool) {
	ctm = ctm.ejesCambiados()
	inv, ok := ctm.Inversa()
	if !ok {
		return rejilla{}, false
	}
	g, ok := rejillaExacta(w, h, ctm, inv, r.ejesCambiados(), lado)
	g.tras = ok
	return g, ok
}

// ejesCambiados: lo mismo, con la x del dispositivo en la y y al revés.
func (m Matriz) ejesCambiados() Matriz { return Matriz{m[1], m[0], m[3], m[2], m[5], m[4]} }
func (r IRect) ejesCambiados() IRect   { return IRect{r.Y0, r.X0, r.Y1, r.X1} }

// unCorte: los cortes van en 1/256 de muestra.
const unCorte = 256

// cortesEje reparte las muestras de un eje: la salida o recibe el intervalo [e[o], e[o+1]) (o al revés, si el eje va
// hacia atrás), en 1/unCorte de muestra.
type cortesEje struct {
	e []int64 // creciente
	// de[x], p[x]: la muestra x va a la salida de[x] con peso p[x] y a la siguiente con lo que falta hasta unCorte.
	de []int32
	p  []int32
}

func (c *cortesEje) n() int { return len(c.e) - 1 }

// peso: muestras (en 1/unCorte) que recibe la salida o.
func (c *cortesEje) peso(o int) int64 { return c.e[o+1] - c.e[o] }

func (c *cortesEje) repartir(w int) {
	c.de, c.p = make([]int32, w), make([]int32, w)
	o, n := 0, c.n()
	for x := range c.de {
		ini, fin := int64(x)*unCorte, int64(x+1)*unCorte
		for o < n-1 && c.e[o+1] <= ini {
			o++
		}
		c.de[x] = int32(o)
		c.p[x] = int32(max(min(fin, c.e[o+1])-max(ini, c.e[o]), 0))
	}
}

func cortesBloques(w, r int) *cortesEje {
	r = max(1, min(r, w))
	n := (w + r - 1) / r
	c := &cortesEje{e: make([]int64, n+1)}
	for o := range c.e {
		c.e[o] = int64(min(o*r, w)) * unCorte
	}
	c.repartir(w)
	return c
}

// cortesExactos: n píxeles, con el borde i en la fracción a + b·i del eje. invertido: la salida o es el píxel n-1-o.
func cortesExactos(w, n int, a, b float64) (c *cortesEje, invertido bool) {
	c = &cortesEje{e: make([]int64, n+1)}
	for i := range c.e {
		o := i
		if b < 0 {
			o = n - i
		}
		c.e[o] = int64(math.Round(recortar(a+b*float64(i), 0, 1) * float64(w) * unCorte))
	}
	c.repartir(w)
	return c, b < 0
}

// siguiente: peso con que la muestra x va también a la salida siguiente.
func (c *cortesEje) siguiente(x int) int32 {
	o := int(c.de[x])
	if o+1 >= c.n() {
		return 0
	}
	return int32(max(min(int64(x+1)*unCorte, c.e[o+2])-max(int64(x)*unCorte, c.e[o+1]), 0))
}

// fraccion: el intervalo de la salida o en un eje de n muestras (el de una máscara de otro tamaño).
func (c *cortesEje) fraccion(o, n int) (a, b float64) {
	k := float64(n) / float64(len(c.de)*unCorte)
	return float64(c.e[o]) * k, float64(c.e[o+1]) * k
}

// sumarFila suma en acc (n canales por salida, en 1/unCorte) los bytes b de una fila de muestras de n bytes; b[0] es
// el byte ini de la fila. Devuelve las salidas tocadas [o0, o1).
func (c *cortesEje) sumarFila(b []byte, ini, n int, acc []uint64) (o0, o1 int) {
	fin := ini + len(b)
	x0, x1 := ini/n, (fin-1)/n
	o0, o1 = int(c.de[x0]), min(int(c.de[x1])+2, c.n())
	var t [4]uint32
	parcial := func(o, x int, peso int64) {
		i, j := max(x*n, ini), min((x+1)*n, fin)
		if peso <= 0 || i >= j {
			return
		}
		for ; i < j; i++ {
			acc[o*n+i%n] += uint64(b[i-ini]) * uint64(peso)
		}
	}
	for o := o0; o < o1; o++ {
		a, z := c.e[o], c.e[o+1]
		if a >= z {
			continue
		}
		xa, xz := int((a+unCorte-1)/unCorte), int(z/unCorte) // muestras enteras
		if xa > xz {
			parcial(o, xz, z-a)
			continue
		}
		if f := a % unCorte; f != 0 {
			parcial(o, xa-1, unCorte-f)
		}
		i, j := max(xa*n, ini), min(xz*n, fin)
		if i < j {
			clear(t[:n])
			sumarCanales(b[i-ini:j-ini], i%n, n, t[:n])
			for k, v := range t[:n] {
				acc[o*n+k] += uint64(v) * unCorte
			}
		}
		if f := z % unCorte; f != 0 {
			parcial(o, xz, f)
		}
	}
	return o0, o1
}
