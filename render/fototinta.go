package render

import "gopdf/pdf"

// En una página o un grupo que se mezcla en CMYK, una foto en CMYK hace falta dos veces, una por parte (ver tinta.go): se
// descomprime una sola, y cada parte se queda con sus colores.

type fotoClave struct{ imgClave }

type fotoComun struct {
	m      *imagenJPEG
	faltan int // las partes que aún no han acabado con ella
}

// fotoDe da la foto s, que lee leer, y cómo soltarla.
func (it *Interprete) fotoDe(s *pdf.Stream, dic pdf.Dict, g rejilla, recursos pdf.Dict, leer func() *imagenJPEG) (*imagenJPEG, func()) {
	if !it.imagenEnTinta(dic, recursos) {
		m := leer()
		return m, func() { m.soltar() }
	}
	c := it.c
	k := fotoClave{imgClave{s: s, g: g}}
	f := unaVez(c, c.fotosTinta, k, func() *fotoComun { return &fotoComun{leer(), len(it.parte.t.partes)} }, func(*fotoComun) {})
	return f.m, func() {
		c.mu.Lock()
		f.faltan--
		ultima := f.faltan == 0
		if ultima && c.fotosTinta[k] == f {
			delete(c.fotosTinta, k)
		}
		c.mu.Unlock()
		if ultima {
			f.m.soltar()
		}
	}
}
