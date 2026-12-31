package pdf

import (
	"encoding/binary"
	"errors"
	"io"
)

// Decodificador CCITTFaxDecode (ISO 32000-1, 7.4.6): Recomendaciones T.4 (G3, unidimensional y
// bidimensional mixto, /K >= 0) y T.6 (G4, /K < 0), con fin de línea opcional, alineación a byte, fin de
// bloque y /BlackIs1. Da las filas ya empaquetadas a 1 bit por píxel, una a una, sin guardar la imagen.

// Tablas de códigos de carrera de T.4 (tablas 2 y 3, y la de relleno extendido común a los dos colores).
var (
	t4Blanco = [64]string{
		"00110101", "000111", "0111", "1000", "1011", "1100", "1110", "1111", "10011", "10100", "00111",
		"01000", "001000", "000011", "110100", "110101", "101010", "101011", "0100111", "0001100", "0001000",
		"0010111", "0000011", "0000100", "0101000", "0101011", "0010011", "0100100", "0011000", "00000010",
		"00000011", "00011010", "00011011", "00010010", "00010011", "00010100", "00010101", "00010110",
		"00010111", "00101000", "00101001", "00101010", "00101011", "00101100", "00101101", "00000100",
		"00000101", "00001010", "00001011", "01010010", "01010011", "01010100", "01010101", "00100100",
		"00100101", "01011000", "01011001", "01011010", "01011011", "01001010", "01001011", "00110010",
		"00110011", "00110100"}
	t4Negro = [64]string{
		"0000110111", "010", "11", "10", "011", "0011", "0010", "00011", "000101", "000100", "0000100",
		"0000101", "0000111", "00000100", "00000111", "000011000", "0000010111", "0000011000", "0000001000",
		"00001100111", "00001101000", "00001101100", "00000110111", "00000101000", "00000010111",
		"00000011000", "000011001010", "000011001011", "000011001100", "000011001101", "000001101000",
		"000001101001", "000001101010", "000001101011", "000011010010", "000011010011", "000011010100",
		"000011010101", "000011010110", "000011010111", "000001101100", "000001101101", "000011011010",
		"000011011011", "000001010100", "000001010101", "000001010110", "000001010111", "000001100100",
		"000001100101", "000001010010", "000001010011", "000000100100", "000000110111", "000000111000",
		"000000100111", "000000101000", "000001011000", "000001011001", "000000101011", "000000101100",
		"000001011010", "000001100110", "000001100111"}
	// Relleno (múltiplos de 64 hasta 1728).
	t4RellenoBlanco = [27]string{
		"11011", "10010", "010111", "0110111", "00110110", "00110111", "01100100", "01100101", "01101000",
		"01100111", "011001100", "011001101", "011010010", "011010011", "011010100", "011010101", "011010110",
		"011010111", "011011000", "011011001", "011011010", "011011011", "010011000", "010011001",
		"010011010", "011000", "010011011"}
	t4RellenoNegro = [27]string{
		"0000001111", "000011001000", "000011001001", "000001011011", "000000110011", "000000110100",
		"000000110101", "0000001101100", "0000001101101", "0000001001010", "0000001001011", "0000001001100",
		"0000001001101", "0000001110010", "0000001110011", "0000001110100", "0000001110101", "0000001110110",
		"0000001110111", "0000001010010", "0000001010011", "0000001010100", "0000001010101", "0000001011010",
		"0000001011011", "0000001100100", "0000001100101"}
	// Relleno extendido, de 1792 a 2560.
	t4RellenoExt = [13]string{
		"00000001000", "00000001100", "00000001101", "000000010010", "000000010011", "000000010100",
		"000000010101", "000000010110", "000000010111", "000000011100", "000000011101", "000000011110",
		"000000011111"}
)

// Modos bidimensionales (T.4 2D y T.6).
const (
	modoPaso = iota + 1
	modoHorizontal
	modoV0
	modoVR1
	modoVR2
	modoVR3
	modoVL1
	modoVL2
	modoVL3
)

var t6Modos = map[string]uint16{
	"0001": modoPaso, "001": modoHorizontal, "1": modoV0, "011": modoVR1, "000011": modoVR2,
	"0000011": modoVR3, "010": modoVL1, "000010": modoVL2, "0000010": modoVL3,
}

const bitsCarrera = 13 // el código de carrera más largo
const bitsModo = 7

// Tablas de búsqueda: índice = los próximos bits; valor = (carrera << 4) | longitud, 0 si no hay código.
var tablaBlanco, tablaNegro [1 << bitsCarrera]uint32
var tablaModo [1 << bitsModo]uint16 // (modo << 4) | longitud

