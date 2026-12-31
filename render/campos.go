package render

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"gopdf/pdf"
)

// Campos de formulario sin apariencia (ISO 32000-1, 12.7.3.3): se dibujan con lo que dicen su valor (/V), la cadena /DA y
// las características de /MK. Los demás lectores también lo hacen, lo pida o no /NeedAppearances.

// Bits de /Ff.
const (
	campoVariasLineas = 1 << 12
	campoClave        = 1 << 13
	campoRadio        = 1 << 15
	campoBoton        = 1 << 16
	campoCombo        = 1 << 17
	campoCasillas     = 1 << 24
)

// Lo que se mira de un campo como mucho: hay documentos con miles que comparten un valor enorme.
const (
	maxTextoCampo  = 1 << 14
	maxLineasCampo = 512
	maxNivelCampo  = 32
	maxCampos      = 1 << 20 // entre todos los de una página: caracteres y opciones
)

// heredadoCampo busca k en el campo y en sus padres.
func heredadoCampo(d *pdf.Doc, a pdf.Dict, k pdf.Name) any {
	for n := 0; a != nil && n < maxNivelCampo; n++ {
		if v := d.Resolver(a[k]); v != nil {
			return v
		}
		a = d.Dic(a["Parent"])
	}
	return nil
}

// rehacerCampo dice si la apariencia s del campo a no vale: el documento pide que se rehagan (/NeedAppearances) y esta no
// lleva el texto que dice el valor.
func rehacerCampo(d *pdf.Doc, a pdf.Dict, s *pdf.Stream) bool {
	if d.Nombre(a["Subtype"]) != "Widget" {
		return false
	}
	if n, _ := d.Resolver(d.Dic(d.Catalogo()["AcroForm"])["NeedAppearances"]).(bool); !n {
		return false
	}
	if t, _ := heredadoCampo(d, a, "FT").(pdf.Name); t != "Tx" && t != "Ch" {
		return false
	}
	if v, _ := heredadoCampo(d, a, "V").(pdf.String); len(v) == 0 || s.Dict["Resources"] != nil && d.Dic(d.Dic(s.Dict["Resources"])["XObject"]) != nil {
		return false
	}
	b, err := pdf.DecodificarHasta(s, d, 1<<16)
	return err == nil && !bytes.Contains(b, []byte("Tj")) && !bytes.Contains(b, []byte("TJ")) && !bytes.Contains(b, []byte("'"))
}

// letraCampo es la fuente con la que se escribe un campo.
type letraCampo struct {
	dic   any // la fuente, para los recursos
	f     *Tipo
	tam   float64
	color string // operadores
	otras []rune // las que no están en WinAnsi, en los códigos de codigosLibres (ver ampliar)
}

// codigosLibres: los que no usa WinAnsi, menos el tabulador y los saltos de línea.
const codigosLibres = "\x01\x02\x03\x04\x05\x06\x07\x08\x0b\x0c\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f\x7f\x81\x8d\x8f\x90\x9d"

// ampliar cambia la fuente por una normal que tenga también las letras rs, que la del campo no sabe escribir.
func (l *letraCampo) ampliar(it *Interprete, rs []rune) {
	n := len(l.otras)
	for _, r := range rs {
		if len(l.otras) < len(codigosLibres) && !slices.Contains(l.otras, r) {
			l.otras = append(l.otras, r)
		}
	}
	if len(l.otras) == n {
		return
	}
	base, _ := it.doc.Resolver(it.doc.Dic(l.dic)["BaseFont"]).(pdf.Name)
	if e := string(base); !strings.HasPrefix(e, "Times-") && !strings.HasPrefix(e, "Courier") {
		base = "Helvetica"
	}
	clave := string(base) + string(l.otras)
	if v, ok := it.letrasCampo[clave]; ok {
		l.dic, l.f = v.dic, v.f
		return
	}
	var dif pdf.Array
	for i, r := range l.otras {
		dif = append(dif, int(codigosLibres[i]), pdf.Name(nombreDeRuna(r)))
	}
	f := pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type1"), "BaseFont": base,
		"Encoding": pdf.Dict{"BaseEncoding": pdf.Name("WinAnsiEncoding"), "Differences": dif}}
	l.dic, l.f = f, it.c.fuente(it.doc, f)
	if it.letrasCampo == nil {
		it.letrasCampo = map[string]letraCampo{}
	}
	it.letrasCampo[clave] = *l
}

