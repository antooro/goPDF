package jpx

// Transformada de ondículas inversa (ISO 15444-1, anexo F): 5/3 reversible en enteros y 9/7 en coma flotante.

const (
	alfa97  = -1.586134342059924
	beta97  = -0.052980118572961
	gamma97 = 0.882911075530934
	delta97 = 0.443506852043971
	k97     = 1.230174104914001
	anchoV  = 16 // columnas que se tratan a la vez en vertical
)

// inversa deshace un nivel en v (paso st): la región [0,w)x[0,h), con las bajas delante, pasa a tener las muestras en
// su sitio. px, py: paridad de la primera columna y de la primera fila (1 si empieza en una alta).
func inversa[T int32 | float32](v []T, st, w, h, px, py int, reversible bool, tareas func(n int, f func(a, b int))) {
	sube := subir53[T]
	if !reversible {
		sube = subir97[T]
	}
	if w > 1 || px == 1 {
		tareas(h, func(a, b int) {
			t := make([]T, w)
			nb := (w + 1 - px) / 2
			for y := a; y < b; y++ {
				f := v[y*st : y*st+w]
				for i, q := range f[:nb] {
					t[2*i+px] = q
				}
				for i, q := range f[nb:] {
					t[2*i+1-px] = q
				}
				sube(t, 1, w, px)
				copy(f, t)
			}
		})
	}
	if h > 1 || py == 1 {
		tareas((w+anchoV-1)/anchoV, func(a, b int) {
			t := make([]T, h*anchoV)
			nb := (h + 1 - py) / 2
			for c := a; c < b; c++ {
				x0 := c * anchoV
				n := min(anchoV, w-x0)
				for y := 0; y < h; y++ {
					d := 2*y + py
					if y >= nb {
						d = 2*(y-nb) + 1 - py
					}
					copy(t[d*anchoV:d*anchoV+n], v[y*st+x0:y*st+x0+n])
				}
				sube(t, anchoV, h, py)
				for y := 0; y < h; y++ {
					copy(v[y*st+x0:y*st+x0+n], t[y*anchoV:y*anchoV+n])
				}
			}
		})
	}
}

// vecinos de la muestra i de n, reflejados en los bordes.
func vecinos(i, n int) (int, int) {
	a, b := i-1, i+1
	if a < 0 {
		a = b
	}
	if b >= n {
		b = a
	}
	return a, b
}

// subir53 deshace la 5/3 en n grupos de g muestras seguidas; par: paridad del primero.
func subir53[T int32 | float32](t []T, g, n, par int) {
	if n == 1 {
		if par == 1 {
			for i := range t[:g] {
				t[i] = T(int32(t[i]) / 2)
			}
		}
		return
	}
	for i := par; i < n; i += 2 {
		a, b := vecinos(i, n)
		d, p, q := t[i*g:i*g+g], t[a*g:a*g+g], t[b*g:b*g+g]
		for k := range d {
			d[k] -= T((int32(p[k]) + int32(q[k]) + 2) >> 2)
		}
	}
	for i := 1 - par; i < n; i += 2 {
		a, b := vecinos(i, n)
		d, p, q := t[i*g:i*g+g], t[a*g:a*g+g], t[b*g:b*g+g]
		for k := range d {
			d[k] += T((int32(p[k]) + int32(q[k])) >> 1)
		}
	}
}

func subir97[T int32 | float32](t []T, g, n, par int) {
	if n == 1 {
		if par == 1 {
			for i := range t[:g] {
				t[i] = T(float32(t[i]) / 2)
			}
		}
		return
	}
	for i := 0; i < n; i++ {
		k := float32(k97)
		if (i+par)&1 == 1 {
			k = 1 / k97
		}
		d := t[i*g : i*g+g]
		for j := range d {
			d[j] = T(float32(d[j]) * k)
		}
	}
	for e, c := range [4]float32{delta97, gamma97, beta97, alfa97} {
		for i := (par + e) & 1; i < n; i += 2 {
			a, b := vecinos(i, n)
			d, p, q := t[i*g:i*g+g], t[a*g:a*g+g], t[b*g:b*g+g]
			for k := range d {
				d[k] -= T(c * (float32(p[k]) + float32(q[k])))
			}
		}
	}
}