func init() {
	poner := func(t *[1 << bitsCarrera]uint32, cod string, carrera int) {
		v := 0
		for _, c := range cod {
			v = v<<1 | int(c-'0')
		}
		l := len(cod)
		base := v << (bitsCarrera - l)
		for i := 0; i < 1<<(bitsCarrera-l); i++ {
			t[base+i] = uint32(carrera)<<4 | uint32(l)
		}
	}
	for i := 0; i < 64; i++ {
		poner(&tablaBlanco, t4Blanco[i], i)
		poner(&tablaNegro, t4Negro[i], i)
	}
	for i := range t4RellenoBlanco {
		poner(&tablaBlanco, t4RellenoBlanco[i], 64*(i+1))
		poner(&tablaNegro, t4RellenoNegro[i], 64*(i+1))
	}
	for i := range t4RellenoExt {
		poner(&tablaBlanco, t4RellenoExt[i], 1792+64*i)
		poner(&tablaNegro, t4RellenoExt[i], 1792+64*i)
	}
	for cod, m := range t6Modos {
		v := 0
		for _, c := range cod {
			v = v<<1 | int(c-'0')
		}
		l := len(cod)
		base := v << (bitsModo - l)
		for i := 0; i < 1<<(bitsModo-l); i++ {
			tablaModo[base+i] = m<<4 | uint16(l)
		}
	}
}

var errCCITT = errors.New("ccitt: código no válido")

// maxColumnasCCITT limita el ancho (como el de las imágenes) para no reservar filas desmesuradas.
const maxColumnasCCITT = 1 << 20

// maxSalidaCCITT: octetos que da un flujo como mucho; una fila de un millón de píxeles puede ocupar un bit.
const maxSalidaCCITT = 1 << 33

type lectorCCITT struct {
	datos   []byte
	bit     int // posición en bits
	nbits   int
	k       int
	cols    int
	salida  int // bytes por fila que se dan
	total   int // filas que se dan (0: hasta el fin de los datos)
	eol     bool
	alinear bool
	negro1  bool

	ref, cur []int // elementos que cambian de color, en orden (el primero pasa a negro)
	fila     []byte
	pend     []byte
	hechas   int
	conEOL   int  // filas que han empezado con su EOL
	perdido  bool // con /K > 0, hasta una fila unidimensional no se sabe cómo va cada una
	agotado  bool // los datos se acabaron o son malos: el resto de filas sale en blanco
	fin      bool
}

// NuevoLectorCCITT decodifica los datos CCITT de r con los parámetros p (/DecodeParms). ancho y alto son
// los de la imagen: salen los bytes de alto filas de ceil(ancho/8), en blanco los que falten. Si /Columns dice otro ancho, las filas
// que salen son de ese, una tras otra, como de cualquier otro filtro (7.4.6).
func NuevoLectorCCITT(r io.Reader, p Dict, d *Doc, ancho, alto int) (io.Reader, error) {
	datos, err := io.ReadAll(r)
	if err != nil && len(datos) == 0 {
		return nil, err
	}
	z := &lectorCCITT{datos: datos, nbits: 8 * len(datos), cols: 1728}
	entero := func(n Name, def int) int {
		if v, ok := Int(d.Resolver(p[n])); ok {
			return v
		}
		return def
	}
	logico := func(n Name, def bool) bool {
		if v, ok := d.Resolver(p[n]).(bool); ok {
			return v
		}
		return def
	}
	if p != nil {
		z.k = entero("K", 0)
		z.cols = entero("Columns", 1728)
		z.total = entero("Rows", 0)
		z.eol = logico("EndOfLine", false)
		z.alinear = logico("EncodedByteAlign", false)
		z.negro1 = logico("BlackIs1", false)
	}
	if alto > 0 {
		z.total = alto
	}
	if z.cols <= 0 || z.cols > maxColumnasCCITT {
		return nil, errors.New("ccitt: /Columns fuera de rango")
	}
	z.salida = (z.cols + 7) / 8
	if pide := (ancho + 7) / 8; alto > 0 && pide > 0 {
		z.total = (alto*pide + z.salida - 1) / z.salida
	}
	z.fila = make([]byte, z.salida)
	z.pend = z.fila[:0]
	return z, nil
}

// MMR decodifica h filas de w píxeles en T.6, como van dentro de JBIG2 (negro 1), y da cada una a fila (que no puede
// guardarla). Devuelve los octetos gastados, con el fin de bloque si lo hay.
func MMR(datos []byte, w, h int, fila func(y int, f []byte)) int {
	z := &lectorCCITT{datos: datos, nbits: 8 * len(datos), k: -1, cols: w, total: h, negro1: true, salida: (w + 7) / 8}
	z.fila = make([]byte, z.salida)
	for y := 0; y < h && z.siguienteFila(); y++ {
		fila(y, z.pend)
	}
	if !z.agotado && z.finDeBloque() {
		z.finDeLinea()
		z.finDeLinea()
	}
	return min((z.bit+7)/8, len(datos))
}

