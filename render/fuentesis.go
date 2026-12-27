package render

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/image/font/sfnt"

	"gopdf/internal/fichero"
)

// Fuentes que el PDF no trae incrustadas. Se usan las del sistema con las mismas métricas que las 14 estándar
// (en macOS, las propias Times, Helvetica y Courier; si no, Times New Roman, Arial, Courier New o las Liberation, Symbol y ZapfDingbats) o la que se llame como la pedida;
// si no las hay, las Go.

// fuenteSis es una fuente del sistema.
type fuenteSis struct {
	sf    *sfnt.Font
	cmaps *cmapsTT
}

var fuentesSis struct {
	mu       sync.Mutex
	leidas   map[string]func() *fuenteSis // por ruta o nombre; la abre quien la pide primero, y da nil si no se puede
	ficheros func() map[string]string     // nombre sin adornos -> ruta
}

// deSistema da la fuente de esa clave y la abre si es la primera vez. Dos fuentes distintas se abren a la vez.
func deSistema(clave string, abrir func() *fuenteSis) *fuenteSis {
	s := &fuentesSis
	s.mu.Lock()
	f := s.leidas[clave]
	if f == nil {
		if s.leidas == nil {
			s.leidas = map[string]func() *fuenteSis{}
		}
		f = sync.OnceValue(abrir)
		s.leidas[clave] = f
	}
	s.mu.Unlock()
	return f()
}

// abrirFichero abre una fuente del sistema sin copiarla: solo se leen las partes que se usan. No se cierra nunca.
func abrirFichero(ruta string) *fuenteSis {
	a, err := os.Open(ruta)
	if err != nil {
		return nil
	}
	defer a.Close()
	st, err := a.Stat()
	if err != nil || st.Size() <= 0 || st.Size() > 1<<30 {
		return nil
	}
	b, err := fichero.Proyectar(a, st.Size(), false)
	if err != nil {
		return nil
	}
	if sf, cm := abrirTrueType(b, nil); sf != nil {
		return &fuenteSis{sf, cm}
	}
	return nil
}

// conocidas: las fuentes de macOS que más se piden, por su nombre llano. Se abren sin mirar qué más hay en las carpetas.
var conocidas = map[string]string{"symbol": "Symbol.ttf", "zapfdingbats": "ZapfDingbats.ttf", "arialunicode": "Arial Unicode.ttf",
	"arialblack": "Arial Black.ttf"}

func init() {
	for _, n := range []string{"Arial", "Arial Narrow", "Times New Roman", "Courier New", "Georgia", "Verdana", "Trebuchet MS"} {
		for _, e := range []string{"", " Bold", " Italic", " Bold Italic"} {
			conocidas[nombreLlano(n+e)] = n + e + ".ttf"
		}
	}
}

func carpetasFuentes() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"/System/Library/Fonts/Supplemental", "/System/Library/Fonts", "/Library/Fonts"}
	case "windows":
		return []string{filepath.Join(os.Getenv("WINDIR"), "Fonts")}
	}
	return []string{"/usr/share/fonts/truetype/liberation", "/usr/share/fonts/truetype/liberation2", "/usr/share/fonts/liberation",
		"/usr/share/fonts/liberation-sans", "/usr/share/fonts/liberation-serif", "/usr/share/fonts/liberation-mono",
		"/usr/share/fonts/TTF", "/usr/share/fonts/truetype/msttcorefonts"}
}

// nombreLlano quita lo que cambia de una forma de escribir un nombre de fuente a otra.
func nombreLlano(n string) string {
	if i := strings.IndexByte(n, '+'); i == 6 {
		n = n[7:]
	}
	return strings.ToLower(adornos.Replace(n))
}

var adornos = strings.NewReplacer("PSMT", "", "PS", "", "MT", "", " ", "", "-", "", ",", "", "_", "")

// abrirSis busca la fuente en las carpetas del sistema por su nombre llano.
func abrirSis(llano string) *fuenteSis {
	if n := conocidas[llano]; n != "" && runtime.GOOS == "darwin" {
		if f := deSistema(n, func() *fuenteSis { return abrirFichero(filepath.Join(carpetasFuentes()[0], n)) }); f != nil {
			return f
		}
	}
	s := &fuentesSis
	s.mu.Lock()
	if s.ficheros == nil {
		s.ficheros = sync.OnceValue(listarFuentes)
	}
	listar := s.ficheros
	s.mu.Unlock()
	ruta, ok := listar()[llano]
	if !ok {
		return nil
	}
	return deSistema(ruta, func() *fuenteSis { return abrirFichero(ruta) })
}

