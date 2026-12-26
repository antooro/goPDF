// Package jpx lee imágenes JPEG 2000 (ISO 15444-1): ficheros JP2/JPX o el flujo de código suelto, como los que
// lleva el filtro JPXDecode de un PDF.
package jpx

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Espacios de color que puede declarar un JP2 (los enumerados del anexo I y de la parte 2).
const (
	ColorDesconocido = 0
	ColorCMYK        = 12
	ColorRGB         = 16
	ColorGris        = 17
	ColorYCC         = 18
)

// Topes: por encima no se intenta (un fichero de cien bytes puede declarar 2^32 x 2^32).
const (
	maxMuestras = 1 << 27
	maxBloques  = 1 << 22
	maxVistas   = 1 << 24 // distritos recorridos en una tesela, sumando todas sus progresiones
)

var errMal = errors.New("jpx: fichero mal formado")

// Plano son las muestras de un componente.
type Plano struct {
	W, H     int
	Bits     int
	Signo    bool
	V        []int32
	dx, dy   int
	ox0, oy0 int
}

type Paleta struct {
	N       int // columnas
	Bits    []int
	Valores []int32 // por filas
	// Por canal: componente del que sale y columna de la paleta (-1: directo).
	Comp, Col []int
}

type Canal struct {
	Indice, Tipo, Asoc int // Tipo: 0 color, 1 opacidad, 2 opacidad premultiplicada
}

// Imagen es un JPEG 2000 con la cabecera ya leída.
type Imagen struct {
	W, H     int
	Color    int
	Paleta   *Paleta
	Canales  []Canal
	comps    []infoComp
	x0, y0   int
	x1, y1   int
	tw, th   int
	tx, ty   int
	par      parametros
	teselas  []*tesela
	ppm      []byte
	hayPPM   bool
	anchoTes int
}

type infoComp struct {
	bits   int
	signo  bool
	dx, dy int
}

type cuanto struct {
	estilo, guarda int
	exp            []uint8
	mant           []uint16
}

type parComp struct {
	niveles    int
	xcb, ycb   uint
	estilo     int
	reversible bool
	pp         []byte // tamaños de distrito, si los hay
	q          cuanto
	roi        int
	coc, qcc   bool // puestos para este componente en particular
}

type parametros struct {
	orden, capas int
	mct          bool
	c            []parComp
	progs        []progresion
	hayCOD       bool
	hayQCD       bool
}

func (p *parametros) copia() parametros {
	q := *p
	q.c = append([]parComp(nil), p.c...)
	for i := range q.c {
		q.c[i].coc, q.c[i].qcc = false, false
	}
	return q
}

type compTesela struct {
	x0, y0, x1, y1 int
	dx, dy         int
	par            *parComp
	res            []resolucion
	// Coeficientes hasta la resolución pedida; uno de los dos.
	w, h int
	ent  []int32
	flo  []float32
}

type tesela struct {
	x0, y0, x1, y1 int
	par            parametros
	capas          int
	progs          []progresion
	datos          []byte
	partes         [][]byte
	ppt            map[int][]byte
	cabeceras      []byte
	vistas         int
	comp           []compTesela
}

func be16(b []byte) int { return int(binary.BigEndian.Uint16(b)) }

// be32: en 32 bits, con un tope que deja sumar dos sin pasarse.
func be32(b []byte) int {
	v := binary.BigEndian.Uint32(b)
	if math.MaxInt == math.MaxInt32 {
		v = min(v, math.MaxInt32/2)
	}
	return int(v)
}

func techo(a, b int) int { return (a + b - 1) / b }
func techo2(a int, n uint) int {
	return (a + 1<<n - 1) >> n
}

