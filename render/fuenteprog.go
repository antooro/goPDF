package render

import (
	"math"
	"strings"
	"sync"
)

// programaFuente: un programa de fuente PostScript incrustado —CFF (FontFile3 /Type1C o /CIDFontType0C) o
// Type 1 (FontFile)— con lo necesario para sacar el contorno de cada glifo.
type programaFuente struct {
	cs      [][]byte       // charstring de cada glifo
	nombres map[string]int // nombre de glifo -> glifo
	codif   [256]string    // codificación propia de la fuente
	matriz  Matriz         // FontMatrix: de espacio de glifo a em
	tipo1   bool           // charstrings Type 1 (si no, Type 2)
	lenIV   int            // Type 1: bytes aleatorios al principio de cada charstring cifrado
	subrs   [][]byte       // subrutinas locales (Type 1, o CFF no CID)
	pesos   []float64      // WeightVector de una multiple master (Type 1)
	// Type 2 (CFF)
	gsubrs  [][]byte
	fdSubrs [][][]byte   // subrutinas locales de cada FD (CFF CID)
	fdMat   []Matriz     // matriz de glifo a em de cada FD (CFF CID)
	runas   map[rune]int // carácter -> glifo (ver glifoRuna)
	fdSel   []uint8      // FD de cada glifo (CFF CID)
	defW    []float64    // defaultWidthX de cada FD (o del único Private)
	nomW    []float64    // nominalWidthX
	esCID   bool
	cidGid  map[int]int // CID -> glifo (CFF CID)
	// CFF2 (ver fuentecff2.go)
	cff2        bool
	variaciones []int     // cuántas regiones tiene cada juego de variaciones
	regiones    []int     // las del juego con el que empieza cada FD
	anchos2     []float64 // los de hmtx
}

// glifoNombre devuelve el glifo con ese nombre (0, .notdef, si no hay).
func (p *programaFuente) glifoNombre(n string) int {
	if n == "" {
		return 0
	}
	return p.nombres[n]
}

// glifoRuna devuelve el glifo cuyo nombre es el de ese carácter, aunque se escriba de otra forma (0 si no hay).
func (p *programaFuente) glifoRuna(r rune) int {
	if r == 0 {
		return 0
	}
	if p.runas == nil {
		p.runas = map[rune]int{}
		for n, g := range p.nombres {
			if strings.IndexByte(n, '.') >= 0 {
				continue
			}
			if x := runaDeNombre(n); x != 0 {
				if h, ya := p.runas[x]; !ya || g < h {
					p.runas[x] = g
				}
			}
		}
	}
	return p.runas[r]
}

// glifoCID: glifo de un CID en una fuente Type0.
func (p *programaFuente) glifoCID(cid int) int {
	if p.esCID {
		return p.cidGid[cid]
	}
	return cid
}

// Límites contra programas hostiles.
const (
	maxOpsGlifo   = 1 << 18
	maxProfSubr   = 10
	maxPuntosGlif = 1 << 18
)

// contorno devuelve el contorno del glifo en em (y hacia arriba) y su avance en milésimas.
func (p *programaFuente) contorno(gid int) (*Trazado, float64) {
	tr := &Trazado{}
	ancho := p.dibujar(gid, 0, 0, tr, 0)
	return tr, ancho
}

// dibujar añade el glifo, desplazado (dx, dy) en espacio de glifo, y devuelve su avance en milésimas.
func (p *programaFuente) dibujar(gid int, dx, dy float64, tr *Trazado, prof int) float64 {
	if gid < 0 || gid >= len(p.cs) || prof > 2 {
		return 0
	}
	t := &trazador{p: p, tr: tr, x: dx, y: dy, ox: dx, oy: dy, mat: p.matriz}
	if t.pila = t.base[:]; p.cff2 {
		t.pila = make([]float64, 513)
	}
	if p.tipo1 {
		t.ejecutar1(p.cs[gid], 0)
	} else {
		if gid < len(p.fdSel) {
			t.fd = int(p.fdSel[gid])
			if t.fd < len(p.fdMat) {
				t.mat = p.fdMat[t.fd]
			}
		}
		if t.ancho = p.anchoFD(t.fd, false); p.cff2 {
			t.anchoVisto = true // no va con el dibujo, sino en hmtx
			if gid < len(p.anchos2) {
				t.ancho = p.anchos2[gid]
			}
			if t.fd < len(p.regiones) {
				t.regiones = p.regiones[t.fd]
			}
		}
		t.ejecutar2(p.cs[gid], 0)
	}
	t.cerrar()
	if t.seac != nil {
		s := t.seac
		base := p.glifoNombre(nombreEstandar(int(s[3])))
		acento := p.glifoNombre(nombreEstandar(int(s[4])))
		p.dibujar(base, dx, dy, tr, prof+1)
		p.dibujar(acento, dx+s[1]-s[0], dy+s[2], tr, prof+1)
	}
	return t.ancho * t.mat[0] * 1000
}

