package render

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"gopdf/pdf"
)

// EstadoTexto: parámetros de texto del estado gráfico.
type EstadoTexto struct {
	Tc, Tw, Tz, TL, Ts float64
	Tr                 int
	Fuente             *Tipo
	Tam                float64
}

type textoActivo struct {
	tm, tlm Matriz
	recorte *Trazado // trazados acumulados para los modos de recorte
	dentro  bool
}

// glifo es el contorno de un glifo en unidades de texto (1 = tamaño de la fuente) y su tinta media.
type glifo struct {
	tr    *Trazado
	tinta float64
}

// Fuente PDF ya preparada.
type Tipo struct {
	tipo     int // 0 simple, 1 Type0, 3 Type3
	sf       *sfnt.Font
	prog     *programaFuente // CFF o Type 1 incrustado (si sfnt no lo lee)
	gidProg  [256]int
	upem     float64
	anchos   map[int]float64 // en milésimas
	anchoDef float64
	gid      [256]sfnt.GlyphIndex
	runas    [256]rune
	cidGid   []uint16
	identGid bool
	dosBytes bool
	// Type3
	procs      map[int]*pdf.Stream
	matriz     Matriz
	recT3      pdf.Dict
	mu         sync.Mutex
	glifos     map[int]*glifo
	tintaMedia float64
	tabla      atomic.Pointer[[256][2]float64] // ver tablaSimple
}

var (
	fuentesGo     = map[string]*sfnt.Font{}
	fuentesGoOnce sync.Once
)

func cargarFuentesGo() {
	fuentesGoOnce.Do(func() {
		for nombre, datos := range map[string][]byte{
			"regular": goregular.TTF, "bold": gobold.TTF, "italic": goitalic.TTF, "bolditalic": gobolditalic.TTF,
			"mono": gomono.TTF, "monobold": gomonobold.TTF,
		} {
			f, err := sfnt.Parse(datos)
			if err == nil {
				fuentesGo[nombre] = f
			}
		}
	})
}

// fuenteGoPara elige una fuente Go parecida a la base pedida.
func fuenteGoPara(base string) *sfnt.Font {
	cargarFuentesGo()
	b := strings.ToLower(base)
	negrita := strings.Contains(b, "bold") || strings.Contains(b, "black") || strings.Contains(b, "heavy")
	cursiva := strings.Contains(b, "italic") || strings.Contains(b, "oblique")
	if strings.Contains(b, "courier") || strings.Contains(b, "mono") {
		if negrita {
			return fuentesGo["monobold"]
		}
		return fuentesGo["mono"]
	}
	switch {
	case negrita && cursiva:
		return fuentesGo["bolditalic"]
	case negrita:
		return fuentesGo["bold"]
	case cursiva:
		return fuentesGo["italic"]
	}
	return fuentesGo["regular"]
}

func (c *Caches) fuente(d *pdf.Doc, o any) *Tipo {
	k, cachear := claveObj(o)
	if cachear {
		c.mu.Lock()
		f, ok := c.fuentes[k]
		c.mu.Unlock()
		if ok {
			return f
		}
	}
	f := leerFuente(d, d.Dic(o))
	if cachear {
		c.mu.Lock()
		c.fuentes[k] = f
		c.mu.Unlock()
	}
	return f
}

