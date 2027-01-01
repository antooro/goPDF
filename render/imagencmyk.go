package render

import (
	"io"
	"sync"
)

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
	return &lectorTintas{r: r, w: w, conv: conv}
}

func (l *lectorTintas) Read(p []byte) (int, error) {
	if len(l.quedan) == 0 {
		if l.acabado != nil {
			return 0, l.acabado
		}
		if l.cmyk == nil { // no antes: las fotos dan sus filas por otro lado
			filas := max(1, (1<<18)/l.w)
			l.cmyk, l.rgb = make([]byte, 4*l.w*filas), make([]byte, 3*l.w*filas)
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
		if hayTintasN {
			t, luz := nuevasTablasTintas(&cubre), luzAOcteto()
			return func(rgb, cmyk []byte) {
				if n := min(len(cmyk)/4, len(rgb)/3); n > 0 {
					fundirTintasN(&rgb[0], &cmyk[0], n, t, luz)
				}
			}
		}
		uno = func(p [4]byte, _ []float64) (r, g, b float32) {
			return fundirTintas(&cubre[0][p[0]], &cubre[1][p[1]], &cubre[2][p[2]], &cubre[3][p[3]])
		}
	case enTinta:
		if len(e.p.t.partes) < 2 || e.EspacioColor != e.p.t.esp {
			return nil
		}
		// Lo que falta de cada una (ver deTintas).
		var falta [4][256]byte
		for j := range falta {
			for v := range falta[j] {
				falta[j][v] = aByte(1 - float32(recortar(valor[j][v], 0, 1)))
			}
		}
		if e.p.k == 1 {
			return func(rgb, cmyk []byte) {
				for ; len(cmyk) >= 4 && len(rgb) >= 3; cmyk, rgb = cmyk[4:], rgb[3:] {
					v := falta[3][cmyk[3]]
					rgb[0], rgb[1], rgb[2] = v, v, v
				}
			}
		}
		return func(rgb, cmyk []byte) {
			for ; len(cmyk) >= 4 && len(rgb) >= 3; cmyk, rgb = cmyk[4:], rgb[3:] {
				rgb[0], rgb[1], rgb[2] = falta[0][cmyk[0]], falta[1][cmyk[1]], falta[2][cmyk[2]]
			}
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

// tablasTintas: lo que usa fundirTintasN, con un carril por canal. Lee los campos por su orden.
type tablasTintas struct {
	base, negro [8][4]float32 // la luz de cada combinación de cian, magenta y amarillo, y lo que cambia con negro
	pasos, uno  [4]float32
	cubre       [4][256][4]float32
}

func nuevasTablasTintas(cubre *[4][256][3]float32) *tablasTintas {
	t := new(tablasTintas)
	for q := range mezclaTintas {
		for i := range t.base {
			t.base[i][q] = mezclaTintas[q][2*i]
			t.negro[i][q] = mezclaTintas[q][2*i+1] - mezclaTintas[q][2*i]
		}
	}
	for i := range t.uno {
		t.pasos[i], t.uno[i] = pasosLuz, 1
	}
	for j := range cubre {
		for v := range cubre[j] {
			copy(t.cubre[j][v][:], cubre[j][v][:])
		}
	}
	return t
}

// pasosLuz: con estos, el valor de antes de redondear a octeto cambia menos de 0,02.
const pasosLuz = 1 << 14

// luzAOcteto: el octeto sRGB de cada raíz de la luz.
var luzAOcteto = sync.OnceValue(func() *[pasosLuz + 1]byte {
	t := new([pasosLuz + 1]byte)
	for i := range t {
		v := float32(i) / pasosLuz
		t[i] = aByte(luzASRGB(v * v))
	}
	return t
})