func (p *programaFuente) anchoFD(fd int, nominal bool) float64 {
	v := p.defW
	if nominal {
		v = p.nomW
	}
	if fd >= 0 && fd < len(v) {
		return v[fd]
	}
	return 0
}

// trazador interpreta un charstring.
type trazador struct {
	p       *programaFuente
	mat     Matriz
	tr      *Trazado
	fd      int
	pila    []float64
	base    [64]float64 // donde está la pila si no es una CFF2, que las pide más grandes
	memoria [32]float64 // la de put y get
	n       int
	x, y    float64
	ox, oy  float64 // el origen de la letra: no es cero en un acento montado sobre otra
	abierto bool
	ops     int
	fin     bool
	puntos  int
	// Type 2
	nStems     int
	anchoVisto bool
	ancho      float64
	// Type 1
	ps       []float64
	flex     bool
	flexPts  [][2]float64
	flexIni  [2]float64
	seac     []float64 // asb adx ady bchar achar
	margen   float64   // el izquierdo, el de hsbw
	regiones int       // CFF2: ver blend
}

func (t *trazador) push(v float64) {
	if t.n < len(t.pila) {
		t.pila[t.n] = v
		t.n++
	}
}

func (t *trazador) pop() float64 {
	if t.n == 0 {
		return 0
	}
	t.n--
	return t.pila[t.n]
}

func (t *trazador) punto(x, y float64) (float64, float64) {
	return t.mat.Aplicar(x, y)
}

func (t *trazador) mover() {
	t.cerrar()
	px, py := t.punto(t.x, t.y)
	t.tr.Mover(px, py)
	t.abierto = true
}

func (t *trazador) linea(dx, dy float64) {
	if !t.abierto {
		t.mover()
	}
	t.x += dx
	t.y += dy
	t.puntos++
	px, py := t.punto(t.x, t.y)
	t.tr.Linea(px, py)
}

func (t *trazador) curva(dx1, dy1, dx2, dy2, dx3, dy3 float64) {
	if !t.abierto {
		t.mover()
	}
	x1, y1 := t.x+dx1, t.y+dy1
	x2, y2 := x1+dx2, y1+dy2
	t.x, t.y = x2+dx3, y2+dy3
	t.puntos += 3
	ax, ay := t.punto(x1, y1)
	bx, by := t.punto(x2, y2)
	cx, cy := t.punto(t.x, t.y)
	t.tr.Curva(ax, ay, bx, by, cx, cy)
}

func (t *trazador) cerrar() {
	if t.abierto {
		// Sin nada dibujado desde el moveto no hay qué cerrar, y el siguiente lo sustituye: hay letras con miles seguidos.
		if t.tr.ultima() != opMover {
			t.tr.Cerrar()
		}
		t.abierto = false
	}
}

func (t *trazador) agotado() bool {
	t.ops++
	return t.fin || t.ops > maxOpsGlifo || t.puntos > maxPuntosGlif
}

// sesgo de los índices de subrutina de Type 2.
func sesgoSubr(n int) int {
	switch {
	case n < 1240:
		return 107
	case n < 33900:
		return 1131
	}
	return 32768
}