// leerDA lee la cadena /DA: "/Helv 12 Tf 0 g".
func (it *Interprete) leerDA(a pdf.Dict) letraCampo {
	d := it.doc
	form := d.Dic(d.Catalogo()["AcroForm"])
	da, ok := heredadoCampo(d, a, "DA").(pdf.String)
	if !ok {
		da, _ = d.Resolver(form["DA"]).(pdf.String)
	}
	b := []byte(da[:min(len(da), 1024)])
	var nombre, ultimo pdf.Name
	l := letraCampo{color: "0 g"}
	var nums []float64
	for i := pdf.SaltarBlancos(b, 0); i < len(b); i = pdf.SaltarBlancos(b, i) {
		if b[i] == '/' {
			ultimo, i = pdf.LeerNombre(b, i)
			continue
		}
		j := i
		for j < len(b) && pdf.EsRegular(b[j]) {
			j++
		}
		op := string(b[i:j])
		i = max(j, i+1)
		if v, err := strconv.ParseFloat(op, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			nums = append(nums, v)
			continue
		}
		n := map[string]int{"g": 1, "rg": 3, "k": 4}[op]
		if op == "Tf" && len(nums) > 0 {
			nombre, l.tam = ultimo, math.Abs(nums[len(nums)-1])
		} else if n > 0 && len(nums) >= n {
			l.color = ""
			for _, v := range nums[len(nums)-n:] {
				l.color += fmt.Sprintf("%.5f ", v)
			}
			l.color += op
		}
		nums = nums[:0]
	}
	for _, r := range []any{heredadoCampo(d, a, "DR"), form["DR"], it.recursos} {
		if f := d.Dic(d.Dic(r)["Font"])[nombre]; f != nil && d.Dic(f) != nil {
			l.dic = f
			break
		}
	}
	if l.dic != nil {
		l.f = it.c.fuente(d, l.dic)
	}
	if l.f == nil || l.f.tipo != 0 { // no está, o no se sabe qué código toca a cada letra
		l.deReserva(it, map[pdf.Name]pdf.Name{"ZaDb": "ZapfDingbats", "HeBo": "Helvetica-Bold", "TiRo": "Times-Roman", "TiBo": "Times-Bold",
			"CoBo": "Courier-Bold", "Cour": "Courier", "CoRo": "Courier"}[nombre])
	}
	return l
}

func (l *letraCampo) deReserva(it *Interprete, base pdf.Name) {
	if base == "" {
		base = "Helvetica"
	}
	if v, ok := it.letrasCampo[string(base)]; ok { // la misma para todas: leerla cuesta más que escribir con ella
		l.dic, l.f = v.dic, v.f
		return
	}
	f := pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("Type1"), "BaseFont": base}
	if base != "ZapfDingbats" {
		f["Encoding"] = pdf.Name("WinAnsiEncoding")
	}
	l.dic, l.f = f, it.c.fuente(it.doc, f)
	if it.letrasCampo == nil {
		it.letrasCampo = map[string]letraCampo{}
	}
	it.letrasCampo[string(base)] = *l
}