// Abrir lee las cabeceras de b.
func Abrir(b []byte) (im *Imagen, err error) {
	defer func() {
		if r := recover(); r != nil {
			im, err = nil, fmt.Errorf("jpx: %v", r)
		}
	}()
	im = &Imagen{}
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0x4F {
		return im, im.flujo(b)
	}
	cod := im.cajas(b, 0)
	if cod == nil {
		// Sin cajas legibles: se busca el principio del flujo (SOC y SIZ seguidos).
		for i := 0; i+3 < len(b); i++ {
			if b[i] == 0xFF && b[i+1] == 0x4F && b[i+2] == 0xFF && b[i+3] == 0x51 {
				cod = b[i:]
				break
			}
		}
	}
	if cod == nil {
		return nil, errMal
	}
	return im, im.flujo(cod)
}

// cajas recorre las del formato JP2 y devuelve el flujo de código.
func (im *Imagen) cajas(b []byte, hondo int) (cod []byte) {
	for len(b) >= 8 && hondo < 4 {
		n, tipo, cab := be32(b), string(b[4:8]), 8
		if n == 1 && len(b) >= 16 {
			n, cab = int(binary.BigEndian.Uint64(b[8:])), 16
		}
		if n == 0 || n > len(b) {
			n = len(b)
		}
		if n < cab {
			return cod
		}
		d := b[cab:n]
		b = b[n:]
		switch tipo {
		case "jp2h":
			im.cajas(d, hondo+1)
		case "colr":
			if len(d) >= 7 && d[0] == 1 && im.Color == 0 {
				im.Color = be32(d[3:])
			}
		case "pclr":
			im.paleta(d)
		case "cmap":
			if p := im.Paleta; p != nil {
				for ; len(d) >= 4; d = d[4:] {
					col := -1
					if d[2] == 1 {
						col = int(d[3])
					}
					p.Comp, p.Col = append(p.Comp, be16(d)), append(p.Col, col)
				}
			}
		case "cdef":
			if len(d) >= 2 {
				for d = d[2:]; len(d) >= 6; d = d[6:] {
					im.Canales = append(im.Canales, Canal{be16(d), be16(d[2:]), be16(d[4:])})
				}
			}
		case "jp2c":
			if cod == nil {
				cod = d
			}
		}
	}
	return cod
}

func (im *Imagen) paleta(d []byte) {
	if len(d) < 3 {
		return
	}
	ne, nc := be16(d), int(d[2])
	if d = d[3:]; ne == 0 || ne > 1024 || nc == 0 || len(d) < nc {
		return
	}
	p := &Paleta{N: nc}
	for _, b := range d[:nc] {
		p.Bits = append(p.Bits, int(b&0x7F)+1)
	}
	d = d[nc:]
	for i := 0; i < ne*nc; i++ {
		n := (p.Bits[i%nc] + 7) / 8
		if len(d) < n {
			return
		}
		v := int32(0)
		for _, b := range d[:n] {
			v = v<<8 | int32(b)
		}
		p.Valores = append(p.Valores, v)
		d = d[n:]
	}
	im.Paleta = p
}