// leerNumCS lee un número de charstring en code[i]; devuelve el valor y el siguiente índice (o -1 si no es
// un número). En Type 2, 28 es un entero de 16 bits y 255 un 16.16; en Type 1, 255 es un entero de 32 bits.
func leerNumCS(code []byte, i int, tipo1 bool) (float64, int) {
	b := code[i]
	switch {
	case b >= 32 && b <= 246:
		return float64(int(b) - 139), i + 1
	case b >= 247 && b <= 250:
		if i+1 >= len(code) {
			return 0, len(code)
		}
		return float64((int(b)-247)*256 + int(code[i+1]) + 108), i + 2
	case b >= 251 && b <= 254:
		if i+1 >= len(code) {
			return 0, len(code)
		}
		return float64(-(int(b)-251)*256 - int(code[i+1]) - 108), i + 2
	case b == 28 && !tipo1:
		if i+2 >= len(code) {
			return 0, len(code)
		}
		return float64(int16(uint16(code[i+1])<<8 | uint16(code[i+2]))), i + 3
	case b == 255:
		if i+4 >= len(code) {
			return 0, len(code)
		}
		v := int32(uint32(code[i+1])<<24 | uint32(code[i+2])<<16 | uint32(code[i+3])<<8 | uint32(code[i+4]))
		if tipo1 {
			return float64(v), i + 5
		}
		return float64(v) / 65536, i + 5
	}
	return 0, -1
}

// ---------------------------------------------------------------- Type 2

// anchoT2 trata el ancho opcional del primer operador que vacía la pila: está si sobra un argumento.
func (t *trazador) anchoT2(sobra bool) {
	if t.anchoVisto {
		return
	}
	t.anchoVisto = true
	if sobra && t.n > 0 {
		t.ancho = t.p.anchoFD(t.fd, true) + t.pila[0]
		copy(t.pila[:], t.pila[1:t.n])
		t.n--
	}
}

func (t *trazador) ejecutar2(code []byte, prof int) {
	if prof > maxProfSubr {
		return
	}
	a := func(k int) float64 { return t.pila[k] }
	for i := 0; i < len(code) && !t.fin; {
		if v, j := leerNumCS(code, i, false); j >= 0 {
			t.push(v)
			i = j
			continue
		}
		b := code[i]
		i++
		if t.agotado() {
			return
		}
		switch b {
		case 1, 3, 18, 23: // hstem vstem hstemhm vstemhm
			t.anchoT2(t.n%2 == 1)
			t.nStems += t.n / 2
			t.n = 0
		case 19, 20: // hintmask cntrmask
			t.anchoT2(t.n%2 == 1)
			t.nStems += t.n / 2
			t.n = 0
			i += (t.nStems + 7) / 8
		case 21: // rmoveto
			t.anchoT2(t.n > 2)
			if t.n >= 2 {
				t.cerrar()
				t.x += a(t.n - 2)
				t.y += a(t.n - 1)
			}
			t.n = 0
			t.mover()
		case 22: // hmoveto
			t.anchoT2(t.n > 1)
			if t.n >= 1 {
				t.cerrar()
				t.x += a(t.n - 1)
			}
			t.n = 0
			t.mover()
		case 4: // vmoveto
			t.anchoT2(t.n > 1)
			if t.n >= 1 {
				t.cerrar()
				t.y += a(t.n - 1)
			}
			t.n = 0
			t.mover()
		case 5, 6, 7, 8, 30, 31:
			t.trazo(b)
		case 24: // rcurveline
			k := 0
			for ; k+5 < t.n-2; k += 6 {
				t.curva(a(k), a(k+1), a(k+2), a(k+3), a(k+4), a(k+5))
			}
			if k+1 < t.n {
				t.linea(a(k), a(k+1))
			}
			t.n = 0
		case 25: // rlinecurve
			k := 0
			for ; k+1 < t.n-6; k += 2 {
				t.linea(a(k), a(k+1))
			}
			if k+5 < t.n {
				t.curva(a(k), a(k+1), a(k+2), a(k+3), a(k+4), a(k+5))
			}
			t.n = 0
		case 26: // vvcurveto
			k := 0
			dx1 := 0.0
			if t.n%2 == 1 {
				dx1 = a(0)
				k = 1
			}
			for ; k+3 < t.n; k += 4 {
				t.curva(dx1, a(k), a(k+1), a(k+2), 0, a(k+3))
				dx1 = 0
			}
			t.n = 0
		case 27: // hhcurveto
			k := 0
			dy1 := 0.0
			if t.n%2 == 1 {
				dy1 = a(0)
				k = 1
			}
			for ; k+3 < t.n; k += 4 {
				t.curva(a(k), dy1, a(k+1), a(k+2), a(k+3), 0)
				dy1 = 0
			}
			t.n = 0
		case 10, 29: // callsubr callgsubr
			subrs := t.p.gsubrs
			if b == 10 {
				subrs = t.p.subrs
				if t.p.fdSubrs != nil {
					subrs = nil
					if t.fd < len(t.p.fdSubrs) {
						subrs = t.p.fdSubrs[t.fd]
					}
				}
			}
			k := int(t.pop()) + sesgoSubr(len(subrs))
			if k >= 0 && k < len(subrs) {
				t.ejecutar2(subrs[k], prof+1)
			}
		case 15: // vsindex (CFF2)
			if k := int(t.pop()); t.p.cff2 && k >= 0 && k < len(t.p.variaciones) {
				t.regiones = t.p.variaciones[k]
			}
			t.n = 0
		case 16: // blend (CFF2): n valores y lo que cambia cada uno en cada región; se ve la fuente sin variar
			if n := int(t.pop()); t.p.cff2 && n >= 0 && n <= t.n {
				t.n = max(t.n-n*t.regiones, 0)
			}
		case 11: // return
			return
		case 14: // endchar
			t.anchoT2(t.n == 1 || t.n == 5)
			if t.n >= 4 {
				t.seac = []float64{0, a(t.n - 4), a(t.n - 3), a(t.n - 2), a(t.n - 1)}
			}
			t.n = 0
			t.cerrar()
			t.fin = true
			return
		case 12:
			if i >= len(code) {
				return
			}
			e := code[i]
			i++
			t.escape2(e)
		default:
			t.n = 0
		}
	}
}

