package jbig2

// mapa es una imagen de un bit por píxel (1 = negro). Cada fila son paso palabras, con el píxel de la izquierda en el
// bit de más peso; los bits que sobran al final de la fila son siempre cero.
type mapa struct {
	w, h, paso int
	b          []uint64
}

func nuevoMapa(w, h int) *mapa {
	p := (w + 63) / 64
	return &mapa{w: w, h: h, paso: p, b: make([]uint64, p*h)}
}

func (m *mapa) fila(y int) []uint64 { return m.b[y*m.paso : (y+1)*m.paso] }

// filaO da la fila y, o nil (que se lee como blanca) si está fuera.
func (m *mapa) filaO(y int) []uint64 {
	if y < 0 || y >= m.h {
		return nil
	}
	return m.fila(y)
}

func (m *mapa) punto(x, y int) uint32 {
	if x < 0 || y < 0 || x >= m.w || y >= m.h {
		return 0
	}
	return uint32(m.b[y*m.paso+x>>6]>>(63-uint(x)&63)) & 1
}

func (m *mapa) llenar() {
	for i := range m.b {
		m.b[i] = ^uint64(0)
	}
	m.recortar()
}

// recortar pone a cero lo que sobra al final de cada fila.
func (m *mapa) recortar() {
	if s := uint(m.w) & 63; s != 0 {
		for i := m.paso - 1; i < len(m.b); i += m.paso {
			m.b[i] &= ^uint64(0) << (64 - s)
		}
	}
}

// trozo da los 64 píxeles de la fila f que empiezan en p, que puede ser negativo o pasarse: fuera hay ceros.
func trozo(f []uint64, p int) (v uint64) {
	k, s := p>>6, uint(p)&63
	if uint(k) < uint(len(f)) {
		v = f[k] << s
	}
	if s > 0 && uint(k+1) < uint(len(f)) {
		v |= f[k+1] >> (64 - s)
	}
	return v
}

// ponerOctetos copia en la fila y los octetos f.
func (m *mapa) ponerOctetos(y int, f []byte) {
	o := m.fila(y)
	for i := range o {
		var v uint64
		for j := range 8 {
			v <<= 8
			if k := 8*i + j; k < len(f) {
				v |= uint64(f[k])
			}
		}
		o[i] = v
	}
	if s := uint(m.w) & 63; s != 0 {
		o[len(o)-1] &= ^uint64(0) << (64 - s)
	}
}

// cortar da las columnas [x, x+w).
func (m *mapa) cortar(x, w int) *mapa {
	o := nuevoMapa(w, m.h)
	for y := range m.h {
		f, g := m.fila(y), o.fila(y)
		for k := range g {
			g[k] = trozo(f, x+64*k)
		}
	}
	o.recortar()
	return o
}

type operador uint8

const (
	opO operador = iota
	opY
	opX
	opNoX
	opPone
)

// componer pinta s en m con la esquina en (x, y).
func (m *mapa) componer(s *mapa, x, y int, op operador) {
	x0, x1 := max(x, 0), min(x+s.w, m.w)
	y0, y1 := max(y, 0), min(y+s.h, m.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	k0, k1 := x0>>6, (x1-1)>>6
	ma, mb := ^uint64(0)>>(uint(x0)&63), ^uint64(0)<<(63-uint(x1-1)&63)
	if op == opO && x >= 0 && s.paso == 1 { // un símbolo corriente: cae en una palabra o en dos
		d := uint(x) & 63
		for j := y0; j < y1; j++ {
			v := s.b[j-y]
			m.b[j*m.paso+k0] |= v >> d & mb0(mb, k0 == k1)
			if k1 > k0 {
				m.b[j*m.paso+k1] |= v << (64 - d) & mb
			}
		}
		return
	}
	for j := y0; j < y1; j++ {
		f, g := s.fila(j-y), m.fila(j)
		for k := k0; k <= k1; k++ {
			v, q := trozo(f, 64*k-x), ^uint64(0)
			if k == k0 {
				q &= ma
			}
			if k == k1 {
				q &= mb
			}
			a := g[k]
			switch op {
			case opO:
				v |= a
			case opY:
				v &= a
			case opX:
				v ^= a
			case opNoX:
				v = ^(v ^ a)
			}
			g[k] = a&^q | v&q
		}
	}
}

func mb0(mb uint64, ultima bool) uint64 {
	if ultima {
		return mb
	}
	return ^uint64(0)
}