// flujo lee las cabeceras del flujo de código (anexo A) y reparte los datos por teselas.
func (im *Imagen) flujo(b []byte) error {
	ppm := map[int][]byte{}
	i := 2
	for {
		if i+4 > len(b) || b[i] != 0xFF {
			return errMal
		}
		m := b[i+1]
		if m == 0x90 || m == 0xD9 {
			break
		}
		n := be16(b[i+2:])
		if n < 2 || i+2+n > len(b) {
			return errMal
		}
		d := b[i+4 : i+2+n]
		if m == 0x51 {
			if err := im.siz(d); err != nil {
				return err
			}
		} else if im.comps == nil {
			return errMal
		} else if m == 0x60 && len(d) > 0 {
			ppm[int(d[0])] = d[1:]
			im.hayPPM = true
		} else if err := im.par.marca(m, d); err != nil {
			return err
		}
		i += 2 + n
	}
	if im.comps == nil || !im.par.hayCOD || !im.par.hayQCD {
		return errMal
	}
	im.ppm = juntar(ppm)
	for i+12 <= len(b) && b[i] == 0xFF && b[i+1] == 0x90 {
		num, largo := be16(b[i+4:]), be32(b[i+6:])
		fin := i + largo
		if largo < 14 || fin > len(b) {
			fin = len(b)
		}
		if num >= len(im.teselas) {
			return nil
		}
		t := im.teselas[num]
		if t == nil {
			t = &tesela{par: im.par.copia()}
			im.teselas[num] = t
		}
		j := i + 12
		for j+2 <= fin && !(b[j] == 0xFF && b[j+1] == 0x93) {
			if j+4 > fin || b[j] != 0xFF {
				return nil
			}
			n := be16(b[j+2:])
			if n < 2 || j+2+n > fin {
				return nil
			}
			d := b[j+4 : j+2+n]
			if b[j+1] == 0x61 && len(d) > 0 {
				if t.ppt == nil {
					t.ppt = map[int][]byte{}
				}
				t.ppt[int(d[0])] = d[1:]
			} else if err := t.par.marca(b[j+1], d); err != nil {
				return nil
			}
			j += 2 + n
		}
		if j+2 > fin {
			return nil
		}
		t.partes = append(t.partes, b[j+2:fin])
		if im.hayPPM && len(im.ppm) >= 4 {
			n := min(be32(im.ppm), len(im.ppm)-4)
			t.cabeceras = append(t.cabeceras, im.ppm[4:4+n]...)
			im.ppm = im.ppm[4+n:]
		}
		i = fin
	}
	return nil
}

