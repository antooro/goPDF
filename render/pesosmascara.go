package render

import (
	"io"

	"gopdf/pdf"
)

// Al reducir una imagen con transparencia, cada muestra cuenta en el color de su píxel por lo opaca que es. Lo que hay
// debajo de lo transparente (casi siempre negro) no se ve, y sin esto dejaría un cerco alrededor de lo que sí.

// pesosMascara: la opacidad de cada muestra, a la resolución de la máscara.
type pesosMascara struct {
	w, h int
	a    []byte
	buf  []byte
}

// maxPesosMascara: muestras de una máscara que se leen enteras para esto como mucho.
const maxPesosMascara = 1 << 28

// leerPesos lee las opacidades de la /SMask o la /Mask de una imagen; nil si no tiene, si es opaca o si no hay que
// contar con ella.
func leerPesos(d *pdf.Doc, dic pdf.Dict) *pesosMascara {
	s, explicita := d.Str(dic["SMask"]), false
	if s == nil {
		s, explicita = d.Str(dic["Mask"]), true
	} else if s.Dict["Matte"] != nil {
		return nil // los colores ya vienen multiplicados por su opacidad
	}
	if s == nil {
		return nil
	}
	w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
	h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
	bpc, _ := pdf.Int(d.Resolver(s.Dict["BitsPerComponent"]))
	if explicita {
		bpc = 1
	}
	if w <= 0 || h <= 0 || w > 1<<20 || h > 1<<20 || w*h > maxPesosMascara {
		return nil
	}
	dec := d.Nums(s.Dict["Decode"])
	alReves := len(dec) >= 2 && dec[0] > dec[1]
	if explicita {
		alReves = !alReves // la muestra 0 es la que se pinta
	}
	p := &pesosMascara{w: w, h: h}
	r, err := d.Lector(s)
	if err != nil {
		return nil
	}
	switch f, _ := d.UltimoFiltro(s); f {
	case "DCTDecode", "DCT":
		b, _ := io.ReadAll(r)
		im, err := leerJPEG(b)
		if err != nil {
			return nil
		}
		var nc int
		if p.a, nc, p.w, p.h = pixelesJPEG(im); nc != 1 {
			return nil
		}
	case "JPXDecode", "JBIG2Decode", "CCITTFaxDecode", "CCF":
		return nil
	default:
		if bpc != 1 && bpc != 2 && bpc != 4 && bpc != 8 && bpc != 16 {
			return nil
		}
		fila := make([]byte, (w*bpc+7)/8)
		p.a = make([]byte, w*h)
		tope := uint32(1)<<uint(bpc) - 1
		for y := 0; y < h; y++ {
			o := p.a[y*w : (y+1)*w]
			if _, err := io.ReadFull(r, fila); err != nil {
				return nil
			}
			if bpc == 8 {
				copy(o, fila)
				continue
			}
			for x := range o {
				o[x] = byte(leerMuestra(fila, x, bpc) * 255 / tope)
			}
		}
	}
	opaca := byte(255)
	for i, v := range p.a {
		if alReves {
			v = 255 - v
			p.a[i] = v
		}
		opaca &= v
	}
	if opaca == 255 {
		return nil
	}
	return p
}

// fila da las opacidades de la fila y de una imagen de w x h.
func (p *pesosMascara) fila(y, w, h int) []byte {
	m := p.a[y*p.h/h*p.w:][:p.w]
	if p.w == w {
		return m
	}
	if len(p.buf) != w {
		p.buf = make([]byte, w)
	}
	for x := range p.buf {
		p.buf[x] = m[x*p.w/w]
	}
	return p.buf
}

// pesarFila escribe en b (n octetos por muestra) su producto por las opacidades a.
func pesarFila(b, a []byte, n int) {
	if n == 3 {
		for x, v := range a {
			q := b[3*x : 3*x+3 : 3*x+3]
			if v == 255 {
				continue
			}
			if v == 0 {
				q[0], q[1], q[2] = 0, 0, 0
				continue
			}
			w := uint32(v)
			q[0], q[1], q[2] = byte((uint32(q[0])*w+127)/255), byte((uint32(q[1])*w+127)/255), byte((uint32(q[2])*w+127)/255)
		}
		return
	}
	for i := range b[:len(a)*n] {
		b[i] = byte((uint32(b[i])*uint32(a[i/n]) + 127) / 255)
	}
}

// dividir deshace en los colores de img, ya reducida desde w x h, el producto por las opacidades.
func (p *pesosMascara) dividir(img *imagenDec, w, h int) {
	cx, cy := img.cx, img.cy
	suma := make([]uint64, img.w*img.h)
	loc := make([]uint64, img.w)
	for y := 0; y < h; y++ {
		py, py2 := uint64(cy.p[y]), uint64(cy.siguiente(y))
		if py == 0 && py2 == 0 {
			continue
		}
		clear(loc)
		cx.sumarFila(p.fila(y, w, h), 0, 1, loc)
		oy := int(cy.de[y]) * img.w
		for x, v := range loc {
			suma[oy+x] += v * py
		}
		if py2 > 0 {
			for x, v := range loc {
				suma[oy+img.w+x] += v * py2
			}
		}
	}
	for i, v := range suma {
		if v == 0 {
			continue
		}
		x, y := i%img.w, i/img.w
		k := float32(cx.peso(x)*cy.peso(y)) * 255 / float32(v)
		q := img.px[4*i : 4*i+3 : 4*i+3]
		q[0], q[1], q[2] = min(q[0]*k, 1), min(q[1]*k, 1), min(q[2]*k, 1)
	}
}
