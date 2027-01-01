package render

import (
	"bytes"
	"encoding/binary"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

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
	bloque  int  // cuántos BT van
	todas   bool // guardar también las letras opacas (ver opacasConOtras)
}

// glifo es el contorno de un glifo en unidades de texto (1 = tamaño de la fuente) y su tinta media.
type glifo struct {
	tr    *Trazado
	tinta float64
	caja  Rect // la de todos sus puntos, sin transformar
	par   bool // se rellena con par-impar (solo en las Type 3)
}

// glifoRapido: un glifo ya hecho y su código.
type glifoRapido struct {
	code int
	g    *glifo
}

// Fuente PDF ya preparada.
type Tipo struct {
	rapidos    [256]atomic.Pointer[glifoRapido] // los últimos, por código (ver glifoDe)
	tipo       int                              // 0 simple, 1 Type0, 3 Type3
	sf         *sfnt.Font
	prog       *programaFuente // CFF o Type 1 incrustado (si sfnt no lo lee)
	cmaps      *cmapsTT        // las cmap de una TrueType incrustada
	gidProg    [256]int
	upem       float64
	anchos     map[int]float64 // en milésimas
	anchoDef   float64
	gid        [256]sfnt.GlyphIndex
	runas      [256]rune
	cidGid     []uint16
	identGid   bool
	gidDirecto bool  // OpenType con CFF en una CIDFontType2: el CID, o lo que diga /CIDToGIDMap, ya es el glifo
	cm         *cmap // Type0: de bytes a CID
	// Escritura vertical: vector y avance por defecto, y los de cada CID (w1, vx, vy), en milésimas.
	dw2       [2]float64
	vert      map[int][3]float64
	de14      bool                       // es una de las 14 estándar: se dibuja con su forma aunque /Widths diga otra cosa
	coleccion string                     // la de Adobe de una Type0: "Japan1", "GB1", "CNS1", "Korea1" o ""
	conNombre bool                       // con susti: sf es la que se llama como la pedida, y no es de las 14
	susti     bool                       // no va incrustada: sf es una fuente parecida, y sus glifos se ajustan al ancho pedido
	aUnic     map[int]rune               // Type0 sin incrustar: el carácter de cada CID, por /ToUnicode
	simbolica bool                       // TrueType simbólica: los códigos van directos a la cmap
	porNombre map[string]sfnt.GlyphIndex // ver glifoPorNombre
	post      []byte                     // la tabla post, si se tiene
	mismoGid  bool                       // sustituida por la del mismo nombre: sin /ToUnicode, los CID son sus glifos
	asia      *fuenteAsia                // para pasar de carácter a CID (ver fuenteasia.go)
	deAsia    bool                       // sin incrustar: prog es el de asia
	media     int                        // ver cidMedia
	propia    bool                       // sustituta con su propia codificación (Symbol, ZapfDingbats)
	falta     float64                    // ancho de los códigos que no están en /Widths (/MissingWidth)
	// Type3
	procs      map[int]*pdf.Stream
	matriz     Matriz
	recT3      pdf.Dict
	mu         sync.Mutex
	glifos     map[int]*glifo
	tintaMedia float64
	tabla      atomic.Pointer[tablaTexto] // ver tablaSimple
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
	if !cachear {
		return deDirecto(c, o, sustitutos{}, func() *Tipo { return leerFuente(d, d.Dic(o)) })
	}
	return unaVez(c, c.fuentes, k, func() *Tipo { return leerFuente(d, d.Dic(o)) }, func(*Tipo) {})
}

// Fuentes que se adelantan como mucho (ver adelantarFuentes), y octetos comprimidos de la más grande.
const (
	maxFuentesAdelantadas = 16
	maxBytesFuente        = 4 << 20
)

// adelantarFuentes empieza a leer, cada una en su hilo, las fuentes incrustadas de una página mientras se descomprime y
// se interpreta su contenido, que esperará a la que le haga falta si aún no está. Si hay muchas, ninguna: puede que la
// página use dos.
func (c *Caches) adelantarFuentes(d *pdf.Doc, recursos pdf.Dict) {
	fs := d.Dic(recursos["Font"])
	if len(fs) < 2 || len(fs) > maxFuentesAdelantadas || runtime.NumCPU() < 2 {
		return
	}
	for _, o := range fs {
		k, cachear := claveObj(o)
		if !cachear {
			continue
		}
		c.mu.Lock()
		_, ya := c.fuentes[k]
		c.mu.Unlock()
		if ya {
			continue
		}
		d.EnSegundoPlano(func() {
			if incrustada(d, d.Dic(o)) {
				c.fuente(d, o)
			}
		})
	}
}

// incrustada dice si la fuente trae su programa y es de un tamaño normal.
func incrustada(d *pdf.Doc, fd pdf.Dict) bool {
	if a, ok := d.Resolver(fd["DescendantFonts"]).(pdf.Array); ok && len(a) > 0 {
		fd = d.Dic(a[0])
	}
	desc := d.Dic(fd["FontDescriptor"])
	for _, k := range []pdf.Name{"FontFile", "FontFile2", "FontFile3"} {
		if s, ok := d.Resolver(desc[k]).(*pdf.Stream); ok {
			n, _ := pdf.Int(d.Resolver(s.Dict["Length"]))
			return n > 0 && n <= maxBytesFuente
		}
	}
	return false
}