// trazo: las rectas y curvas que hay en los dos tipos. En Type 1 cada operador lleva una sola; si trae varias, se dibujan
// todas, como en Type 2.
func (t *trazador) trazo(b byte) {
	a := func(k int) float64 { return t.pila[k] }
	switch b {
	case 5: // rlineto
		for k := 0; k+1 < t.n; k += 2 {
			t.linea(a(k), a(k+1))
		}
	case 6, 7: // hlineto vlineto
		h := b == 6
		for k := 0; k < t.n; k++ {
			if h {
				t.linea(a(k), 0)
			} else {
				t.linea(0, a(k))
			}
			h = !h
		}
	case 8: // rrcurveto
		for k := 0; k+5 < t.n; k += 6 {
			t.curva(a(k), a(k+1), a(k+2), a(k+3), a(k+4), a(k+5))
		}
	case 30, 31: // vhcurveto hvcurveto
		h := b == 31
		for k := 0; k+3 < t.n; k += 4 {
			ult := 0.0
			if k+5 == t.n {
				ult = a(k + 4)
			}
			if h {
				t.curva(a(k), 0, a(k+1), a(k+2), ult, a(k+3))
			} else {
				t.curva(0, a(k), a(k+1), a(k+2), a(k+3), ult)
			}
			h = !h
		}
	}
	t.n = 0
}