// codigos pasa una cadena de texto (PDFDocEncoding, UTF-16 o UTF-8, 7.9.2.2) a los códigos de la fuente. Los saltos de línea
// quedan como \n.
func (l *letraCampo) codigos(it *Interprete, s pdf.String) []byte {
	b := []byte(s[:min(len(s), maxTextoCampo)])
	if it.gastoCampos += len(b); it.gastoCampos > maxCampos {
		return nil
	}
	var rs []rune
	switch {
	case len(b) >= 2 && (b[0] == 0xFE && b[1] == 0xFF || b[0] == 0xFF && b[1] == 0xFE):
		alto := 0
		if b[0] == 0xFF {
			alto = 1
		}
		var u []uint16
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i+alto])<<8|uint16(b[i+1-alto]))
		}
		rs = utf16.Decode(u)
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		rs = []rune(string(b[3:]))
	default:
		for _, c := range b {
			rs = append(rs, rune(c))
		}
	}
	var de map[rune]byte
	mirar := func() {
		de = map[rune]byte{}
		for c := 255; c > 0; c-- {
			if r := l.f.runas[c]; r != 0 && (c >= 32 || l.otras != nil) {
				de[r] = byte(c)
			}
		}
	}
	mirar()
	var faltan []rune
	for _, r := range rs {
		if _, ok := de[r]; !ok && r > 255 && r < 0xFFFE && !slices.Contains(faltan, r) && len(faltan) < len(codigosLibres) {
			faltan = append(faltan, r)
		}
	}
	if faltan != nil {
		l.ampliar(it, faltan)
		mirar()
	}
	var o []byte
	for i, r := range rs {
		if r == '\n' && i > 0 && rs[i-1] == '\r' {
			continue
		}
		if r == '\r' || r == '\n' {
			o = append(o, '\n')
		} else if c, ok := de[r]; ok {
			o = append(o, c)
		} else if r >= 32 && r < 256 {
			o = append(o, byte(r))
		} else if r > 255 {
			o = append(o, '?')
		}
	}
	return o
}

// largo es lo que ocupa s con cuerpo 1.
func (l *letraCampo) largo(s []byte) (w float64) {
	for _, c := range s {
		w += l.f.ancho(int(c)) / 1000
	}
	return w
}

// aparienciaCampo escribe la apariencia del campo a, en las coordenadas de la página, o nil si no hay nada que dibujar.
func (it *Interprete) aparienciaCampo(a pdf.Dict) *pdf.Stream {
	d := it.doc
	rect := d.Nums(a["Rect"])
	if len(rect) < 4 || it.gastoCampos > maxCampos {
		return nil
	}
	r := norm([4]float64(rect[:4]))
	w, h := r[2]-r[0], r[3]-r[1]
	if !(w > 0 && h > 0) {
		return nil
	}
	tipo, _ := heredadoCampo(d, a, "FT").(pdf.Name)
	bits, _ := pdf.Int(heredadoCampo(d, a, "Ff"))
	mk := d.Dic(a["MK"])
	var b bytes.Buffer
	giro, _ := pdf.Int(d.Resolver(mk["R"]))
	switch (giro%360 + 360) % 360 {
	case 90:
		fmt.Fprintf(&b, "0 1 -1 0 %g %g cm\n", r[2], r[1])
		w, h = h, w
	case 180:
		fmt.Fprintf(&b, "-1 0 0 -1 %g %g cm\n", r[2], r[3])
	case 270:
		fmt.Fprintf(&b, "0 -1 1 0 %g %g cm\n", r[0], r[3])
		w, h = h, w
	default:
		fmt.Fprintf(&b, "1 0 0 1 %g %g cm\n", r[0], r[1])
	}
	vacio := b.Len()
	redondo := tipo == "Btn" && bits&campoRadio != 0
	borde := it.marcoCampo(&b, a, mk, w, h, redondo)
	var l letraCampo
	switch tipo {
	case "Tx":
		if v, _ := heredadoCampo(d, a, "V").(pdf.String); len(v) > 0 {
			l = it.leerDA(a)
			it.textoCampo(&b, a, &l, l.codigos(it, v), bits, w, h, borde)
		}
	case "Ch":
		if bits&campoCombo != 0 {
			if v, _ := heredadoCampo(d, a, "V").(pdf.String); len(v) > 0 {
				l = it.leerDA(a)
				it.textoCampo(&b, a, &l, l.codigos(it, it.opcionCampo(a, v)), 0, w, h, borde)
			}
		} else if o, _ := heredadoCampo(d, a, "Opt").(pdf.Array); len(o) > 0 {
			l = it.leerDA(a)
			it.listaCampo(&b, a, &l, o, w, h, borde)
		}
	case "Btn":
		ca, _ := d.Resolver(mk["CA"]).(pdf.String)
		if bits&campoBoton == 0 {
			estado := d.Nombre(a["AS"])
			if estado == "" {
				estado, _ = heredadoCampo(d, a, "V").(pdf.Name)
			}
			if estado == "" || estado == "Off" {
				break
			}
			if ca == "" {
				if ca = "3"; redondo {
					ca = "l"
				}
			}
			l = it.leerDA(a)
			l.deReserva(it, "ZapfDingbats")
			if largo := l.largo([]byte(ca[:1])); l.tam == 0 && largo > 0 {
				l.tam = min(h, w/largo)
			}
			l.linea(&b, []byte(ca[:1]), 1, w, h, borde)
		} else if ca != "" {
			l = it.leerDA(a)
			l.linea(&b, l.codigos(it, ca), 1, w, h, borde)
		}
	}
	if b.Len() == vacio {
		return nil
	}
	rec := pdf.Dict{}
	if l.dic != nil {
		rec["Font"] = pdf.Dict{"F": l.dic}
	}
	return &pdf.Stream{Raw: b.Bytes(), Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{r[0], r[1], r[2], r[3]}, "Resources": rec}}
}

