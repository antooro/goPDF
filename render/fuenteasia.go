package render

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"

	"gopdf/pdf"
)

// Texto chino, japonés y coreano con los CMap predefinidos (9.7.5.2) o sin la fuente incrustada. Los CMap y las tablas de
// CID de Adobe ocupan megas; aquí cada código se pasa a Unicode (los CMap son codificaciones de siempre: Shift-JIS, GBK,
// Big5, UHC, UTF-16...), y para ir de Unicode a CID y al revés valen las propias fuentes del sistema, que en macOS llevan
// los glifos numerados por CID de Adobe-Japan1, GB1 y Korea1.

// baseUni: los códigos de una fuente Type0 a partir de este son caracteres (r + baseUni) y no CID.
const baseUni = 1 << 24

// decoUni lee un carácter de una cadena: cuál es y cuántos bytes ocupa.
type decoUni func(s []byte) (r rune, n int)

// decodificadorCMap da el decodificador de un CMap predefinido, o nil si no es de los que llevan a caracteres.
func decodificadorCMap(nombre string) decoUni {
	n := strings.TrimSuffix(strings.TrimSuffix(nombre, "-H"), "-V")
	tiene := func(s string) bool { return strings.Contains(n, s) }
	if strings.HasPrefix(n, "Uni") {
		switch {
		case tiene("UTF8"):
			return func(s []byte) (rune, int) { return utf8.DecodeRune(s) }
		case tiene("UTF32"):
			return func(s []byte) (rune, int) {
				if len(s) < 4 {
					return 0, len(s)
				}
				return rune(binary.BigEndian.Uint32(s) & 0x1FFFFF), 4
			}
		case tiene("UCS2"), tiene("UTF16"):
			return func(s []byte) (rune, int) {
				if len(s) < 2 {
					return 0, len(s)
				}
				r := rune(binary.BigEndian.Uint16(s))
				if utf16.IsSurrogate(r) && len(s) >= 4 {
					if q := utf16.DecodeRune(r, rune(binary.BigEndian.Uint16(s[2:]))); q != utf8.RuneError {
						return q, 4
					}
				}
				return r, 2
			}
		}
		return nil
	}
	var e encoding.Encoding
	siete := false // códigos de dos bytes de siete bits: los de EUC sin el bit alto
	switch {
	case tiene("RKSJ"):
		e = japanese.ShiftJIS
	case nombre == "H", nombre == "V":
		e, siete = japanese.EUCJP, true
	case n == "EUC":
		e = japanese.EUCJP
	case tiene("GBK"), tiene("GB-EUC"), tiene("GBpc"):
		e = simplifiedchinese.GB18030
	case tiene("B5"), tiene("HKscs"):
		e = traditionalchinese.Big5
	case n == "KSC":
		e, siete = korean.EUCKR, true
	case strings.HasPrefix(n, "KSC") && !tiene("Johab"):
		e = korean.EUCKR
	default:
		return nil
	}
	sjis, gb := tiene("RKSJ"), e == simplifiedchinese.GB18030
	return func(s []byte) (rune, int) {
		if len(s) == 0 {
			return 0, 0
		}
		k := 1
		switch c := s[0]; {
		case siete, c >= 0x81 && !(sjis && (c >= 0xA0 && c <= 0xDF || c > 0xFC)):
			k = 2
			if gb && len(s) >= 4 && s[1] >= '0' && s[1] <= '9' {
				k = 4
			}
		}
		if k > len(s) {
			return 0, len(s)
		}
		b := append(make([]byte, 0, 4), s[:k]...)
		if siete {
			b[0], b[1] = b[0]|0x80, b[1]|0x80
		}
		o, err := e.NewDecoder().Bytes(b)
		if r, _ := utf8.DecodeRune(o); err == nil && r != utf8.RuneError {
			return r, k
		}
		return 0, k
	}
}

// coleccionDe dice de qué colección de Adobe es una fuente: "Japan1", "GB1", "CNS1", "Korea1" o "" si de ninguna.
func coleccionDe(orden string) string {
	switch orden {
	case "Japan1", "Japan2":
		return "Japan1"
	case "GB1", "CNS1", "Korea1":
		return orden
	case "KR":
		return ""
	}
	return ""
}

