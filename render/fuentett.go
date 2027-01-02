package render

import (
	"encoding/binary"
	"math"
	"slices"
	"sort"
	"sync/atomic"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Fuentes TrueType incrustadas. Quien hace un PDF suele recortarlas a los glifos que usa y quitarles las
// tablas que PDF no pide (ISO 32000-1, 9.9: sin cmap, post, name ni OS/2), con las demás sin alinear o con
// algún byte de más. sfnt, pensado para fuentes instaladas, las rechaza enteras: cuando pasa, se rehace el
// envoltorio con las tablas que hacen falta, sin tocar los contornos.

// tablasTT son las tablas de una fuente sfnt; las que se salen del fichero, recortadas.
type tablasTT map[string][]byte

func leerTablasTT(b []byte) tablasTT {
	if len(b) < 12 {
		return nil
	}
	dir := 0
	if string(b[:4]) == "ttcf" && len(b) >= 16 { // colección: la primera fuente
		if dir = int(binary.BigEndian.Uint32(b[12:])); dir < 0 || dir+12 > len(b) {
			return nil
		}
	}
	n := int(binary.BigEndian.Uint16(b[dir+4:]))
	t := tablasTT{}
	for i := 0; i < n && dir+28+16*i <= len(b); i++ {
		e := b[dir+12+16*i:]
		o, l := uint64(binary.BigEndian.Uint32(e[8:])), uint64(binary.BigEndian.Uint32(e[12:]))
		if o >= uint64(len(b)) {
			continue
		}
		nombre := string(e[:4])
		if _, ya := t[nombre]; !ya {
			t[nombre] = b[o:min(o+l, uint64(len(b)))]
		}
	}
	return t
}

// abrirTrueType lee una fuente sfnt incrustada, rehaciéndola si hace falta. Devuelve también sus cmap.
func abrirTrueType(b []byte, pasos *atomic.Int64) (*sfnt.Font, *cmapsTT) {
	f, err := sfnt.Parse(b)
	t := leerTablasTT(b)
	cmaps := leerCmapsTT(t["cmap"])
	if h := t.montar(pasos); h != nil {
		if r := rehacerTT(h, true); r != nil {
			if f, err := sfnt.Parse(r); err == nil {
				cmaps.tt, cmaps.montada = h, true
				return f, cmaps
			}
		}
	}
	cmaps.tt = t
	if err == nil && f.NumGlyphs() > 0 {
		return f, cmaps
	}
	if t["glyf"] == nil || t["loca"] == nil {
		return nil, nil
	}
	// Primero con su cmap y su post; si alguna es lo que falla (o faltan), con otras vacías.
	for _, propias := range []bool{true, false} {
		if r := rehacerTT(t, propias); r != nil {
			if f, err := sfnt.Parse(r); err == nil {
				return f, cmaps
			}
		}
	}
	return nil, nil
}

// deTamano copia b recortada o alargada con ceros a n bytes.
func deTamano(b []byte, n int) []byte {
	r := make([]byte, n)
	copy(r, b)
	return r
}

// rehacerTT escribe una fuente con las tablas de t alineadas y del tamaño exacto que les toca.
func rehacerTT(t tablasTT, propias bool) []byte {
	be := binary.BigEndian
	if len(t["head"]) < 52 || len(t["maxp"]) < 6 {
		return nil
	}
	head, maxp := deTamano(t["head"], 54), deTamano(t["maxp"], 32)
	ng := int(be.Uint16(maxp[4:]))
	largo := be.Uint16(head[50:]) != 0
	if !largo && len(t["loca"]) >= 4*(ng+1) { // dice que es corta, pero mide lo que una larga
		largo = true
	}
	// loca: ng+1 posiciones crecientes y dentro de glyf. Si vienen menos, los glifos que faltan, vacíos.
	loca := make([]byte, 4*(ng+1))
	glyf := t["glyf"]
	if largo && len(t["loca"]) >= 4*(ng+1) {
		glyf, t["loca"] = ordenarGlifos(glyf, t["loca"][:4*(ng+1)])
		t["glyf"] = glyf // van juntas: puede haber una segunda vuelta
	}
	ant := uint32(0)
	for i := 0; i <= ng; i++ {
		v := ant
		if l := t["loca"]; largo && 4*i+4 <= len(l) {
			v = be.Uint32(l[4*i:])
		} else if !largo && 2*i+2 <= len(l) {
			v = 2 * uint32(be.Uint16(l[2*i:]))
		}
		v = max(ant, min(v, uint32(len(glyf))))
		be.PutUint32(loca[4*i:], v)
		ant = v
	}
	be.PutUint16(head[50:], 1)
	hhea := deTamano(t["hhea"], 36)
	nm := min(int(be.Uint16(hhea[34:])), ng, len(t["hmtx"])/4)
	hmtx := t["hmtx"]
	if nm == 0 { // sin anchos: los da el PDF
		nm = min(1, ng)
	}
	be.PutUint16(hhea[34:], uint16(nm))
	hmtx = deTamano(hmtx, 4*nm+2*(ng-nm))
	cmap, post := t["cmap"], t["post"]
	if !propias || len(cmap) < 4 || leerCmapsTT(cmap).vacia() {
		// Una subtabla (3, 1) de formato 4 con el segmento final obligatorio y nada más.
		cmap = []byte{0, 0, 0, 1, 0, 3, 0, 1, 0, 0, 0, 12,
			0, 4, 0, 24, 0, 0, 0, 2, 0, 2, 0, 0, 0, 0, 0xFF, 0xFF, 0, 0, 0xFF, 0xFF, 0, 1, 0, 0}
	}
	if !propias || len(post) < 32 {
		post = make([]byte, 32)
		be.PutUint32(post, 0x30000) // versión 3: sin nombres de glifo
	}
	type tabla struct {
		nombre string
		b      []byte
	}
	tt := []tabla{{"cmap", cmap}, {"glyf", glyf}, {"head", head}, {"hhea", hhea}, {"hmtx", hmtx}, {"loca", loca}, {"maxp", maxp}, {"post", post}}
	sort.Slice(tt, func(i, j int) bool { return tt[i].nombre < tt[j].nombre })
	total := 12 + 16*len(tt)
	for _, x := range tt {
		total += (len(x.b) + 3) &^ 3
	}
	out := make([]byte, 12+16*len(tt), total)
	be.PutUint32(out, 0x10000)
	be.PutUint16(out[4:], uint16(len(tt)))
	for i, x := range tt {
		e := out[12+16*i:]
		copy(e, x.nombre)
		be.PutUint32(e[8:], uint32(len(out)))
		be.PutUint32(e[12:], uint32(len(x.b)))
		out = append(out, x.b...)
		out = append(out, make([]byte, -len(x.b)&3)...)
	}
	return out
}

// ordenarGlifos: si las posiciones de loca (de 32 bits) no van en orden, copia los glifos uno detrás de otro. Cada uno
// llega entonces hasta donde empieza el siguiente en el fichero; el que empieza donde el siguiente de la lista, vacío.
func ordenarGlifos(glyf, loca []byte) (g, l []byte) {
	be := binary.BigEndian
	n := len(loca) / 4
	pos := make([]uint32, n)
	ordenada := true
	for i := range pos {
		pos[i] = min(be.Uint32(loca[4*i:]), uint32(len(glyf)))
		ordenada = ordenada && (i == 0 || pos[i] >= pos[i-1])
	}
	if ordenada {
		return glyf, loca
	}
	inicios := append(slices.Clone(pos), uint32(len(glyf)))
	slices.Sort(inicios)
	l = make([]byte, len(loca))
	tope := 4*len(glyf) + 1<<16 // muchos glifos en el mismo sitio: no se copia sin fin
	for i, a := range pos {
		be.PutUint32(l[4*i:], uint32(len(g)))
		if i+1 == n || a == pos[i+1] || len(g) > tope {
			continue
		}
		if k, _ := slices.BinarySearch(inicios, a+1); k < len(inicios) {
			g = append(g, glyf[a:inicios[k]]...)
		}
	}
	return g, l
}

// ---------------------------------------------------------------- cmap

// cmapsTT son las subtablas de cmap que usan las fuentes simples de PDF (9.6.6.4): la de símbolos (3, 0), la
// de Mac Roman (1, 0) y la Unicode.
type cmapsTT struct {
	mandaSim               bool // la (3, 0) sirve, y no se mezcla con la (1, 0)
	montada                bool // sus glifos ya salen en su sitio (ver ttprograma.go)
	simbolos, mac, unicode []byte
	tt                     tablasTT // la fuente entera, para sangria
}

// sangria: lo que hay que correr en horizontal el glifo g, en unidades de la fuente. El margen izquierdo que da hmtx manda
// sobre el que sale de sus puntos, y casi siempre son el mismo.
func (c *cmapsTT) sangria(g, prof int) int {
	if c != nil && c.montada {
		return 0
	}
	if c == nil {
		return 0
	}
	be := binary.BigEndian
	head, hhea, hmtx, loca, glyf := c.tt["head"], c.tt["hhea"], c.tt["hmtx"], c.tt["loca"], c.tt["glyf"]
	if len(head) < 52 || len(hhea) < 36 || g < 0 {
		return 0
	}
	var o, fin int
	if be.Uint16(head[50:]) != 0 {
		if 4*g+8 > len(loca) {
			return 0
		}
		o, fin = int(be.Uint32(loca[4*g:])), int(be.Uint32(loca[4*g+4:]))
	} else {
		if 2*g+4 > len(loca) {
			return 0
		}
		o, fin = 2*int(be.Uint16(loca[2*g:])), 2*int(be.Uint16(loca[2*g+2:]))
	}
	if fin < o+10 || o+10 > len(glyf) {
		return 0
	}
	if int16(be.Uint16(glyf[o:])) < 0 && prof < 8 {
		// Compuesto: si toma las medidas de una de sus partes, las de esa.
		for q := glyf[o+10 : min(fin, len(glyf))]; len(q) >= 6; {
			marcas := be.Uint16(q)
			if marcas&0x200 != 0 {
				return c.sangria(int(be.Uint16(q[2:])), prof+1)
			}
			n := 6
			if marcas&1 != 0 {
				n += 2
			}
			switch {
			case marcas&8 != 0:
				n += 2
			case marcas&0x40 != 0:
				n += 4
			case marcas&0x80 != 0:
				n += 8
			}
			if marcas&0x20 == 0 || n > len(q) {
				break
			}
			q = q[n:]
		}
	}
	nm := int(be.Uint16(hhea[34:]))
	i := 4*g + 2
	if g >= nm {
		i = 4*nm + 2*(g-nm)
	}
	if i+2 > len(hmtx) {
		return 0
	}
	return int(int16(be.Uint16(hmtx[i:]))) - int(int16(be.Uint16(glyf[o+2:])))
}

func leerCmapsTT(b []byte) *cmapsTT {
	c := &cmapsTT{}
	if len(b) < 4 {
		return c
	}
	be := binary.BigEndian
	mejor := 0 // de la Unicode: la (3, 1) es la que pide la norma; luego la (3, 10) y las de la plataforma 0
	for i := 0; i < int(be.Uint16(b[2:])) && 12+8*i <= len(b); i++ {
		e := b[4+8*i:]
		p, s, o := be.Uint16(e), be.Uint16(e[2:]), uint64(be.Uint32(e[4:]))
		if o+6 > uint64(len(b)) {
			continue
		}
		switch {
		case p == 3 && s == 0:
			c.simbolos = b[o:]
		case p == 1 && s == 0:
			c.mac = b[o:]
		case be.Uint16(b[o:]) == 14: // solo variantes
		case p == 3 && s == 1:
			c.unicode, mejor = b[o:], 3
		case p == 3 && s == 10 && mejor < 2:
			c.unicode, mejor = b[o:], 2
		case p == 0 && mejor < 1:
			c.unicode, mejor = b[o:], 1
		}
	}
	c.mandaSim = c.mandaSimbolos()
	return c
}

// vacia dice si la fuente no trae ninguna subtabla que sirva.
func (c *cmapsTT) vacia() bool { return c.simbolos == nil && c.mac == nil && c.unicode == nil }

// soloMac dice si la única subtabla que trae la fuente es la de Mac Roman.
func (c *cmapsTT) soloMac() bool {
	return c != nil && c.mac != nil && c.simbolos == nil && c.unicode == nil
}

// mandaSimbolos mira si la (3, 0) sirve: si tiene glifo para alguna letra o cifra.
func (c *cmapsTT) mandaSimbolos() bool {
	for code := uint32(0x21); c.simbolos != nil && code < 0x7F; code++ {
		if buscarCmap(c.simbolos, 0xF000+code) != 0 || buscarCmap(c.simbolos, code) != 0 {
			return true
		}
	}
	return false
}

// conNombres dice si la tabla post da nombre a los glifos.
func (c *cmapsTT) conNombres() bool {
	p := c.tt["post"]
	return len(p) >= 32 && (binary.BigEndian.Uint32(p) == 0x10000 || binary.BigEndian.Uint32(p) == 0x20000)
}

// simbolo da el glifo de un código de una fuente simbólica: directamente en (3, 0), donde los códigos van
// sumados a 0xF000 (o 0xF100, 0xF200), o en (1, 0).
func (c *cmapsTT) simbolo(code int) int {
	for _, alto := range [...]int{0xF000, 0, 0xF100, 0xF200} {
		if g := buscarCmap(c.simbolos, uint32(alto+code)); g != 0 {
			return g
		}
	}
	if g := buscarCmap(c.mac, uint32(code)); g != 0 && !c.mandaSim { // las dos no se mezclan
		return g
	}
	if g := buscarCmap(c.unicode, uint32(0xF000+code)); g != 0 {
		return g
	}
	return buscarCmap(c.unicode, uint32(code))
}

// runa da el glifo de un carácter, en la subtabla Unicode o en la de Mac Roman.
func (c *cmapsTT) runa(r rune) int {
	if r == 0xAD { // en WinAnsi es otro guion (anexo D.2, nota 6)
		if g := buscarCmap(c.unicode, 0xAD); g != 0 {
			return g
		}
		r = '-'
	}
	if g := buscarCmap(c.unicode, uint32(r)); g != 0 {
		return g
	}
	if c.mac != nil && r != 0 {
		if r == '¤' {
			return buscarCmap(c.mac, 0xDB)
		}
		for code, u := range macRoman {
			if rune(u) == r {
				return buscarCmap(c.mac, uint32(code))
			}
		}
	}
	return 0
}

// buscarCmap busca un código en una subtabla (formatos 0, 2, 4, 6, 8, 10, 12 y 13); 0 si no está o la subtabla está rota.
func buscarCmap(b []byte, c uint32) int {
	if len(b) < 6 {
		return 0
	}
	be := binary.BigEndian
	u16 := func(o int) int {
		if o < 0 || o+2 > len(b) {
			return 0
		}
		return int(be.Uint16(b[o:]))
	}
	switch be.Uint16(b) {
	case 0:
		if c < 256 && 6+int(c) < len(b) {
			return int(b[6+c])
		}
	case 2: // de uno y dos octetos: el primero elige la subcabecera, y la 0 es la de los de uno
		if c > 0xFFFF {
			return 0
		}
		alto, bajo := int(c>>8), int(c&0xFF)
		k := u16(6 + 2*alto)
		if alto == 0 {
			if u16(6+2*bajo) != 0 { // es la primera mitad de uno de dos
				return 0
			}
		} else if k == 0 {
			return 0
		}
		h := 518 + k
		if bajo -= u16(h); bajo < 0 || bajo >= u16(h+2) {
			return 0
		}
		if g := u16(h + 6 + u16(h+6) + 2*bajo); g != 0 {
			return (g + u16(h+4)) & 0xFFFF
		}
	case 4:
		if c > 0xFFFF {
			return 0
		}
		n, code := u16(6)/2, int(c)
		// Segmentos ordenados por su último código.
		k := sort.Search(n, func(i int) bool { return u16(14+2*i) >= code })
		if k == n {
			return 0
		}
		ini, delta, ro := u16(16+2*n+2*k), u16(16+4*n+2*k), u16(16+6*n+2*k)
		if code < ini {
			return 0
		}
		if ro == 0 {
			return (code + delta) & 0xFFFF
		}
		if g := u16(16 + 6*n + 2*k + ro + 2*(code-ini)); g != 0 {
			return (g + delta) & 0xFFFF
		}
	case 6:
		if k := int(c) - u16(6); k >= 0 && k < u16(8) {
			return u16(10 + 2*k)
		}
	case 10:
		if len(b) < 20 {
			return 0
		}
		if a := be.Uint32(b[12:]); c >= a && c-a < be.Uint32(b[16:]) && c-a < 1<<20 {
			return u16(20 + 2*int(c-a))
		}
	case 8, 12, 13:
		mismo := be.Uint16(b) == 13 // todo el rango, al mismo glifo
		if be.Uint16(b) == 8 {      // como la 12, tras una tabla que dice qué códigos son de 32 bits
			if len(b) < 8208 {
				return 0
			}
			b = b[8192:]
		}
		if len(b) < 16 {
			return 0
		}
		n := min(int(be.Uint32(b[12:])), (len(b)-16)/12)
		k := sort.Search(n, func(i int) bool { return be.Uint32(b[20+12*i:]) >= c })
		if k < n {
			if ini := be.Uint32(b[16+12*k:]); c >= ini {
				if mismo {
					c = ini
				}
				return int((be.Uint32(b[24+12*k:]) + c - ini) & 0xFFFF)
			}
		}
	}
	return 0
}

// maxPuntosGlifo: los de un glifo con todas sus piezas. Uno normal tiene cientos; los hay hechos para que unas pocas
// piezas dentro de piezas dentro de piezas sean millones.
const maxPuntosGlifo = 1 << 19

// desmedido dice si el glifo g, con sus piezas, pasa de maxPuntosGlifo.
func (t tablasTT) desmedido(g int) bool {
	be := binary.BigEndian
	hechos := map[int]int{}
	var puntos func(g, hondo int) int
	puntos = func(g, hondo int) int {
		if n, ok := hechos[g]; ok {
			return n
		}
		d := t.datosGlifo(g)
		if d == nil || hondo > 8 {
			return 0
		}
		if nc := int(int16(be.Uint16(d))); nc >= 0 {
			if nc == 0 || 10+2*nc > len(d) {
				return 0
			}
			return int(be.Uint16(d[10+2*nc-2:])) + 1
		}
		hechos[g] = 0 // si se contiene a sí mismo, no se sigue
		n := 0
		for i := 10; i+4 <= len(d) && n <= maxPuntosGlifo; {
			fl := be.Uint16(d[i:])
			n += 1 + puntos(int(be.Uint16(d[i+2:])), hondo+1)
			i += 6
			if fl&1 != 0 { // desplazamientos de 16 bits
				i += 2
			}
			switch {
			case fl&8 != 0:
				i += 2
			case fl&0x40 != 0:
				i += 4
			case fl&0x80 != 0:
				i += 8
			}
			if fl&0x20 == 0 { // no hay más piezas
				break
			}
		}
		hechos[g] = n
		return n
	}
	return puntos(g, 0) > maxPuntosGlifo
}

// desborda dice si con el glifo g, por su tamaño y las unidades por em de la fuente, no llegan los 32 bits de sfnt.
func (t tablasTT) desborda(g int) bool {
	h := t["head"]
	if len(h) < 20 {
		return false
	}
	upem := int(binary.BigEndian.Uint16(h[18:]))
	if upem > 2048 {
		return true
	}
	if upem <= 1024 {
		return false
	}
	d := t.datosGlifo(g)
	for i := 2; i < 10 && d != nil; i += 2 {
		if v := int(int16(binary.BigEndian.Uint16(d[i:]))); absI(v) > 1<<14-1 {
			return true
		}
	}
	return false
}

// segmentos da el contorno del glifo g como sfnt, con los puntos en 26.6 de unidades de la fuente y la y hacia abajo. Vale
// para lo que sfnt no sabe: fuentes de muchas unidades por em, y piezas escaladas que se colocan casando dos puntos.
func (t tablasTT) segmentos(g int) (sfnt.Segments, error) {
	return t.segmentosDe(g, &maquinaTT{t: t, pasos: maxPasosGlifo})
}

func (t tablasTT) segmentosDe(g int, m *maquinaTT) (sfnt.Segments, error) {
	z, _, err := m.glifo(g, 0)
	if err != nil {
		return nil, err
	}
	s := make(sfnt.Segments, 0, len(z.act)+2*len(z.fin))
	pto := func(v vecTT) fixed.Point26_6 { return fixed.Point26_6{X: fixed.Int26_6(v.x), Y: fixed.Int26_6(-v.y)} }
	medio := func(a, b vecTT) vecTT { return vecTT{(a.x + b.x) / 2, (a.y + b.y) / 2} }
	ini := 0
	for _, fin := range z.fin {
		p, en := z.act[ini:fin+1], z.curva[ini:fin+1]
		ini = fin + 1
		n := len(p)
		if n < 2 {
			continue
		}
		// Se empieza en un punto del contorno; si no hay ninguno, en medio de los dos primeros.
		k := slices.Index(en, true)
		a := medio(p[0], p[n-1])
		if k >= 0 {
			a = p[k]
		} else {
			k = n - 1
		}
		s = append(s, sfnt.Segment{Op: sfnt.SegmentOpMoveTo, Args: [3]fixed.Point26_6{pto(a)}})
		control, hay := vecTT{}, false
		for i := 1; i <= n; i++ {
			j := (k + i) % n
			q, sobre := p[j], en[j]
			if i == n && !sobre { // la última vuelta, sin puntos del contorno, acaba donde empezó
				s = append(s, sfnt.Segment{Op: sfnt.SegmentOpQuadTo, Args: [3]fixed.Point26_6{pto(control), pto(medio(control, q))}})
				control = q
				q, sobre = a, true
			}
			switch {
			case sobre && hay:
				s = append(s, sfnt.Segment{Op: sfnt.SegmentOpQuadTo, Args: [3]fixed.Point26_6{pto(control), pto(q)}})
				hay = false
			case sobre:
				s = append(s, sfnt.Segment{Op: sfnt.SegmentOpLineTo, Args: [3]fixed.Point26_6{pto(q)}})
			case hay:
				s = append(s, sfnt.Segment{Op: sfnt.SegmentOpQuadTo, Args: [3]fixed.Point26_6{pto(control), pto(medio(control, q))}})
				control = q
			default:
				control, hay = q, true
			}
		}
	}
	return s, nil
}

// afinar da segs, los de sfnt para el glifo g, sin su redondeo: sfnt deja en unidades enteras los puntos medios de las curvas
// y los de las piezas escaladas, y en una fuente de pocas unidades por em se nota. Tampoco mira si el desplazamiento de una
// pieza va escalado. Si segmentos da otra cosa, segs.
func (t tablasTT) afinar(g int, segs sfnt.Segments) sfnt.Segments {
	h := t["head"]
	if len(segs) == 0 || len(h) < 20 || binary.BigEndian.Uint16(h[18:]) >= 1000 && !t.conMatriz(g, 0) {
		return segs // con tantas unidades por em, media no se ve
	}
	m := &maquinaTT{t: t, pasos: maxPasosGlifo}
	finos, err := t.segmentosDe(g, m)
	if err == nil && m.escalado {
		return finos
	}
	if err != nil || len(finos) != len(segs) {
		return segs
	}
	// Cada uno puede empezar los contornos en un punto distinto: se miran las cajas, lo largo y lo que encierran.
	a, b := medirSegmentos(segs), medirSegmentos(finos)
	for k := range a.caja {
		if math.Abs(a.caja[k]-b.caja[k]) > 2 {
			return segs
		}
	}
	n := 2 * float64(len(segs))
	if math.Abs(a.area-b.area) > 2*(a.largo+b.largo)+n {
		return segs
	}
	return finos
}

// conMatriz dice si alguna pieza del glifo g va escalada o girada.
func (t tablasTT) conMatriz(g, hondo int) bool {
	be := binary.BigEndian
	d := t.datosGlifo(g)
	if len(d) < 10 || int16(be.Uint16(d)) >= 0 || hondo > 6 {
		return false
	}
	for i := 10; i+4 <= len(d); {
		fl := be.Uint16(d[i:])
		if fl&(8|0x40|0x80) != 0 || t.conMatriz(int(be.Uint16(d[i+2:])), hondo+1) {
			return true
		}
		i += 6
		if fl&1 != 0 {
			i += 2
		}
		switch {
		case fl&8 != 0:
			i += 2
		case fl&0x40 != 0:
			i += 4
		case fl&0x80 != 0:
			i += 8
		}
		if fl&0x20 == 0 {
			break
		}
	}
	return false
}

type medidaSegmentos struct {
	caja        [4]float64
	largo, area float64
}

// medirSegmentos mide, en unidades de la fuente, el polígono de los puntos de un contorno, con los de control.
func medirSegmentos(segs sfnt.Segments) (m medidaSegmentos) {
	m.caja = [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	var x, y, x0, y0 float64
	ir := func(u, v float64) {
		m.largo += math.Abs(u-x) + math.Abs(v-y)
		m.area += (x*v - u*y) / 2
		x, y = u, v
	}
	for _, s := range segs {
		n := 1
		switch s.Op {
		case sfnt.SegmentOpQuadTo:
			n = 2
		case sfnt.SegmentOpCubeTo:
			n = 3
		}
		for _, p := range s.Args[:n] {
			u, v := float64(p.X)/64, float64(p.Y)/64
			m.caja = [4]float64{min(m.caja[0], u), min(m.caja[1], v), max(m.caja[2], u), max(m.caja[3], v)}
			if s.Op == sfnt.SegmentOpMoveTo {
				ir(x0, y0)
				x, y, x0, y0 = u, v, u, v
				continue
			}
			ir(u, v)
		}
	}
	ir(x0, y0)
	return m
}