func (z *lectorCCITT) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		if len(z.pend) == 0 {
			if !z.siguienteFila() {
				if n == 0 {
					return 0, io.EOF
				}
				return n, nil
			}
		}
		c := copy(p[n:], z.pend)
		z.pend = z.pend[c:]
		n += c
	}
	return n, nil
}

// ver devuelve los próximos n bits (n <= 25), con ceros pasado el final.
func (z *lectorCCITT) ver(n int) uint32 {
	i := z.bit >> 3
	if i+4 <= len(z.datos) {
		return binary.BigEndian.Uint32(z.datos[i:]) << (z.bit & 7) >> (32 - n)
	}
	var v uint32
	for j := 0; j < 4; j++ {
		v <<= 8
		if i+j < len(z.datos) {
			v |= uint32(z.datos[i+j])
		}
	}
	return v << (z.bit & 7) >> (32 - n)
}

func (z *lectorCCITT) carrera(negro bool) (int, error) {
	t := &tablaBlanco
	if negro {
		t = &tablaNegro
	}
	suma := 0
	for {
		if z.bit >= z.nbits {
			return 0, io.ErrUnexpectedEOF
		}
		v := t[z.ver(bitsCarrera)]
		if v == 0 {
			return 0, errCCITT
		}
		z.bit += int(v & 15)
		c := int(v >> 4)
		suma += c
		if c < 64 {
			return suma, nil
		}
		if suma > z.cols+2560 {
			return 0, errCCITT
		}
	}
}

// finDeLinea consume un EOL (con ceros de relleno delante) si lo hay.
func (z *lectorCCITT) finDeLinea() bool {
	b := z.bit
	for b < z.nbits && z.datos[b>>3]&(0x80>>(b&7)) == 0 {
		b++
	}
	if b-z.bit < 11 || b >= z.nbits {
		return false
	}
	z.bit = b + 1
	return true
}

// buscarEOL va al próximo EOL, si lo hay y no es el del fin de bloque.
func (z *lectorCCITT) buscarEOL() bool {
	ceros := 0
	for b := z.bit; b < z.nbits; b++ {
		if z.bitEn(b) == 0 {
			ceros++
			continue
		}
		if ceros >= 11 {
			ini := z.bit
			if z.bit = b - 11; z.finDeBloque() {
				z.bit = ini
				return false
			}
			return true
		}
		ceros = 0
	}
	return false
}

// bitEn da el bit de la posición b (0 pasado el final).
func (z *lectorCCITT) bitEn(b int) uint32 {
	if b >= z.nbits {
		return 0
	}
	return uint32(z.datos[b>>3]>>(7-b&7)) & 1
}

// finDeBloque dice si desde aquí vienen dos EOL (el primero con ceros de relleno delante; con /K > 0
// cada uno lleva su bit de etiqueta detrás).
func (z *lectorCCITT) finDeBloque() bool {
	b := z.bit
	for b < z.nbits && z.bitEn(b) == 0 {
		b++
	}
	if b-z.bit < 11 || b >= z.nbits {
		return false
	}
	b++
	if z.k > 0 {
		b++
	}
	for i := 0; i < 11; i++ {
		if z.bitEn(b+i) != 0 {
			return false
		}
	}
	return z.bitEn(b+11) == 1
}

// añadir agrega un cambio de color en x (dos cambios en el mismo sitio se anulan).
func (z *lectorCCITT) añadir(x int) {
	n := len(z.cur)
	if n > 0 && x < z.cur[n-1] {
		x = z.cur[n-1]
	}
	if n > 0 && z.cur[n-1] == x {
		z.cur = z.cur[:n-1]
		return
	}
	z.cur = append(z.cur, x)
}

func (z *lectorCCITT) fila1D() error {
	a0, negro := 0, false
	for a0 < z.cols {
		c, err := z.carrera(negro)
		if err != nil {
			return err
		}
		a0 += c
		if a0 >= z.cols {
			break
		}
		z.añadir(a0)
		negro = !negro
	}
	return nil
}