func (t *trazador) escape2(e byte) {
	a := func(k int) float64 { return t.pila[k] }
	switch e {
	case 35: // flex
		if t.n >= 12 {
			t.curva(a(0), a(1), a(2), a(3), a(4), a(5))
			t.curva(a(6), a(7), a(8), a(9), a(10), a(11))
		}
		t.n = 0
	case 34: // hflex
		if t.n >= 7 {
			t.curva(a(0), 0, a(1), a(2), a(3), 0)
			t.curva(a(4), 0, a(5), -a(2), a(6), 0)
		}
		t.n = 0
	case 36: // hflex1
		if t.n >= 9 {
			t.curva(a(0), a(1), a(2), a(3), a(4), 0)
			t.curva(a(5), 0, a(6), a(7), a(8), -(a(1) + a(3) + a(7)))
		}
		t.n = 0
	case 37: // flex1
		if t.n >= 11 {
			dx := a(0) + a(2) + a(4) + a(6) + a(8)
			dy := a(1) + a(3) + a(5) + a(7) + a(9)
			t.curva(a(0), a(1), a(2), a(3), a(4), a(5))
			if math.Abs(dx) > math.Abs(dy) {
				t.curva(a(6), a(7), a(8), a(9), a(10), -dy)
			} else {
				t.curva(a(6), a(7), a(8), a(9), -dx, a(10))
			}
		}
		t.n = 0
	case 9: // abs
		if t.n >= 1 {
			t.pila[t.n-1] = math.Abs(t.pila[t.n-1])
		}
	case 10, 11, 24, 12: // add sub mul div
		if t.n >= 2 {
			y := t.pop()
			x := t.pop()
			switch e {
			case 10:
				t.push(x + y)
			case 11:
				t.push(x - y)
			case 24:
				t.push(x * y)
			default:
				if y != 0 {
					t.push(x / y)
				} else {
					t.push(0)
				}
			}
		}
	case 14: // neg
		if t.n >= 1 {
			t.pila[t.n-1] = -t.pila[t.n-1]
		}
	case 26: // sqrt
		if t.n >= 1 {
			t.pila[t.n-1] = math.Sqrt(math.Abs(t.pila[t.n-1]))
		}
	case 18: // drop
		t.pop()
	case 27: // dup
		if t.n >= 1 {
			t.push(t.pila[t.n-1])
		}
	case 28: // exch
		if t.n >= 2 {
			t.pila[t.n-1], t.pila[t.n-2] = t.pila[t.n-2], t.pila[t.n-1]
		}
	case 3, 4, 15: // and or eq
		if t.n >= 2 {
			y, x := t.pop(), t.pop()
			t.pushSi(e == 3 && x != 0 && y != 0 || e == 4 && (x != 0 || y != 0) || e == 15 && x == y)
		}
	case 5: // not
		if t.n >= 1 {
			t.pushSi(t.pop() == 0)
		}
	case 22: // ifelse
		if t.n >= 4 {
			v2, v1, s2, s1 := t.pop(), t.pop(), t.pop(), t.pop()
			if v1 <= v2 {
				t.push(s1)
			} else {
				t.push(s2)
			}
		}
	case 23: // random: mayor que 0 y hasta 1; siempre el mismo, que una letra no cambie de una vez a otra
		t.push(0.5)
	case 20: // put
		if t.n >= 2 {
			k, v := int(t.pop()), t.pop()
			if k >= 0 && k < len(t.memoria) {
				t.memoria[k] = v
			}
		}
	case 21: // get
		if t.n >= 1 {
			v := 0.0
			if k := int(t.pop()); k >= 0 && k < len(t.memoria) {
				v = t.memoria[k]
			}
			t.push(v)
		}
	case 29: // index
		if t.n >= 2 {
			k := min(max(int(t.pop()), 0), t.n-1)
			t.push(t.pila[t.n-1-k])
		}
	case 30: // roll
		if t.n >= 2 {
			j, n := int(t.pop()), int(t.pop())
			if n > 0 && n <= t.n {
				j = ((j % n) + n) % n
				v := t.pila[t.n-n : t.n]
				giro := append(append(make([]float64, 0, n), v[n-j:]...), v[:n-j]...)
				copy(v, giro)
			}
		}
	default:
		t.n = 0
	}
}

func (t *trazador) pushSi(v bool) {
	if v {
		t.push(1)
	} else {
		t.push(0)
	}
}

// ---------------------------------------------------------------- Type 1

