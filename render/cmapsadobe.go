package render

import (
	"bytes"
	"compress/flate"
	_ "embed"
	"encoding/binary"
	"io"
	"sync"
)

// cmapsBin lleva los CMap predefinidos de Adobe, de código a CID (9.7.5.2), comprimidos uno a uno. Lo hace
// herramientas/cmaps.py, que cuenta su formato, con los de cmap-resources (Copyright 1990-2019 Adobe, licencia BSD de tres
// cláusulas, en LICENSE-cmaps).
//
//go:embed cmaps.bin
var cmapsBin []byte

// cmapsAdobe: dónde está cada uno en cmapsBin, y los ya leídos. Solo se descomprimen los que pide el documento.
type cmapsAdobe struct {
	una    sync.Once
	sitios map[string][2]int
	mu     sync.Mutex
	leidos map[string]*cmap
}

var adobe cmapsAdobe

// cmapAdobe da el CMap predefinido de ese nombre, que no se puede tocar, o nil si no lo hay.
func cmapAdobe(nombre string) *cmap {
	a := &adobe
	a.una.Do(a.indice)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.leer(nombre)
}

func (a *cmapsAdobe) indice() {
	a.sitios, a.leidos = map[string][2]int{}, map[string]*cmap{}
	l := lectorVarint{b: cmapsBin}
	nombres := make([]string, l.n())
	largos := make([]int, len(nombres))
	for i := range nombres {
		nombres[i], largos[i] = l.texto(), l.n()
	}
	p := len(cmapsBin) - len(l.b)
	for i, n := range nombres {
		a.sitios[n] = [2]int{p, p + largos[i]}
		p += largos[i]
	}
}

// leer va con mu tomado.
func (a *cmapsAdobe) leer(nombre string) *cmap {
	if c := a.leidos[nombre]; c != nil {
		return c
	}
	s, hay := a.sitios[nombre]
	if !hay {
		return nil
	}
	b, err := io.ReadAll(flate.NewReader(bytes.NewReader(cmapsBin[s[0]:s[1]])))
	if err != nil {
		return nil
	}
	l := lectorVarint{b: b}
	usa := l.texto()
	c := &cmap{vertical: esVertical(nombre), espacios: make([]espacioCod, l.n())}
	for i := range c.espacios {
		c.espacios[i] = espacioCod{l.n(), uint32(l.n()), uint32(l.n())}
	}
	c.rangos, c.sinLetra = l.rangos(), l.rangos()
	for i := range c.sinLetra {
		c.sinLetra[i].fijo = true
	}
	if usa != "" {
		c.partirDe(a.leer(usa))
	}
	c.porLargo = indexarEspacios(c.espacios)
	a.leidos[nombre] = c
	return c
}

type lectorVarint struct{ b []byte }

func (l *lectorVarint) n() int {
	v, k := binary.Uvarint(l.b)
	l.b = l.b[max(k, 0):]
	return int(v)
}

func (l *lectorVarint) texto() string {
	n := l.n()
	s := string(l.b[:n])
	l.b = l.b[n:]
	return s
}

func (l *lectorVarint) rangos() []rangoCID {
	r := make([]rangoCID, l.n())
	for i := range r {
		r[i].n = l.n()
	}
	for i := range r {
		r[i].lo = uint32(l.n())
	}
	for i := range r {
		r[i].hi = uint32(l.n())
	}
	cid := 0
	var fin uint32
	for i := range r {
		e := &r[i]
		if i > 0 && e.n != r[i-1].n {
			fin = 0
		}
		z := l.n()
		e.cid = cid + (z>>1 ^ -(z & 1))
		e.lo += fin
		e.hi += e.lo
		fin, cid = e.hi, e.cid+int(e.hi-e.lo)
	}
	return r
}