func leerFuente(d *pdf.Doc, fd pdf.Dict) *Tipo {
	f := &Tipo{anchos: map[int]float64{}, glifos: map[int]*glifo{}, matriz: Matriz{0.001, 0, 0, 0.001, 0, 0}}
	if fd == nil {
		f.sf = fuenteGoPara("Helvetica")
		f.prepararSimple(d, nil, "Helvetica")
		return f
	}
	sub := d.Nombre(fd["Subtype"])
	base := string(d.Nombre(fd["BaseFont"]))
	switch sub {
	case "Type0":
		f.tipo = 1
		f.dosBytes = true
		desc := d.Arr(fd["DescendantFonts"])
		var cid pdf.Dict
		if len(desc) > 0 {
			cid = d.Dic(desc[0])
		}
		f.anchoDef = 1000
		if cid != nil {
			if dw, ok := d.Num(cid["DW"]); ok {
				f.anchoDef = dw
			}
			leerAnchosCID(d, d.Arr(cid["W"]), f.anchos)
			fdesc := d.Dic(cid["FontDescriptor"])
			f.sf, f.prog = fuenteIncrustada(d, fdesc)
			switch m := d.Resolver(cid["CIDToGIDMap"]).(type) {
			case *pdf.Stream:
				b, _ := pdf.Decodificar(m, d)
				f.cidGid = make([]uint16, len(b)/2)
				for i := range f.cidGid {
					f.cidGid[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
				}
			default:
				f.identGid = true
			}
		}
		if f.sf == nil && f.prog == nil {
			f.sf = fuenteGoPara(base)
			f.identGid = false
		}
	case "Type3":
		f.tipo = 3
		if v := d.Nums(fd["FontMatrix"]); len(v) == 6 {
			f.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
		}
		f.recT3 = d.Dic(fd["Resources"])
		f.procs = map[int]*pdf.Stream{}
		procs := d.Dic(fd["CharProcs"])
		nombres := codificacion(d, fd, nil)
		for code := 0; code < 256; code++ {
			if n := nombres[code]; n != "" {
				if s := d.Str(procs[pdf.Name(n)]); s != nil {
					f.procs[code] = s
				}
			}
		}
		leerAnchosSimples(d, fd, f.anchos)
		// Los anchos de Type3 están en espacio de glifo: se pasan a milésimas.
		for k, v := range f.anchos {
			x, _ := f.matriz.Vector(v, 0)
			f.anchos[k] = x * 1000
		}
	default:
		fdesc := d.Dic(fd["FontDescriptor"])
		f.sf, f.prog = fuenteIncrustada(d, fdesc)
		if f.sf == nil && f.prog == nil {
			f.sf = fuenteGoPara(base)
		}
		f.prepararSimple(d, fd, base)
	}
	if f.sf != nil {
		f.upem = float64(f.sf.UnitsPerEm())
	}
	return f
}

// fuenteIncrustada lee el programa de fuente del descriptor: TrueType u OpenType con sfnt, y si no, CFF
// (FontFile3) o Type 1 (FontFile) con los lectores propios.
func fuenteIncrustada(d *pdf.Doc, fdesc pdf.Dict) (*sfnt.Font, *programaFuente) {
	if fdesc == nil {
		return nil, nil
	}
	for _, k := range []pdf.Name{"FontFile2", "FontFile3", "FontFile"} {
		s := d.Str(fdesc[k])
		if s == nil {
			continue
		}
		b, err := pdf.Decodificar(s, d)
		if err != nil || len(b) == 0 {
			continue
		}
		if k != "FontFile" {
			if f, err := sfnt.Parse(b); err == nil {
				return f, nil
			}
		}
		var p *programaFuente
		if k == "FontFile" {
			p, err = leerType1(b)
		} else {
			p, err = leerCFF(b)
		}
		if err == nil {
			return nil, p
		}
	}
	return nil, nil
}

func leerAnchosCID(d *pdf.Doc, w pdf.Array, out map[int]float64) {
	for i := 0; i < len(w); {
		c0, ok := pdf.Int(d.Resolver(w[i]))
		if !ok || i+1 >= len(w) {
			return
		}
		if arr, ok := d.Resolver(w[i+1]).(pdf.Array); ok {
			for k, v := range arr {
				f, _ := d.Num(v)
				out[c0+k] = f
			}
			i += 2
			continue
		}
		if i+2 >= len(w) {
			return
		}
		c1, _ := pdf.Int(d.Resolver(w[i+1]))
		v, _ := d.Num(w[i+2])
		if c1-c0 > 65536 {
			c1 = c0 + 65536
		}
		for c := c0; c <= c1; c++ {
			out[c] = v
		}
		i += 3
	}
}

func leerAnchosSimples(d *pdf.Doc, fd pdf.Dict, out map[int]float64) {
	first, _ := pdf.Int(d.Resolver(fd["FirstChar"]))
	for k, v := range d.Arr(fd["Widths"]) {
		f, _ := d.Num(v)
		out[first+k] = f
	}
}

func (f *Tipo) prepararSimple(d *pdf.Doc, fd pdf.Dict, base string) {
	if fd != nil {
		leerAnchosSimples(d, fd, f.anchos)
	}
	nombres := codificacion(d, fd, nil)
	simbolica := false
	if fd != nil {
		if desc := d.Dic(fd["FontDescriptor"]); desc != nil {
			fl, _ := pdf.Int(d.Resolver(desc["Flags"]))
			simbolica = fl&4 != 0
		}
		if fd["Encoding"] != nil {
			simbolica = false
		}
	}
	if f.prog != nil {
		// Con /Encoding manda la del PDF; sin ella, la de la fuente. Lo que no se encuentre, por la otra.
		propia := fd == nil || fd["Encoding"] == nil
		for code := 0; code < 256; code++ {
			var g int
			if propia {
				g = f.prog.glifoNombre(f.prog.codif[code])
			}
			if g == 0 {
				g = f.prog.glifoNombre(nombres[code])
			}
			if g == 0 && !propia {
				g = f.prog.glifoNombre(f.prog.codif[code])
			}
			f.gidProg[code] = g
		}
	}
	var buf sfnt.Buffer
	for code := 0; code < 256; code++ {
		r := runaDeNombre(nombres[code])
		if r == 0 && nombres[code] == "" {
			r = rune(winAnsi[code])
		}
		f.runas[code] = r
		if f.sf == nil {
			continue
		}
		var g sfnt.GlyphIndex
		if simbolica {
			g, _ = f.sf.GlyphIndex(&buf, rune(0xF000+code))
			if g == 0 {
				g, _ = f.sf.GlyphIndex(&buf, rune(code))
			}
		}
		if g == 0 && r != 0 {
			g, _ = f.sf.GlyphIndex(&buf, r)
		}
		if g == 0 && nombres[code] != "" {
			// Nombre de glifo en la tabla post de la fuente.
			for gi := 0; gi < f.sf.NumGlyphs() && gi < 4096; gi++ {
				if n, err := f.sf.GlyphName(&buf, sfnt.GlyphIndex(gi)); err == nil && n == nombres[code] {
					g = sfnt.GlyphIndex(gi)
					break
				}
			}
		}
		f.gid[code] = g
	}
	// Anchos que no vienen: los del programa incrustado.
	if len(f.anchos) == 0 && f.prog != nil {
		for code := 0; code < 256; code++ {
			if g := f.gidProg[code]; g != 0 {
				_, w := f.prog.contorno(g)
				f.anchos[code] = w
			}
		}
	}
	// Anchos de las 14 estándar si no vienen: los de la fuente Go escalados.
	if len(f.anchos) == 0 && f.sf != nil {
		upem := float64(f.sf.UnitsPerEm())
		for code := 0; code < 256; code++ {
			if f.gid[code] == 0 {
				continue
			}
			adv, err := f.sf.GlyphAdvance(&buf, f.gid[code], fixed.Int26_6(f.sf.UnitsPerEm())<<6, font.HintingNone)
			if err == nil {
				f.anchos[code] = float64(adv) / 64 / upem * 1000
			}
		}
	}
}

// codificacion devuelve el nombre de glifo de cada código.
func codificacion(d *pdf.Doc, fd pdf.Dict, _ any) [256]string {
	var n [256]string
	base := "WinAnsiEncoding"
	var dif pdf.Array
	if fd != nil {
		switch e := d.Resolver(fd["Encoding"]).(type) {
		case pdf.Name:
			base = string(e)
		case pdf.Dict:
			if b := d.Nombre(e["BaseEncoding"]); b != "" {
				base = string(b)
			} else if d.Nombre(fd["Subtype"]) == "Type3" {
				base = ""
			}
			dif = d.Arr(e["Differences"])
		}
	}
	for c := 0; c < 256; c++ {
		var r rune
		switch base {
		case "MacRomanEncoding":
			r = rune(macRoman[c])
		case "StandardEncoding":
			r = rune(winAnsi[c])
		case "":
		default:
			r = rune(winAnsi[c])
		}
		if r != 0 {
			n[c] = nombreDeRuna(r)
		}
	}
	code := 0
	for _, x := range dif {
		switch v := d.Resolver(x).(type) {
		case int:
			code = v
		case float64:
			code = int(v)
		case pdf.Name:
			if code >= 0 && code < 256 {
				n[code] = string(v)
			}
			code++
		}
	}
	return n
}

// ---------------------------------------------------------------- glifos

func (f *Tipo) ancho(code int) float64 {
	if w, ok := f.anchos[code]; ok {
		return w
	}
	if f.tipo == 1 {
		return f.anchoDef
	}
	return 0
}

// glifoDe devuelve el contorno del código en unidades de texto.
func (f *Tipo) glifoDe(code int) *glifo {
	f.mu.Lock()
	g, ok := f.glifos[code]
	f.mu.Unlock()
	if ok {
		return g
	}
	g = &glifo{tr: &Trazado{}}
	if f.prog != nil {
		gid := 0
		switch {
		case f.tipo == 1 && f.cidGid != nil && !f.prog.esCID:
			if code < len(f.cidGid) {
				gid = int(f.cidGid[code])
			}
		case f.tipo == 1:
			gid = f.prog.glifoCID(code)
		case code >= 0 && code < 256:
			gid = f.gidProg[code]
		}
		if gid != 0 {
			g.tr, _ = f.prog.contorno(gid)
		}
	} else if f.sf != nil {
		var gid sfnt.GlyphIndex
		switch {
		case f.tipo == 1 && f.identGid:
			gid = sfnt.GlyphIndex(code)
		case f.tipo == 1 && f.cidGid != nil:
			if code < len(f.cidGid) {
				gid = sfnt.GlyphIndex(f.cidGid[code])
			}
		case f.tipo == 1:
			var buf sfnt.Buffer
			gid, _ = f.sf.GlyphIndex(&buf, rune(code))
		default:
			if code >= 0 && code < 256 {
				gid = f.gid[code]
			}
		}
		if gid != 0 {
			var buf sfnt.Buffer
			ppem := fixed.Int26_6(f.sf.UnitsPerEm()) << 6
			segs, err := f.sf.LoadGlyph(&buf, gid, ppem, nil)
			if err == nil {
				s := 1 / (64 * f.upem)
				t := g.tr
				var cx, cy float64
				for _, sg := range segs {
					a := sg.Args
					switch sg.Op {
					case sfnt.SegmentOpMoveTo:
						t.Cerrar()
						cx, cy = float64(a[0].X)*s, -float64(a[0].Y)*s
						t.Mover(cx, cy)
					case sfnt.SegmentOpLineTo:
						cx, cy = float64(a[0].X)*s, -float64(a[0].Y)*s
						t.Linea(cx, cy)
					case sfnt.SegmentOpQuadTo:
						qx, qy := float64(a[0].X)*s, -float64(a[0].Y)*s
						x, y := float64(a[1].X)*s, -float64(a[1].Y)*s
						t.Curva(cx+2.0/3*(qx-cx), cy+2.0/3*(qy-cy), x+2.0/3*(qx-x), y+2.0/3*(qy-y), x, y)
						cx, cy = x, y
					case sfnt.SegmentOpCubeTo:
						x, y := float64(a[2].X)*s, -float64(a[2].Y)*s
						t.Curva(float64(a[0].X)*s, -float64(a[0].Y)*s, float64(a[1].X)*s, -float64(a[1].Y)*s, x, y)
						cx, cy = x, y
					}
				}
				t.Cerrar()
			}
		}
	}
	// Tinta: área del contorno respecto a la caja ancho x 0,7 em.
	area := 0.0
	for _, p := range g.tr.Aplanar(Identidad, 0.01) {
		n := len(p.P) / 2
		for k := 0; k < n; k++ {
			j := (k + 1) % n
			area += p.P[2*k]*p.P[2*j+1] - p.P[2*j]*p.P[2*k+1]
		}
	}
	w := f.ancho(code) / 1000
	if w <= 0 {
		w = 0.5
	}
	g.tinta = min(1, math.Abs(area/2)/(w*0.7))
	f.mu.Lock()
	f.glifos[code] = g
	f.mu.Unlock()
	return g
}

// ---------------------------------------------------------------- operadores

func (it *Interprete) operadorTexto(op string, ops []operando) {
	ts := &it.gs.Texto
	ta := &it.txt
	num := func(k int) []float64 {
		if !it.nums(ops, k) {
			return nil
		}
		r := make([]float64, k)
		for i := 0; i < k; i++ {
			r[i] = ops[len(ops)-k+i].n
		}
		return r
	}
	switch op {
	case "BT":
		ta.tm, ta.tlm = Identidad, Identidad
		ta.dentro = true
		ta.recorte = nil
	case "ET":
		ta.dentro = false
		if ta.recorte != nil {
			// Recorte con el texto acumulado (modos 4-7).
			guard := it.tr
			it.tr = *ta.recorte
			gs := it.gs.CTM
			it.gs.CTM = Identidad
			it.recortar(false)
			it.gs.CTM = gs
			it.tr = guard
			ta.recorte = nil
		}
	case "Tc":
		if v := num(1); v != nil {
			ts.Tc = v[0]
		}
	case "Tw":
		if v := num(1); v != nil {
			ts.Tw = v[0]
		}
	case "Tz":
		if v := num(1); v != nil {
			ts.Tz = v[0] / 100
		}
	case "TL":
		if v := num(1); v != nil {
			ts.TL = v[0]
		}
	case "Ts":
		if v := num(1); v != nil {
			ts.Ts = v[0]
		}
	case "Tr":
		if v := num(1); v != nil {
			ts.Tr = int(v[0])
		}
	case "Tf":
		if len(ops) >= 2 && ops[len(ops)-2].t == tNombre {
			if u := &it.ultTf; u.f != nil && bytes.Equal(u.nombre, ops[len(ops)-2].s) {
				ts.Fuente = u.f
			} else {
				nombre := pdf.Name(ops[len(ops)-2].s)
				fo := it.doc.Dic(it.recursos["Font"])[nombre]
				ts.Fuente = it.c.fuente(it.doc, fo)
				u.nombre = append(u.nombre[:0], ops[len(ops)-2].s...)
				u.f = ts.Fuente
			}
			ts.Tam = ops[len(ops)-1].n
		}
	case "Td":
		if v := num(2); v != nil {
			ta.tlm = Matriz{1, 0, 0, 1, v[0], v[1]}.Mul(ta.tlm)
			ta.tm = ta.tlm
		}
	case "TD":
		if v := num(2); v != nil {
			ts.TL = -v[1]
			ta.tlm = Matriz{1, 0, 0, 1, v[0], v[1]}.Mul(ta.tlm)
			ta.tm = ta.tlm
		}
	case "Tm":
		if v := num(6); v != nil {
			ta.tlm = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
			ta.tm = ta.tlm
		}
	case "T*":
		ta.tlm = Matriz{1, 0, 0, 1, 0, -ts.TL}.Mul(ta.tlm)
		ta.tm = ta.tlm
	case "Tj":
		if len(ops) >= 1 && ops[len(ops)-1].t == tCadena {
			it.mostrar(ops[len(ops)-1].s)
		}
	case "'":
		ta.tlm = Matriz{1, 0, 0, 1, 0, -ts.TL}.Mul(ta.tlm)
		ta.tm = ta.tlm
		if len(ops) >= 1 && ops[len(ops)-1].t == tCadena {
			it.mostrar(ops[len(ops)-1].s)
		}
	case "\"":
		if len(ops) >= 3 {
			ts.Tw = ops[len(ops)-3].n
			ts.Tc = ops[len(ops)-2].n
		}
		ta.tlm = Matriz{1, 0, 0, 1, 0, -ts.TL}.Mul(ta.tlm)
		ta.tm = ta.tlm
		if len(ops) >= 1 && ops[len(ops)-1].t == tCadena {
			it.mostrar(ops[len(ops)-1].s)
		}
	case "TJ":
		if len(ops) >= 1 && ops[len(ops)-1].t == tObj {
			arr, _ := ops[len(ops)-1].o.(pdf.Array)
			for _, x := range arr {
				switch v := x.(type) {
				case pdf.String:
					it.mostrar([]byte(v))
				case int, float64:
					f, _ := pdf.Num(v)
					tx := -f / 1000 * ts.Tam * ts.Tz
					ta.tm = Matriz{1, 0, 0, 1, tx, 0}.Mul(ta.tm)
				}
			}
		}
	}
}

// mostrar dibuja una cadena con el estado de texto actual.
func (it *Interprete) mostrar(s []byte) {
	ts := &it.gs.Texto
	ta := &it.txt
	f := ts.Fuente
	if f == nil {
		f = it.c.fuente(it.doc, nil)
		ts.Fuente = f
	}
	tam := ts.Tam
	if !f.dosBytes && f.tipo != 3 {
		// Cadena diminuta de una fuente simple: solo hace falta el avance y la tinta media, sin glifos.
		trm := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
		if math.Sqrt(math.Abs(trm.Det())) < 1.5 {
			it.mostrarDiminuto(f, s)
			return
		}
	}
	// Códigos.
	var codes []int
	if f.dosBytes {
		for i := 0; i+1 < len(s); i += 2 {
			codes = append(codes, int(s[i])<<8|int(s[i+1]))
		}
	} else {
		for _, c := range s {
			codes = append(codes, int(c))
		}
	}
	modo := ts.Tr
	invisible := modo == 3 || modo == 7
	// Matriz de texto -> dispositivo para medir el tamaño.
	trm := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
	tamDisp := math.Sqrt(math.Abs(trm.Det()))
	diminuto := tamDisp < 1.5 && f.tipo != 3
	var cajaIni Matriz
	var avanceTotal float64
	var tinta float64
	if diminuto {
		cajaIni = ta.tm
	}
	for _, code := range codes {
		w0 := f.ancho(code) / 1000
		if f.tipo == 3 {
			// Anchos de Type 3 ya pasados a milésimas.
		}
		if !invisible && (!it.soloEstado || (modo >= 4 && !diminuto && f.tipo != 3)) {
			if diminuto {
				g := f.glifoDe(code)
				tinta += g.tinta * w0
			} else if f.tipo == 3 {
				it.glifoT3(f, code, tam)
			} else {
				g := f.glifoDe(code)
				if !g.tr.Vacio() {
					m := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
					it.pintarGlifo(g.tr, m, modo, ta)
				}
			}
		}
		// Avance.
		esp := ts.Tc
		if (!f.dosBytes && code == 32) || (f.dosBytes && code == 32) {
			esp += ts.Tw
		}
		tx := (w0*tam + esp) * ts.Tz
		avanceTotal += tx
		ta.tm = Matriz{1, 0, 0, 1, tx, 0}.Mul(ta.tm)
	}
	if diminuto && !invisible && avanceTotal != 0 && !it.soloEstado {
		// Caja de la cadena con la tinta media de sus glifos.
		alfa := tinta / max(1e-9, avanceTotal/(tam*ts.Tz))
		if alfa > 1 {
			alfa = 1
		}
		m := cajaIni.Mul(it.gs.CTM)
		if it.diminutoPintable(&it.gs.Relleno) {
			var q [8]float64
			q[0], q[1] = m.Aplicar(0, ts.Ts)
			q[2], q[3] = m.Aplicar(avanceTotal, ts.Ts)
			q[4], q[5] = m.Aplicar(avanceTotal, ts.Ts+tam*0.7)
			q[6], q[7] = m.Aplicar(0, ts.Ts+tam*0.7)
			if it.pintarDiminuto(q[:], &it.gs.Relleno, it.gs.AlfaR*float32(alfa)) {
				return
			}
		}
		tr := &Trazado{}
		tr.Rect(0, ts.Ts, avanceTotal, tam*0.7)
		l := NuevasLineas()
		LineasRelleno(tr.Aplanar(m, tolAplanado), l)
		lim := it.limite()
		cov := Rasterizar(l, lim, false)
		if cov != nil {
			cov = it.conRecorte(cov)
			it.pintar(cov, &it.gs.Relleno, it.gs.AlfaR*float32(alfa))
		}
	}
}

// mostrarDiminuto: mostrar para una cadena de una fuente simple cuyo tamaño en el dispositivo no llega a
// 1,5 píxeles. Pinta una caja con la tinta media de sus glifos y avanza la matriz de texto.
func (it *Interprete) mostrarDiminuto(f *Tipo, s []byte) {
	ts := &it.gs.Texto
	ta := &it.txt
	tam := ts.Tam
	tab := f.tablaSimple()
	invisible := ts.Tr == 3 || ts.Tr == 7
	cajaIni := ta.tm
	var avanceTotal, tinta float64
	for _, c := range s {
		e := &tab[c]
		tinta += e[1] * e[0]
		esp := ts.Tc
		if c == 32 {
			esp += ts.Tw
		}
		avanceTotal += (e[0]*tam + esp) * ts.Tz
	}
	ta.tm = Matriz{1, 0, 0, 1, avanceTotal, 0}.Mul(ta.tm)
	if invisible || avanceTotal == 0 || it.soloEstado {
		return
	}
	alfa := min(tinta/max(1e-9, avanceTotal/(tam*ts.Tz)), 1)
	m := cajaIni.Mul(it.gs.CTM)
	if it.diminutoPintable(&it.gs.Relleno) {
		var q [8]float64
		q[0], q[1] = m.Aplicar(0, ts.Ts)
		q[2], q[3] = m.Aplicar(avanceTotal, ts.Ts)
		q[4], q[5] = m.Aplicar(avanceTotal, ts.Ts+tam*0.7)
		q[6], q[7] = m.Aplicar(0, ts.Ts+tam*0.7)
		if it.pintarDiminuto(q[:], &it.gs.Relleno, it.gs.AlfaR*float32(alfa)) {
			return
		}
	}
	tr := &Trazado{}
	tr.Rect(0, ts.Ts, avanceTotal, tam*0.7)
	l := NuevasLineas()
	LineasRelleno(tr.Aplanar(m, tolAplanado), l)
	if cov := Rasterizar(l, it.limite(), false); cov != nil {
		cov = it.conRecorte(cov)
		it.pintar(cov, &it.gs.Relleno, it.gs.AlfaR*float32(alfa))
	}
}

// tablaSimple: avance (en unidades de texto) y tinta de los 256 códigos de una fuente de un byte. Se
// calcula una vez por fuente.
func (f *Tipo) tablaSimple() *[256][2]float64 {
	if t := f.tabla.Load(); t != nil {
		return t
	}
	t := new([256][2]float64)
	for c := 0; c < 256; c++ {
		t[c][0] = f.ancho(c) / 1000
		t[c][1] = f.glifoDe(c).tinta
	}
	f.tabla.CompareAndSwap(nil, t)
	return f.tabla.Load()
}

func (it *Interprete) pintarGlifo(tr *Trazado, m Matriz, modo int, ta *textoActivo) {
	lim := it.limite()
	if lim.Vacio() {
		return
	}
	if tr.Caja(m).Pixeles().Interseca(lim).Vacio() && modo < 4 {
		return
	}
	relleno := (modo == 0 || modo == 2 || modo == 4 || modo == 6) && !it.soloEstado
	trazo := (modo == 1 || modo == 2 || modo == 5 || modo == 6) && !it.soloEstado
	if relleno {
		l := NuevasLineas()
		LineasRelleno(tr.AplanarAparte(m, tolAplanado), l)
		if cov := Rasterizar(l, lim, false); cov != nil {
			cov = it.conRecorte(cov)
			it.pintar(cov, &it.gs.Relleno, it.gs.AlfaR)
		}
	}
	if trazo {
		// El ancho de línea está en espacio de usuario: se traza el glifo pasado a usuario.
		inv, ok := it.gs.CTM.Inversa()
		if ok {
			tu := transformarTrazado(tr, m.Mul(inv))
			l := NuevasLineas()
			Trazar(tu, it.gs.CTM, it.gs.Estilo, l)
			if cov := Rasterizar(l, lim, false); cov != nil {
				cov = it.conRecorte(cov)
				it.pintar(cov, &it.gs.Trazo, it.gs.AlfaT)
			}
		}
	}
	if modo >= 4 {
		if ta.recorte == nil {
			ta.recorte = &Trazado{}
		}
		t := transformarTrazado(tr, m)
		ta.recorte.Ops = append(ta.recorte.Ops, t.Ops...)
		ta.recorte.P = append(ta.recorte.P, t.P...)
		ta.recorte.hay = true
	}
}

func transformarTrazado(t *Trazado, m Matriz) *Trazado {
	o := &Trazado{Ops: append([]uint8(nil), t.Ops...), P: make([]float64, len(t.P)), hay: t.hay}
	for k := 0; k+1 < len(t.P); k += 2 {
		o.P[k], o.P[k+1] = m.Aplicar(t.P[k], t.P[k+1])
	}
	return o
}

// glifoT3 ejecuta el procedimiento de un glifo Type 3.
func (it *Interprete) glifoT3(f *Tipo, code int, tam float64) {
	s := f.procs[code]
	if s == nil || it.prof >= profMax {
		return
	}
	ts := &it.gs.Texto
	m := f.matriz.Mul(Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}).Mul(it.txt.tm).Mul(it.gs.CTM)
	gs := it.gs
	gs.CTM = m
	rec := f.recT3
	if rec == nil {
		rec = it.recursos
	}
	h := it.subinterprete(it.dest, gs, rec)
	h.Ejecutar(it.c.contenido(it.doc, s))
}

