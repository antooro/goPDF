package render

import (
	"bytes"
	"io"

	"gopdf/pdf"
)

// Al reducir una imagen con transparencia, cada muestra cuenta en el color de su píxel por lo opaca que es. Lo que hay
// debajo de lo transparente (casi siempre negro) no se ve, y sin esto dejaría un cerco alrededor de lo que sí.

// pesosMascara: la opacidad de cada muestra, a la resolución de la máscara.
type pesosMascara struct {
	w, h int
	a    []byte
}

// maxPesosMascara: muestras de una máscara que se leen enteras para esto como mucho.
const maxPesosMascara = 1 << 28

// leerPesos lee las opacidades de la /SMask o la /Mask de una imagen; nil si no tiene, si es opaca o si no hay que
// contar con ella.
func leerPesos(d *pdf.Doc, dic pdf.Dict) *pesosMascara {
	s := d.Str(dic["SMask"])
	if s == nil {
		s = d.Str(dic["Mask"])
	} else if s.Dict["Matte"] != nil {
		return nil // los colores ya vienen multiplicados por su opacidad
	}
	if s == nil {
		return nil
	}
	w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
	h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
	bpc, _ := pdf.Int(d.Resolver(s.Dict["BitsPerComponent"]))
	explicita := d.Resolver(s.Dict["ImageMask"]) == true
	if explicita {
		bpc = 1
	}
	if w <= 0 || h <= 0 || w > 1<<20 || h > 1<<20 || w*h > maxPesosMascara {
		return nil
	}
	dec := d.Nums(s.Dict["Decode"])
	if len(dec) < 2 {
		dec = []float64{0, 1}
	}
	if explicita { // la muestra 0 es la que se pinta
		if dec[0] != 1 {
			dec = []float64{1, 0}
		} else {
			dec = []float64{0, 1}
		}
	}
	directo := dec[0] == 0 && dec[1] == 1
	var valor [256]byte
	for v := range valor {
		valor[v] = octeto(float32(255 * (dec[0] + float64(v)/255*(dec[1]-dec[0]))))
	}
	p := &pesosMascara{w: w, h: h}
	r, err := d.Lector(s)
	if err != nil {
		return nil
	}
	switch f, _ := d.UltimoFiltro(s); f {
	case "DCTDecode", "DCT":
		b, _ := io.ReadAll(r)
		m, err := leerFoto(b, h, nil)
		if err != nil || m.nc != 1 {
			return nil
		}
		p.a, p.w, p.h = m.pixeles(), m.w, m.h
	case "JPXDecode", "JBIG2Decode", "CCITTFaxDecode", "CCF":
		return nil
	default:
		if bpc != 1 && bpc != 2 && bpc != 4 && bpc != 8 && bpc != 16 {
			return nil
		}
		paso := (w*bpc + 7) / 8
		todo := d.ImagenEntera(s, h*paso)
		if bpc == 8 && todo != nil {
			p.a = todo
			break
		}
		if todo != nil {
			r = bytes.NewReader(todo)
		}
		fila := make([]byte, paso)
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
		if !directo {
			v = valor[v]
			p.a[i] = v
		}
		opaca &= v
	}
	if opaca == 255 {
		return nil
	}
	return p
}

// lector da las opacidades de cada fila de una imagen de w x h.
func (p *pesosMascara) lector(w, h int) func(y int) []byte {
	if p.w == w && h%p.h == 0 {
		return func(y int) []byte { return p.a[y/(h/p.h)*w:][:w] }
	}
	// Una muestra que toca varias de la máscara lleva su media, y nunca cero si se ve algo de ella: se quedaría sin color.
	buf, suma := make([]byte, w), make([]uint32, p.w)
	h0, h1 := -1, -1
	return func(y int) []byte {
		y0, y1 := y*p.h/h, ((y+1)*p.h+h-1)/h
		if y0 == h0 && y1 == h1 {
			return buf
		}
		h0, h1 = y0, y1
		clear(suma)
		for v := y0; v < y1; v++ {
			for i, a := range p.a[v*p.w:][:p.w] {
				suma[i] += uint32(a)
			}
		}
		for x := range buf {
			x0, x1 := x*p.w/w, ((x+1)*p.w+w-1)/w
			var s uint32
			for _, a := range suma[x0:x1] {
				s += a
			}
			n := uint32((x1 - x0) * (y1 - y0))
			buf[x] = byte((s + n - 1) / n)
		}
		return buf
	}
}

// pesar: las filas de f, de w x h, multiplicadas por las opacidades.
func (p *pesosMascara) pesar(f *filasImagen, w, h int) *filasImagen {
	return &filasImagen{n: f.n, nueva: func() func(int, []byte) {
		fila, opacidad := f.nueva(), p.lector(w, h)
		return func(y int, dst []byte) {
			fila(y, dst)
			pesarFila(dst, opacidad(y), f.n)
		}
	}}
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
	f := &filasImagen{n: 1, nueva: func() func(int, []byte) {
		fila := p.lector(w, h)
		return func(y int, dst []byte) { copy(dst, fila(y)) }
	}}
	f.sumar(cx, cy, w, h, func(y int, tot []uint64, _ int64) {
		for x, v := range tot {
			if v == 0 {
				continue
			}
			k := float32(cx.peso(x)*cy.peso(y)) * 255 / float32(v)
			q := img.px[4*(y*img.w+x):][:3]
			q[0], q[1], q[2] = min(q[0]*k, 1), min(q[1]*k, 1), min(q[2]*k, 1)
		}
	})
}
