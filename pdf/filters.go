package pdf

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/lzw"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Filtros de un stream, ya resueltos: nombre y parámetros de cada uno.
func (d *Doc) filtros(s *Stream) ([]Name, []Dict) {
	res := func(o any) any {
		if d != nil {
			return d.Resolver(o)
		}
		return o
	}
	var fs []Name
	var ps []Dict
	switch f := res(s.Dict["Filter"]).(type) {
	case Name:
		fs = []Name{f}
	case Array:
		for _, x := range f {
			if n, ok := res(x).(Name); ok {
				fs = append(fs, n)
			}
		}
	}
	parms := res(s.Dict["DecodeParms"])
	if parms == nil {
		parms = res(s.Dict["DP"]) // la abreviatura es de las imágenes en línea, pero la entienden todos
	}
	switch p := parms.(type) {
	case Dict:
		ps = []Dict{p}
	case Array:
		for _, x := range p {
			dd, _ := res(x).(Dict)
			ps = append(ps, dd)
		}
	}
	for len(ps) < len(fs) {
		ps = append(ps, nil)
	}
	return fs, ps
}

// EsImagenComprimida dice si el último filtro es de imagen (DCT, JPX, CCITT, JBIG2): esos datos no se
// descomprimen con Lector.
func (d *Doc) UltimoFiltro(s *Stream) (Name, Dict) {
	fs, ps := d.filtros(s)
	if len(fs) == 0 {
		return "", nil
	}
	return fs[len(fs)-1], ps[len(fs)-1]
}