// ---------------------------------------------------------------- tablas

// winAnsi: código -> Unicode (CP1252).
var winAnsi = func() [256]uint16 {
	var t [256]uint16
	for i := 32; i < 127; i++ {
		t[i] = uint16(i)
	}
	for i := 160; i < 256; i++ {
		t[i] = uint16(i)
	}
	extra := map[int]uint16{128: 0x20AC, 130: 0x201A, 131: 0x0192, 132: 0x201E, 133: 0x2026, 134: 0x2020, 135: 0x2021,
		136: 0x02C6, 137: 0x2030, 138: 0x0160, 139: 0x2039, 140: 0x0152, 142: 0x017D, 145: 0x2018, 146: 0x2019,
		147: 0x201C, 148: 0x201D, 149: 0x2022, 150: 0x2013, 151: 0x2014, 152: 0x02DC, 153: 0x2122, 154: 0x0161,
		155: 0x203A, 156: 0x0153, 158: 0x017E, 159: 0x0178}
	for k, v := range extra {
		t[k] = v
	}
	return t
}()

var macRoman = func() [256]uint16 {
	var t [256]uint16
	for i := 32; i < 127; i++ {
		t[i] = uint16(i)
	}
	alto := []uint16{0xC4, 0xC5, 0xC7, 0xC9, 0xD1, 0xD6, 0xDC, 0xE1, 0xE0, 0xE2, 0xE4, 0xE3, 0xE5, 0xE7, 0xE9, 0xE8,
		0xEA, 0xEB, 0xED, 0xEC, 0xEE, 0xEF, 0xF1, 0xF3, 0xF2, 0xF4, 0xF6, 0xF5, 0xFA, 0xF9, 0xFB, 0xFC,
		0x2020, 0xB0, 0xA2, 0xA3, 0xA7, 0x2022, 0xB6, 0xDF, 0xAE, 0xA9, 0x2122, 0xB4, 0xA8, 0x2260, 0xC6, 0xD8,
		0x221E, 0xB1, 0x2264, 0x2265, 0xA5, 0xB5, 0x2202, 0x2211, 0x220F, 0x3C0, 0x222B, 0xAA, 0xBA, 0x3A9, 0xE6, 0xF8,
		0xBF, 0xA1, 0xAC, 0x221A, 0x192, 0x2248, 0x2206, 0xAB, 0xBB, 0x2026, 0xA0, 0xC0, 0xC3, 0xD5, 0x152, 0x153,
		0x2013, 0x2014, 0x201C, 0x201D, 0x2018, 0x2019, 0xF7, 0x25CA, 0xFF, 0x178, 0x2044, 0x20AC, 0x2039, 0x203A, 0xFB01, 0xFB02,
		0x2021, 0xB7, 0x201A, 0x201E, 0x2030, 0xC2, 0xCA, 0xC1, 0xCB, 0xC8, 0xCD, 0xCE, 0xCF, 0xCC, 0xD3, 0xD4,
		0xF8FF, 0xD2, 0xDA, 0xDB, 0xD9, 0x131, 0x2C6, 0x2DC, 0xAF, 0x2D8, 0x2D9, 0x2DA, 0xB8, 0x2DD, 0x2DB, 0x2C7}
	for i, v := range alto {
		t[128+i] = v
	}
	return t
}()