func leerFuente(d *pdf.Doc, fd pdf.Dict) *Tipo {
	f := &Tipo{anchos: map[int]float64{}, glifos: map[int]*glifo{}, matriz: Matriz{0.001, 0, 0, 0.001, 0, 0}}
	if fd == nil {
		f.sustituir(d, nil, "Helvetica")
		f.upem = float64(f.sf.UnitsPerEm())
		f.prepararSimple(d, nil, "Helvetica")
		return f
	}
	sub := d.Nombre(fd["Subtype"])
	base := string(d.Nombre(fd["BaseFont"]))
	if sub == "Type0" && len(d.Arr(fd["DescendantFonts"])) == 0 {
		enc := d.Resolver(fd["Encoding"])
		if _, ok := enc.(pdf.Dict); ok || enc == pdf.Name("WinAnsiEncoding") || enc == pdf.Name("MacRomanEncoding") {
			sub = "Type1" // dice ser compuesta, pero todo lo demás es de una simple
		}
	}
	switch sub {
	case "Type0":
		f.tipo = 1
		f.cm = leerCMap(d, fd["Encoding"])
		f.dw2 = [2]float64{880, -1000}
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
			if f.cm.vertical {
				if v := d.Nums(cid["DW2"]); len(v) >= 2 {
					f.dw2 = [2]float64{v[0], v[1]}
				}
				f.vert = leerVerticalesCID(d, d.Arr(cid["W2"]))
			}
			fdesc := d.Dic(cid["FontDescriptor"])
			f.sf, f.prog, f.cmaps = fuenteIncrustada(d, fdesc)
			if f.sf != nil && f.prog != nil {
				// OpenType con CFF. En una CIDFontType2, /CIDToGIDMap da el glifo; si no, el CID va por el charset.
				f.sf, f.cmaps, f.gidDirecto = nil, nil, d.Nombre(cid["Subtype"]) == "CIDFontType2"
			}
			switch m := d.Resolver(cid["CIDToGIDMap"]).(type) {
			case *pdf.Stream:
				b, _ := pdf.DecodificarAcotado(m, d)
				f.cidGid = make([]uint16, len(b)/2)
				for i := range f.cidGid {
					f.cidGid[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
				}
			default:
				f.identGid = true
			}
		}
		if cid != nil {
			f.prepararAsia(d, cid, base)
		}
		if f.sf == nil && f.prog == nil {
			f.sustituir(d, fd, base)
			f.identGid = false
			f.aUnic = leerAUnicode(d, fd["ToUnicode"], f.cm)
			f.mismoGid = d.Nombre(cid["Subtype"]) == "CIDFontType2" && f.sf != nil && abrirSis(nombreLlano(base)) != nil
			if !f.mismoGid {
				f.cidGid = nil
			}
		}
	case "Type3":
		f.tipo = 3
		if v := d.Nums(fd["FontMatrix"]); len(v) == 6 {
			f.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
		}
		f.recT3 = d.Dic(fd["Resources"])
		f.procs = map[int]*pdf.Stream{}
		procs := d.Dic(fd["CharProcs"])
		nombres := codificacion(d, fd)
		for code := 0; code < 256; code++ {
			if n := nombres[code]; n != "" {
				if s := d.Str(procs[pdf.Name(n)]); s != nil {
					f.procs[code] = s
				}
			}
		}
		leerAnchosSimples(d, fd, f.anchos)
		if len(f.anchos) == 0 {
			for code, s := range f.procs {
				f.anchos[code] = anchoT3(d, s)
			}
		}
		// Los anchos de Type3 están en espacio de glifo: se pasan a milésimas.
		for k, v := range f.anchos {
			x, _ := f.matriz.Vector(v, 0)
			f.anchos[k] = x * 1000
		}
	default:
		fdesc := d.Dic(fd["FontDescriptor"])
		if f.sf, f.prog, f.cmaps = fuenteIncrustada(d, fdesc); f.cmaps != nil {
			f.post = f.cmaps.tt["post"]
		}
		if f.sf == nil && f.prog == nil {
			f.sustituir(d, fd, base)
			f.de14 = sub == "Type1" && (anchosEstandar[base] != [256]uint16{} || strings.HasPrefix(base, "Courier"))
		}
		if p := f.prog; p != nil && f.sf != nil && sub == "TrueType" { // OpenType con CFF, por su cmap
			f.prog = nil
			f.prepararSimple(d, fd, base)
			f.prog = p
			nombres := codificacion(d, fd)
			for code, g := range f.gid {
				if f.gidProg[code] = int(g); g == 0 {
					f.gidProg[code] = p.glifoNombre(nombres[code])
				}
			}
			break
		} else if p != nil {
			f.sf, f.post = nil, nil // por los nombres de sus glifos
			if !p.cff2 {
				f.cmaps = nil
			}
		}
		f.prepararSimple(d, fd, base)
	}
	if f.sf != nil {
		f.upem = float64(f.sf.UnitsPerEm())
	}
	return f
}

// anchoT3 es el ancho que dice el propio glifo de una Type 3, con d0 o d1.
func anchoT3(d *pdf.Doc, s *pdf.Stream) float64 {
	b, _ := pdf.DecodificarAcotado(s, d)
	c := bytes.Fields(b[:min(len(b), 200)])
	for i, op := range c {
		if n := map[string]int{"d0": 2, "d1": 6}[string(op)]; n > 0 && i >= n {
			w, _ := strconv.ParseFloat(string(c[i-n]), 64)
			return w
		}
	}
	return 0
}

// sustituir pone en f una fuente parecida a la que el PDF no trae.
func (f *Tipo) sustituir(d *pdf.Doc, fd pdf.Dict, base string) {
	f.susti = true
	flags := 0
	if fd != nil {
		desc := d.Dic(fd["FontDescriptor"])
		if a := d.Arr(fd["DescendantFonts"]); desc == nil && len(a) > 0 {
			if cid := d.Dic(a[0]); cid != nil {
				desc = d.Dic(cid["FontDescriptor"])
			}
		}
		if desc != nil {
			flags, _ = pdf.Int(d.Resolver(desc["Flags"]))
		}
	}
	e := estiloDe(base, flags)
	if s := fuenteSustituta(base, e); s != nil {
		f.sf = s.sf
		f.conNombre = !deLas14(base) && s == abrirSis(nombreLlano(base)) // en este orden: abrirSis puede leer las carpetas
		if s.cmaps != nil {
			f.post = s.cmaps.tt["post"]
		}
		if e.familia == "symbol" || e.familia == "dingbats" {
			f.cmaps, f.propia = s.cmaps, true
		}
		return
	}
	f.sf = fuenteGoPara(base)
}

// fuenteIncrustada lee el programa de fuente del descriptor: TrueType u OpenType con sfnt, y si no, CFF
// (FontFile3) o Type 1 (FontFile) con los lectores propios.
func fuenteIncrustada(d *pdf.Doc, fdesc pdf.Dict) (*sfnt.Font, *programaFuente, *cmapsTT) {
	if fdesc == nil {
		return nil, nil, nil
	}
	for _, k := range []pdf.Name{"FontFile2", "FontFile3", "FontFile"} {
		s := d.Str(fdesc[k])
		if s == nil {
			continue
		}
		b, err := pdf.DecodificarAcotado(s, d)
		if err != nil || len(b) == 0 {
			continue
		}
		// Por su contenido, no por la clave: hay ficheros con un CFF en FontFile, o una TrueType en FontFile3.
		var p *programaFuente
		if t := leerTablasTT(b); t["CFF "] != nil && t["glyf"] == nil {
			// OpenType con CFF: los contornos, con el lector propio, que sabe de CID, de FontMatrix y de todos los operadores.
			upem := 0
			if h := t["head"]; len(h) >= 20 {
				upem = int(binary.BigEndian.Uint16(h[18:]))
			}
			if p, err = leerCFFde(t["CFF "], upem); err == nil {
				f, cm := abrirTrueType(b, &d.PasosFuentes)
				return f, p, cm
			}
		}
		if t := leerTablasTT(b); t["CFF2"] != nil && t["glyf"] == nil {
			if p, err = leerCFF2(t); err == nil {
				return nil, p, leerCmapsTT(t["cmap"])
			}
		}
		if bytes.HasPrefix(b, []byte("%!")) || b[0] == 0x80 {
			p, err = leerType1(b)
		} else {
			if f, cm := abrirTrueType(b, &d.PasosFuentes); f != nil {
				return f, nil, cm
			}
			if p, err = leerCFF(b); err != nil {
				p, err = leerType1(b)
			}
		}
		if err == nil {
			return nil, p, nil
		}
	}
	return nil, nil, nil
}

func leerAnchosCID(d *pdf.Doc, w pdf.Array, out map[int]float64) {
	quedan := maxAnchosCID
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
		c0, c1 = max(c0, 0), min(c1, maxCID)
		if quedan -= max(0, c1-c0); quedan < 0 {
			return
		}
		for c := c0; c <= c1; c++ {
			out[c] = v
		}
		i += 3
	}
}

// maxCID: un CID tiene 16 bits.
const maxCID = 65535

// maxAnchosCID: caracteres que se rellenan por rangos como mucho, sumándolos todos. Hay 65536 CID.
const maxAnchosCID = 1 << 21