// Lector devuelve los datos del stream con todos los filtros aplicados salvo los de imagen (DCT, JPX...),
// que se dejan para quien sepa tratarlos. Para streams grandes conviene leer de aquí en vez de usar
// Decodificar.
func (d *Doc) Lector(s *Stream) (io.Reader, error) {
	var r io.Reader = bytes.NewReader(s.Raw)
	fs, ps := d.filtros(s)
	for k, f := range fs {
		p := ps[k]
		var err error
		switch f {
		case "FlateDecode", "Fl":
			r, err = lectorFlate(r)
			if err == nil {
				r = conPredictor(r, p, d)
			}
		case "LZWDecode", "LZW":
			early := 1
			if p != nil {
				if v, ok := Int(d.Resolver(p["EarlyChange"])); ok {
					early = v
				}
			}
			if early == 0 {
				r = lzw.NewReader(r, lzw.MSB, 8)
			} else {
				r = newLZW(r)
			}
			r = conPredictor(r, p, d)
		case "ASCIIHexDecode", "AHx":
			r = &hexReader{r: bufio.NewReader(r)}
		case "ASCII85Decode", "A85":
			br := bufio.NewReader(r)
			if m, _ := br.Peek(2); string(m) == "<~" { // la marca con la que empieza en PostScript, que en PDF sobra
				br.Discard(2)
			}
			r = &a85Reader{r: br}
		case "RunLengthDecode", "RL":
			r = &rlReader{r: bufio.NewReader(r)}
		case "Crypt":
		case "DCTDecode", "DCT", "JPXDecode", "CCITTFaxDecode", "CCF", "JBIG2Decode":
			if k != len(fs)-1 {
				return nil, fmt.Errorf("filtro de imagen %s en medio de la cadena", f)
			}
			if k > 0 {
				r = io.LimitReader(r, int64(s.Tope()))
			}
			return r, nil
		default:
			return nil, fmt.Errorf("filtro no soportado: %s", f)
		}
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Tope: lo que se lee, como mucho, de un stream que no es el contenido de una página ni las muestras de una imagen: una
// fuente, una función, un perfil, una imagen comprimida dentro de otro filtro... Uno de 1 MB puede dar 1 GB, que hay que
// guardar entero, y ninguno de verdad se comprime tanto.
func (s *Stream) Tope() int { return max(128<<20, 100*len(s.Raw)) }

// DecodificarAcotado es Decodificar sin pasar de Tope: lo demás se deja.
func DecodificarAcotado(s *Stream, d *Doc) ([]byte, error) {
	if s == nil {
		return nil, errors.New("stream nulo")
	}
	return decodificar(s, d, s.Tope())
}

// Decodificar devuelve los datos del stream con sus filtros aplicados.
func Decodificar(s *Stream, d *Doc) ([]byte, error) { return decodificar(s, d, math.MaxInt) }

// DecodificarHasta es Decodificar sin pasar de tope octetos: lo demás se deja.
func DecodificarHasta(s *Stream, d *Doc, tope int) ([]byte, error) { return decodificar(s, d, tope) }

// soloFlate: si s lleva varios filtros y el último es un FlateDecode sin predictor, quita los demás y da uno igual que solo
// tiene ese, para que lo lea el inflador propio. Si no, s.
func (d *Doc) soloFlate(s *Stream) *Stream {
	fs, ps := d.filtros(s)
	k := len(fs) - 1
	if k < 1 || fs[k] != "FlateDecode" && fs[k] != "Fl" || !sinPredictor(d, ps[k]) {
		return s
	}
	antes := &Stream{Dict: Dict{}, Raw: s.Raw}
	var f, p Array
	for i := range k {
		f = append(f, fs[i])
		p = append(p, ps[i])
	}
	antes.Dict["Filter"], antes.Dict["DecodeParms"] = f, p
	b, err := decodificar(antes, d, s.Tope())
	if err != nil {
		return s
	}
	return &Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Raw: b}
}

// topeFiltros: lo que se saca como mucho de un stream que no lleva solo un FlateDecode.
const topeFiltros = 256 << 20

func decodificar(s *Stream, d *Doc, tope int) ([]byte, error) {
	if s == nil {
		return nil, errors.New("stream nulo")
	}
	s = d.soloFlate(s)
	// Atajo: un único FlateDecode sin predictor, con el inflador propio.
	if fs, ps := d.filtros(s); len(fs) == 1 && (fs[0] == "FlateDecode" || fs[0] == "Fl") && sinPredictor(d, ps[0]) {
		if b, err := inflarRapido(s.Raw, tope); err == nil {
			return b, nil
		}
	}
	var r io.Reader
	var err error
	if d == nil {
		d0 := (*Doc)(nil)
		r, err = d0.Lector(s)
	} else {
		r, err = d.Lector(s)
	}
	if err != nil {
		return nil, err
	}
	if br, ok := r.(*bytes.Reader); ok && br.Len() == len(s.Raw) {
		return s.Raw, nil
	}
	// Varios filtros seguidos multiplican lo que crece cada uno.
	tope = min(tope, max(topeFiltros, 100*len(s.Raw)))
	var buf bytes.Buffer
	buf.Grow(len(s.Raw) * 4)
	_, err = io.Copy(&buf, io.LimitReader(r, int64(tope)))
	if err != nil && buf.Len() == 0 {
		return nil, err
	}
	return buf.Bytes(), nil
}

// lectorFlate acepta streams con cabecera zlib y también deflate a secas. Los errores del final (suma de
// comprobación, datos truncados) se ignoran: los visores dibujan lo que haya.
func lectorFlate(r io.Reader) (io.Reader, error) { return &flatePerezoso{de: r}, nil }

// flatePerezoso no prepara nada hasta la primera lectura: a menudo las muestras se sacan por otro camino más rápido, y
// las tablas y los búferes de este no hacen falta.
type flatePerezoso struct{ de, r io.Reader }

func (f *flatePerezoso) Read(p []byte) (int, error) {
	if f.r == nil {
		f.r = abrirFlate(f.de)
	}
	return f.r.Read(p)
}

func abrirFlate(r io.Reader) io.Reader {
	tam := 1 << 16
	if m, ok := r.(interface{ Len() int }); ok { // ya en memoria
		tam = min(tam, max(m.Len(), 16))
	}
	br := bufio.NewReaderSize(r, tam)
	cab, err := br.Peek(2)
	if err != nil {
		return bytes.NewReader(nil)
	}
	if cab[0]&0x0f == 8 && (uint16(cab[0])<<8|uint16(cab[1]))%31 == 0 {
		zr, err := zlib.NewReader(br)
		if err == nil {
			return &tolerante{r: zr}
		}
	}
	return &tolerante{r: flate.NewReader(br)}
}

// tolerante convierte los errores de datos corruptos en un final de stream.
type tolerante struct{ r io.Reader }

func (t *tolerante) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && err != io.EOF {
		if n > 0 {
			return n, nil
		}
		return 0, io.EOF
	}
	return n, err
}

// ---------------------------------------------------------------- predictores