// Nombres de glifo frecuentes (lista de Adobe, parte latina).
var nombresGlifo = map[string]rune{
	"space": ' ', "exclam": '!', "quotedbl": '"', "numbersign": '#', "dollar": '$', "percent": '%',
	"ampersand": '&', "quotesingle": '\'', "parenleft": '(', "parenright": ')', "asterisk": '*', "plus": '+',
	"comma": ',', "hyphen": '-', "period": '.', "slash": '/', "zero": '0', "one": '1', "two": '2', "three": '3',
	"four": '4', "five": '5', "six": '6', "seven": '7', "eight": '8', "nine": '9', "colon": ':', "semicolon": ';',
	"less": '<', "equal": '=', "greater": '>', "question": '?', "at": '@', "bracketleft": '[', "backslash": '\\',
	"bracketright": ']', "asciicircum": '^', "underscore": '_', "grave": '`', "braceleft": '{', "bar": '|',
	"braceright": '}', "asciitilde": '~', "quoteleft": 0x2018, "quoteright": 0x2019, "quotedblleft": 0x201C,
	"quotedblright": 0x201D, "bullet": 0x2022, "endash": 0x2013, "emdash": 0x2014, "ellipsis": 0x2026,
	"fi": 0xFB01, "fl": 0xFB02, "Euro": 0x20AC, "trademark": 0x2122, "copyright": 0xA9, "registered": 0xAE,
	"degree": 0xB0, "aacute": 0xE1, "eacute": 0xE9, "iacute": 0xED, "oacute": 0xF3, "uacute": 0xFA, "ntilde": 0xF1,
	"Aacute": 0xC1, "Eacute": 0xC9, "Iacute": 0xCD, "Oacute": 0xD3, "Uacute": 0xDA, "Ntilde": 0xD1,
	"udieresis": 0xFC, "Udieresis": 0xDC, "ccedilla": 0xE7, "Ccedilla": 0xC7, "agrave": 0xE0, "egrave": 0xE8,
	"questiondown": 0xBF, "exclamdown": 0xA1, "ordfeminine": 0xAA, "ordmasculine": 0xBA, "minus": 0x2212,
	"periodcentered": 0xB7, "section": 0xA7, "paragraph": 0xB6, "dagger": 0x2020, "daggerdbl": 0x2021,
	"guillemotleft": 0xAB, "guillemotright": 0xBB, "nbspace": 0xA0, "germandbls": 0xDF, "multiply": 0xD7,
	"divide": 0xF7, "plusminus": 0xB1, "mu": 0xB5, "adieresis": 0xE4, "odieresis": 0xF6, "Adieresis": 0xC4,
	"Odieresis": 0xD6, "acircumflex": 0xE2, "ecircumflex": 0xEA, "ocircumflex": 0xF4, "edieresis": 0xEB,
	"idieresis": 0xEF, "atilde": 0xE3, "otilde": 0xF5, "aring": 0xE5, "Aring": 0xC5, "ae": 0xE6, "AE": 0xC6,
	"oslash": 0xF8, "Oslash": 0xD8, "cent": 0xA2, "sterling": 0xA3, "yen": 0xA5, "florin": 0x192,
}

var runaANombre = func() map[rune]string {
	m := map[rune]string{}
	for k, v := range nombresGlifo {
		m[v] = k
	}
	for c := 'A'; c <= 'Z'; c++ {
		m[c] = string(c)
	}
	for c := 'a'; c <= 'z'; c++ {
		m[c] = string(c)
	}
	return m
}()

func nombreDeRuna(r rune) string {
	if n, ok := runaANombre[r]; ok {
		return n
	}
	return "uni" + strings.ToUpper(strconv.FormatInt(int64(r)+0x10000, 16)[1:])
}

func runaDeNombre(n string) rune {
	if n == "" {
		return 0
	}
	if len(n) == 1 {
		return rune(n[0])
	}
	if r, ok := nombresGlifo[n]; ok {
		return r
	}
	if strings.HasPrefix(n, "uni") && len(n) >= 7 {
		if v, err := strconv.ParseUint(n[3:7], 16, 32); err == nil {
			return rune(v)
		}
	}
	if strings.HasPrefix(n, "u") && len(n) >= 5 && len(n) <= 7 {
		if v, err := strconv.ParseUint(n[1:], 16, 32); err == nil {
			return rune(v)
		}
	}
	return 0
}