func juntar(m map[int][]byte) (r []byte) {
	var ks []int
	for k := range m {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	for _, k := range ks {
		r = append(r, m[k]...)
	}
	return r
}

func (im *Imagen) siz(d []byte) error {
	if len(d) < 36 {
		return errMal
	}
	im.x1, im.y1, im.x0, im.y0 = be32(d[2:]), be32(d[6:]), be32(d[10:]), be32(d[14:])
	im.tw, im.th, im.tx, im.ty = be32(d[18:]), be32(d[22:]), be32(d[26:]), be32(d[30:])
	nc := be16(d[34:])
	if len(d) < 36+3*nc || nc == 0 || im.x1 <= im.x0 || im.y1 <= im.y0 || im.tw == 0 || im.th == 0 ||
		im.tx > im.x0 || im.ty > im.y0 || im.tx+im.tw <= im.x0 || im.ty+im.th <= im.y0 {
		return errMal
	}
	im.comps = nil
	for c := 0; c < nc; c++ {
		q := d[36+3*c:]
		ic := infoComp{bits: int(q[0]&0x7F) + 1, signo: q[0]&0x80 != 0, dx: int(q[1]), dy: int(q[2])}
		if ic.dx == 0 || ic.dy == 0 || ic.bits > 31 {
			return errMal
		}
		im.comps = append(im.comps, ic)
	}
	im.W, im.H = im.x1-im.x0, im.y1-im.y0
	im.anchoTes = techo(im.x1-im.tx, im.tw)
	n := im.anchoTes * techo(im.y1-im.ty, im.th)
	if n > 65535 {
		return errMal
	}
	im.teselas = make([]*tesela, n)
	im.par.c = make([]parComp, nc)
	return nil
}

// marca aplica una de las que fijan parámetros; las demás no importan.
func (p *parametros) marca(m byte, d []byte) error {
	idx := func() (int, []byte) {
		if len(p.c) > 256 {
			return be16(d), d[2:]
		}
		return int(d[0]), d[1:]
	}
	switch m {
	case 0x52: // COD
		if len(d) < 10 {
			return errMal
		}
		p.orden, p.capas, p.mct, p.hayCOD = int(d[1]), be16(d[2:]), d[4] != 0, true
		var n parComp
		if err := n.codificacion(d[5:], d[0]&1 != 0); err != nil {
			return err
		}
		for i := range p.c {
			if c := &p.c[i]; !c.coc {
				c.niveles, c.xcb, c.ycb, c.estilo, c.reversible, c.pp = n.niveles, n.xcb, n.ycb, n.estilo, n.reversible, n.pp
			}
		}
	case 0x53: // COC
		if len(d) < 8 {
			return errMal
		}
		i, r := idx()
		if i >= len(p.c) {
			return nil
		}
		p.c[i].coc = true
		return p.c[i].codificacion(r[1:], r[0]&1 != 0)
	case 0x5C: // QCD
		q, err := leerCuanto(d)
		if err != nil {
			return err
		}
		p.hayQCD = true
		for i := range p.c {
			if !p.c[i].qcc {
				p.c[i].q = q
			}
		}
	case 0x5D: // QCC
		if len(d) < 3 {
			return errMal
		}
		i, r := idx()
		q, err := leerCuanto(r)
		if err != nil {
			return err
		}
		if i < len(p.c) {
			p.c[i].q, p.c[i].qcc = q, true
		}
	case 0x5E: // RGN
		if len(d) < 3 {
			return errMal
		}
		if i, r := idx(); i < len(p.c) && len(r) >= 2 {
			p.c[i].roi = int(r[1])
		}
	case 0x5F: // POC
		n := 7
		if len(p.c) > 256 {
			n = 9
		}
		for ; len(d) >= n; d = d[n:] {
			var g progresion
			if n == 7 {
				g = progresion{int(d[0]), int(d[1]), be16(d[2:]), int(d[4]), int(d[5]), int(d[6])}
				if g.c1 == 0 {
					g.c1 = 256
				}
			} else {
				g = progresion{int(d[0]), be16(d[1:]), be16(d[3:]), int(d[5]), be16(d[6:]), int(d[8])}
				if g.c1 == 0 {
					g.c1 = 16384
				}
			}
			p.progs = append(p.progs, g)
		}
	}
	return nil
}

func (c *parComp) codificacion(d []byte, conPP bool) error {
	if len(d) < 5 {
		return errMal
	}
	c.niveles, c.xcb, c.ycb = int(d[0]), uint(d[1]&15)+2, uint(d[2]&15)+2
	c.estilo, c.reversible, c.pp = int(d[3]), d[4] == 1, nil
	if c.niveles > 32 || c.xcb > 10 || c.ycb > 10 || c.xcb+c.ycb > 12 {
		return errMal
	}
	if conPP {
		if len(d) < 6+c.niveles {
			return errMal
		}
		c.pp = d[5 : 6+c.niveles]
	}
	return nil
}

func leerCuanto(d []byte) (q cuanto, err error) {
	if len(d) < 2 {
		return q, errMal
	}
	q.estilo, q.guarda = int(d[0]&31), int(d[0]>>5)
	d = d[1:]
	if q.estilo == 0 {
		for _, b := range d {
			q.exp, q.mant = append(q.exp, b>>3), append(q.mant, 0)
		}
		return q, nil
	}
	for ; len(d) >= 2; d = d[2:] {
		v := be16(d)
		q.exp, q.mant = append(q.exp, uint8(v>>11)), append(q.mant, uint16(v&0x7FF))
	}
	if len(q.exp) == 0 {
		return q, errMal
	}
	return q, nil
}

// Niveles que se pueden saltar: cada uno divide el tamaño por dos.
func (im *Imagen) Niveles() int {
	n := 32
	for _, t := range im.teselas {
		if t != nil {
			for i := range t.par.c {
				n = min(n, t.par.c[i].niveles)
			}
		}
	}
	return n
}

// Cabe dice si la imagen, saltándose reducir niveles, no pasa del tope de muestras.
func (im *Imagen) Cabe(reducir int) bool {
	k := 1 << uint(reducir)
	return techo(im.W, k) <= maxMuestras/len(im.comps)/techo(im.H, k)
}

// repartir ejecuta f(i) para i en [0, n) entre todos los núcleos. Si alguno falla, devuelve el error.
func repartir(n int, f func(i int)) error {
	var sig atomic.Int64
	var wg sync.WaitGroup
	var mal atomic.Value
	for range min(n, nucleos) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					mal.Store(fmt.Errorf("jpx: %v", r))
				}
			}()
			for {
				i := int(sig.Add(1)) - 1
				if i >= n {
					return
				}
				f(i)
			}
		}()
	}
	wg.Wait()
	if e, ok := mal.Load().(error); ok {
		return e
	}
	return nil
}