// leerVerticalesCID lee /W2: avance vertical y vector de posición por CID (c [w1 vx vy ...] o c1 c2 w1 vx vy).
func leerVerticalesCID(d *pdf.Doc, w pdf.Array) map[int][3]float64 {
	quedan := maxAnchosCID
	out := map[int][3]float64{}
	for i := 0; i+1 < len(w); {
		c0, ok := pdf.Int(d.Resolver(w[i]))
		if !ok {
			break
		}
		if _, ok := d.Resolver(w[i+1]).(pdf.Array); ok {
			v := d.Nums(w[i+1])
			for k := 0; k+2 < len(v); k += 3 {
				out[c0+k/3] = [3]float64{v[k], v[k+1], v[k+2]}
			}
			i += 2
			continue
		}
		if i+4 >= len(w) {
			break
		}
		c1, _ := pdf.Int(d.Resolver(w[i+1]))
		v := d.Nums(w[i+2 : i+5])
		c0, c1 = max(c0, 0), min(c1, maxCID)
		if quedan -= max(0, c1-c0); quedan < 0 {
			break
		}
		for c := c0; c <= c1; c++ {
			out[c] = [3]float64{v[0], v[1], v[2]}
		}
		i += 5
	}
	return out
}

// vertical da el avance y el vector de posición de un CID en escritura vertical, en milésimas.
func (f *Tipo) vertical(cid int) (w1, vx, vy float64) {
	cid = f.cidDe(cid)
	if v, ok := f.vert[cid]; ok {
		return v[0], v[1], v[2]
	}
	return f.dw2[1], f.ancho(cid) / 2, f.dw2[0]
}

// deLas14 dice si el nombre es de una familia de las 14 estándar o de sus equivalentes de siempre, de las mismas medidas.
func deLas14(base string) bool {
	n := nombreLlano(base)
	for _, e := range [...]string{"bold", "italic", "oblique", "roman", "regular"} {
		n = strings.ReplaceAll(n, e, "")
	}
	switch n {
	case "helvetica", "times", "courier", "arial", "timesnew", "couriernew", "symbol", "zapfdingbats":
		return true
	}
	return false
}

// metricaEstandar elige las métricas de la fuente estándar que mejor va con el nombre base.
func metricaEstandar(base string) *[256]uint16 {
	b := strings.ToLower(base)
	negrita := strings.Contains(b, "bold") || strings.Contains(b, "black") || strings.Contains(b, "heavy")
	cursiva := strings.Contains(b, "italic") || strings.Contains(b, "oblique")
	n := "Helvetica"
	switch {
	case strings.Contains(b, "courier") || strings.Contains(b, "mono"):
		return nil // la Go Mono también mide 600
	case strings.Contains(b, "symbol") || strings.Contains(b, "dingbats"):
		return nil
	case strings.Contains(b, "times"):
		switch {
		case negrita && cursiva:
			n = "Times-BoldItalic"
		case negrita:
			n = "Times-Bold"
		case cursiva:
			n = "Times-Italic"
		default:
			n = "Times-Roman"
		}
	case negrita:
		n = "Helvetica-Bold"
	}
	t := anchosEstandar[n]
	return &t
}

// anchoNotdef14: lo que avanza .notdef en una de las 14 estándar.
func anchoNotdef14(base string) float64 {
	switch {
	case strings.HasPrefix(base, "Courier"):
		return 600
	case strings.HasPrefix(base, "Times"), base == "Symbol":
		return 250
	}
	return 278
}

func leerAnchosSimples(d *pdf.Doc, fd pdf.Dict, out map[int]float64) {
	first, _ := pdf.Int(d.Resolver(fd["FirstChar"]))
	ultimo, hay := pdf.Int(d.Resolver(fd["LastChar"]))
	for k, v := range d.Arr(fd["Widths"]) {
		if hay && ultimo >= first && first+k > ultimo {
			break // los que sobran no cuentan
		}
		f, _ := d.Num(v)
		out[first+k] = f
	}
}

