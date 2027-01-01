package render

import "math"

// Imágenes que se reducen y no van de forma exacta (ver cortes.go): las pequeñas, que comparten la imagen leída entre todos sus
// sitios, y las giradas. Tomar de cada píxel un solo punto, aunque sea interpolando, se salta muestras: hay que promediar las
// que caen en él.

// reducida: muestras por píxel, en un eje, a partir de las que se promedian. Las mismas que en rejillaExacta.
const reducida = 1.05

// maxPuntosGiro: puntos por lado que se toman en cada píxel de una imagen girada.
const maxPuntosGiro = 4

// promediar prepara f para la imagen que la matriz m lleva al dispositivo, si se reduce en los dos ejes.
func (f *fuenteImagen) promediar(m Matriz) {
	im := f.img
	if im.exacta || !im.ven.entera() {
		return
	}
	kx, ky := float64(im.w)/math.Hypot(m[0], m[1]), float64(im.h)/math.Hypot(m[2], m[3])
	if !(min(kx, ky) >= reducida) {
		return
	}
	inv, ok := m.Inversa()
	if !ok {
		return
	}
	const e = 1e-9
	switch {
	case math.Abs(m[1]) <= e*math.Abs(m[0]) && math.Abs(m[2]) <= e*math.Abs(m[3]),
		math.Abs(m[0]) <= e*math.Abs(m[1]) && math.Abs(m[3]) <= e*math.Abs(m[2]):
		f.cajas, f.invMedia = true, inv
	default:
		f.puntos, f.invMedia = int(min(math.Ceil(max(kx, ky)-0.2), maxPuntosGiro)), inv
		f.puntos = max(f.puntos, 2)
	}
}

// ladoCaja: las muestras de un eje de n que caen entre a y b, fracciones del eje. Fuera de él, la más cercana.
func ladoCaja(a, b float64, n int) (float64, float64) {
	if a > b {
		a, b = b, a
	}
	N := float64(n)
	a, b = recortar(a*N, 0, N), recortar(b*N, 0, N)
	if b-a < 1e-6 {
		a = min(math.Floor(a), N-1)
		b = a + 1
	}
	return a, b
}

// filaCajas: una imagen sin girar, o girada un cuarto de vuelta: lo que cae en cada píxel es un rectángulo de muestras.
func (f *fuenteImagen) filaCajas(y, x0, x1 int, out []float32) {
	im, m := f.img, &f.invMedia
	recta := math.Abs(m[0]) > math.Abs(m[1])
	if recta && im.bits != nil {
		f.filaCajasLeida(y, x0, x1, out)
		return
	}
	px := im.px
	if im.bits != nil {
		px = im.bits.entera(im)
	}
	Y := float64(y)
	var ua, ub, va, vb float64
	if recta {
		va, vb = ladoCaja(1-(m[3]*Y+m[5]), 1-(m[3]*(Y+1)+m[5]), im.h)
	} else {
		ua, ub = ladoCaja(m[2]*Y+m[4], m[2]*(Y+1)+m[4], im.w)
	}
	for x := x0; x < x1; x++ {
		X := float64(x)
		if recta {
			ua, ub = ladoCaja(m[0]*X+m[4], m[0]*(X+1)+m[4], im.w)
		} else {
			va, vb = ladoCaja(1-(m[1]*X+m[5]), 1-(m[1]*(X+1)+m[5]), im.h)
		}
		var r, g, b, a float32
		i0, i1 := int(ua), int(math.Ceil(ub))
		for j := int(va); float64(j) < vb; j++ {
			wy := float32(min(vb, float64(j+1)) - max(va, float64(j)))
			fila := px[4*(j*im.w+i0) : 4*(j*im.w+i1)]
			for i := 0; i < len(fila); i += 4 {
				w := wy
				if i == 0 || i == len(fila)-4 {
					c := float64(i0 + i/4)
					w *= float32(min(ub, c+1) - max(ua, c))
				}
				w *= fila[i+3]
				r += fila[i] * w
				g += fila[i+1] * w
				b += fila[i+2] * w
				a += w
			}
		}
		f.ponerMedia((*[4]float32)(out[4*(x-x0):]), [4]float32{r, g, b, a}, (ub-ua)*(vb-va))
	}
}