// enTrozos reparte [0, n) en tramos seguidos entre los núcleos.
func enTrozos(n int, f func(a, b int)) {
	k := min(n, 4*nucleos)
	if n < 64 {
		f(0, n)
		return
	}
	if err := repartir(k, func(i int) { f(i*n/k, (i+1)*n/k) }); err != nil {
		panic(err)
	}
}

// Decodificar devuelve los planos de los componentes, saltándose los reducir niveles más finos. Solo se puede llamar
// una vez. Con datos cortados o estropeados devuelve lo que haya podido leer.
func (im *Imagen) Decodificar(reducir int) (planos []Plano, err error) {
	defer func() {
		if r := recover(); r != nil {
			planos, err = nil, fmt.Errorf("jpx: %v", r)
		}
	}()
	reducir = max(0, min(reducir, im.Niveles()))
	red := uint(reducir)
	total := 0
	for _, c := range im.comps {
		p := Plano{Bits: c.bits, Signo: c.signo, dx: c.dx, dy: c.dy}
		p.ox0, p.oy0 = techo2(techo(im.x0, c.dx), red), techo2(techo(im.y0, c.dy), red)
		p.W, p.H = techo2(techo(im.x1, c.dx), red)-p.ox0, techo2(techo(im.y1, c.dy), red)-p.oy0
		if p.W <= 0 || p.H <= 0 {
			return nil, errMal
		}
		if p.W > maxMuestras/p.H {
			return nil, errors.New("jpx: imagen demasiado grande")
		}
		if total += p.W * p.H; total > maxMuestras {
			return nil, errors.New("jpx: imagen demasiado grande")
		}
		planos = append(planos, p)
	}
	type tarea struct {
		tc *compTesela
		r  int
		bn *banda
		b  *bloque
	}
	piscina := sync.Pool{New: func() any { return new(descodificador) }}
	bloques := 0
	// Las teselas, por tandas: mientras se hacen ocupan tanto como la imagen entera.
	for ini := 0; ini < len(im.teselas); {
		var tareas []tarea
		fin, muestras := ini, 0
		for ; fin < len(im.teselas) && muestras < muestrasTanda; fin++ {
			t := im.teselas[fin]
			if t == nil {
				continue
			}
			if err := im.montar(t, fin, &bloques); err != nil {
				im.teselas[fin] = nil
				continue
			}
			t.leerPaquetes()
			for c := range t.comp {
				tc := &t.comp[c]
				hasta := len(tc.res) - 1 - reducir
				rs := &tc.res[hasta]
				tc.w, tc.h = rs.x1-rs.x0, rs.y1-rs.y0
				muestras += tc.w * tc.h
				if tc.par.reversible {
					tc.ent = make([]int32, tc.w*tc.h)
				} else {
					tc.flo = make([]float32, tc.w*tc.h)
				}
				for r := 0; r <= hasta; r++ {
					for k := range tc.res[r].bandas {
						bn := &tc.res[r].bandas[k]
						for d := range bn.dist {
							for j := range bn.dist[d].bloques {
								if b := &bn.dist[d].bloques[j]; len(b.segs) > 0 {
									tareas = append(tareas, tarea{tc, r, bn, b})
								}
							}
						}
					}
				}
			}
		}
		if err := repartir(len(tareas), func(i int) {
			q := &tareas[i]
			t := piscina.Get().(*descodificador)
			q.tc.colocar(t, q.r, q.bn, q.b)
			piscina.Put(t)
		}); err != nil {
			return nil, err
		}
		for i, t := range im.teselas[ini:fin] {
			if t == nil {
				continue
			}
			for c := range t.comp {
				t.comp[c].sintetizar(reducir)
			}
			if t.par.mct && len(t.comp) >= 3 {
				t.mezclar()
			}
			for c := range t.comp {
				t.comp[c].volcar(&planos[c], reducir)
			}
			im.teselas[ini+i] = nil
		}
		ini = fin
	}
	for c := range planos {
		planos[c].reservar()
	}
	return planos, nil
}