func (z *lectorCCITT) fila2D() error {
	r := z.ref
	a0, color, j := -1, 0, 0
	for a0 < z.cols {
		// b1: primer cambio de la línea de referencia a la derecha de a0 y al color contrario del de a0
		// (los cambios de índice par pasan a negro); b2, el siguiente.
		for j < len(r) && r[j] <= a0 {
			j++
		}
		i := j
		if i < len(r) && i&1 != color {
			i++
		}
		b1, b2 := z.cols, z.cols
		if i < len(r) {
			b1 = r[i]
		}
		if i+1 < len(r) {
			b2 = r[i+1]
		}
		if z.bit >= z.nbits {
			return io.ErrUnexpectedEOF
		}
		m := tablaModo[z.ver(bitsModo)]
		if m == 0 {
			return errCCITT
		}
		z.bit += int(m & 15)
		switch m >> 4 {
		case modoPaso:
			a0 = b2
		case modoHorizontal:
			ini := max(a0, 0)
			c1, err := z.carrera(color == 1)
			if err != nil {
				return err
			}
			c2, err := z.carrera(color == 0)
			if err != nil {
				return err
			}
			a1, a2 := ini+c1, ini+c1+c2
			if a1 < z.cols {
				z.añadir(a1)
				if a2 < z.cols {
					z.añadir(a2)
				}
			}
			a0 = a2
		default:
			d := [...]int{modoV0: 0, modoVR1: 1, modoVR2: 2, modoVR3: 3, modoVL1: -1, modoVL2: -2, modoVL3: -3}[m>>4]
			a1 := min(max(b1+d, a0, 0), z.cols)
			if a1 < z.cols {
				z.añadir(a1)
			}
			a0 = a1
			color ^= 1
		}
	}
	return nil
}

// siguienteFila decodifica y empaqueta la fila siguiente en z.pend; false si no hay más.
func (z *lectorCCITT) siguienteFila() bool {
	if z.fin || (z.total > 0 && z.hechas >= z.total) || z.hechas > maxSalidaCCITT/z.salida {
		return false
	}
	z.cur = z.cur[:0]
	if !z.agotado {
		if err := z.decodificarFila(); err != nil {
			if z.total <= 0 {
				z.fin = true
				if err == io.EOF || len(z.cur) == 0 {
					return false
				}
			}
			// Con EOL se puede seguir en la fila siguiente; la estropeada queda con lo que se entendió.
			if err == errCCITT && z.k >= 0 && z.buscarEOL() {
				z.perdido = z.k > 0
			} else {
				z.agotado = true
			}
		}
	}
	z.empaquetar()
	z.ref, z.cur = z.cur, z.ref
	if z.agotado {
		z.ref = z.ref[:0]
	}
	z.hechas++
	return true
}

func (z *lectorCCITT) decodificarFila() error {
	// Fin de bloque (EOFB en T.6, RTC en T.4): dos EOL seguidos. Se mira antes de alinear, porque puede
	// no empezar en byte; ningún dato válido tiene tantos ceros.
	if z.finDeBloque() {
		return io.EOF
	}
	// Sin EOL, con /EncodedByteAlign cada fila empieza en byte. Con EOL, sus ceros de relleno ya alinean; que los haya puede no
	// estar dicho, y estar dicho y que no los haya.
	hay := false
	if ini := z.bit; !z.alinear || z.eol || z.conEOL > 0 {
		hay = z.finDeLinea()
		if hay && z.alinear && z.conEOL == 0 && ini > 0 && z.bit&7 != 0 {
			hay, z.bit = false, ini // eran el relleno y los ceros de un código
		}
	}
	if !hay && z.alinear {
		z.bit = (z.bit + 7) &^ 7
		hay = z.finDeLinea()
	}
	if hay {
		z.conEOL++
	} else if z.k >= 0 && z.conEOL > 1 && z.conEOL == z.hechas {
		z.buscarEOL() // a la anterior le sobraba algo
		z.conEOL++
	}
	if z.bit >= z.nbits {
		return io.EOF
	}
	dosD := z.k < 0
	if z.k > 0 {
		dosD = z.ver(1) == 0
		z.bit++
		if z.perdido && dosD {
			z.cur = append(z.cur, z.ref...) // la de antes, a falta de otra cosa
			return errCCITT
		}
		z.perdido = false
	}
	if dosD {
		return z.fila2D()
	}
	return z.fila1D()
}

// empaquetar pasa z.cur a bits: blanco 1 y negro 0 salvo con /BlackIs1.
func (z *lectorCCITT) empaquetar() {
	f := z.fila
	blanco := byte(0xFF)
	if z.negro1 {
		blanco = 0
	}
	for i := range f {
		f[i] = blanco
	}
	for i := 0; i < len(z.cur); i += 2 {
		x0, x1 := z.cur[i], z.cols
		if i+1 < len(z.cur) {
			x1 = z.cur[i+1]
		}
		if x0 >= x1 {
			continue
		}
		a, b := x0>>3, (x1-1)>>3
		ini, fin := byte(0xFF)>>(x0&7), byte(0xFF)<<(7-(x1-1)&7)
		if a == b {
			f[a] ^= ini & fin
			continue
		}
		f[a] ^= ini
		for j := a + 1; j < b; j++ {
			f[j] = ^blanco
		}
		f[b] ^= fin
	}
	z.pend = f[:z.salida]
}