func (t *trazador) ejecutar1(code []byte, prof int) {
	if prof > maxProfSubr {
		return
	}
	a := func(k int) float64 { return t.pila[k] }
	for i := 0; i < len(code) && !t.fin; {
		if v, j := leerNumCS(code, i, true); j >= 0 {
			t.push(v)
			i = j
			continue
		}
		b := code[i]
		i++
		if t.agotado() {
			return
		}
		switch b {
		case 13: // hsbw
			if t.n >= 2 {
				t.margen, t.ancho = a(t.n-2), a(t.n-1)
				t.x += t.margen
			}
			t.n = 0
		case 21, 22, 4: // rmoveto hmoveto vmoveto
			var dx, dy float64
			switch {
			case b == 21 && t.n >= 2:
				dx, dy = a(t.n-2), a(t.n-1)
			case b == 22 && t.n >= 1:
				dx = a(t.n - 1)
			case b == 4 && t.n >= 1:
				dy = a(t.n - 1)
			}
			t.n = 0
			t.x += dx
			t.y += dy
			if t.flex {
				if len(t.flexPts) < 16 {
					t.flexPts = append(t.flexPts, [2]float64{t.x, t.y})
				}
				continue
			}
			t.mover()
		case 5, 6, 7, 8, 30, 31:
			t.trazo(b)
		case 9: // closepath
			t.cerrar()
			t.n = 0
		case 10: // callsubr
			k := int(t.pop())
			if k >= 0 && k < len(t.p.subrs) {
				t.ejecutar1(t.p.subrs[k], prof+1)
			}
		case 11: // return
			return
		case 14: // endchar
			t.cerrar()
			t.fin = true
			return
		case 12:
			if i >= len(code) {
				return
			}
			e := code[i]
			i++
			t.escape1(e)
		default: // hstem vstem y reservados
			t.n = 0
		}
	}
}

// mezclasMM: cuántos valores da cada OtherSubr de las multiple master.
var mezclasMM = map[int]int{14: 1, 15: 2, 16: 3, 17: 4, 18: 6}

func (t *trazador) escape1(e byte) {
	a := func(k int) float64 { return t.pila[k] }
	switch e {
	case 7: // sbw
		if t.n >= 4 {
			t.x += a(0)
			t.y += a(1)
			t.margen = a(0)
			t.ancho = a(2)
		}
		t.n = 0
	case 6: // seac
		if t.n >= 5 {
			t.seac = []float64{a(0) - t.margen, a(1), a(2), a(3), a(4)} // el acento se coloca desde el margen de la letra
		}
		t.n = 0
		t.cerrar()
		t.fin = true
	case 12: // div
		if t.n >= 2 {
			y := t.pop()
			x := t.pop()
			if y != 0 {
				t.push(x / y)
			} else {
				t.push(0)
			}
		}
	case 16: // callothersubr
		otro := int(t.pop())
		k := int(t.pop())
		if k < 0 || k > t.n {
			k = t.n
		}
		args := append([]float64(nil), t.pila[t.n-k:t.n]...)
		t.n -= k
		switch otro {
		case 0: // fin de flex: dos curvas con los 7 puntos recogidos
			if len(t.flexPts) >= 7 {
				// Las curvas salen del punto anterior al flex; el primer punto es solo la referencia.
				p := t.flexPts
				t.x, t.y = t.flexIni[0], t.flexIni[1]
				t.curva(p[1][0]-t.x, p[1][1]-t.y, p[2][0]-p[1][0], p[2][1]-p[1][1], p[3][0]-p[2][0], p[3][1]-p[2][1])
				t.curva(p[4][0]-t.x, p[4][1]-t.y, p[5][0]-p[4][0], p[5][1]-p[4][1], p[6][0]-p[5][0], p[6][1]-p[5][1])
			}
			t.flex = false
			t.flexPts = t.flexPts[:0]
			if len(args) >= 3 {
				t.ps = append(t.ps, args[2], args[1])
			}
		case 1: // comienzo de flex
			t.flex = true
			t.flexIni = [2]float64{t.x, t.y}
			t.flexPts = t.flexPts[:0]
		case 2:
		case 3: // cambio de pistas: la subrutina 3 no hace nada
			t.ps = append(t.ps, 3)
		default:
			if n := mezclasMM[otro]; n > 0 && len(t.p.pesos) > 1 && len(args) == n*len(t.p.pesos) {
				// Multiple master: n valores del primer diseño y, de cada uno, lo que cambia en los demás.
				for k := range n {
					for j, w := range t.p.pesos[1:] {
						args[k] += w * args[n+k*(len(t.p.pesos)-1)+j]
					}
				}
				args = args[:n]
			}
			for k := len(args) - 1; k >= 0; k-- {
				t.ps = append(t.ps, args[k])
			}
		}
		if len(t.ps) > 64 {
			t.ps = t.ps[len(t.ps)-64:]
		}
	case 17: // pop
		v := 0.0
		if n := len(t.ps); n > 0 {
			v = t.ps[n-1]
			t.ps = t.ps[:n-1]
		}
		t.push(v)
	case 33: // setcurrentpoint
		if t.n >= 2 {
			t.x, t.y = t.ox+a(0), t.oy+a(1)
		}
		t.n = 0
	default: // dotsection vstem3 hstem3
		t.n = 0
	}
}