// muestrasTanda: las que se descodifican a la vez, si hay varias teselas.
const muestrasTanda = 4 << 20

func (p *Plano) reservar() {
	if p.V == nil {
		p.V = make([]int32, p.W*p.H)
	}
}

// montar calcula la geometría de la tesela: resoluciones, bandas, distritos y bloques (B.3 a B.7).
func (im *Imagen) montar(t *tesela, num int, bloques *int) error {
	p, q := num%im.anchoTes, num/im.anchoTes
	t.x0, t.y0 = max(im.tx+p*im.tw, im.x0), max(im.ty+q*im.th, im.y0)
	t.x1, t.y1 = min(im.tx+(p+1)*im.tw, im.x1), min(im.ty+(q+1)*im.th, im.y1)
	t.capas = t.par.capas
	t.progs = t.par.progs
	if len(t.progs) == 0 {
		t.progs = []progresion{{0, 0, t.capas, 33, len(im.comps), t.par.orden}}
	}
	if len(t.partes) == 1 {
		t.datos = t.partes[0]
	} else {
		for _, d := range t.partes {
			t.datos = append(t.datos, d...)
		}
	}
	if t.ppt != nil {
		t.cabeceras = juntar(t.ppt)
	}
	if (t.ppt != nil || im.hayPPM) && t.cabeceras == nil {
		t.cabeceras = []byte{}
	}
	t.comp = make([]compTesela, len(im.comps))
	for c := range t.comp {
		tc, ic := &t.comp[c], &im.comps[c]
		tc.dx, tc.dy, tc.par = ic.dx, ic.dy, &t.par.c[c]
		tc.x0, tc.y0, tc.x1, tc.y1 = techo(t.x0, ic.dx), techo(t.y0, ic.dy), techo(t.x1, ic.dx), techo(t.y1, ic.dy)
		nl := tc.par.niveles
		tc.res = make([]resolucion, nl+1)
		for r := range tc.res {
			rs := &tc.res[r]
			n := uint(nl - r)
			rs.x0, rs.y0, rs.x1, rs.y1 = techo2(tc.x0, n), techo2(tc.y0, n), techo2(tc.x1, n), techo2(tc.y1, n)
			rs.ppx, rs.ppy = 15, 15
			if tc.par.pp != nil {
				rs.ppx, rs.ppy = uint(tc.par.pp[r]&15), uint(tc.par.pp[r]>>4)
			}
			if rs.x1 > rs.x0 && rs.y1 > rs.y0 {
				rs.pw = techo2(rs.x1, rs.ppx) - rs.x0>>rs.ppx
				rs.ph = techo2(rs.y1, rs.ppy) - rs.y0>>rs.ppy
			}
			if *bloques += rs.pw * rs.ph; *bloques > maxBloques || rs.pw > maxBloques || rs.ph > maxBloques {
				return errMal
			}
			rs.capa = make([]int32, rs.pw*rs.ph)
			tipos := []int{bandaLL}
			menos := uint(0)
			if r > 0 {
				tipos = []int{bandaHL, bandaLH, bandaHH}
				menos = 1
				if rs.ppx == 0 || rs.ppy == 0 {
					return errMal
				}
			}
			for k, tipo := range tipos {
				bn := banda{tipo: tipo}
				nb := n + menos
				xo, yo := 0, 0
				if r > 0 {
					xo, yo = tipo&1<<(nb-1), tipo>>1<<(nb-1)
				}
				f := func(v, o int) int { return max(0, techo2(v-o, nb)) }
				bn.x0, bn.y0, bn.x1, bn.y1 = f(tc.x0, xo), f(tc.y0, yo), f(tc.x1, xo), f(tc.y1, yo)
				if err := bn.cuantizar(&tc.par.q, r, max(0, 3*(r-1)+1+k)*min(r, 1), ic.bits, tc.par.reversible); err != nil {
					return err
				}
				if err := bn.repartirBloques(rs, menos, tc.par, bloques); err != nil {
					return err
				}
				rs.bandas = append(rs.bandas, bn)
			}
		}
	}
	return nil
}