// fuenteAsia: una fuente del sistema de una colección. Sus CID son los de Adobe.
type fuenteAsia struct {
	prog  *programaFuente
	cmaps *cmapsTT
	cids  []int32 // CID de cada glifo
	big5  bool    // Adobe-CNS1: el sistema no trae ninguna con sus CID, solo se sabe qué CID es cada carácter (ver cidBig5)
}

// cid da el CID de un carácter, 0 si no lo tiene.
func (f *fuenteAsia) cid(r rune) int {
	if f != nil && f.big5 {
		return cidBig5(r)
	}
	if f != nil {
		if g := buscarCmap(f.cmaps.unicode, uint32(r)); g > 0 && g < len(f.cids) {
			return int(f.cids[g])
		}
	}
	return 0
}

var fuentesAsia struct {
	mu     sync.Mutex
	leidas map[string]*fuenteAsia
}

// abrirAsia abre la fuente del sistema de una colección, o nil si no la hay.
func abrirAsia(coleccion string, serif, negrita bool) *fuenteAsia {
	if coleccion == "CNS1" {
		return &fuenteAsia{big5: true}
	}
	if runtime.GOOS != "darwin" {
		return nil
	}
	var fichero string
	indice := 0
	switch {
	case coleccion == "Japan1" && serif:
		fichero = "ヒラギノ明朝 ProN.ttc"
		if negrita {
			indice = 2
		}
	case coleccion == "Japan1" && negrita:
		fichero = "ヒラギノ角ゴシック W6.ttc"
	case coleccion == "Japan1":
		fichero = "ヒラギノ角ゴシック W3.ttc"
	case coleccion == "GB1":
		fichero = "Hiragino Sans GB.ttc"
		if negrita {
			indice = 2
		}
	case coleccion == "Korea1":
		fichero = "AppleSDGothicNeo.ttc"
		if negrita {
			indice = 6
		}
	default:
		return nil
	}
	s := &fuentesAsia
	s.mu.Lock()
	defer s.mu.Unlock()
	clave := fichero + string(rune('0'+indice))
	if f, ya := s.leidas[clave]; ya {
		return f
	}
	if s.leidas == nil {
		s.leidas = map[string]*fuenteAsia{}
	}
	f := leerAsia(filepath.Join("/System/Library/Fonts", fichero), indice)
	s.leidas[clave] = f
	return f
}

// leerAsia lee las tablas que hacen falta (son colecciones de decenas de megas) de la fuente número indice.
func leerAsia(ruta string, indice int) *fuenteAsia {
	fi, err := os.Open(ruta)
	if err != nil {
		return nil
	}
	defer fi.Close()
	be := binary.BigEndian
	leer := func(pos, n uint32) []byte {
		if n > 64<<20 {
			return nil
		}
		b := make([]byte, n)
		if _, err := fi.ReadAt(b, int64(pos)); err != nil {
			return nil
		}
		return b
	}
	cab := leer(0, uint32(16+4*indice))
	if cab == nil || string(cab[:4]) != "ttcf" || indice >= int(be.Uint32(cab[8:])) {
		return nil
	}
	dir := be.Uint32(cab[12+4*indice:])
	n := leer(dir, 12)
	if n == nil {
		return nil
	}
	tabla := leer(dir+12, 16*uint32(be.Uint16(n[4:])))
	f := &fuenteAsia{}
	for i := 0; i+16 <= len(tabla); i += 16 {
		pos, largo := be.Uint32(tabla[i+8:]), be.Uint32(tabla[i+12:])
		switch string(tabla[i : i+4]) {
		case "cmap":
			f.cmaps = leerCmapsTT(leer(pos, largo))
		case "CFF ":
			f.prog, _ = leerCFF(leer(pos, largo))
		}
	}
	if f.prog == nil || !f.prog.esCID || f.cmaps == nil {
		return nil
	}
	f.cids = make([]int32, len(f.prog.cs))
	for c, g := range f.prog.cidGid {
		if g < len(f.cids) {
			f.cids[g] = int32(c)
		}
	}
	return f
}