// ---------------------------------------------------------------- nombres estándar

// cadenasCFF: las 391 cadenas estándar de CFF (SID 0-390).
var cadenasCFF = sync.OnceValue(func() []string {
	s := strings.Fields(`.notdef space exclam quotedbl numbersign dollar percent ampersand quoteright parenleft
	parenright asterisk plus comma hyphen period slash zero one two three four five six seven eight nine colon
	semicolon less equal greater question at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z bracketleft
	backslash bracketright asciicircum underscore quoteleft a b c d e f g h i j k l m n o p q r s t u v w x y z
	braceleft bar braceright asciitilde exclamdown cent sterling fraction yen florin section currency
	quotesingle quotedblleft guillemotleft guilsinglleft guilsinglright fi fl endash dagger daggerdbl
	periodcentered paragraph bullet quotesinglbase quotedblbase quotedblright guillemotright ellipsis
	perthousand questiondown grave acute circumflex tilde macron breve dotaccent dieresis ring cedilla
	hungarumlaut ogonek caron emdash AE ordfeminine Lslash Oslash OE ordmasculine ae dotlessi lslash oslash oe
	germandbls onesuperior logicalnot mu trademark Eth onehalf plusminus Thorn onequarter divide brokenbar
	degree thorn threequarters twosuperior registered minus eth multiply threesuperior copyright Aacute
	Acircumflex Adieresis Agrave Aring Atilde Ccedilla Eacute Ecircumflex Edieresis Egrave Iacute Icircumflex
	Idieresis Igrave Ntilde Oacute Ocircumflex Odieresis Ograve Otilde Scaron Uacute Ucircumflex Udieresis
	Ugrave Yacute Ydieresis Zcaron aacute acircumflex adieresis agrave aring atilde ccedilla eacute
	ecircumflex edieresis egrave iacute icircumflex idieresis igrave ntilde oacute ocircumflex odieresis
	ograve otilde scaron uacute ucircumflex udieresis ugrave yacute ydieresis zcaron exclamsmall
	Hungarumlautsmall dollaroldstyle dollarsuperior ampersandsmall Acutesmall parenleftsuperior
	parenrightsuperior twodotenleader onedotenleader zerooldstyle oneoldstyle twooldstyle threeoldstyle
	fouroldstyle fiveoldstyle sixoldstyle sevenoldstyle eightoldstyle nineoldstyle commasuperior
	threequartersemdash periodsuperior questionsmall asuperior bsuperior centsuperior dsuperior esuperior
	isuperior lsuperior msuperior nsuperior osuperior rsuperior ssuperior tsuperior ff ffi ffl
	parenleftinferior parenrightinferior Circumflexsmall hyphensuperior Gravesmall Asmall Bsmall Csmall Dsmall
	Esmall Fsmall Gsmall Hsmall Ismall Jsmall Ksmall Lsmall Msmall Nsmall Osmall Psmall Qsmall Rsmall Ssmall
	Tsmall Usmall Vsmall Wsmall Xsmall Ysmall Zsmall colonmonetary onefitted rupiah Tildesmall
	exclamdownsmall centoldstyle Lslashsmall Scaronsmall Zcaronsmall Dieresissmall Brevesmall Caronsmall
	Dotaccentsmall Macronsmall figuredash hypheninferior Ogoneksmall Ringsmall Cedillasmall questiondownsmall
	oneeighth threeeighths fiveeighths seveneighths onethird twothirds zerosuperior foursuperior fivesuperior
	sixsuperior sevensuperior eightsuperior ninesuperior zeroinferior oneinferior twoinferior threeinferior
	fourinferior fiveinferior sixinferior seveninferior eightinferior nineinferior centinferior
	dollarinferior periodinferior commainferior Agravesmall Aacutesmall Acircumflexsmall Atildesmall
	Adieresissmall Aringsmall AEsmall Ccedillasmall Egravesmall Eacutesmall Ecircumflexsmall Edieresissmall
	Igravesmall Iacutesmall Icircumflexsmall Idieresissmall Ethsmall Ntildesmall Ogravesmall Oacutesmall
	Ocircumflexsmall Otildesmall Odieresissmall OEsmall Oslashsmall Ugravesmall Uacutesmall Ucircumflexsmall
	Udieresissmall Yacutesmall Thornsmall Ydieresissmall 001.000 001.001 001.002 001.003 Black Bold Book
	Light Medium Regular Roman Semibold`)
	return s
})