// cuantizar fija los planos de bits y el paso de la banda i (E.1).
func (bn *banda) cuantizar(q *cuanto, r, i, bits int, reversible bool) error {
	var e, m int
	switch {
	case q.estilo == 1:
		e, m = int(q.exp[0])-max(0, r-1), int(q.mant[0])
	case i < len(q.exp):
		e, m = int(q.exp[i]), int(q.mant[i])
	default:
		return errMal
	}
	bn.planos = q.guarda + e - 1
	gan := [4]int{0, 1, 1, 2}[bn.tipo]
	bn.delta = 1
	if !reversible && q.estilo != 0 {
		bn.delta = float32(math.Ldexp(1+float64(m)/2048, bits+gan-e))
	}
	return nil
}

func (bn *banda) repartirBloques(rs *resolucion, menos uint, par *parComp, bloques *int) error {
	bn.dist = make([]distrito, rs.pw*rs.ph)
	ppx, ppy := rs.ppx-menos, rs.ppy-menos
	xcb, ycb := min(par.xcb, ppx), min(par.ycb, ppy)
	for k := range bn.dist {
		d := &bn.dist[k]
		px, py := rs.x0>>rs.ppx+k%rs.pw, rs.y0>>rs.ppy+k/rs.pw
		x0, x1 := max(bn.x0, px<<ppx), min(bn.x1, (px+1)<<ppx)
		y0, y1 := max(bn.y0, py<<ppy), min(bn.y1, (py+1)<<ppy)
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		cx, cy := x0>>xcb, y0>>ycb
		d.bw, d.bh = techo2(x1, xcb)-cx, techo2(y1, ycb)-cy
		if *bloques += d.bw * d.bh; *bloques > maxBloques {
			return errMal
		}
		d.bloques = make([]bloque, d.bw*d.bh)
		for j := range d.bloques {
			bx, by := cx+j%d.bw, cy+j/d.bw
			d.bloques[j] = bloque{x0: int32(max(x0, bx<<xcb)), y0: int32(max(y0, by<<ycb)),
				x1: int32(min(x1, (bx+1)<<xcb)), y1: int32(min(y1, (by+1)<<ycb))}
		}
		d.inc.hacer(d.bw, d.bh)
		d.cer.hacer(d.bw, d.bh)
	}
	return nil
}

// colocar decodifica un bloque y deja sus coeficientes en su sitio del plano de la tesela.
func (tc *compTesela) colocar(t *descodificador, r int, bn *banda, b *bloque) {
	planos := bn.planos + tc.par.roi
	if planos-int(b.ceros) > 30 || planos <= int(b.ceros) {
		return
	}
	t.bloque(b, bn.tipo, planos, tc.par.estilo)
	if s := tc.par.roi; s > 0 {
		for i, v := range t.v {
			if a := max(v, -v); a >= 2<<s {
				a >>= s
				if v < 0 {
					a = -a
				}
				t.v[i] = a
			}
		}
	}
	x, y := int(b.x0)-bn.x0, int(b.y0)-bn.y0
	if r > 0 {
		pr := &tc.res[r-1]
		if bn.tipo&1 != 0 {
			x += pr.x1 - pr.x0
		}
		if bn.tipo&2 != 0 {
			y += pr.y1 - pr.y0
		}
	}
	for j := 0; j < t.h; j++ {
		f := t.v[j*t.w : (j+1)*t.w]
		i := (y+j)*tc.w + x
		if tc.ent != nil {
			o := tc.ent[i : i+t.w]
			for k, v := range f {
				o[k] = v / 2
			}
		} else {
			o := tc.flo[i : i+t.w]
			for k, v := range f {
				o[k] = float32(v) * 0.5 * bn.delta
			}
		}
	}
}