// marcoCampo pinta el fondo (/BG) y el borde (/BC) de /MK. Devuelve el ancho del borde, si lo hay.
func (it *Interprete) marcoCampo(b *bytes.Buffer, a, mk pdf.Dict, w, h float64, redondo bool) float64 {
	color := func(k pdf.Name, ops [5]string) bool {
		c := it.doc.Nums(mk[k])
		if n := len(c); n != 1 && n != 3 && n != 4 {
			return false
		}
		for _, v := range c {
			fmt.Fprintf(b, "%.5f ", recortar(v, 0, 1))
		}
		b.WriteString(ops[len(c)] + "\n")
		return true
	}
	figura := func(m float64) {
		if !redondo {
			fmt.Fprintf(b, "%g %g %g %g re ", m, m, w-2*m, h-2*m)
			return
		}
		const k = 0.5522847498
		x, y, q := w/2, h/2, min(w, h)/2-m
		fmt.Fprintf(b, "%g %g m %g %g %g %g %g %g c %g %g %g %g %g %g c %g %g %g %g %g %g c %g %g %g %g %g %g c h ", x+q, y,
			x+q, y+k*q, x+k*q, y+q, x, y+q, x-k*q, y+q, x-q, y+k*q, x-q, y, x-q, y-k*q, x-k*q, y-q, x, y-q, x+k*q, y-q, x+q, y-k*q, x+q, y)
	}
	if color("BG", [5]string{1: "g", 3: "rg", 4: "k"}) {
		figura(0)
		b.WriteString("f\n")
	}
	ancho, guiones := bordeAnotacion(it.doc, a)
	if ancho <= 0 || ancho >= min(w, h) || !color("BC", [5]string{1: "G", 3: "RG", 4: "K"}) {
		return 0
	}
	fmt.Fprintf(b, "%g w %s\n", ancho, guiones)
	if it.doc.Nombre(it.doc.Dic(a["BS"])["S"]) == "U" {
		fmt.Fprintf(b, "0 %g m %g %g l S\n", ancho/2, w, ancho/2)
	} else {
		figura(ancho / 2)
		b.WriteString("S\n")
	}
	return ancho
}