func conPredictor(r io.Reader, p Dict, d *Doc) io.Reader {
	if p == nil {
		return r
	}
	num := func(k Name, def int) int {
		var o any = p[k]
		if d != nil {
			o = d.Resolver(o)
		}
		if v, ok := Int(o); ok {
			return v
		}
		return def
	}
	pred := num("Predictor", 1)
	if pred < 2 {
		return r
	}
	colores, bpc, cols := num("Colors", 1), num("BitsPerComponent", 8), num("Columns", 1)
	bpp := (colores*bpc + 7) / 8
	fila := (colores*bpc*cols + 7) / 8
	if bpp < 1 || fila < 1 || fila > 1<<28 {
		return r
	}
	if pred == 2 {
		return &tiffPred{r: r, bpp: bpp, fila: make([]byte, fila), bpc: bpc, colores: colores}
	}
	return &pngPred{r: bufio.NewReaderSize(r, 1<<16), bpp: bpp, prev: make([]byte, fila), cur: make([]byte, fila+1), sal: make([]byte, fila)}
}

type pngPred struct {
	r         *bufio.Reader
	bpp       int
	prev, cur []byte // la fila anterior, sin filtro, y la que se lee, con él
	sal       []byte
	pend      []byte
}

func (p *pngPred) Read(out []byte) (int, error) {
	n := 0
	for n < len(out) {
		if len(p.pend) > 0 {
			c := copy(out[n:], p.pend)
			n += c
			p.pend = p.pend[c:]
			continue
		}
		leido, err := io.ReadFull(p.r, p.cur)
		if leido < 2 { // ni una muestra
			if n > 0 {
				return n, nil
			}
			return 0, io.EOF
		}
		if err != nil { // la última fila puede quedarse corta
			clear(p.cur[leido:])
		}
		desfiltrar(p.cur[0], p.sal, p.cur[1:], p.prev, p.bpp)
		p.prev, p.sal = p.sal, p.prev
		p.pend = p.prev[:leido-1]
	}
	return n, nil
}

type tiffPred struct {
	r            io.Reader
	bpp          int
	bpc, colores int
	fila         []byte
	pend         []byte
}

// sumar deshace el predictor 2 de TIFF en la fila: a cada muestra se le suma la del mismo color del píxel de la izquierda.
func (p *tiffPred) sumar() {
	f, n := p.fila, p.colores
	switch p.bpc {
	case 8:
		for i := n; i < len(f); i++ {
			f[i] += f[i-n]
		}
	case 16:
		for i := 2 * n; i+1 < len(f); i += 2 {
			v := binary.BigEndian.Uint16(f[i:]) + binary.BigEndian.Uint16(f[i-2*n:])
			binary.BigEndian.PutUint16(f[i:], v)
		}
	case 1, 2, 4:
		masc := byte(1)<<p.bpc - 1
		por := 8 / p.bpc
		for i := n; i < por*len(f); i++ {
			izq := f[(i-n)/por] >> (8 - p.bpc*((i-n)%por+1))
			d := 8 - p.bpc*(i%por+1)
			v := (f[i/por]>>d + izq) & masc
			f[i/por] = f[i/por]&^(masc<<d) | v<<d
		}
	}
}

func (p *tiffPred) Read(out []byte) (int, error) {
	if len(p.pend) == 0 {
		leido, _ := io.ReadFull(p.r, p.fila)
		if leido == 0 {
			return 0, io.EOF
		}
		clear(p.fila[leido:]) // la última fila puede quedarse corta
		p.sumar()
		p.pend = p.fila[:leido]
	}
	n := copy(out, p.pend)
	p.pend = p.pend[n:]
	return n, nil
}

// ---------------------------------------------------------------- ASCII

type hexReader struct {
	r   *bufio.Reader
	fin bool
}

func (h *hexReader) Read(out []byte) (int, error) {
	n := 0
	alto := -1
	for n < len(out) && !h.fin {
		c, err := h.r.ReadByte()
		if err != nil || c == '>' {
			h.fin = true
			break
		}
		v := hexval(c)
		if v < 0 {
			continue
		}
		if alto < 0 {
			alto = v
		} else {
			out[n] = byte(alto<<4 | v)
			n++
			alto = -1
		}
	}
	if alto >= 0 {
		out[n] = byte(alto << 4)
		n++
	}
	if n == 0 && h.fin {
		return 0, io.EOF
	}
	return n, nil
}

