package render

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/image/font/sfnt"
)

// Fuentes que el PDF no trae incrustadas. Se usan las del sistema con las mismas métricas que las 14 estándar
// (Times New Roman, Arial, Courier New o las Liberation, Symbol y ZapfDingbats) o la que se llame como la pedida;
// si no las hay, las Go.

// fuenteSis es una fuente del sistema.
type fuenteSis struct {
	sf    *sfnt.Font
	cmaps *cmapsTT
}

var fuentesSis struct {
	mu       sync.Mutex
	leidas   map[string]*fuenteSis // por ruta; nil si no se puede leer
	ficheros map[string]string     // nombre sin adornos -> ruta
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
	n = strings.NewReplacer("PSMT", "", "PS", "", "MT", "", " ", "", "-", "", ",", "", "_", "").Replace(n)
	return strings.ToLower(n)
}

// abrirSis busca la fuente en las carpetas del sistema por su nombre llano.
func abrirSis(llano string) *fuenteSis {
	s := &fuentesSis
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ficheros == nil {
		s.ficheros, s.leidas = map[string]string{}, map[string]*fuenteSis{}
		for _, c := range carpetasFuentes() {
			es, _ := os.ReadDir(c)
			for _, e := range es {
				n := e.Name()
				if ext := filepath.Ext(n); strings.EqualFold(ext, ".ttf") {
					l := nombreLlano(strings.TrimSuffix(n, ext))
					if _, ya := s.ficheros[l]; !ya {
						s.ficheros[l] = filepath.Join(c, n)
					}
				}
			}
		}
	}
	ruta, ok := s.ficheros[llano]
	if !ok {
		return nil
	}
	if f, ya := s.leidas[ruta]; ya {
		return f
	}
	var f *fuenteSis
	if b, err := os.ReadFile(ruta); err == nil {
		if sf, cm := abrirTrueType(b); sf != nil {
			f = &fuenteSis{sf, cm}
		}
	}
	s.leidas[ruta] = f
	return f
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
	if base != "" {
		if f := abrirSis(nombreLlano(base)); f != nil {
			return f
		}
	}
	k := 0
	if e.negrita {
		k |= 1
	}
	if e.cursiva {
		k |= 2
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