// Medidas de costumbre: lo que se separa el texto del borde y, para centrar una línea, lo que baja su base, en cuerpos.
const (
	aireCampo  = 2
	bajadaBase = 0.4
	parteAuto  = 0.67 // el cuerpo automático (0 en /DA), en alturas del campo
)

func (l *letraCampo) mostrar(b *bytes.Buffer, s []byte, x, y float64) {
	fmt.Fprintf(b, "1 0 0 1 %g %g Tm <%s> Tj\n", x, y, hex.EncodeToString(s))
}

func (l *letraCampo) empezar(b *bytes.Buffer, w, h, borde float64) {
	fmt.Fprintf(b, "q %g %g %g %g re W n BT %s /F %g Tf\n", borde, borde, w-2*borde, h-2*borde, l.color, l.tam)
}

// linea escribe una sola línea, centrada en vertical; q es la alineación (/Q).
func (l *letraCampo) linea(b *bytes.Buffer, s []byte, q int, w, h, borde float64) {
	largo, sitio := l.largo(s), w-2*(aireCampo+borde)
	if l.tam == 0 {
		l.tam = parteAuto * h
		if largo > 0 && sitio > 0 {
			l.tam = min(l.tam, sitio/largo)
		}
	}
	l.empezar(b, w, h, borde)
	l.mostrar(b, s, aireCampo+borde+(sitio-largo*l.tam)*float64(q)/2, h/2-bajadaBase*l.tam)
	b.WriteString("ET Q\n")
}

func alineacionCampo(d *pdf.Doc, a pdf.Dict) int {
	q, ok := pdf.Int(heredadoCampo(d, a, "Q"))
	if !ok {
		q, _ = pdf.Int(d.Resolver(d.Dic(d.Catalogo()["AcroForm"])["Q"]))
	}
	return min(max(q, 0), 2)
}

func (it *Interprete) textoCampo(b *bytes.Buffer, a pdf.Dict, l *letraCampo, s []byte, bits int, w, h, borde float64) {
	q := alineacionCampo(it.doc, a)
	if bits&campoClave != 0 {
		s = bytes.Repeat([]byte("*"), len(s))
	}
	if bits&campoVariasLineas != 0 {
		l.parrafo(b, s, q, w, h, borde, 1)
		return
	}
	s = bytes.ReplaceAll(s, []byte("\n"), []byte(" "))
	n, _ := pdf.Int(heredadoCampo(it.doc, a, "MaxLen"))
	if bits&campoCasillas == 0 || n <= 0 {
		l.linea(b, s, q, w, h, borde)
		return
	}
	// Cada letra, en el centro de su casilla.
	s = s[:min(len(s), n)]
	paso := (w - 2*borde) / float64(n)
	if l.tam == 0 {
		l.tam = min(parteAuto*h, paso)
	}
	l.empezar(b, w, h, borde)
	desde := (n - len(s)) * q / 2
	for i := range s {
		l.mostrar(b, s[i:i+1], borde+paso*(float64(desde+i)+0.5)-l.largo(s[i:i+1])*l.tam/2, h/2-bajadaBase*l.tam)
	}
	b.WriteString("ET Q\n")
}

