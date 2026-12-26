package render

// Las filas de píxeles que se componen enteras, con NEON lo que se puede y lo demás en Go. Sale lo mismo:
// los float32() de las cuentas impiden que el compilador junte un producto y una suma, que redondea de otra forma.

// minFilasN: píxeles desde los que compensa.
const minFilasN = 8

// hacia lleva d una parte a hacia s.
func hacia(d, s []float32, a float32) {
	n := 0
	if g := len(s) / 16; hayFilasN && g >= minFilasN/4 {
		_ = d[16*g-1]
		haciaN(&d[0], &s[0], g, a)
		n = 16 * g
	}
	d = d[:len(s)]
	for c := n; c < len(s); c++ {
		d[c] += float32((s[c] - d[c]) * a)
	}
}

// componerPremul compone sobre d los píxeles premultiplicados s.
func componerPremul(d, s []float32) {
	n := 0
	if g := len(s) / 16; hayFilasN && g >= minFilasN/4 {
		_ = d[16*g-1]
		componerPremulN(&d[0], &s[0], g)
		n = 16 * g
	}
	for ; n < len(s); n += 4 {
		a, q := s[n:n+4:n+4], d[n:n+4:n+4]
		c := a[3]
		if c <= 0 {
			continue
		}
		c = min(c, 1)
		k := 1 - c
		q[0] = float32(q[0]*k) + a[0]
		q[1] = float32(q[1]*k) + a[1]
		q[2] = float32(q[2]*k) + a[2]
		q[3] = float32(q[3]*k) + c
	}
}

// sumarIgual suma v a todos los píxeles de d.
func sumarIgual(d []float32, v *[4]float32) {
	n := 0
	if g := len(d) / 16; hayFilasN && g >= minFilasN/4 {
		sumarIgualN(&d[0], v, g)
		n = 16 * g
	}
	for ; n < len(d); n += 4 {
		p := d[n : n+4 : n+4]
		p[0] += v[0]
		p[1] += v[1]
		p[2] += v[2]
		p[3] += v[3]
	}
}