type a85Reader struct {
	r    *bufio.Reader
	pend []byte
	fin  bool
}

func (a *a85Reader) Read(out []byte) (int, error) {
	for len(a.pend) == 0 {
		if a.fin {
			return 0, io.EOF
		}
		var grupo [5]byte
		k := 0
		for k < 5 {
			c, err := a.r.ReadByte()
			if err != nil || c == '~' {
				a.fin = true
				break
			}
			if c == 'z' && k == 0 {
				a.pend = append(a.pend, 0, 0, 0, 0)
				break
			}
			if c < '!' || c > 'u' {
				continue
			}
			grupo[k] = c - '!'
			k++
		}
		if k == 0 {
			continue
		}
		n := k
		for ; k < 5; k++ {
			grupo[k] = 84
		}
		v := uint32(0)
		for _, g := range grupo {
			v = v*85 + uint32(g)
		}
		b := []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
		if n < 5 {
			b = b[:n-1]
		}
		a.pend = append(a.pend, b...)
	}
	c := copy(out, a.pend)
	a.pend = a.pend[c:]
	return c, nil
}

type rlReader struct {
	r    *bufio.Reader
	pend []byte
	fin  bool
}

func (l *rlReader) Read(out []byte) (int, error) {
	for len(l.pend) == 0 {
		if l.fin {
			return 0, io.EOF
		}
		c, err := l.r.ReadByte()
		if err != nil || c == 128 {
			l.fin = true
			continue
		}
		if c < 128 {
			b := make([]byte, int(c)+1)
			n, _ := io.ReadFull(l.r, b)
			l.pend = b[:n]
		} else {
			v, err := l.r.ReadByte()
			if err != nil {
				continue
			}
			l.pend = bytes.Repeat([]byte{v}, 257-int(c))
		}
	}
	c := copy(out, l.pend)
	l.pend = l.pend[c:]
	return c, nil
}

// ---------------------------------------------------------------- LZW con EarlyChange 1 (el de los PDF)

type lzwReader struct {
	r     *bufio.Reader
	bits  uint32
	nbits uint
	tabla [][]byte
	ancho uint
	prev  []byte
	pend  []byte
	fin   bool
}

func newLZW(r io.Reader) *lzwReader {
	l := &lzwReader{r: bufio.NewReader(r)}
	l.reiniciar()
	return l
}

func (l *lzwReader) reiniciar() {
	l.tabla = l.tabla[:0]
	for i := 0; i < 256; i++ {
		l.tabla = append(l.tabla, []byte{byte(i)})
	}
	l.tabla = append(l.tabla, nil, nil) // 256 clear, 257 EOD
	l.ancho = 9
	l.prev = nil
}

func (l *lzwReader) Read(out []byte) (int, error) {
	for len(l.pend) == 0 {
		if l.fin {
			return 0, io.EOF
		}
		for l.nbits < l.ancho {
			c, err := l.r.ReadByte()
			if err != nil {
				l.fin = true
				break
			}
			l.bits = l.bits<<8 | uint32(c)
			l.nbits += 8
		}
		if l.fin {
			continue
		}
		code := int(l.bits>>(l.nbits-l.ancho)) & (1<<l.ancho - 1)
		l.nbits -= l.ancho
		switch {
		case code == 256:
			l.reiniciar()
			continue
		case code == 257:
			l.fin = true
			continue
		}
		var ent []byte
		if code < len(l.tabla) && l.tabla[code] != nil {
			ent = l.tabla[code]
		} else if code == len(l.tabla) && l.prev != nil {
			ent = append(append([]byte{}, l.prev...), l.prev[0])
		} else {
			l.fin = true
			continue
		}
		if l.prev != nil && len(l.tabla) < 4096 {
			nueva := append(append(make([]byte, 0, len(l.prev)+1), l.prev...), ent[0])
			l.tabla = append(l.tabla, nueva)
		}
		l.prev = ent
		switch len(l.tabla) + 1 {
		case 512:
			l.ancho = 10
		case 1024:
			l.ancho = 11
		case 2048:
			l.ancho = 12
		}
		l.pend = ent
	}
	c := copy(out, l.pend)
	l.pend = l.pend[c:]
	return c, nil
}

func sinPredictor(d *Doc, p Dict) bool {
	if p == nil {
		return true
	}
	pr, ok := Int(d.Resolver(p["Predictor"]))
	return !ok || pr <= 1
}