// parrafo reparte s en líneas que quepan a lo ancho. La base de la primera va a baja cuerpos de arriba.
func (l *letraCampo) parrafo(b *bytes.Buffer, s []byte, q int, w, h, borde, baja float64) {
	sitio := w - 2*(aireCampo+borde)
	partir := func(tam float64) (lineas [][]byte) {
		for _, p := range bytes.Split(s, []byte("\n")) {
			for {
				ancho, corte, k := 0.0, -1, 0
				for ; k < len(p); k++ {
					ancho += l.f.ancho(int(p[k])) / 1000 * tam
					if p[k] == ' ' {
						corte = k
					} else if ancho > sitio && k > 0 {
						break
					}
				}
				if len(lineas) >= maxLineasCampo {
					return lineas
				}
				if k == len(p) {
					lineas = append(lineas, p)
					break
				}
				if corte < 0 {
					corte = k - 1
				}
				lineas = append(lineas, p[:corte+1])
				p = p[corte+1:]
			}
		}
		return lineas
	}
	auto := l.tam == 0
	if auto {
		l.tam = 12
	}
	lineas := partir(l.tam)
	for auto && l.tam > 4 && float64(len(lineas))*l.tam > h-2*(aireCampo+borde) {
		l.tam--
		lineas = partir(l.tam)
	}
	l.empezar(b, w, h, borde)
	y := h - borde - aireCampo + (1-baja)*l.tam
	for _, t := range lineas {
		if y -= l.tam; y < -l.tam {
			break
		}
		t = bytes.TrimRight(t, " ")
		l.mostrar(b, t, aireCampo+borde+(sitio-l.largo(t)*l.tam)*float64(q)/2, y)
	}
	b.WriteString("ET Q\n")
}

// opcionDe da el valor de una opción de /Opt y el texto que se ve: es una cadena o [valor texto].
func (it *Interprete) opcionDe(x any) (valor, texto pdf.String) {
	d := it.doc
	if t, ok := d.Resolver(x).(pdf.String); ok {
		return t, t
	}
	if p := d.Arr(x); len(p) >= 2 {
		valor, _ = d.Resolver(p[0]).(pdf.String)
		texto, _ = d.Resolver(p[1]).(pdf.String)
	}
	return valor, texto
}

// elegidasCampo da las opciones elegidas de un campo de valores vs. Si varias valen lo mismo, /I dice cuál es; sin él, o si no
// cuadra con /V, que es quien manda (12.7.4.4), la primera.
func (it *Interprete) elegidasCampo(a pdf.Dict, opt pdf.Array, vs []pdf.String) map[int]bool {
	d := it.doc
	elegidas := map[int]bool{}
	is, _ := heredadoCampo(d, a, "I").(pdf.Array)
	faltan := map[pdf.String]bool{}
	for _, v := range vs {
		faltan[v] = true
	}
	hechas := map[pdf.String]bool{}
	for _, x := range is[:min(len(is), maxTextoCampo)] {
		n, ok := pdf.Int(d.Resolver(x))
		if !ok || n < 0 || n >= len(opt) {
			continue
		}
		if v, _ := it.opcionDe(opt[n]); len(vs) == 0 || faltan[v] {
			elegidas[n], hechas[v] = true, true
		}
	}
	for v := range hechas {
		delete(faltan, v)
	}
	for i, x := range opt[:min(len(opt), maxTextoCampo)] {
		if it.gastoCampos++; len(faltan) == 0 || it.gastoCampos > maxCampos {
			break
		}
		if v, _ := it.opcionDe(x); faltan[v] {
			elegidas[i] = true
			delete(faltan, v)
		}
	}
	return elegidas
}

// opcionCampo da el texto que se ve de la opción de valor v.
func (it *Interprete) opcionCampo(a pdf.Dict, v pdf.String) pdf.String {
	opt, _ := heredadoCampo(it.doc, a, "Opt").(pdf.Array)
	for i := range it.elegidasCampo(a, opt, []pdf.String{v}) {
		if val, t := it.opcionDe(opt[i]); val == v {
			return t
		}
	}
	return v
}

