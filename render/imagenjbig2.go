package render

import (
	"gopdf/jbig2"
	"gopdf/pdf"
	"io"
)

// leerJBIG2 decodifica una imagen JBIG2Decode (ISO 32000 7.4.7) y la da como si fuera cruda: un bit por muestra, con el
// negro a 0, h filas de w muestras. Lo que la página no cubra queda blanco.
func leerJBIG2(d *pdf.Doc, s *pdf.Stream, w, h int) []byte {
	r, err := d.Lector(s)
	if err != nil {
		return nil
	}
	raw, _ := io.ReadAll(r)
	var comunes []byte
	if _, prm := d.UltimoFiltro(s); prm != nil {
		if g := d.Str(prm["JBIG2Globals"]); g != nil {
			if r, err := d.Lector(g); err == nil {
				comunes, _ = io.ReadAll(io.LimitReader(r, int64(g.Tope())))
			}
		}
	}
	im, err := jbig2.Decodificar(raw, comunes, h)
	if err != nil {
		return nil
	}
	paso := (w + 7) / 8
	o := make([]byte, paso*h)
	for y := range h {
		f := o[y*paso : (y+1)*paso]
		var g []uint64
		if y < im.H {
			g = im.B[y*im.Paso : (y+1)*im.Paso]
		}
		for i := range f {
			var v byte
			if k := i >> 3; k < len(g) {
				v = byte(g[k] >> (56 - 8*uint(i&7)))
			}
			f[i] = ^v
		}
	}
	return o
}