// prepararAsia deja lista en f una fuente Type0 con un CMap predefinido o de una colección asiática. cid es su CIDFont
// y base su nombre.
func (f *Tipo) prepararAsia(d *pdf.Doc, cid pdf.Dict, base string) {
	info := d.Dic(cid["CIDSystemInfo"])
	orden := ""
	if s, ok := d.Resolver(info["Ordering"]).(pdf.String); ok {
		orden = string(s)
	}
	col := coleccionDe(orden)
	incrustada := f.sf != nil || f.prog != nil
	if incrustada {
		f.cm.porCID()
	}
	if col == "" || incrustada && f.cm.uni == nil {
		return
	}
	flags, _ := pdf.Int(d.Resolver(d.Dic(cid["FontDescriptor"])["Flags"]))
	e := estiloDe(base, flags)
	b := strings.ToLower(base)
	serif := flags&2 != 0
	for _, n := range []string{"mincho", "ming", "song", "sung", "serif", "ryumin", "batang", "myeongjo", "明朝"} {
		serif = serif || strings.Contains(b, n)
	}
	f.asia, f.coleccion = abrirAsia(col, serif, e.negrita), col
	f.media = f.cm.media
	if !incrustada && f.asia != nil && f.asia.prog != nil {
		f.prog, f.deAsia = f.asia.prog, true
	}
}

// cidDe pasa un código de carácter (baseUni + r) al CID con el que el PDF da sus anchos; 0 si no se sabe.
func (f *Tipo) cidDe(code int) int {
	if code < baseUni {
		return code
	}
	r := rune(code - baseUni)
	if f.cm != nil && f.cm.vertical {
		if c := cidVertical(f.coleccion, r); c != 0 {
			return c
		}
	}
	if r >= ' ' && r <= '~' && f.media > 0 {
		return f.media + int(r-' ')
	}
	if c := f.asia.cid(r); c != 0 || r < ' ' || r > '~' {
		return c
	}
	return 1 + int(r-' ') // sin fuente de la colección: en todas, el ASCII proporcional son los CID 1 a 95
}

// cidMedia: el CID del espacio de ancho mitad en los CMap que ponen así el ASCII, o 0 si lo ponen proporcional.
func cidMedia(nombre string) int {
	n := strings.TrimSuffix(strings.TrimSuffix(nombre, "-H"), "-V")
	switch n {
	case "90ms-RKSJ", "EUC", "UniJIS-UCS2-HW", "Ext-RKSJ", "Add-RKSJ", "83pv-RKSJ":
		return 231
	case "GBK-EUC", "GBK2K", "GB-EUC":
		return 814
	case "ETen-B5", "HKscs-B5":
		return 13648
	case "KSC-EUC", "KSCms-UHC-HW":
		return 8094
	}
	return 0
}

// formasVerticales: la puntuación que cambia de forma en escritura vertical.
var formasVerticales = map[rune]rune{'、': 0xFE11, '。': 0xFE12, '「': 0xFE41, '」': 0xFE42, '『': 0xFE43, '』': 0xFE44,
	'（': 0xFE35, '）': 0xFE36, '｛': 0xFE37, '｝': 0xFE38, '〔': 0xFE39, '〕': 0xFE3A, '【': 0xFE3B, '】': 0xFE3C,
	'《': 0xFE3D, '》': 0xFE3E, '〈': 0xFE3F, '〉': 0xFE40, '—': 0xFE31, '…': 0xFE19}

// girados: los signos que en escritura vertical se tumban con el texto.
var girados = map[rune]bool{'ー': true, '〜': true, '～': true, '―': true, '—': true, '–': true, '…': true, '‥': true, '－': true,
	'＝': true, '（': true, '）': true, '「': true, '」': true, '『': true, '』': true, '【': true, '】': true, '〔': true, '〕': true,
	'〈': true, '〉': true, '《': true, '》': true, '［': true, '］': true, '｛': true, '｝': true, '：': true}