// deWindows: los ficheros de Windows tienen nombres cortos; aquí, el nombre llano de la fuente que hay en cada uno.
var deWindows = map[string]string{"ariblk": "arialblack", "trebuc": "trebuchetms"}

func init() {
	for corto, n := range map[string]string{"arial": "arial", "arialn": "arialnarrow", "times": "timesnewroman", "cour": "couriernew",
		"georgia": "georgia", "verdana": "verdana", "calibri": "calibri", "tahoma": "tahoma", "segoeui": "segoeui"} {
		deWindows[corto] = n
		b, i, z := "bd", "i", "bi"
		switch corto {
		case "arialn", "georgia", "verdana", "calibri", "segoeui":
			b, z = "b", "z"
		}
		if corto == "arialn" {
			z = "bi"
		}
		deWindows[corto+b], deWindows[corto+i], deWindows[corto+z] = n+"bold", n+"italic", n+"bolditalic"
	}
	deWindows["trebucbd"], deWindows["trebucit"], deWindows["trebucbi"] = "trebuchetmsbold", "trebuchetmsitalic", "trebuchetmsbolditalic"
}

// listarFuentes da la ruta de cada fuente del sistema por su nombre llano.
func listarFuentes() map[string]string {
	m := map[string]string{}
	for _, c := range carpetasFuentes() {
		es, _ := os.ReadDir(c)
		for _, e := range es {
			n := e.Name()
			if ext := filepath.Ext(n); strings.EqualFold(ext, ".ttf") {
				l := nombreLlano(strings.TrimSuffix(n, ext))
				if largo := deWindows[l]; largo != "" && runtime.GOOS == "windows" {
					m[largo] = filepath.Join(c, n)
				}
				if _, ya := m[l]; !ya {
					m[l] = filepath.Join(c, n)
				}
			}
		}
	}
	return m
}

// abrirEstandar da la Times, la Helvetica o la Courier del sistema (macOS las trae en colecciones .ttc) si es una de
// ellas la que se pide, y no otra que se les parece. k: 1 negrita, 2 cursiva.
func abrirEstandar(llano string, k int) *fuenteSis {
	if runtime.GOOS != "darwin" {
		return nil
	}
	for _, c := range colecciones {
		resto, es := strings.CutPrefix(llano, strings.ToLower(c.nombre))
		if !es {
			continue
		}
		switch resto {
		case "", "roman", "regular", "bold", "italic", "oblique", "bolditalic", "boldoblique":
		default:
			return nil
		}
		cara := c.nombre + c.caras[k]
		return deSistema(cara, func() *fuenteSis {
			if sf, cm := abrirTrueType(leerCara("/System/Library/Fonts/"+c.nombre+".ttc", cara), nil); sf != nil {
				return &fuenteSis{sf, cm}
			}
			return nil
		})
	}
	return nil
}

var colecciones = []struct {
	nombre string
	caras  [4]string // por negrita y cursiva
}{
	{"Times", [4]string{"-Roman", "-Bold", "-Italic", "-BoldItalic"}},
	{"Helvetica", [4]string{"", "-Bold", "-Oblique", "-BoldOblique"}},
	{"Courier", [4]string{"", "-Bold", "-Oblique", "-BoldOblique"}},
}