func (f *Tipo) prepararSimple(d *pdf.Doc, fd pdf.Dict, base string) {
	if fd != nil {
		leerAnchosSimples(d, fd, f.anchos)
	}
	nombres, dichos := codificacionDe(d, fd)
	simbolica, marcada := false, false // marcada: lo dice /Flags, aunque haya /Encoding
	conDif := false                    // /Encoding es un diccionario
	if fd != nil {
		if desc := d.Dic(fd["FontDescriptor"]); desc != nil {
			fl, _ := pdf.Int(d.Resolver(desc["Flags"]))
			simbolica = fl&4 != 0
			marcada = simbolica
			f.falta, _ = d.Num(desc["MissingWidth"])
		}
		switch e := d.Resolver(fd["Encoding"]).(type) {
		case pdf.Dict:
			simbolica, conDif = false, true
		case pdf.Name:
			simbolica = simbolica && !codificacionConocida(string(e))
		}
	}
	if f.prog != nil {
		// Manda lo que diga /Encoding, y si ese nombre no está en la fuente es .notdef; lo que no diga, la codificación de la
		// fuente (9.6.5.2).
		for code := 0; code < 256; code++ {
			n := nombres[code]
			if !dichos[code] {
				f.gidProg[code] = f.prog.glifoNombre(f.prog.codif[code])
			} else if g := f.prog.glifoNombre(n); g != 0 || n == ".notdef" {
				f.gidProg[code] = g
			} else if strings.IndexByte(n, '.') < 0 { // A.alt no es la A
				r := runaDeNombre(n)
				if g = f.prog.glifoRuna(r); g == 0 { // otra forma de escribir el guion y el espacio (anexo D.2, notas 5 y 6)
					switch r {
					case 0xAD:
						g = f.prog.glifoRuna('-')
					case 0xA0:
						g = f.prog.glifoRuna(' ')
					}
				}
				f.gidProg[code] = g
			}
			if c := f.cmaps; f.prog.cff2 && c != nil && f.gidProg[code] == 0 {
				// Sin nombres: por el carácter, o por el código en una simbólica.
				r := runaDeNombre(n)
				if r == 0 && n == "" {
					r = rune(winAnsi[code])
				}
				if g := buscarCmap(c.unicode, uint32(r)); g != 0 && r != 0 {
					f.gidProg[code] = g
				} else if g = c.runa(r); g != 0 {
					f.gidProg[code] = g
				} else {
					f.gidProg[code] = c.simbolo(code)
				}
			}
		}
	}
	if c := f.cmaps; c != nil && c.unicode == nil && f.prog == nil {
		// Sin subtabla Unicode, en una fuente marcada como simbólica los códigos van directos a la (3, 0), o a la (1, 0) si
		// /Encoding es un diccionario o los glifos no tienen nombre, diga /Encoding lo que diga (9.6.5.4). Y si no hay
		// /Encoding, también a la (3, 0).
		if marcada && (c.simbolos != nil || c.mac != nil && (conDif || !c.conNombres())) || c.simbolos != nil && fd != nil && d.Resolver(fd["Encoding"]) == nil {
			simbolica = true
		}
	}
	if c := f.cmaps; f.prog == nil && !f.susti && c != nil && fd != nil && d.Resolver(fd["Encoding"]) == nil &&
		(c.vacia() && c.conNombres() || c.unicode != nil && !marcada) {
		// Una TrueType incrustada sin /Encoding, con cmap Unicode o solo con los nombres de los glifos: los códigos se leen
		// como WinAnsi. En las que no van incrustadas, como StandardEncoding.
		for code, u := range winAnsi {
			if nombres[code] = ""; u != 0 {
				nombres[code] = nombreDeRuna(rune(u))
			}
		}
	}
	f.simbolica = simbolica
	var buf sfnt.Buffer
	for code := 0; code < 256; code++ {
		r := runaDeNombre(nombres[code])
		if r == 0 && nombres[code] == "" && !(f.susti && fd != nil) {
			r = rune(winAnsi[code])
		}
		f.runas[code] = r
		if f.sf == nil {
			continue
		}
		var g sfnt.GlyphIndex
		if f.propia {
			// Symbol y ZapfDingbats: por nombre si /Differences lo dice; si no, por el código.
			if dichos[code] && nombres[code] != "" {
				if g = f.glifoPorNombre(&buf, nombres[code]); g == 0 && r != 0 {
					g, _ = f.sf.GlyphIndex(&buf, r)
				}
			}
			if g == 0 {
				g = sfnt.GlyphIndex(f.cmaps.simbolo(code))
			}
			f.gid[code] = g
			continue
		}
		if simbolica && f.cmaps != nil {
			g = sfnt.GlyphIndex(f.cmaps.simbolo(code))
		}
		if simbolica && g == 0 {
			g, _ = f.sf.GlyphIndex(&buf, rune(0xF000+code))
			if g == 0 {
				g, _ = f.sf.GlyphIndex(&buf, rune(code))
			}
		}
		if g == 0 && r != 0 {
			if f.cmaps.soloMac() {
				// sfnt busca en ella el carácter Unicode sin pasarlo a Mac Roman: daría la ˆ por la ö.
				g = sfnt.GlyphIndex(f.cmaps.runa(r))
			} else {
				if c := f.cmaps; !f.susti && c != nil {
					if g = sfnt.GlyphIndex(buscarCmap(c.unicode, uint32(r))); g == 0 && c.unicode == nil && (dichos[code] || conDif) && !marcada {
						// No simbólica: por la (1, 0) antes que por la (3, 0) (9.6.5.4).
						g = sfnt.GlyphIndex(c.runa(r))
					}
				}
				if g == 0 {
					g, _ = f.sf.GlyphIndex(&buf, r)
				}
			}
		}
		if g == 0 && nombres[code] != "" {
			// Nombre de glifo en la tabla post de la fuente.
			g = f.glifoPorNombre(&buf, nombres[code])
			if g == 0 && marcada && f.cmaps != nil {
				g = sfnt.GlyphIndex(f.cmaps.simbolo(code))
			}
			if g == 0 && !f.susti && dichos[code] {
				g = sfnt.GlyphIndex(glifoNumerado(nombres[code], f.sf.NumGlyphs()))
			}
		}
		if g == 0 && f.cmaps != nil {
			g = sfnt.GlyphIndex(f.cmaps.runa(r))
			if g == 0 && (marcada || r == 0 || f.cmaps.unicode == nil) {
				g = sfnt.GlyphIndex(f.cmaps.simbolo(code))
			}
			if g == 0 && f.cmaps.vacia() && !f.cmaps.conNombres() && code < f.sf.NumGlyphs() {
				g = sfnt.GlyphIndex(code) // sin cmap ni nombres: los códigos son los glifos
			}
		}
		f.gid[code] = g
	}
	// Anchos que no vienen: los del programa incrustado.
	if len(f.anchos) == 0 && f.prog != nil {
		for code := 0; code < 256; code++ {
			_, w := f.prog.contorno(f.gidProg[code])
			f.anchos[code] = w
		}
	}
	// Anchos de las 14 estándar si no vienen: los de sus métricas; lo que no esté en ellas, los de la fuente Go.
	if len(f.anchos) == 0 && f.sf != nil {
		if f.susti {
			if t := metricaEstandar(base); t != nil && !f.conNombre {
				for code := 0; code < 256; code++ {
					r := f.runas[code]
					if nombres[code] == ".notdef" { // sin glifo, pero el hueco es el de su código
						r = rune(winAnsi[code])
					}
					for c, u := range winAnsi {
						if u != 0 && rune(u) == r && t[c] != 0 {
							f.anchos[code] = float64(t[c])
							break
						}
					}
				}
			}
		}
		upem := float64(f.sf.UnitsPerEm())
		for code := 0; code < 256; code++ {
			if _, ok := f.anchos[code]; ok {
				continue
			}
			if f.gid[code] == 0 && f.susti {
				if f.de14 { // el del .notdef de cada una
					f.anchos[code] = anchoNotdef14(base)
				}
				continue
			}
			adv, err := f.sf.GlyphAdvance(&buf, f.gid[code], fixed.Int26_6(f.sf.UnitsPerEm())<<6, font.HintingNone)
			if err == nil {
				f.anchos[code] = float64(adv) / 64 / upem * 1000
			}
		}
	}
}

// indicePost: el nombre que tiene un glifo en una tabla post de la versión 2. De 258 en adelante son los de la propia
// tabla.
func indicePost(post []byte, gi int) int {
	if len(post) < 36+2*gi {
		return -1
	}
	return int(binary.BigEndian.Uint16(post[34+2*gi:]))
}

// nombresPost: los nombres propios de una tabla post de la versión 2; nil si es otra. sfnt recorre la lista desde el
// principio por cada uno que se le pide.
func nombresPost(post []byte, glifos int) []string {
	if len(post) < 34+2*glifos || binary.BigEndian.Uint32(post) != 0x20000 {
		return nil
	}
	r := []string{}
	for b := post[34+2*glifos:]; len(b) > 0 && len(b) > int(b[0]) && len(r) < 1<<15-258; b = b[1+int(b[0]):] {
		r = append(r, string(b[1:1+int(b[0])]))
	}
	return r
}

// glifoPorNombre busca un nombre de glifo en la tabla post de la fuente.
func (f *Tipo) glifoPorNombre(buf *sfnt.Buffer, nombre string) sfnt.GlyphIndex {
	if f.porNombre == nil {
		f.porNombre = map[string]sfnt.GlyphIndex{}
		n := min(f.sf.NumGlyphs(), 4096)
		propios := nombresPost(f.post, f.sf.NumGlyphs())
		for gi := range n {
			var nm string
			var err error
			if k := indicePost(f.post, gi); propios != nil && k >= 258 && k-258 < len(propios) {
				nm = propios[k-258]
			} else if nm, err = f.sf.GlyphName(buf, sfnt.GlyphIndex(gi)); err != nil {
				break
			}
			if _, ya := f.porNombre[nm]; !ya {
				f.porNombre[nm] = sfnt.GlyphIndex(gi)
			}
		}
	}
	return f.porNombre[nombre]
}

// glifoNumerado: los nombres que solo son un número de glifo (g123, glyph123, cid123, index123).
func glifoNumerado(nombre string, ng int) int {
	for _, p := range [...]string{"glyph", "index", "cid", "gid", "g"} {
		if s, ok := strings.CutPrefix(nombre, p); ok {
			if v, err := strconv.Atoi(s); err == nil && v > 0 && v < ng {
				return v
			}
		}
	}
	return 0
}

func codificacionConocida(n string) bool {
	return n == "WinAnsiEncoding" || n == "MacRomanEncoding" || n == "StandardEncoding" || n == "MacExpertEncoding"
}

// codificacion devuelve el nombre de glifo de cada código.
func codificacion(d *pdf.Doc, fd pdf.Dict) [256]string {
	n, _ := codificacionDe(d, fd)
	return n
}

