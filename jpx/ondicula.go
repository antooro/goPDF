package jpx

// Transformada de ondículas inversa (ISO 15444-1, anexo F): 5/3 reversible en enteros y 9/7 en coma flotante, por
// elevación. Las bajas y las altas se quedan cada una en su mitad hasta el final: así cada paso es d[i] += f(p[i], q[i])
// sobre muestras seguidas, igual en horizontal que en vertical, y lo hace un solo núcleo vectorial.

const (
	alfa97  = -1.586134342059924
	beta97  = -0.052980118572961
	gamma97 = 0.882911075530934
	delta97 = 0.443506852043971
	k97     = 1.230174104914001
	anchoV  = 32 // columnas que se tratan a la vez en vertical
)

var pesos97 = [4]float32{delta97, gamma97, beta97, alfa97}

// inversa53 e inversa97 deshacen un nivel en v (paso st): la región [0,w)x[0,h), con las bajas delante, pasa a tener
// las muestras en su sitio. px, py: paridad de la primera columna y de la primera fila (1 si empieza en una alta).
func inversa53(v []int32, st, w, h, px, py int, tareas func(n int, f func(a, b int))) {
	inversa(v, st, w, h, px, py, 2, func(e int, d, p, q []int32) {
		if e == 0 {
			bajas53(d, p, q)
		} else {
			altas53(d, p, q)
		}
	}, nil, tareas)
}

func inversa97(v []float32, st, w, h, px, py int, tareas func(n int, f func(a, b int))) {
	inversa(v, st, w, h, px, py, 4, func(e int, d, p, q []float32) { elevar97(d, p, q, pesos97[e]) },
		func(bajas, altas []float32) {
			escalar97(bajas, k97)
			escalar97(altas, 1/k97)
		}, tareas)
}

func inversa[T int32 | float32](v []T, st, w, h, px, py, pasos int, elevar func(e int, d, p, q []T),
	escalar func(bajas, altas []T), tareas func(n int, f func(a, b int))) {
	if w == 1 && px == 1 {
		for y := range h {
			v[y*st] /= 2
		}
	} else if w > 1 {
		tareas(h, func(a, b int) {
			t := make([]T, w)
			nb := (w + 1 - px) / 2
			for y := a; y < b; y++ {
				f := v[y*st : y*st+w]
				copy(t, f)
				l, a := t[:nb], t[nb:]
				if escalar != nil {
					escalar(l, a)
				}
				for e := range pasos {
					if e&1 == 0 {
						elevarFila(e, l, a, px, elevar)
					} else {
						elevarFila(e, a, l, 1-px, elevar)
					}
				}
				if px == 1 {
					l, a = a, l
				}
				entrelazar(f, l, a)
			}
		})
	}
	if h == 1 && py == 1 {
		for x := range v[:w] {
			v[x] /= 2
		}
	} else if h > 1 {
		tareas((w+anchoV-1)/anchoV, func(a, b int) {
			t := make([]T, h*anchoV)
			nb := (h + 1 - py) / 2
			l, a2 := t[:nb*anchoV], t[nb*anchoV:]
			for c := a; c < b; c++ {
				x0 := c * anchoV
				n := min(anchoV, w-x0)
				for y := range h {
					copy(t[y*anchoV:y*anchoV+n], v[y*st+x0:y*st+x0+n])
				}
				if escalar != nil {
					escalar(l, a2)
				}
				for e := range pasos {
					if e&1 == 0 {
						elevarFilas(e, l, a2, py, elevar)
					} else {
						elevarFilas(e, a2, l, 1-py, elevar)
					}
				}
				for y := range h {
					d := 2*y + py
					if y >= nb {
						d = 2*(y-nb) + 1 - py
					}
					copy(v[d*st+x0:d*st+x0+n], t[y*anchoV:y*anchoV+n])
				}
			}
		})
	}
}

// elevarFila aplica el paso e a d, cuya muestra i está entre la i+o-1 y la i+o de p (reflejadas en los bordes).
func elevarFila[T int32 | float32](e int, d, p []T, o int, elevar func(e int, d, p, q []T)) {
	a, b := 1-o, min(len(d), len(p)-o) // las que tienen los dos vecinos
	if a == 1 {
		elevar(e, d[:1], p[:1], p[:1])
	}
	if b > a {
		elevar(e, d[a:b], p[a+o-1:b+o-1], p[a+o:b+o])
	}
	if b < len(d) && b >= a {
		elevar(e, d[b:b+1], p[b+o-1:b+o], p[b+o-1:b+o])
	}
}

// elevarFilas es lo mismo con filas de anchoV muestras.
func elevarFilas[T int32 | float32](e int, d, p []T, o int, elevar func(e int, d, p, q []T)) {
	n := len(p) / anchoV
	for i := range len(d) / anchoV {
		a, b := i+o-1, i+o
		if a < 0 {
			a = b
		}
		if b >= n {
			b = a
		}
		elevar(e, d[i*anchoV:][:anchoV], p[a*anchoV:][:anchoV], p[b*anchoV:][:anchoV])
	}
}

// Los núcleos en Go: los usan las demás arquitecturas, y las pruebas para comparar.

func bajas53Go(d, p, q []int32) {
	p, q = p[:len(d)], q[:len(d)]
	for k := range d {
		d[k] -= (p[k] + q[k] + 2) >> 2
	}
}

func altas53Go(d, p, q []int32) {
	p, q = p[:len(d)], q[:len(d)]
	for k := range d {
		d[k] += (p[k] + q[k]) >> 1
	}
}

func elevar97Go(d, p, q []float32, c float32) {
	p, q = p[:len(d)], q[:len(d)]
	for k := range d {
		d[k] -= float32(c * (p[k] + q[k]))
	}
}

func escalar97Go(d []float32, c float32) {
	for k := range d {
		d[k] *= c
	}
}

// entrelazar pone en o las de a en las posiciones pares y las de b en las impares; a tiene las mismas o una más.
func entrelazar[T int32 | float32](o, a, b []T) {
	b = b[:min(len(a), len(b))]
	o = o[:len(a)+len(b)]
	for i, v := range b {
		j := 2 * i
		if j+1 < len(o) {
			o[j], o[j+1] = a[i], v
		}
	}
	if len(a) > len(b) {
		o[len(o)-1] = a[len(a)-1]
	}
}