// leerCara saca de una colección TrueType la fuente con ese nombre PostScript, como fichero suelto; nil si no está.
// Solo lee del disco las tablas de esa fuente.
func leerCara(ruta, nombre string) []byte {
	a, err := os.Open(ruta)
	if err != nil {
		return nil
	}
	defer a.Close()
	be := binary.BigEndian
	leer := func(p, n uint32) []byte {
		if n > 1<<26 {
			return nil
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(io.NewSectionReader(a, int64(p), int64(n)), b); err != nil {
			return nil
		}
		return b
	}
	cab := leer(0, 12)
	if cab == nil || string(cab[:4]) != "ttcf" {
		return nil
	}
	pos := leer(12, 4*min(be.Uint32(cab[8:]), 256))
	for ; len(pos) >= 4; pos = pos[4:] {
		o := be.Uint32(pos)
		c := leer(o, 12)
		if c == nil {
			continue
		}
		dir := leer(o+12, 16*uint32(be.Uint16(c[4:])))
		es := false
		for t := dir; len(t) >= 16; t = t[16:] {
			if string(t[:4]) == "name" {
				es = nombrePS(leer(be.Uint32(t[8:]), be.Uint32(t[12:]))) == nombre
			}
		}
		if !es {
			continue
		}
		r := append(c, dir...)
		for i := 12; i < 12+len(dir); i += 16 {
			t := leer(be.Uint32(r[i+8:]), be.Uint32(r[i+12:]))
			if t == nil {
				return nil
			}
			be.PutUint32(r[i+8:], uint32(len(r)))
			r = append(r, t...)
			r = append(r, make([]byte, -len(t)&3)...)
		}
		return r
	}
	return nil
}

// nombrePS da el nombre PostScript que hay en una tabla name.
func nombrePS(b []byte) string {
	be := binary.BigEndian
	if len(b) < 6 {
		return ""
	}
	for i := range int(be.Uint16(b[2:])) {
		p := 6 + 12*i
		if len(b) < p+12 {
			break
		}
		if be.Uint16(b[p+6:]) != 6 {
			continue
		}
		q := int(be.Uint16(b[4:])) + int(be.Uint16(b[p+10:]))
		if n := int(be.Uint16(b[p+8:])); q+n <= len(b) {
			return strings.ReplaceAll(string(b[q:q+n]), "\x00", "")
		}
	}
	return ""
}

// estiloFuente: lo que se sabe de una fuente por su nombre y por /Flags de su descriptor.
type estiloFuente struct {
	familia          string // times, arial, courier, symbol, dingbats
	negrita, cursiva bool
}

func estiloDe(base string, flags int) estiloFuente {
	b := strings.ToLower(base)
	hay := func(ns ...string) bool {
		for _, n := range ns {
			if strings.Contains(b, n) {
				return true
			}
		}
		return false
	}
	e := estiloFuente{familia: "arial"}
	e.negrita = hay("bold", "black", "heavy", "demi") || flags&(1<<18) != 0
	e.cursiva = hay("italic", "oblique") || flags&64 != 0
	switch {
	case hay("dingbats"):
		e.familia = "dingbats"
	case strings.HasPrefix(nombreLlano(base), "symbol"):
		e.familia = "symbol"
	case hay("courier", "mono", "consolas") || flags&1 != 0:
		e.familia = "courier"
	case hay("arial", "helvetica", "sans", "verdana", "tahoma", "calibri"):
	case hay("times", "serif", "roman", "georgia", "garamond", "palatino", "bookman", "schoolbook", "cambria", "minion") || flags&2 != 0:
		e.familia = "times"
	}
	return e
}

// fuenteSustituta elige la fuente del sistema para una que no va incrustada, o nil.
func fuenteSustituta(base string, e estiloFuente) *fuenteSis {
	k := 0
	if e.negrita {
		k |= 1
	}
	if e.cursiva {
		k |= 2
	}
	if f := abrirEstandar(nombreLlano(base), k); f != nil {
		return f
	}
	if base != "" {
		if f := abrirSis(nombreLlano(base)); f != nil {
			return f
		}
	}
	var nombres [3][4]string // macOS, Liberation y Windows; por negrita y cursiva
	switch e.familia {
	case "symbol":
		return abrirSis("symbol")
	case "dingbats":
		return abrirSis("zapfdingbats")
	case "times":
		nombres = [3][4]string{{"timesnewroman", "timesnewromanbold", "timesnewromanitalic", "timesnewromanbolditalic"},
			{"liberationserifregular", "liberationserifbold", "liberationserifitalic", "liberationserifbolditalic"},
			{"times", "timesbd", "timesi", "timesbi"}}
	case "courier":
		nombres = [3][4]string{{"couriernew", "couriernewbold", "couriernewitalic", "couriernewbolditalic"},
			{"liberationmonoregular", "liberationmonobold", "liberationmonoitalic", "liberationmonobolditalic"},
			{"cour", "courbd", "couri", "courbi"}}
	default:
		nombres = [3][4]string{{"arial", "arialbold", "arialitalic", "arialbolditalic"},
			{"liberationsansregular", "liberationsansbold", "liberationsansitalic", "liberationsansbolditalic"},
			{"arial", "arialbd", "ariali", "arialbi"}}
	}
	for _, n := range nombres {
		if f := abrirSis(n[k]); f != nil {
			return f
		}
	}
	return nil
}
