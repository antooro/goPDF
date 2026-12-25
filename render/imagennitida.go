package render

import "math"

// filasNitidas: lo que guarda un hilo para dibujar una imagen opaca, sin girar y con las muestras a la vista (ver
// ampliaNitida). Cada fila de la imagen se estira una sola vez y vale para todas las de píxeles que caen en ella.
type filasNitidas struct {
	x0, x1 int
	lista  bool // las columnas son las de [x0, x1)
	i0, i1 []int32
	w      []float32 // lo que cuenta i1
	j      [2]int    // las filas que hay estiradas
	fila   [2][]float32
}

// filaNitida es Fila para esas imágenes. Con false no ha hecho nada: la primera vez que se piden unas columnas no se
// prepara nada, por si en cada fila son otras.
func (f *fuenteImagen) filaNitida(y, x0, x1 int, out []float32) bool {
	im := f.img
	if !im.opaca || im.mascara || im.bits != nil && im.bits.oct == nil || f.kx <= 1 || f.ky <= 1 || f.inv[1] != 0 || f.inv[2] != 0 || x1 <= x0 {
		return false
	}
	r, _ := f.nitidas.Get().(*filasNitidas)
	if r == nil {
		r = &filasNitidas{}
	}
	defer f.nitidas.Put(r)
	if r.x0 != x0 || r.x1 != x1 {
		r.x0, r.x1, r.lista = x0, x1, false
		return false
	}
	if !r.lista {
		r.columnas(f)
	}
	_, v := f.inv.Aplicar(0, float64(y)+0.5)
	ya, yb, w := vecinas((1-v)*float64(im.h)-0.5, f.ky, im.h)
	a := r.estirada(im, ya, yb)
	out = out[:4*(x1-x0)]
	if w == 0 {
		copy(out, a)
		return true
	}
	b := r.estirada(im, yb, ya)
	a, b = a[:len(out)], b[:len(out)]
	k := 1 - w
	for i := range out {
		out[i] = a[i]*k + b[i]*w
	}
	return true
}

// vecinas da las dos muestras, de n, entre las que cae p, y lo que cuenta la segunda. Si solo cuenta una, es la primera.
func vecinas(p, k float64, n int) (int, int, float32) {
	i := math.Floor(p)
	w := float32(nitido(p-i, k))
	a, b := min(max(int(i), 0), n-1), min(max(int(i)+1, 0), n-1)
	if w >= 1 {
		a = b
	}
	if a == b || w >= 1 {
		w = 0
	}
	return a, b, w
}

func (r *filasNitidas) columnas(f *fuenteImagen) {
	n := r.x1 - r.x0
	r.i0, r.i1, r.w = make([]int32, n), make([]int32, n), make([]float32, n)
	for x := range n {
		u, _ := f.inv.Aplicar(float64(r.x0+x)+0.5, 0)
		a, b, w := vecinas(u*float64(f.img.w)-0.5, f.kx, f.img.w)
		r.i0[x], r.i1[x], r.w[x] = int32(a), int32(b), w
	}
	r.j = [2]int{-1, -1}
	r.lista = true
}

// estirada da la fila j de la imagen a lo ancho de los píxeles, sin perder la otra.
func (r *filasNitidas) estirada(im *imagenDec, j, otra int) []float32 {
	k := 0
	switch {
	case r.j[0] == j:
		return r.fila[0]
	case r.j[1] == j:
		return r.fila[1]
	case r.j[0] == otra:
		k = 1
	}
	n := len(r.w)
	if len(r.fila[k]) != 4*n {
		r.fila[k] = make([]float32, 4*n)
	}
	var src []float32
	if im.bits != nil {
		b := im.bits.coger(im)
		defer im.bits.libres.Put(b)
		src = b.fila(im, j)
	} else {
		src = im.px[4*j*im.w : 4*(j+1)*im.w]
	}
	o := r.fila[k]
	i0, i1 := r.i0[:n], r.i1[:n]
	for x, w := range r.w {
		d := (*[4]float32)(o[4*x:])
		p := (*[4]float32)(src[4*int(i0[x]):])
		if w == 0 {
			*d = *p
			continue
		}
		q := (*[4]float32)(src[4*int(i1[x]):])
		c := 1 - w
		d[0], d[1], d[2], d[3] = p[0]*c+q[0]*w, p[1]*c+q[1]*w, p[2]*c+q[2]*w, 1
	}
	r.j[k] = j
	return o
}