func (tc *compTesela) sintetizar(reducir int) {
	for r := 1; r < len(tc.res)-reducir; r++ {
		rs := &tc.res[r]
		w, h := rs.x1-rs.x0, rs.y1-rs.y0
		if w <= 0 || h <= 0 {
			continue
		}
		if tc.ent != nil {
			inversa53(tc.ent, tc.w, w, h, rs.x0&1, rs.y0&1, enTrozos)
		} else {
			inversa97(tc.flo, tc.w, w, h, rs.x0&1, rs.y0&1, enTrozos)
		}
	}
}

// mezclar deshace la transformación de color de los tres primeros componentes (anexo G).
func (t *tesela) mezclar() {
	a, b, c := &t.comp[0], &t.comp[1], &t.comp[2]
	if a.ent != nil && len(b.ent) == len(a.ent) && len(c.ent) == len(a.ent) {
		enTrozos(len(a.ent), func(i, j int) {
			for ; i < j; i++ {
				y, u, v := a.ent[i], b.ent[i], c.ent[i]
				g := y - (u+v)>>2
				a.ent[i], b.ent[i], c.ent[i] = v+g, g, u+g
			}
		})
	} else if a.flo != nil && len(b.flo) == len(a.flo) && len(c.flo) == len(a.flo) {
		enTrozos(len(a.flo), func(i, j int) {
			for ; i < j; i++ {
				y, u, v := a.flo[i], b.flo[i], c.flo[i]
				a.flo[i], b.flo[i], c.flo[i] = y+1.402*v, y-0.344136*u-0.714136*v, y+1.772*u
			}
		})
	}
}

// volcar copia la tesela al plano, con el desplazamiento de nivel y los topes del componente.
func (tc *compTesela) volcar(p *Plano, reducir int) {
	rs := &tc.res[len(tc.res)-1-reducir]
	x, y := rs.x0-p.ox0, rs.y0-p.oy0
	lo, hi, mas := int32(0), int32(1)<<uint(p.Bits)-1, int32(1)<<uint(p.Bits-1)
	if p.Bits >= 31 {
		hi = math.MaxInt32
	}
	if p.Signo {
		lo, hi, mas = -mas, mas-1, 0
	}
	if p.V == nil && x == 0 && y == 0 && tc.w == p.W && tc.h == p.H {
		// Es la única: el plano se hace encima de ella, muestra a muestra.
		if p.V = tc.ent; tc.ent == nil {
			p.V = unsafe.Slice((*int32)(unsafe.Pointer(unsafe.SliceData(tc.flo))), len(tc.flo))
		}
	}
	p.reservar()
	enTrozos(tc.h, func(a, b int) {
		for j := a; j < b; j++ {
			o := p.V[(y+j)*p.W+x : (y+j)*p.W+x+tc.w]
			if tc.ent != nil {
				for i, v := range tc.ent[j*tc.w : (j+1)*tc.w] {
					o[i] = max(lo, min(v+mas, hi))
				}
			} else {
				for i, v := range tc.flo[j*tc.w : (j+1)*tc.w] {
					o[i] = int32(max(float64(lo), min(math.RoundToEven(float64(v))+float64(mas), float64(hi))))
				}
			}
		}
	})
}