// codificacionDe devuelve también qué códigos nombra el PDF (los demás los pone la fuente).
func codificacionDe(d *pdf.Doc, fd pdf.Dict) ([256]string, [256]bool) {
	var n [256]string
	var dichos [256]bool
	base := "WinAnsiEncoding"
	dicha := false
	if fd != nil && (d.Nombre(fd["Subtype"]) != "TrueType" || d.Resolver(fd["Encoding"]) == nil) {
		base = "StandardEncoding"
	}
	var dif pdf.Array
	if fd != nil {
		switch e := d.Resolver(fd["Encoding"]).(type) {
		case pdf.Name:
			if codificacionConocida(string(e)) {
				base, dicha = string(e), true
			}
		case pdf.Dict:
			if b := d.Nombre(e["BaseEncoding"]); codificacionConocida(string(b)) {
				base, dicha = string(b), true
			} else if d.Nombre(fd["Subtype"]) == "Type3" {
				base = ""
			}
			dif = d.Arr(e["Differences"])
		}
	}
	for c := 0; c < 256; c++ {
		dichos[c] = dicha // también los que deja vacíos: no son los de la fuente
		if base == "StandardEncoding" {
			if s := nombreEstandar(c); s != ".notdef" {
				n[c] = s
			}
			continue
		}
		var r rune
		switch base {
		case "MacRomanEncoding":
			if r = rune(macRoman[c]); c == 0xDB {
				r = '¤' // en la norma (anexo D) sigue siendo la moneda genérica; Apple puso después el euro
			}
		case "MacExpertEncoding":
			n[c] = nombresMacExpert()[c]
		case "":
		default:
			if r = rune(winAnsi[c]); r == 0 && c > 0o40 && dicha {
				r = '•' // los códigos sin usar son viñetas (anexo D.2, nota 3)
			}
		}
		if r != 0 {
			n[c] = nombreDeRuna(r)
		}
	}
	code := 0
	for _, x := range dif {
		switch v := d.Resolver(x).(type) {
		case int: // un número con decimales no es un código
			code = v
		case pdf.Name:
			if code >= 0 && code < 256 {
				n[code], dichos[code] = string(v), true
			}
			code++
		}
	}
	return n, dichos
}

// ---------------------------------------------------------------- glifos

func (f *Tipo) ancho(code int) float64 {
	code = f.cidDe(code)
	if w, ok := f.anchos[code]; ok {
		return w
	}
	if f.tipo == 1 {
		return f.anchoDef
	}
	return f.falta
}