// listaCampo escribe las opciones de una lista desde /TI, con las elegidas (/I, o las que digan /V) sobre fondo azul.
func (it *Interprete) listaCampo(b *bytes.Buffer, a pdf.Dict, l *letraCampo, opt pdf.Array, w, h, borde float64) {
	d := it.doc
	if l.tam == 0 {
		l.tam = 12
	}
	var valores []pdf.String
	switch v := heredadoCampo(d, a, "V").(type) {
	case pdf.String:
		valores = append(valores, v)
	case pdf.Array:
		for _, x := range v[:min(len(v), maxTextoCampo)] {
			if s, ok := d.Resolver(x).(pdf.String); ok {
				valores = append(valores, s)
			}
		}
	}
	elegidas := it.elegidasCampo(a, opt, valores)
	ti, _ := pdf.Int(heredadoCampo(d, a, "TI"))
	if ti < 0 || ti >= len(opt) {
		ti = 0
	}
	alto := max(l.tam, 1) * 1.15
	y := h - borde - aireCampo/2
	for i := ti; i < len(opt) && i-ti < maxLineasCampo && y > borde; i++ {
		_, texto := it.opcionDe(opt[i])
		y -= alto
		if elegidas[i] {
			fmt.Fprintf(b, "0.6 0.75686 0.8549 rg %g %g %g %g re f\n", borde, max(y, borde), w-2*borde, y+alto-max(y, borde))
		}
		l.empezar(b, w, h, borde)
		s := l.codigos(it, texto)
		l.mostrar(b, s, aireCampo+borde, y+0.25*l.tam)
		b.WriteString("ET Q\n")
	}
}

// aparienciaTexto escribe la apariencia de una anotación de texto libre (12.5.6.6): /Contents con lo que dice /DA, sobre un
// fondo del color /C y con un recuadro del color de la letra.
func (it *Interprete) aparienciaTexto(a pdf.Dict) *pdf.Stream {
	d := it.doc
	rect := d.Nums(a["Rect"])
	if len(rect) < 4 || it.gastoCampos > maxCampos {
		return nil
	}
	r := norm([4]float64(rect[:4]))
	x0, y0, x1, y1 := r[0], r[1], r[2], r[3]
	if rd := d.Nums(a["RD"]); len(rd) == 4 {
		x0, y0, x1, y1 = x0+rd[0], y0+rd[1], x1-rd[2], y1-rd[3]
	}
	w, h := x1-x0, y1-y0
	if !(w > 0 && h > 0) {
		return nil
	}
	l := it.leerDA(a)
	var b bytes.Buffer
	fmt.Fprintf(&b, "/G gs 1 0 0 1 %g %g cm\n", x0, y0)
	if c := d.Nums(a["C"]); len(c) == 1 || len(c) == 3 || len(c) == 4 {
		for _, v := range c {
			fmt.Fprintf(&b, "%.5f ", recortar(v, 0, 1))
		}
		fmt.Fprintf(&b, "%s 0 0 %g %g re f\n", [5]string{1: "g", 3: "rg", 4: "k"}[len(c)], w, h)
	}
	ancho, guiones := bordeAnotacion(d, a)
	if ancho > 0 && ancho < min(w, h) {
		fmt.Fprintf(&b, "%s %g w %s %g %g %g %g re S\n", strings.ToUpper(l.color), ancho, guiones, ancho/2, ancho/2, w-ancho, h-ancho)
	} else {
		ancho = 0
	}
	if t, _ := d.Resolver(a["Contents"]).(pdf.String); len(t) > 0 {
		q, _ := pdf.Int(d.Resolver(a["Q"]))
		l.parrafo(&b, l.codigos(it, t), min(max(q, 0), 2), w, h, ancho, 0.8)
	}
	alfa := 1.0
	if v, ok := d.Num(a["CA"]); ok {
		alfa = recortar(v, 0, 1)
	}
	return &pdf.Stream{Raw: b.Bytes(), Dict: pdf.Dict{"Subtype": pdf.Name("Form"), "BBox": pdf.Array{r[0], r[1], r[2], r[3]},
		"Resources": pdf.Dict{"Font": pdf.Dict{"F": l.dic}, "ExtGState": pdf.Dict{"G": pdf.Dict{"ca": alfa, "CA": alfa}}}}}
}