// codificacionEstandar: Adobe StandardEncoding, como SID de cada código.
var codificacionEstandar = sync.OnceValue(func() [256]int {
	var c [256]int
	for k := 32; k <= 126; k++ {
		c[k] = k - 31
	}
	altos := []int{161, 162, 163, 164, 165, 166, 167, 168, 169, 170, 171, 172, 173, 174, 175, 177, 178, 179,
		180, 182, 183, 184, 185, 186, 187, 188, 189, 191, 193, 194, 195, 196, 197, 198, 199, 200, 202, 203,
		205, 206, 207, 208, 225, 227, 232, 233, 234, 235, 241, 245, 248, 249, 250, 251}
	for k, code := range altos {
		c[code] = 96 + k
	}
	return c
})

// nombreEstandar: nombre del glifo de un código en StandardEncoding.
func nombreEstandar(code int) string {
	if code < 0 || code > 255 {
		return ""
	}
	sid := codificacionEstandar()[code]
	if sid == 0 {
		return ""
	}
	return cadenasCFF()[sid]
}

// codificacionExperta: Adobe Expert Encoding, como SID de cada código (CFF, apéndice B).
func codificacionExperta() [256]int {
	var c [256]int
	c[32] = 1
	for k, sid := range []int{229, 230, 0, 231, 232, 233, 234, 235, 236, 237, 238, 13, 14, 15, 99, 239, 240, 241, 242, 243, 244,
		245, 246, 247, 248, 27, 28, 249, 250, 251, 252, 0, 253, 254, 255, 256, 257, 0, 0, 0, 258, 0, 0, 259, 260, 261, 262, 0, 0,
		263, 264, 265, 0, 266, 109, 110, 267, 268, 269, 0, 270, 271, 272, 273} {
		c[33+k] = sid
	}
	for k := 97; k <= 126; k++ {
		c[k] = 274 + k - 97
	}
	for k, sid := range []int{304, 305, 306, 0, 0, 307, 308, 309, 310, 311, 0, 312, 0, 0, 313, 0, 0, 314, 315, 0, 0, 316, 317, 318,
		0, 0, 0, 158, 155, 163, 319, 320, 321, 322, 323, 324, 325, 0, 0, 326, 150, 164, 169} {
		c[161+k] = sid
	}
	for k := 204; k <= 255; k++ {
		c[k] = 327 + k - 204
	}
	return c
}

// charsetExperto y charsetExpertoParte: los charset predefinidos Expert y ExpertSubset (CFF, apéndice C), desde el glifo 1.
var charsetExperto = charsetDe([][2]uint16{{1, 1}, {229, 238}, {13, 15}, {99, 99}, {239, 248}, {27, 28}, {249, 266}, {109, 110}, {267, 318},
	{158, 158}, {155, 155}, {163, 163}, {319, 326}, {150, 150}, {164, 164}, {169, 169}, {327, 378}})

var charsetExpertoParte = charsetDe([][2]uint16{{1, 1}, {231, 232}, {235, 238}, {13, 15}, {99, 99}, {239, 248}, {27, 28}, {249, 251},
	{253, 266}, {109, 110}, {267, 270}, {272, 272}, {300, 302}, {305, 305}, {314, 315}, {158, 158}, {155, 155}, {163, 163}, {320, 326},
	{150, 150}, {164, 164}, {169, 169}, {327, 346}})

func charsetDe(rangos [][2]uint16) (s []uint16) {
	for _, r := range rangos {
		for v := r[0]; v <= r[1]; v++ {
			s = append(s, v)
		}
	}
	return s
}
