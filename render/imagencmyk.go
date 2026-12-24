package render

import "io"

// lectorTintas lee filas de píxeles CMYK de 8 bits y las da en RGB de 8 bits, convertidas en paralelo por bloques. Así
// una foto de imprenta sigue por el mismo camino que una en RGB.
type lectorTintas struct {
	r       io.Reader
	w       int
	conv    func(rgb, cmyk []byte)
	cmyk    []byte
	rgb     []byte
	quedan  []byte
	acabado error
}

func nuevoLectorTintas(r io.Reader, w int, conv func(rgb, cmyk []byte)) *lectorTintas {
	filas := max(1, (1<<18)/w)
	return &lectorTintas{r: r, w: w, conv: conv, cmyk: make([]byte, 4*w*filas), rgb: make([]byte, 3*w*filas)}
}

func (l *lectorTintas) Read(p []byte) (int, error) {
	if len(l.quedan) == 0 {
		if l.acabado != nil {
			return 0, l.acabado
		}
		n, err := io.ReadFull(l.r, l.cmyk)
		if err != nil {
			l.acabado = io.EOF
		}
		filas := n / (4 * l.w) // una fila a medias no cuenta
		if filas == 0 {
			return 0, io.EOF
		}
		paralelo(0, filas, filas*l.w*16, func(a, b int) {
			l.conv(l.rgb[3*l.w*a:3*l.w*b], l.cmyk[4*l.w*a:4*l.w*b])
		})
		l.quedan = l.rgb[:3*l.w*filas]
	}
	n := copy(p, l.quedan)
	l.quedan = l.quedan[n:]
	return n, nil
}

// convertirTintas: el paso de CMYK de 8 bits a RGB de 8 bits en esp, con el Decode dado; nil si no es de los que se
// pueden convertir por filas.
func convertirTintas(esp EspacioColor, dmin, dmax []float64) func(rgb, cmyk []byte) {
	var valor [4][256]float64
	for j := range valor {
		for v := range valor[j] {
			valor[j][v] = dmin[j] + float64(v)*(dmax[j]-dmin[j])/255
		}
	}
	var uno func(p [4]byte, comp []float64) (r, g, b float32)
	switch e := esp.(type) {
	case esCMYK:
		var cubre [4][256][3]float32
		for j := range cubre {
			for v := range cubre[j] {
				cubre[j][v] = cubierto(j, valor[j][v])
			}
		}
		uno = func(p [4]byte, _ []float64) (r, g, b float32) {
			return fundirTintas(&cubre[0][p[0]], &cubre[1][p[1]], &cubre[2][p[2]], &cubre[3][p[3]])
		}
	case *esICC:
		uno = func(p [4]byte, comp []float64) (r, g, b float32) {
			for j, v := range p {
				comp[j] = valor[j][v]
			}
			return e.RGB(comp)
		}
	default:
		return nil
	}
	return func(rgb, cmyk []byte) {
		comp := make([]float64, 4)
		var ant [4]byte
		var q [3]byte
		for i := 0; 4*i < len(cmyk); i++ {
			if p := [4]byte(cmyk[4*i:]); p != ant || i == 0 {
				ant = p
				r, g, b := uno(p, comp)
				q = [3]byte{aByte(r), aByte(g), aByte(b)}
			}
			copy(rgb[3*i:3*i+3], q[:])
		}
	}
}