// ponerMedia deja en o la media de una caja de ese área: s es la suma de sus colores, por su opacidad, y la de las opacidades.
func (f *fuenteImagen) ponerMedia(o *[4]float32, s [4]float32, area float64) {
	a := s[3]
	switch {
	case a <= 0:
		o[3] = 0
		return
	case f.img.mascara:
		o[0], o[1], o[2] = f.col[0], f.col[1], f.col[2]
	default:
		o[0], o[1], o[2] = s[0]/a, s[1]/a, s[2]/a
	}
	if o[3] = min(a/float32(area), 1); f.img.opaca {
		o[3] = 1
	}
}

// filaCajasLeida es filaCajas con una imagen sin girar que se lee por filas: no hace falta tenerla entera, que son 16 octetos
// por muestra.
func (f *fuenteImagen) filaCajasLeida(y, x0, x1 int, out []float32) {
	im, m := f.img, &f.invMedia
	va, vb := ladoCaja(1-(m[3]*float64(y)+m[5]), 1-(m[3]*float64(y+1)+m[5]), im.h)
	lados := make([][2]float64, x1-x0)
	for i := range lados {
		lados[i][0], lados[i][1] = ladoCaja(m[0]*float64(x0+i)+m[4], m[0]*float64(x0+i+1)+m[4], im.w)
	}
	sumas := make([][4]float32, x1-x0)
	lee := im.bits.coger(im)
	defer im.bits.libres.Put(lee)
	for j := int(va); float64(j) < vb; j++ {
		wy := float32(min(vb, float64(j+1)) - max(va, float64(j)))
		px := lee.fila(im, j)
		for k := range sumas {
			s, ua, ub := &sumas[k], lados[k][0], lados[k][1]
			i0, i1 := int(ua), int(math.Ceil(ub))
			for i := i0; i < i1; i++ {
				w, q := wy, (*[4]float32)(px[4*i:])
				if i == i0 || i == i1-1 {
					w *= float32(min(ub, float64(i+1)) - max(ua, float64(i)))
				}
				w *= q[3]
				s[0] += q[0] * w
				s[1] += q[1] * w
				s[2] += q[2] * w
				s[3] += w
			}
		}
	}
	for k := range sumas {
		f.ponerMedia((*[4]float32)(out[4*k:]), sumas[k], (lados[k][1]-lados[k][0])*(vb-va))
	}
}

// filaPuntos: una imagen con cualquier giro: la media de varios puntos de cada píxel.
func (f *fuenteImagen) filaPuntos(y, x0, x1 int, out []float32) {
	n := f.puntos
	g := &fuenteImagen{img: f.img, col: f.col, kx: 1, ky: 1}
	out = out[:4*(x1-x0)]
	fila, _ := f.filas.Get().(*[]float32)
	if fila == nil || len(*fila) < 2*len(out) {
		fila = new([]float32)
		*fila = make([]float32, 2*len(out))
	}
	defer f.filas.Put(fila)
	una, suma := (*fila)[:len(out)], (*fila)[len(out):2*len(out)]
	clear(suma)
	for j := range n {
		for i := range n {
			dx, dy := (float64(i)+0.5)/float64(n)-0.5, (float64(j)+0.5)/float64(n)-0.5
			g.inv = Matriz{1, 0, 0, 1, dx, dy}.Mul(f.invMedia)
			g.Fila(y, x0, x1, una)
			for k := 0; k < len(una); k += 4 {
				a := una[k+3]
				suma[k] += una[k] * a
				suma[k+1] += una[k+1] * a
				suma[k+2] += una[k+2] * a
				suma[k+3] += a
			}
		}
	}
	q := 1 / float32(n*n)
	for k := 0; k < len(out); k += 4 {
		a := suma[k+3]
		if a <= 0 {
			out[k+3] = 0
			continue
		}
		out[k], out[k+1], out[k+2], out[k+3] = suma[k]/a, suma[k+1]/a, suma[k+2]/a, min(a*q, 1)
		if f.img.opaca {
			out[k+3] = 1
		}
	}
}