// glifoDe devuelve el contorno del código en unidades de texto.
func (f *Tipo) glifoDe(code int) *glifo {
	// Las bandas preguntan a la vez por cada letra: lo de siempre, sin cerrojo.
	sitio := &f.rapidos[uint(code)%uint(len(f.rapidos))]
	if r := sitio.Load(); r != nil && r.code == code {
		return r.g
	}
	f.mu.Lock()
	g, ok := f.glifos[code]
	f.mu.Unlock()
	if ok {
		sitio.Store(&glifoRapido{code, g})
		return g
	}
	g = &glifo{tr: &Trazado{}}
	pedido := code
	if code >= baseUni && !f.deAsia && !f.susti {
		code = f.cidDe(code) // incrustada: sus glifos van por CID
	}
	if f.prog != nil {
		gid := 0
		recta := false // el glifo ya es el de escritura vertical
		cambia := false
		switch {
		case f.deAsia && code >= baseUni:
			r := rune(code - baseUni)
			c := cidVertical(f.coleccion, r)
			cambia = c != 0
			if cambia && f.cm.vertical && !f.asia.big5 {
				gid = f.prog.glifoCID(c)
				recta = gid != 0
			}
			if v := formasVerticales[r]; v != 0 && f.cm.vertical && gid == 0 && cambia {
				gid = buscarCmap(f.asia.cmaps.unicode, uint32(v))
				recta = gid != 0
			}
			if gid == 0 {
				gid = buscarCmap(f.asia.cmaps.unicode, uint32(r))
			}
		case f.tipo == 1 && f.gidDirecto && f.cidGid == nil:
			gid = code
		case f.tipo == 1 && f.cidGid != nil && (f.gidDirecto || !f.prog.esCID):
			if gid = code; code < len(f.cidGid) { // de donde acabe la tabla en adelante, como Identity
				gid = int(f.cidGid[code])
			}
		case f.tipo == 1:
			gid = f.prog.glifoCID(code)
		case code >= 0 && code < 256:
			gid = f.gidProg[code]
		}
		if gid != 0 || !f.deAsia { // en una incrustada, .notdef también se dibuja
			var w float64
			g.tr, w = f.prog.contorno(gid)
			if f.deAsia && f.cm.vertical {
				if girados[rune(pedido-baseUni)] && cambia && !recta {
					g.tr = transformarTrazado(g.tr, Matriz{0, -1, 1, 0, w/2000 - 0.38, w/2000 + 0.38})
				}
			} else if pide := f.ancho(pedido); f.deAsia && w > 0 && pide > 0 && pide != w {
				g.tr = transformarTrazado(g.tr, Matriz{recortar(pide/w, 0.5, 1), 0, 0, 1, 0, 0}) // se estrecha, pero no se estira
			}
		}
	} else if f.sf != nil {
		var gid sfnt.GlyphIndex
		sf, upem := f.sf, f.upem
		girar := false // tumbarlo: es de los que en vertical van con el texto, y la fuente no trae su otra forma
		switch {
		case f.tipo == 1 && f.identGid:
			gid = sfnt.GlyphIndex(code)
		case f.tipo == 1 && f.cidGid != nil:
			if gid = sfnt.GlyphIndex(code); code < len(f.cidGid) {
				gid = sfnt.GlyphIndex(f.cidGid[code])
			}
		case f.tipo == 1 && f.mismoGid && f.aUnic[code] == 0:
			gid = sfnt.GlyphIndex(code)
		case f.tipo == 1:
			var buf sfnt.Buffer
			r := rune(code)
			if code >= baseUni {
				r -= baseUni
			} else if f.aUnic != nil {
				r = f.aUnic[code]
			}
			if f.susti && f.cm.vertical && cidVertical(f.coleccion, r) != 0 {
				if v := formasVerticales[r]; v != 0 {
					if u := abrirSis("arialunicode"); u != nil {
						if g, _ := u.sf.GlyphIndex(&buf, v); g != 0 {
							gid, sf, upem = g, u.sf, float64(u.sf.UnitsPerEm())
						}
					}
				}
				girar = gid == 0 && girados[r]
			}
			if gid != 0 {
				break
			}
			if gid, _ = f.sf.GlyphIndex(&buf, r); gid == 0 && r > 0x7F {
				// Lo que no tiene la sustituta (chino, coreano...), de una que lo tiene casi todo.
				if u := abrirSis("arialunicode"); u != nil {
					if g, _ := u.sf.GlyphIndex(&buf, r); g != 0 {
						gid, sf, upem = g, u.sf, float64(u.sf.UnitsPerEm())
					}
				}
			}
		default:
			if code >= 0 && code < 256 {
				gid = f.gid[code]
			}
		}
		propia := !f.susti && f.cmaps != nil && sf == f.sf
		if (gid != 0 || !f.susti && f.gidCeroVale(code)) && !(propia && f.cmaps.tt.desmedido(int(gid))) {
			var buf sfnt.Buffer
			ppem := fixed.Int26_6(sf.UnitsPerEm()) << 6
			var segs sfnt.Segments
			err := errTT
			if desborda := propia && f.cmaps.tt.desborda(int(gid)); !desborda {
				segs, err = sf.LoadGlyph(&buf, gid, ppem, nil)
			}
			if err != nil && propia {
				segs, err = f.cmaps.tt.segmentos(int(gid))
			}
			if err == nil {
				s := 1 / (64 * upem)
				t := g.tr
				ex := s // escala horizontal
				if f.susti && !f.de14 {
					adv, err := sf.GlyphAdvance(&buf, gid, ppem, font.HintingNone)
					w, dicho := f.anchos[f.cidDe(code)]
					if f.tipo == 1 && !dicho {
						w = f.anchoDef
					}
					if w /= 1000; err == nil && adv > 0 && w > 0 {
						tope := 2.
						if f.coleccion != "" {
							tope = 1
						}
						ex *= recortar(w/(float64(adv)*s), 0.5, tope)
					}
				}
				if !f.susti {
					if k := f.cmaps.sangria(int(gid), 0); k != 0 {
						for i := range segs {
							for j := range segs[i].Args {
								segs[i].Args[j].X += fixed.Int26_6(k * 64)
							}
						}
					}
				}
				var cx, cy float64
				for _, sg := range segs {
					a := sg.Args
					switch sg.Op {
					case sfnt.SegmentOpMoveTo:
						t.Cerrar()
						cx, cy = float64(a[0].X)*ex, -float64(a[0].Y)*s
						t.Mover(cx, cy)
					case sfnt.SegmentOpLineTo:
						cx, cy = float64(a[0].X)*ex, -float64(a[0].Y)*s
						t.Linea(cx, cy)
					case sfnt.SegmentOpQuadTo:
						qx, qy := float64(a[0].X)*ex, -float64(a[0].Y)*s
						x, y := float64(a[1].X)*ex, -float64(a[1].Y)*s
						t.Curva(cx+2.0/3*(qx-cx), cy+2.0/3*(qy-cy), x+2.0/3*(qx-x), y+2.0/3*(qy-y), x, y)
						cx, cy = x, y
					case sfnt.SegmentOpCubeTo:
						x, y := float64(a[2].X)*ex, -float64(a[2].Y)*s
						t.Curva(float64(a[0].X)*ex, -float64(a[0].Y)*s, float64(a[1].X)*ex, -float64(a[1].Y)*s, x, y)
						cx, cy = x, y
					}
				}
				t.Cerrar()
				if adv, err := sf.GlyphAdvance(&buf, gid, ppem, font.HintingNone); girar && err == nil {
					w := float64(adv) * ex
					g.tr = transformarTrazado(t, Matriz{0, -1, 1, 0, w/2 - 0.38, w/2 + 0.38})
				}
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
	g.tinta = math.Abs(area/2) / (w * 0.7) // más de 1, si se sale del cuerpo
	g.caja = g.tr.Caja(Identidad)
	f.mu.Lock()
	f.glifos[code] = g
	f.mu.Unlock()
	return g
}

// gidCeroVale: si el código, que da el glifo 0 de una fuente incrustada, se dibuja con él (.notdef). En una fuente
// simple, solo si el PDF cuenta con ese código (le da ancho); en las que no son simbólicas, los de control no.
func (f *Tipo) gidCeroVale(code int) bool {
	if f.tipo == 1 {
		return true
	}
	control := code == '\t' || code == '\n' || code == '\r'
	return f.anchos[code] > 0 && (f.simbolica || !control)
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
		it.pintarGuardadas()
		ta.bloque++
		ta.tm, ta.tlm = Identidad, Identidad
		ta.dentro = true
		ta.recorte = nil
	case "ET":
		it.pintarGuardadas()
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
		if v := num(1); v != nil && v[0] >= 0 && v[0] < 8 {
			ts.Tr = int(v[0])
		}
	case "Tf":
		if len(ops) >= 2 && ops[len(ops)-2].t == tNombre {
			if u := &it.ultTf; u.f != nil && bytes.Equal(u.nombre, ops[len(ops)-2].s) {
				ts.Fuente = u.f
			} else {
				nombre := pdf.Name(ops[len(ops)-2].s)
				fo := it.doc.Dic(it.recursos["Font"])[nombre]
				for h := it.padre; fo == nil && h != nil; h = h.padre {
					fo = it.doc.Dic(h.recursos["Font"])[nombre] // no está en los recursos del formulario: la de quien lo usa
				}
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
					it.mostrar(unsafe.Slice(unsafe.StringData(string(v)), len(v))) // sin copiar: mostrar solo lee
				case int, float64:
					f, _ := pdf.Num(v)
					it.ajustarTexto(f)
				}
			}
		} else if len(ops) >= 1 && ops[len(ops)-1].t == tLista {
			it.mostrarLista(ops[len(ops)-1].s)
		}
	}
}

// ajustarTexto: un número de TJ (milésimas del cuerpo, hacia atrás).
func (it *Interprete) ajustarTexto(f float64) {
	ts, ta := &it.gs.Texto, &it.txt
	if ts.Fuente != nil && ts.Fuente.cm != nil && ts.Fuente.cm.vertical {
		ta.tm = Matriz{1, 0, 0, 1, 0, -f / 1000 * ts.Tam}.Mul(ta.tm)
		return
	}
	ta.tm = Matriz{1, 0, 0, 1, -f / 1000 * ts.Tam * ts.Tz, 0}.Mul(ta.tm)
}

// mostrarLista hace TJ con el array tal cual está en el contenido (ver listaCruda).
func (it *Interprete) mostrarLista(b []byte) {
	for i := 1; i < len(b); {
		switch c := b[i]; {
		case c == '(':
			a := i + 1
			i = a + bytes.IndexByte(b[a:], ')')
			it.mostrar(b[a:i:i])
			i++
		case c == ']' || pdf.EsBlanco(c):
			i++
		default:
			var f float64
			f, i = leerNumeroRapido(b, i)
			it.ajustarTexto(f)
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
	if f.cm == nil && f.tipo != 3 && (ts.Tr == 0 || ts.Tr == 3) {
		// Cadena diminuta de una fuente simple: solo hace falta el avance y la tinta media, sin glifos.
		trm := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
		if t := math.Sqrt(math.Abs(trm.Det())); t < 1.5 && it.mostrarDiminuto(f, s, t) {
			return
		}
	}
	// Códigos.
	var codes []int
	var espacios []bool // cuáles son el código 32 de un byte (el único al que se aplica Tw)
	vertical := false
	if f.cm != nil {
		vertical = f.cm.vertical
		for i := 0; i < len(s); {
			cid, n := f.cm.siguiente(s[i:])
			codes = append(codes, cid)
			espacios = append(espacios, n == 1 && s[i] == 32)
			i += max(n, 1)
		}
	} else {
		for _, c := range s {
			codes = append(codes, int(c))
		}
	}
	modo := ts.Tr
	invisible := modo == 3
	// Matriz de texto -> dispositivo para medir el tamaño.
	trm := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
	tamDisp := math.Sqrt(math.Abs(trm.Det()))
	diminuto := tamDisp < 1.5 && f.tipo == 1 && (modo == 0 || modo == 3) && !vertical
	if diminuto && !invisible {
		alcance := 0.0
		for _, code := range codes {
			alcance = max(alcance, f.glifoDe(code).caja.alcance())
		}
		diminuto = tamDisp*alcance < 1.5*maxAlcance
	}
	var cajaIni Matriz
	var avanceTotal float64
	var tinta float64
	if diminuto {
		cajaIni = ta.tm
		if it.apunte != nil {
			it.apunte.todo()
		}
	}
	for k, code := range codes {
		w0 := f.ancho(code) / 1000
		if f.tipo == 3 {
			// Anchos de Type 3 ya pasados a milésimas.
		}
		var w1, vx, vy float64
		if vertical {
			w1, vx, vy = f.vertical(code)
		}
		if !invisible && (!it.soloEstado || (modo >= 4 && f.tipo != 3)) {
			if diminuto {
				g := f.glifoDe(code)
				tinta += g.tinta * w0
			} else if f.tipo == 3 {
				it.glifoT3(f, code, tam)
			} else {
				g := f.glifoDe(code)
				if !g.tr.Vacio() {
					m := Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}.Mul(ta.tm).Mul(it.gs.CTM)
					if vertical {
						m = Matriz{1, 0, 0, 1, -vx / 1000, -vy / 1000}.Mul(m)
					}
					if it.apunte != nil || modo != 0 || !it.fuera(&g.caja, &m) {
						it.pintarGlifo(g.tr, m, modo, ta)
					}
				}
			}
		}
		// Avance.
		esp := ts.Tc
		if espacios == nil && code == 32 || espacios != nil && espacios[k] {
			esp += ts.Tw
		}
		if vertical {
			ta.tm = Matriz{1, 0, 0, 1, 0, w1/1000*tam + esp}.Mul(ta.tm)
			continue
		}
		tx := (w0*tam + esp) * ts.Tz
		avanceTotal += tx
		ta.tm = Matriz{1, 0, 0, 1, tx, 0}.Mul(ta.tm)
	}
	if diminuto && !invisible && avanceTotal != 0 && !it.soloEstado {
		// Caja de la cadena con la tinta media de sus glifos.
		alfa := tinta / max(1e-9, avanceTotal/(tam*ts.Tz))
		alto := tam * 0.7 * max(alfa, 1) // lo que no cabe a lo ancho
		alfa = min(alfa, 1)
		m := cajaIni.Mul(it.gs.CTM)
		if it.diminutoPintable(&it.gs.Relleno) {
			var q [8]float64
			q[0], q[1] = m.Aplicar(0, ts.Ts)
			q[2], q[3] = m.Aplicar(avanceTotal, ts.Ts)
			q[4], q[5] = m.Aplicar(avanceTotal, ts.Ts+alto)
			q[6], q[7] = m.Aplicar(0, ts.Ts+alto)
			if it.pintarDiminuto(q[:], &it.gs.Relleno, it.gs.AlfaR*float32(alfa)) {
				return
			}
		}
		tr := &Trazado{}
		tr.Rect(0, ts.Ts, avanceTotal, alto)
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
// 1,5 píxeles, los que dice t. Pinta una caja con la tinta media de sus glifos y avanza la matriz de texto. No hace nada, y
// lo dice, si así no se parecería: con las letras muy separadas, o que se salen con mucho del cuerpo.
func (it *Interprete) mostrarDiminuto(f *Tipo, s []byte, t float64) bool {
	ts := &it.gs.Texto
	ta := &it.txt
	tam := ts.Tam
	tab := f.tablaSimple()
	invisible := ts.Tr == 3
	cajaIni := ta.tm
	var avanceTotal, tinta, juntas float64
	for _, c := range s {
		e := &tab.v[c]
		tinta += e[1] * e[0]
		juntas += e[0]
		esp := ts.Tc
		if c == 32 {
			esp += ts.Tw
		}
		avanceTotal += (e[0]*tam + esp) * ts.Tz
	}
	if !invisible && (t*tab.alcance >= 1.5*maxAlcance || len(s) > 1 && math.Abs(avanceTotal) > 3*math.Abs(juntas*tam*ts.Tz)) {
		return false
	}
	if it.apunte != nil {
		it.apunte.todo()
	}
	ta.tm = Matriz{1, 0, 0, 1, avanceTotal, 0}.Mul(ta.tm)
	if invisible || avanceTotal == 0 || it.soloEstado {
		return true
	}
	alfa := tinta / max(1e-9, avanceTotal/(tam*ts.Tz))
	alto := tam * 0.7 * max(alfa, 1) // lo que no cabe a lo ancho
	alfa = min(alfa, 1)
	m := cajaIni.Mul(it.gs.CTM)
	if it.diminutoPintable(&it.gs.Relleno) {
		var q [8]float64
		q[0], q[1] = m.Aplicar(0, ts.Ts)
		q[2], q[3] = m.Aplicar(avanceTotal, ts.Ts)
		q[4], q[5] = m.Aplicar(avanceTotal, ts.Ts+alto)
		q[6], q[7] = m.Aplicar(0, ts.Ts+alto)
		if it.pintarDiminuto(q[:], &it.gs.Relleno, it.gs.AlfaR*float32(alfa)) {
			return true
		}
	}
	tr := &Trazado{}
	tr.Rect(0, ts.Ts, avanceTotal, alto)
	l := NuevasLineas()
	LineasRelleno(tr.Aplanar(m, tolAplanado), l)
	if cov := Rasterizar(l, it.limite(), false); cov != nil {
		cov = it.conRecorte(cov)
		it.pintar(cov, &it.gs.Relleno, it.gs.AlfaR*float32(alfa))
	}
	return true
}

// maxAlcance: cuerpos que puede medir una letra desde su origen para tratarla como de su cuerpo.
const maxAlcance = 4

// alcance: hasta dónde llega la caja desde el origen.
func (c Rect) alcance() float64 {
	if c.X0 > c.X1 || c.Y0 > c.Y1 {
		return 0
	}
	return max(-c.X0, c.X1, -c.Y0, c.Y1)
}

type tablaTexto struct {
	v       [256][2]float64
	alcance float64 // el de la letra que más se sale
}

// tablaSimple: avance (en unidades de texto) y tinta de los 256 códigos de una fuente de un byte. Se
// calcula una vez por fuente.
func (f *Tipo) tablaSimple() *tablaTexto {
	if t := f.tabla.Load(); t != nil {
		return t
	}
	t := &tablaTexto{}
	for c := 0; c < 256; c++ {
		g := f.glifoDe(c)
		t.v[c] = [2]float64{f.ancho(c) / 1000, g.tinta}
		t.alcance = max(t.alcance, g.caja.alcance())
	}
	f.tabla.CompareAndSwap(nil, t)
	return f.tabla.Load()
}

// tolGlifo: tolerancia de aplanado para un glifo que m lleva a píxeles. En letra pequeña la de siempre es más
// gruesa que los propios trazos y se los come (un arco fino queda en dos cuerdas que se pisan): una centésima
// del cuerpo.
func tolGlifo(m Matriz) float64 {
	return recortar(m.EscalaMax()*0.01, 0.01, tolAplanado)
}

// fuera dice si una letra de caja c, llevada al dispositivo por m, no puede tocar lo que se está pintando. Al dibujar por
// bandas es lo que pasa con casi todas, y mirar la caja es mucho menos que mirar cada punto.
func (it *Interprete) fuera(c *Rect, m *Matriz) bool {
	lim := it.limite()
	x, y := m.Aplicar((c.X0+c.X1)/2, (c.Y0+c.Y1)/2)
	w, h := (c.X1-c.X0)/2, (c.Y1-c.Y0)/2
	dx, dy := math.Abs(m[0])*w+math.Abs(m[2])*h+1, math.Abs(m[1])*w+math.Abs(m[3])*h+1
	return x+dx < float64(lim.X0) || x-dx > float64(lim.X1) || y+dy < float64(lim.Y0) || y-dy > float64(lim.Y1)
}

func (it *Interprete) pintarGlifo(tr *Trazado, m Matriz, modo int, ta *textoActivo) {
	lim := it.limite()
	if lim.Vacio() && it.apunte == nil {
		return
	}
	caja := tr.Caja(m)
	if modo%4 == 1 || modo%4 == 2 { // el trazo sale de la letra: medio grosor, y más en las esquinas a inglete
		e := it.gs.Estilo.Ancho/2*it.gs.CTM.EscalaMax()*max(1, it.gs.Estilo.Inglete) + 1
		caja = Rect{caja.X0 - e, caja.Y0 - e, caja.X1 + e, caja.Y1 + e}
	}
	if it.apunte != nil {
		it.apunte.nota(caja)
		if lim.Vacio() {
			return
		}
	}
	if caja.Pixeles().Interseca(lim).Vacio() && modo < 4 {
		return
	}
	if modo != 7 && (it.soloEstado || !it.guardarLetra(tr, m, modo, caja.Pixeles())) { // en el 7 no se pinta nada
		it.pintarLetra(tr, m, modo, caja.Pixeles(), lim)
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

// pintarLetra pinta el relleno y el trazo de una letra, que ocupa caja.
func (it *Interprete) pintarLetra(tr *Trazado, m Matriz, modo int, caja, lim IRect) {
	if modo%4 == 2 && !it.soloEstado && it.porExclusion() {
		it.comoExclusion(caja.Interseca(lim), func(h *Interprete) {
			h.pintarLetra(tr, m, modo-2, caja, lim) // el relleno, y encima el trazo
			h.pintarLetra(tr, m, modo-1, caja, lim)
		})
		return
	}
	relleno := (modo == 0 || modo == 2 || modo == 4 || modo == 6) && !it.soloEstado
	trazo := (modo == 1 || modo == 2 || modo == 5 || modo == 6) && !it.soloEstado
	// El trazo, primero: con transparencia, el relleno no se ve debajo (ver rellenarYTrazar).
	var covT *Cobertura
	if trazo {
		covT = it.trazoLetra(tr, m, lim)
	}
	if relleno && covT == nil {
		// Sin aplanarla aquí: lo hace cada núcleo al pintar.
		r := caja
		r.X1++
		if col, rec, ok := it.pinturaEnCola(&it.gs.Relleno, r, false); ok && it.dest.encolarGlifo(tr, m, r, lim, col, it.gs.AlfaR, rec) {
			relleno = false
		}
	}
	if relleno {
		l := it.lineas.Reiniciar()
		LineasRelleno(it.aplanarGlifo(tr, m, tolGlifo(m)), l)
		if covT != nil && it.trazoTransparente() {
			if cov := Rasterizar(l, lim, false); cov != nil {
				it.quitarTrazo(cov, covT)
				it.pintar(it.conRecorte(cov), &it.gs.Relleno, it.gs.AlfaR)
			}
			// Como los rellenos: con pintura lisa el glifo va a la cola y no obliga a pintar lo encolado.
		} else if col, rec, ok := it.pinturaEnCola(&it.gs.Relleno, cajaLineas(l), false); ok && it.dest.encolarLineas(l, lim, modoNoNulo, col, it.gs.AlfaR, rec) {
			// encolado
		} else if cov := Rasterizar(l, lim, false); cov != nil {
			cov = it.conRecorte(cov)
			it.pintar(cov, &it.gs.Relleno, it.gs.AlfaR)
		}
	}
	if covT != nil {
		it.pintar(it.conRecorte(covT), &it.gs.Trazo, it.gs.AlfaT)
	}
}

// aplanarGlifo aplana el trazado de un glifo en la memoria del intérprete, que ahora no usa nadie: un contenido puede tener
// cientos de miles de letras. El trazado no se toca, que lo comparten varios hilos (Aplanar lo cambiaría).
func (it *Interprete) aplanarGlifo(tr *Trazado, m Matriz, tol float64) []Polilinea {
	it.tr.bufOut, it.tr.bufP = tr.aplanarOps(tr.Ops, tr.P, m, tol, it.tr.bufOut[:0], it.tr.bufP[:0])
	return it.tr.bufOut
}

// trazoLetra es lo que cubre el trazo de una letra. El ancho de línea está en espacio de usuario: se traza el glifo
// pasado a él.
func (it *Interprete) trazoLetra(tr *Trazado, m Matriz, lim IRect) *Cobertura {
	inv, ok := it.gs.CTM.Inversa()
	if !ok {
		return nil
	}
	l := NuevasLineas()
	tinta := float32(Trazar(transformarTrazado(tr, m.Mul(inv)), it.gs.CTM, it.gs.Estilo, l, lim))
	cov := it.coberturaPisada(l, lim, it.modoTrazo(l, lim))
	if cov != nil && tinta < 1 { // guiones más finos que un píxel
		for i := range cov.A {
			cov.A[i] *= tinta
		}
	}
	return cov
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
	if s == nil || !it.entrar(s) {
		return
	}
	defer it.salir()
	ts := &it.gs.Texto
	m := f.matriz.Mul(Matriz{tam * ts.Tz, 0, 0, tam, 0, ts.Ts}).Mul(it.txt.tm).Mul(it.gs.CTM)
	b := it.c.contenido(it.doc, s)
	tr, par := f.contornoT3(code, b)
	if tr != nil && !par && m.Finita() {
		if !tr.Vacio() {
			it.pintarGlifo(tr, m, 0, &it.txt)
		}
		return
	}
	gs := it.gs
	gs.CTM = m
	rec := f.recT3
	if rec == nil {
		rec = it.recursos
	}
	// Sin recursos propios usa los de quien lo muestra, y puede no ser siempre lo mismo.
	medir := it.enBandas != nil && !sinSaltos && len(b) < umbralLexPar && m.Finita() && f.recT3 != nil
	if !medir && it.apunte != nil {
		it.apunte.todo()
	}
	k := claveT3{f, code, [4]float64{m[0], m[1], m[2], m[3]}, gs.Estilo.Ancho, gs.Estilo.Inglete}
	if medir {
		if c, ok := it.filasT3[k]; ok {
			y0, y1 := c.en(m[5])
			if it.apunte != nil {
				it.apunte.y0, it.apunte.y1 = min(it.apunte.y0, y0), max(it.apunte.y1, y1)
			}
			if int(y0) >= it.dest.R.Y1 || int(y1) <= it.dest.R.Y0 {
				if y0 <= y1 {
					it.pintarFondo() // de haberlo pintado, el fondo iría delante
				}
				return
			}
			medir = false
		}
	}
	h := it.subinterprete(it.dest, gs, rec)
	h.colorFijo = false // cada glifo dice con d0 o d1 si pone colores
	h.enGlifo = true
	h.soloForma, h.soloAlfa = it.soloForma, it.soloAlfa
	if !medir {
		if tr != nil {
			h.contornoParImpar(tr, it)
		} else {
			h.Ejecutar(b)
		}
		return
	}
	h.apunte = &apunteSaltos{tramo: -1, junto: -1, q: []abiertoSaltos{{k: filasDeGlifo, y0: filaMax, y1: filaMin}}}
	h.ejecutarSeguido(b)
	c := h.apunte.filasGlifo(m[5])
	if it.filasT3 == nil {
		it.filasT3 = map[claveT3]filasT3{}
	}
	it.filasT3[k] = c
	if it.apunte != nil {
		y0, y1 := c.en(m[5])
		it.apunte.y0, it.apunte.y1 = min(it.apunte.y0, y0), max(it.apunte.y1, y1)
	}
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
	if r := runaAGL(n); r != 0 {
		return r
	}
	if i := strings.IndexByte(n, '.'); i > 0 { // a.sc, one.alt
		return runaDeNombre(n[:i])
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
