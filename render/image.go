package render

import (
	"bufio"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"maps"
	"math"
	"runtime"
	"sync"
	"time"

	"gopdf/pdf"
)

type imgClave struct {
	s   *pdf.Stream
	g   rejilla
	por sustitutos
}

// imagenDec es una imagen decodificada (quizá reducida): RGBA no premultiplicado.
type imagenDec struct {
	usada
	w, h    int
	px      []float32
	mascara bool // máscara de esténcil: solo alfa, el color es el de relleno
	// Reducción exacta (ver cortes.go): un elemento por píxel, desde (x0, y0), del revés si invX/invY.
	exacta     bool
	invX, invY bool
	suave      bool // pide /Interpolate
	opaca      bool // toda: el alfa de cada elemento es 1
	cx, cy     *cortesEje
	bits       *filasBits // en vez de px (ver rejilla.porFilas)
	ven        ventana    // si no es la imagen entera
}

// imagen dibuja un Image XObject con la CTM actual.
func (it *Interprete) imagen(s *pdf.Stream) {
	ctm := it.gs.CTM
	if !ctm.Finita() || ctm.Det() == 0 {
		return
	}
	lim := it.limite()
	exacta := ctm // la de una imagen grande que se reduce: el contenido no se mueve, solo se completan los bordes
	if !it.enGlifo {
		ctm = ajustarPixeles(ctm)
	}
	caja := Rect{0, 0, 1, 1}.Transformar(ctm)
	lim = lim.Interseca(caja.Pixeles())
	if lim.Vacio() {
		return
	}
	pix := caja.Pixeles()
	ven := pix.Interseca(it.pagina) // no lim: el trozo vale para todas las bandas
	if ven.Interseca(lim) != lim {
		ven = lim
	}
	g, ok := rejillaImagen(it.doc, s, exacta, ctm, pix, ven)
	if !ok {
		return
	}
	img := it.decodificarImagen(s, g)
	if img == nil {
		return
	}
	if it.gs.Mascara != nil && conOpacidadPropia(it.doc, s) {
		// La máscara de la imagen sustituye a la del estado gráfico (11.6.5.3).
		defer func(m *Cobertura) { it.gs.Mascara = m }(it.gs.Mascara)
		it.gs.Mascara = nil
	}
	borde := ctm
	if img.exacta && it.sinPareja(s) {
		borde = bordeSuave(exacta, ctm, pix, it.pagina)
	}
	it.dibujarImagen(img, ctm, borde, lim, pix)
}

// rejillaImagen decide cómo se reduce la imagen s, que cae en pix. exacta es su transformación y ctm la ajustada a píxeles
// enteros. ven, los píxeles que se ven.
func rejillaImagen(d *pdf.Doc, s *pdf.Stream, exacta, ctm Matriz, pix, ven IRect) (rejilla, bool) {
	w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
	h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
	if w <= 0 || h <= 0 {
		return rejilla{}, false
	}
	fw, fh := math.Hypot(ctm[0], ctm[1]), math.Hypot(ctm[2], ctm[3])
	g := rejillaBloques(w, h, fw, fh)
	mk := d.Str(s.Dict["SMask"])
	if mk == nil {
		mk = d.Str(s.Dict["Mask"])
	}
	if mk != nil && g.rx == 1 && g.ry == 1 {
		mw, _ := pdf.Int(d.Resolver(mk.Dict["Width"]))
		mh, _ := pdf.Int(d.Resolver(mk.Dict["Height"]))
		if mw > w || mh > h {
			// Potencias de dos, para que los usos de tamaño parecido compartan la imagen en la caché.
			g.mx, g.my = potenciaDeDos(fw), potenciaDeDos(fh)
		}
	}
	if inv, ok := exacta.Inversa(); ok {
		if ge, ok := rejillaExacta(w, h, exacta, inv, pix, ladoExacta); ok {
			g = ge
		}
	}
	g.porFilas = true
	if inv, ok := ctm.Inversa(); ok && w > minVentana/h && !esJPX(d, s) && mascaraIgual(d, s, w, h) {
		bpc, _ := pdf.Int(d.Resolver(s.Dict["BitsPerComponent"]))
		if f, _ := d.UltimoFiltro(s); f == "CCITTFaxDecode" || f == "CCF" || f == "JBIG2Decode" || d.Resolver(s.Dict["ImageMask"]) == true {
			bpc = 1
		}
		if mk != nil {
			bpc = 8 // con máscara no se guarda empaquetada
		}
		g = g.asomar(w, h, bpc, inv, ven)
	}
	return g, true
}

// bordeSuave da exacta con los lados que llegan al filo de la página (no al de la banda) como en ajustada: allí el píxel puede salirse de la
// página, y no hay nada con lo que suavizar.
func bordeSuave(exacta, ajustada Matriz, pix, pagina IRect) Matriz {
	eje := func(o, l, ao, al float64, ini, fin bool) (float64, float64) {
		a, b, aa, ab := min(o, o+l), max(o, o+l), min(ao, ao+al), max(ao, ao+al)
		if ini {
			a = aa
		}
		if fin {
			b = ab
		}
		if l < 0 {
			return b, a - b
		}
		return a, b - a
	}
	m := exacta
	m[4], m[0] = eje(m[4], m[0], ajustada[4], ajustada[0], pix.X0 <= pagina.X0, pix.X1 >= pagina.X1)
	m[5], m[3] = eje(m[5], m[3], ajustada[5], ajustada[3], pix.Y0 <= pagina.Y0, pix.Y1 >= pagina.Y1)
	return m
}

// sinPareja: ninguna otra imagen de los recursos del contenido tiene el ancho o el alto de s. Los trozos en que se parte una
// imagen comparten uno de los dos con sus vecinos; una sin pareja no es un trozo, no hay rendija que pueda quedar, y su
// borde se suaviza como el de cualquier figura (ver ajustarPixeles).
func (it *Interprete) sinPareja(s *pdf.Stream) bool {
	lados := func(s *pdf.Stream) (int, int) {
		w, _ := pdf.Int(it.doc.Resolver(s.Dict["Width"]))
		h, _ := pdf.Int(it.doc.Resolver(s.Dict["Height"]))
		return w, h
	}
	w, h := lados(s)
	n := 0
	for _, o := range it.doc.Dic(it.recursos["XObject"]) {
		t := it.doc.Str(o)
		if t == nil || it.doc.Nombre(t.Dict["Subtype"]) != "Image" {
			continue
		}
		if tw, th := lados(t); tw == w || th == h {
			n++
		}
	}
	return n == 1 // ella misma
}

// ajustarPixeles estira hacia fuera, hasta píxeles enteros, el rectángulo en que cae una imagen que no está torcida. Es
// lo que hacen todos los lectores: los bordes salen limpios y las imágenes partidas en trozos no dejan rendijas.
func ajustarPixeles(m Matriz) Matriz {
	const e = 0.001 // lo que se perdona por el redondeo
	eje := func(o, l float64) (float64, float64) {
		a, b := math.Floor(min(o, o+l)+e), math.Ceil(max(o, o+l)-e)
		if b <= a {
			b = a + 1
		}
		if l < 0 {
			return b, a - b
		}
		return a, b - a
	}
	switch {
	case math.Abs(m[1]) < e && math.Abs(m[2]) < e:
		m[4], m[0] = eje(m[4], m[0])
		m[5], m[3] = eje(m[5], m[3])
		m[1], m[2] = 0, 0
	case math.Abs(m[0]) < e && math.Abs(m[3]) < e:
		m[4], m[2] = eje(m[4], m[2])
		m[5], m[1] = eje(m[5], m[1])
		m[0], m[3] = 0, 0
	}
	return m
}

// rejillaBloques: una imagen de w x h muestras no necesita más resolución que los fw x fh píxeles que ocupa.
func rejillaBloques(w, h int, fw, fh float64) rejilla {
	eje := func(n int, f float64) int {
		switch {
		case f < 0.5:
			return n
		case float64(n) > 2*f:
			return int(float64(n) / f)
		}
		return 1
	}
	return rejilla{rx: eje(w, fw), ry: eje(h, fh)}
}

// potenciaDeDos: la primera que no es menor que v.
func potenciaDeDos(v float64) int {
	p := 1
	for float64(p) < v && p < 1<<20 {
		p *= 2
	}
	return p
}

// dibujarImagen pinta img dentro de borde. pix son los píxeles de la imagen entera (solo hacen falta si es exacta).
func (it *Interprete) dibujarImagen(img *imagenDec, ctm, borde Matriz, lim, pix IRect) {
	if !img.ven.entera() {
		ctm = img.ven.matriz().Mul(ctm)
	}
	inv, ok := ctm.Inversa()
	if !ok {
		return
	}
	// Cobertura del paralelogramo de la imagen (bordes suavizados) y del recorte; nil si tapa lim entero.
	var cov *Cobertura
	if img.mascara || !cubre(borde, lim) || !it.gs.Rec.libre(lim) {
		tr := &Trazado{}
		tr.Rect(0, 0, 1, 1)
		l := NuevasLineas()
		LineasRelleno(tr.Aplanar(borde, tolAplanado), l)
		cov = it.conRecorte(Rasterizar(l, lim, false))
		if cov == nil {
			return
		}
		lim = cov.R
	}
	f := &fuenteImagen{img: img, inv: inv, x0: pix.X0, y0: pix.Y0, kx: 1, ky: 1}
	if !img.exacta && !img.suave {
		if k := math.Hypot(ctm[0], ctm[1]) / float64(img.w); k >= ampliaNitida {
			f.kx = k
		}
		if k := math.Hypot(ctm[2], ctm[3]) / float64(img.h); k >= ampliaNitida {
			f.ky = k
		}
	}
	if img.mascara {
		if it.gs.Relleno.Patron == nil && sinColor(it.gs.Relleno.Esp) {
			return
		}
		f.col = [3]float32{it.gs.Relleno.r, it.gs.Relleno.g, it.gs.Relleno.b}
		if it.gs.Relleno.Patron != nil {
			// Máscara pintada con un patrón: se usa la máscara como cobertura.
			mc := &Cobertura{R: cov.R, A: make([]float32, len(cov.A))}
			fila := make([]float32, 4*cov.R.W())
			for y := cov.R.Y0; y < cov.R.Y1; y++ {
				f.Fila(y, cov.R.X0, cov.R.X1, fila)
				for x := 0; x < cov.R.W(); x++ {
					mc.A[(y-cov.R.Y0)*cov.R.W()+x] = cov.A[(y-cov.R.Y0)*cov.R.W()+x] * fila[4*x+3]
				}
			}
			it.pintar(mc, &it.gs.Relleno, it.gs.AlfaR)
			return
		}
	}
	it.dest.Componer(cov, lim, Pintura{Fuente: f, Alfa: it.gs.AlfaR, Modo: it.gs.Modo, Mascara: it.gs.Mascara})
}

// cubre dice si el cuadrado unidad, llevado por m sin girarlo, tapa enteros los píxeles r.
func cubre(m Matriz, r IRect) bool {
	if (m[1] != 0 || m[2] != 0) && (m[0] != 0 || m[3] != 0) {
		return false
	}
	c := Rect{0, 0, 1, 1}.Transformar(m)
	return c.X0 <= float64(r.X0) && c.Y0 <= float64(r.Y0) && c.X1 >= float64(r.X1) && c.Y1 >= float64(r.Y1)
}

// ampliaNitida: una imagen que no pide /Interpolate se suaviza si se amplía menos que esto; si no, cada muestra es un
// rectángulo (8.9.5.3). Los demás motores cambian entre 2 y 4.
const ampliaNitida = 3

type fuenteImagen struct {
	img *imagenDec
	inv Matriz
	col [3]float32
	// Esquina de los píxeles de una imagen exacta.
	x0, y0 int
	// Píxeles por muestra en cada eje si se ven nítidas; 1, si se interpola.
	kx, ky  float64
	nitidas sync.Pool // *filasNitidas
}

// nitido pasa el peso t de la muestra siguiente, el de interpolar, a la parte del píxel que cae en ella cuando cada
// muestra ocupa k píxeles.
func nitido(t, k float64) float64 { return recortar((t-0.5)*k+0.5, 0, 1) }

// filaExacta: cada píxel es un elemento de la imagen.
func (f *fuenteImagen) filaExacta(y, x0, x1 int, out []float32) {
	im := f.img
	j := min(max(y-f.y0, 0), im.h-1)
	if im.invY {
		j = im.h - 1 - j
	}
	var fila []float32
	if im.bits != nil {
		b := im.bits.coger(im)
		defer im.bits.libres.Put(b)
		fila = b.fila(im, j)
	} else {
		fila = im.px[4*j*im.w : 4*(j+1)*im.w]
	}
	if !im.invX && !im.mascara && x0 >= f.x0 && x1 <= f.x0+im.w {
		copy(out, fila[4*(x0-f.x0):4*(x1-f.x0)])
		return
	}
	for x := x0; x < x1; x++ {
		i := min(max(x-f.x0, 0), im.w-1)
		if im.invX {
			i = im.w - 1 - i
		}
		o := out[4*(x-x0) : 4*(x-x0)+4 : 4*(x-x0)+4]
		copy(o, fila[4*i:4*i+4])
		if im.mascara {
			o[0], o[1], o[2] = f.col[0], f.col[1], f.col[2]
		}
	}
}

func (f *fuenteImagen) Fila(y, x0, x1 int, out []float32) {
	im := f.img
	if im.exacta {
		f.filaExacta(y, x0, x1, out)
		return
	}
	if f.filaNitida(y, x0, x1, out) {
		return
	}
	py := float64(y) + 0.5
	W, H := float64(im.w), float64(im.h)
	recta := f.inv[1] == 0 // toda la fila cae a la misma altura de la imagen
	// px son las filas de la imagen desde la j0: todas, o las dos que hacen falta.
	px, j0 := im.px, 0
	if im.bits != nil {
		if recta {
			_, v := f.inv.Aplicar(float64(x0)+0.5, py)
			j0 = int(min(max(math.Floor((1-v)*H-0.5), 0), H-2))
			b := im.bits.coger(im)
			defer im.bits.libres.Put(b)
			px = b.dos(im, j0)
		} else {
			px = im.bits.entera(im)
		}
	}
	var fila0, fila1 []float32
	var wy0, wy1 float32
	xa, xb := x1, x1
	if im.opaca && f.kx == 1 && f.ky == 1 {
		// Con los cuatro vecinos dentro, de una vez. En una imagen opaca los pesos suman uno.
		u, v := f.inv.Aplicar(float64(x0)+0.5, py)
		u0, v0 := u*W-0.5, (1-v)*H-0.5
		du, dv := f.inv[0]*W, -f.inv[1]*H
		a, b := tramoDentro(u0, du, 0, W-1, 0, x1-x0)
		if a, b = tramoDentro(v0, dv, 0, H-1, a, b); a < b {
			o := out[4*a : 4*b]
			clear(o)
			bilineal(o, px, im.w, u0, v0-float64(j0), du, dv, a, 1)
			for i := 3; i < len(o); i += 4 {
				o[i] = 1
			}
			xa, xb = x0+a, x0+b
		}
	}
	primera := true
	for x := x0; x < x1; x++ {
		if x == xa {
			x = xb - 1
			continue
		}
		u, v := f.inv.Aplicar(float64(x)+0.5, py)
		// Bilineal. La fila 0 de la imagen está arriba (v = 1).
		fx := u*W - 0.5
		if !recta || primera {
			primera = false
			fy := (1-v)*H - 0.5
			iy := int(math.Floor(fy))
			wy1 = float32(nitido(fy-float64(iy), f.ky))
			wy0 = 1 - wy1
			y0, y1 := min(max(iy, 0), im.h-1), min(max(iy+1, 0), im.h-1)
			fila0, fila1 = px[4*(y0-j0)*im.w:4*(y0-j0+1)*im.w], px[4*(y1-j0)*im.w:4*(y1-j0+1)*im.w]
		}
		ix := int(math.Floor(fx))
		wx1 := float32(nitido(fx-float64(ix), f.kx))
		wx0 := 1 - wx1
		i0, i1 := 4*min(max(ix, 0), im.w-1), 4*min(max(ix+1, 0), im.w-1)
		o := out[4*(x-x0) : 4*(x-x0)+4 : 4*(x-x0)+4]
		p00, p01 := fila0[i0:i0+4:i0+4], fila0[i1:i1+4:i1+4]
		p10, p11 := fila1[i0:i0+4:i0+4], fila1[i1:i1+4:i1+4]
		w00, w01 := wx0*wy0*p00[3], wx1*wy0*p01[3]
		w10, w11 := wx0*wy1*p10[3], wx1*wy1*p11[3]
		a := w00 + w01 + w10 + w11
		if a <= 0 {
			o[3] = 0
			continue
		}
		if im.mascara {
			o[0], o[1], o[2], o[3] = f.col[0], f.col[1], f.col[2], a
			continue
		}
		r := p00[0] * w00
		r += p01[0] * w01
		r += p10[0] * w10
		r += p11[0] * w11
		g := p00[1] * w00
		g += p01[1] * w01
		g += p10[1] * w10
		g += p11[1] * w11
		b := p00[2] * w00
		b += p01[2] * w01
		b += p10[2] * w10
		b += p11[2] * w11
		o[0], o[1], o[2], o[3] = r/a, g/a, b/a, a
		if im.opaca {
			o[3] = 1 // los pesos suman uno, salvo redondeo
		}
	}
}

// conOpacidadPropia dice si la imagen trae su máscara de opacidad, aparte (/SMask) o en sus datos (/SMaskInData).
func conOpacidadPropia(d *pdf.Doc, s *pdf.Stream) bool {
	if d.Str(s.Dict["SMask"]) != nil {
		return true
	}
	v, _ := pdf.Int(d.Resolver(s.Dict["SMaskInData"]))
	f, _ := d.UltimoFiltro(s)
	return v > 0 && f == "JPXDecode"
}

// claveImagen: la misma imagen da otros colores donde los recursos ponen otro espacio en lugar del suyo (8.6.5.6).
func claveImagen(d *pdf.Doc, s *pdf.Stream, g rejilla, recursos pdf.Dict) imgClave {
	k := imgClave{s: s, g: g}
	if a := d.Arr(s.Dict["ColorSpace"]); len(a) > 0 {
		switch d.Nombre(a[0]) {
		case "ICCBased", "CalRGB", "CalGray", "Lab":
			return k // no se apoyan en ninguno de dispositivo
		}
	}
	k.por = claveSustitutos(soloSustitutos(d, recursos))
	return k
}

// decodificarImagen lee la imagen reduciéndola como dice g.
func (it *Interprete) decodificarImagen(s *pdf.Stream, g rejilla) *imagenDec {
	defer it.pagadoUnaVez(time.Now())
	c := it.c
	k := claveImagen(it.doc, s, g, it.recursos)
	return unaVez(c, c.imagenes, k, func() *imagenDec { return it.decodificar(s, s.Dict, g, nil) }, func(img *imagenDec) {
		if img != nil {
			img.pag = c.pag
		}
	})
}

func (it *Interprete) entero(dic pdf.Dict, largo, corto pdf.Name) int {
	v, ok := dic[largo]
	if !ok {
		v = dic[corto]
	}
	n, _ := pdf.Int(it.doc.Resolver(v))
	return n
}

// minReducirParalelo: octetos comprimidos a partir de los que una imagen se infla y reduce a la vez.
var minReducirParalelo = 32 << 20

// decodificar lee una imagen (de XObject o en línea). datos, si no es nil, son los bytes en línea.
func (it *Interprete) decodificar(s *pdf.Stream, dic pdf.Dict, g rejilla, recursos pdf.Dict) *imagenDec {
	porFilasBits, porFilasOct := g.porFilas, g.porFilas
	prestada := g.prestada
	g.porFilas, g.prestada = false, false // las máscaras, no
	d := it.doc
	get := func(largo, corto pdf.Name) any {
		if v, ok := dic[largo]; ok {
			return d.Resolver(v)
		}
		return d.Resolver(dic[corto])
	}
	w, _ := pdf.Int(get("Width", "W"))
	h, _ := pdf.Int(get("Height", "H"))
	if w <= 0 || h <= 0 || w > 1<<20 || h > 1<<20 {
		return nil
	}
	esMascara, _ := get("ImageMask", "IM").(bool)
	bpc, _ := pdf.Int(get("BitsPerComponent", "BPC"))
	if esMascara {
		bpc = 1
	}
	var esp EspacioColor = esGray{}
	var cso any
	if !esMascara {
		cso = get("ColorSpace", "CS")
		if recursos == nil {
			recursos = it.recursos
		}
		if cso != nil {
			esp = it.c.espacio(d, abreviaturaEspacio(cso), recursos)
		}
	}
	dec := d.Nums(get("Decode", "D"))
	filtro, _ := d.UltimoFiltro(s)
	var r io.Reader
	var err error
	jpegRGB := false
	var jp *imagenJPX
	var bitsJB []byte
	var enMemoria []byte      // los píxeles, si están ya enteros
	var porFilas *filasImagen // o quien da cualquier fila
	var foto *imagenJPEG
	if filtro == "DCTDecode" || filtro == "DCT" {
		r, err = d.Lector(s)
		if err != nil {
			return nil
		}
		raw, _ := io.ReadAll(r)
		var px []byte
		var nc int
		if m, err := leerJPEGPropio(raw); err == nil {
			_, prm := d.UltimoFiltro(s)
			if ct, ok := pdf.Int(d.Resolver(prm["ColorTransform"])); ok && ct == 0 {
				m.sinTransformar()
			}
			nc, w, h = m.nc, m.w, m.h
			foto = m
			porFilas = &filasImagen{n: nc, nueva: func() func(int, []byte) { return m.lector().fila }}
			r = &lectorFilas{f: porFilas, w: w, h: h}
		} else {
			im, err := leerJPEG(raw)
			if err != nil {
				return nil
			}
			px, nc, w, h = pixelesJPEG(im)
			r = bytes.NewReader(px)
		}
		bpc = 8
		// El espacio que dice el diccionario vale si cuadra con los componentes que trae.
		propio := cso != nil && esp.N() == nc
		if nc == 3 {
			if !propio {
				esp = esRGB{}
			}
			jpegRGB = true
		} else if nc == 1 {
			if !propio {
				esp = esGray{}
			}
		} else {
			if !propio {
				esp = esCMYK{}
			}
			// Los JPEG CMYK de Adobe van invertidos.
			if bytes.Contains(raw[:min(len(raw), 4096)], []byte("Adobe")) {
				for i := range px {
					px[i] = 255 - px[i]
				}
			}
		}
		_ = jpegRGB
		enMemoria = px
	} else if filtro == "CCITTFaxDecode" || filtro == "CCF" {
		if s == nil {
			return nil
		}
		r, err = d.Lector(s)
		if err != nil {
			return nil
		}
		_, prm := d.UltimoFiltro(s)
		r, err = pdf.NuevoLectorCCITT(r, prm, d, w, h)
		if err != nil {
			return nil
		}
		bpc = 1
		if !esMascara && (cso == nil || esp.N() != 1) {
			esp = esGray{}
		}
	} else if filtro == "JPXDecode" && !esMascara {
		if r, err = d.Lector(s); err != nil {
			return nil
		}
		raw, _ := io.ReadAll(r)
		if jp = leerJPX(raw, espacioJPX(cso, esp), g, opacidadJPX(d, dic), d.Nums(dic["Matte"])...); jp == nil {
			return nil
		}
		w, h, bpc, esp, g = jp.w, jp.h, 8, jp.esp, jp.g
		r = bytes.NewReader(jp.px)
		enMemoria = jp.px
	} else if filtro == "JBIG2Decode" && s != nil {
		if bitsJB = leerJBIG2(d, s, w, h); bitsJB == nil {
			return nil
		}
		r, bpc = bytes.NewReader(bitsJB), 1
	} else if filtro == "JPXDecode" || filtro == "JBIG2Decode" {
		// Una máscara en JPEG 2000 no es legal: un gris neutro.
		img := &imagenDec{w: 1, h: 1, px: []float32{0.5, 0.5, 0.5, 1}, mascara: esMascara}
		return img
	} else {
		if s != nil {
			r, err = d.Lector(s)
			if err != nil {
				return nil
			}
		} else {
			return nil
		}
	}
	if bpc <= 0 {
		bpc = 8
	}
	if bpc > 16 {
		return nil // no los hay
	}
	n := esp.N()
	if n <= 0 {
		n = 1
		esp = esGray{}
	}
	ven := g.ven
	g.ven = ventana{}
	if ven.w != w || ven.h != h || jp != nil {
		ven = ventana{} // los datos miden otra cosa que el diccionario
	}
	if !ven.entera() {
		l := &lectorVentana{r: r, paso: (w*n*bpc + 7) / 8, a: ven.x0 * n * bpc / 8, salta: ven.y0, filas: ven.y1 - ven.y0}
		if porFilas != nil {
			porFilas = porFilas.asomada(ven)
		}
		w, h = ven.x1-ven.x0, ven.y1-ven.y0
		l.n = (w*n*bpc + 7) / 8
		r, enMemoria, bitsJB = l, nil, nil
	}
	if w <= 0 || h <= 0 { // un JPEG o JPEG 2000 que dice medir cero
		return nil
	}
	_, indexado := esp.(*esIndexado)
	maxv := float64(int(1)<<uint(bpc) - 1)
	if bpc >= 16 {
		maxv = 65535
	}
	// Tabla de decodificación por componente.
	dmin := make([]float64, n)
	dmax := make([]float64, n)
	for c := 0; c < n; c++ {
		if indexado {
			dmin[c], dmax[c] = 0, maxv
		} else {
			dmin[c], dmax[c] = 0, 1
			if l, ok := esp.(esLab); ok {
				if dmax[c] = 100; c > 0 {
					dmin[c], dmax[c] = l.rangos()[2*c-2], l.rangos()[2*c-1]
				}
			}
		}
		if len(dec) >= 2*c+2 {
			dmin[c], dmax[c] = dec[2*c], dec[2*c+1]
		}
	}
	img := &imagenDec{mascara: esMascara, ven: ven}
	img.suave, _ = get("Interpolate", "I").(bool)
	if g.nx > 0 && (float64(w)*math.Abs(g.bx) < 1.01 || float64(h)*math.Abs(g.by) < 1.01) {
		// Los datos (un JPEG, una máscara) tienen menos resolución de la que se esperaba: sin reducir.
		g = rejilla{rx: 1, ry: 1}
	}
	if g.nx > 0 {
		img.exacta = true
		img.cx, img.invX = cortesExactos(w, g.nx, g.ax, g.bx)
		img.cy, img.invY = cortesExactos(h, g.ny, g.ay, g.by)
	} else {
		img.cx, img.cy = cortesBloques(w, g.rx), cortesBloques(h, g.ry)
	}
	cx, cy := img.cx, img.cy
	ow, oh := cx.n(), cy.n()
	bytesFila := (w*n*bpc + 7) / 8
	porFilasBits = porFilasBits && ow*oh >= minFilasBits && oh > 1 && bpc == 1 && n == 1 && jp == nil && s != nil && bytesFila*h <= maxOctetosBits &&
		d.Str(dic["SMask"]) == nil && d.Str(dic["Mask"]) == nil
	porFilasOct = porFilasOct && ow*oh >= minFilasBits && oh > 1 && ow == w && cx.entero() && cy.entero() && bpc == 8 && s != nil && !esMascara &&
		d.Str(dic["SMask"]) == nil && d.Str(dic["Mask"]) == nil && (jp == nil || jp.alfa == nil)
	img.w, img.h = ow, oh
	pedirPx := func() {
		if img.px == nil {
			// La de color, si su máscara puede tener más resolución: entonces se cambia por otra (ver ampliar).
			if prestada || !esMascara && !img.exacta && dic["SMask"] != nil {
				img.px = tomarPix(4*ow*oh, true)
				return
			}
			img.px = make([]float32, 4*ow*oh)
		}
	}
	if !porFilasBits && !porFilasOct {
		pedirPx()
	}
	var br io.Reader = &lectorPerezoso{de: r, tam: bytesFila * h}
	fila := make([]byte, bytesFila)
	// Atajo: 8 bits RGB o gris sin Decode raro y sin reducir de más: se acumulan bytes enteros.
	rapido := bpc == 8 && !indexado && (n == 3 || n == 1) && esDecodeNormal(dmin, dmax)
	// Con un perfil ICC también: se reduce tal cual y se convierten los píxeles que salen.
	icc, _ := esp.(*esICC)
	if _, ok := esp.(esRGB); n == 3 && !ok && icc == nil {
		rapido = false
	}
	if _, ok := esp.(esGray); n == 1 && !ok && icc == nil {
		rapido = false
	}
	// Máscara por clave de color (8.9.6.4): no se pintan las muestras con todos los componentes, sin
	// decodificar, dentro de sus rangos. Solo si no hay una /SMask, que manda sobre /Mask.
	var claves []uint32
	if mk, ok := d.Resolver(dic["Mask"]).(pdf.Array); ok && !esMascara && len(mk) >= 2*n && d.Str(dic["SMask"]) == nil {
		for _, v := range d.Nums(mk)[:2*n] {
			claves = append(claves, uint32(max(v, 0)))
		}
		rapido = false
	}
	// La máscara se decodifica a la vez que el color: no dependen una del otro.
	var mascara func() *imagenDec
	esStencil := false
	if !esMascara && s != nil && (jp == nil || jp.alfa == nil) {
		m := d.Str(dic["SMask"])
		if m == nil {
			m, esStencil = d.Str(dic["Mask"]), true
		}
		if m != nil {
			gm := it.rejillaMascara(g, m)
			if !ven.entera() {
				gm = rejilla{rx: g.rx, ry: g.ry, ven: ven} // miden lo mismo (ver mascaraIgual)
			}
			gm.prestada = true
			mascara = aLaVez(func() *imagenDec { return it.decodificar(m, sinMascaras(d, m.Dict), gm, recursos) })
		}
	}
	var pesos *pesosMascara
	if !esMascara && claves == nil && s != nil && ven.entera() && w <= maxMuestrasPesadas/h && (ow < w || oh < h) && (jp == nil || jp.alfa == nil) {
		pesos = leerPesos(d, dic)
	}
	if n == 4 && bpc == 8 && claves == nil && w > 0 {
		if conv := convertirTintas(esp, dmin, dmax); conv != nil {
			f := porFilas
			if f == nil && enMemoria == nil && s != nil && ven.entera() && h*bytesFila <= maxImagenEntera {
				enMemoria = d.ImagenEntera(s, h*bytesFila)
			}
			if px := enMemoria; f == nil && len(px) >= h*bytesFila {
				f = &filasImagen{n: 4, nueva: func() func(int, []byte) {
					return func(y int, dst []byte) { copy(dst, px[y*bytesFila:]) }
				}}
			}
			br, enMemoria = &lectorPerezoso{de: nuevoLectorTintas(br, w, conv), tam: 3 * w * h}, nil
			if f != nil {
				porFilas = &filasImagen{n: 3, nueva: func() func(int, []byte) {
					fila, cmyk := f.nueva(), make([]byte, 4*w)
					return func(y int, dst []byte) {
						fila(y, cmyk)
						conv(dst, cmyk)
					}
				}}
			}
			n, esp, icc, rapido = 3, esRGB{}, nil, true
			fila = fila[:3*w]
		}
	}
	// Colores precalculados para índices de 8 bits o menos.
	var tablaIdx [][3]float32
	if n == 1 && bpc <= 8 && !rapido && !esMascara {
		tablaIdx = make([][3]float32, int(maxv)+1)
		for v := range tablaIdx {
			r, g, b := esp.RGB([]float64{dmin[0] + float64(v)*(dmax[0]-dmin[0])/maxv})
			tablaIdx[v] = [3]float32{r, g, b}
		}
	}
	hecha := false // ya reducida, por otro camino
	if rapido && pesos == nil && s != nil && ven.entera() && len(s.Raw) > minReducirParalelo && flateSimple(d, s, w, n) {
		pedirPx()
		if reducirParalelo(s.Raw, img, w, h, n, conPredictor(d, s)) {
			hecha = true
		} else {
			// Se sigue por el camino normal (que ya sabe tratar datos rotos).
			clear(img.px)
		}
	}
	unBit := bpc == 1 && n == 1 && pesos == nil
	leidasBits := 0
	if unBit {
		var val [2]muestraBit
		for v := range val {
			m := &val[v]
			m.a = 1
			if esMascara { // la muestra 0 se pinta, salvo con /Decode [1 0]
				if (v == 1) != (len(dec) >= 2 && dec[0] == 1) {
					m.a = 0
				}
				continue
			}
			r, g, b := esp.RGB([]float64{dmin[0] + float64(v)*(dmax[0]-dmin[0])})
			m.r, m.g, m.b = float64(r), float64(g), float64(b)
			if claves != nil && uint32(v) >= claves[0] && uint32(v) <= claves[1] {
				m.a = 0
			}
		}
		if bitsJB == nil && bytesFila*h > maxOctetosBits {
			leidasBits = reducirBitsSeguido(img, br, bytesFila, w, h, val)
		} else {
			var llegan *filasLlegando
			if bitsJB == nil && porFilasBits && (filtro == "CCITTFaxDecode" || filtro == "CCF") && bytesFila*h >= minBitsLlegando && runtime.NumCPU() >= 4 {
				bitsJB, llegan = leerBitsLlegando(d, r, bytesFila, h)
			}
			if bitsJB == nil {
				bitsJB = leerBits(br, bytesFila*h)
			}
			if porFilasBits {
				img.bits = &filasBits{datos: bitsJB, llegan: llegan, paso: bytesFila, w: w, h: min(h, len(bitsJB)/bytesFila), val: val, cortes: nuevosCortesBits(cx)}
			} else {
				reducirBits(img, bitsJB, bytesFila, w, h, val)
			}
			leidasBits = len(bitsJB) / bytesFila
		}
		hecha = true
	}
	leidas := h
	if !hecha {
		seguidas := false
		if porFilas == nil && enMemoria == nil {
			// Entera en memoria se puede repartir. Si faltan datos, se sigue con los que hay.
			if seguidas = h*len(fila) > maxImagenEntera; !seguidas {
				if s != nil && ven.entera() && filtro != "JBIG2Decode" && len(fila) == bytesFila {
					enMemoria = d.ImagenEntera(s, h*bytesFila)
				}
				if enMemoria == nil {
					enMemoria = leerHasta(br, h*len(fila))
				}
			}
		}
		if porFilas == nil && !seguidas {
			px, paso := enMemoria, len(fila)
			leidas = min(h, len(px)/paso)
			porFilas = &filasImagen{n: n, paso: paso, nueva: func() func(int, []byte) {
				return func(y int, dst []byte) { copy(dst, px[y*paso:]) }
			}}
		}
		f := porFilas
		if seguidas {
			f = &filasImagen{n: n, paso: len(fila), seguidas: true, nueva: func() func(int, []byte) {
				return func(y int, dst []byte) {
					if _, err := io.ReadFull(br, dst); err != nil {
						clear(dst)
						leidas = min(leidas, y)
						f.acabada = true
					}
				}
			}}
		}
		if rapido {
			if pesos != nil {
				f = pesos.pesar(f, w, h)
			}
			if porFilasOct && !hecha && pesos == nil && !seguidas && leidas == h && (n == 1 || n == 3) {
				img.px = nil
				img.bits = &filasBits{oct: f, icc: icc, w: w, h: h}
			} else {
				pedirPx()
				f.reducir(img, w, leidas)
			}
		} else {
			pedirPx()
			m := &muestrasImagen{n: n, bpc: bpc, esp: esp, dmin: dmin, dmax: dmax, maxv: maxv, tabla: tablaIdx, claves: claves, pesos: pesos, w: w, h: h}
			var q *filasImagen
			if tablaIdx != nil && claves == nil && pesos == nil && !seguidas {
				q = filasDePaleta(f, tablaIdx, w, bpc)
			}
			if q != nil {
				q.reducir(img, w, leidas)
			} else {
				m.reducir(img, f, leidas)
			}
		}
		if seguidas && leidas < h {
			clear(img.px[4*ow*min(int(cy.de[leidas])+1, oh):])
		}
	}
	if pesos != nil {
		pesos.dividir(img, w, h)
	}
	if foto != nil && img.bits == nil {
		foto.soltar()
	}
	if icc != nil && rapido && img.bits == nil {
		icc.convertir(img.px)
	}
	// Los datos truncados dejan partes transparentes.
	img.opaca = !esMascara && claves == nil && (!hecha && leidas == h || hecha && (!unBit || leidasBits >= h))
	// Máscara suave o máscara explícita.
	if jp != nil && jp.alfa != nil {
		aplicarMascaraImagen(img, jp.mascara(), false)
	} else if mascara != nil {
		if m := mascara(); m != nil {
			aplicarMascaraImagen(img, m, esStencil)
			poolPix.guardar(m.px) // nadie más la tiene
			if sm := d.Str(dic["SMask"]); sm != nil {
				if mate := d.Nums(sm.Dict["Matte"]); len(mate) == n {
					r, g, b := esp.RGB(mate)
					img.quitarMate([3]float32{r, g, b})
				}
			}
		}
	}
	return img
}

// aLaVez empieza a hacer f en otro hilo; lo que devuelve espera a que acabe y da el resultado.
func aLaVez[V any](f func() V) func() V {
	var v V
	var fallo any
	fin := make(chan struct{})
	go func() {
		defer close(fin)
		defer func() { fallo = recover() }()
		v = f()
	}()
	return func() V {
		<-fin
		if fallo != nil {
			panic(fallo)
		}
		return v
	}
}

// lectorPerezoso es un bufio.Reader que no reserva su búfer hasta que se lee de él. tam es lo que se espera leer: una página
// puede llevar miles de imágenes de unos pocos octetos.
type lectorPerezoso struct {
	de  io.Reader
	tam int
	br  *bufio.Reader
}

func (l *lectorPerezoso) Read(p []byte) (int, error) {
	if l.br == nil {
		l.br = bufio.NewReaderSize(l.de, min(max(l.tam, 512), 1<<20))
	}
	return l.br.Read(p)
}

// sinMascaras devuelve dic sin las máscaras que tenga: la imagen que hace de máscara no puede tener otra, que podría
// ser ella misma.
func sinMascaras(d *pdf.Doc, dic pdf.Dict) pdf.Dict {
	if d.Str(dic["SMask"]) == nil && d.Str(dic["Mask"]) == nil {
		return dic
	}
	dic = maps.Clone(dic)
	delete(dic, "SMask")
	delete(dic, "Mask")
	return dic
}

// volcarSumas pasa a colores una fila de sumas de bytes (n canales). filas es el peso de las filas sumadas.
func volcarSumas(o []float32, acc []uint64, cx *cortesEje, filas int64, n int) {
	for x := 0; x < cx.n(); x++ {
		den := float32(cx.peso(x)*filas) * 255
		if den <= 0 {
			continue
		}
		if n == 3 {
			o[4*x], o[4*x+1], o[4*x+2] = float32(acc[3*x])/den, float32(acc[3*x+1])/den, float32(acc[3*x+2])/den
		} else {
			v := float32(acc[x]) / den
			o[4*x], o[4*x+1], o[4*x+2] = v, v, v
		}
		o[4*x+3] = 1
	}
}

// maxMuestrasPesadas: las de una imagen, como mucho, para pesar cada una con su opacidad.
const maxMuestrasPesadas = 1 << 32

// Una máscara de más de maxMascaraEntera muestras se lee reducida, a no menos de ladoMascara por lado.
const (
	maxMascaraEntera = 1 << 26
	ladoMascara      = 4096
)

// rejillaMascara: la de la máscara de una imagen reducida con g. Si es exacta, los mismos píxeles; si no, entera.
func (it *Interprete) rejillaMascara(g rejilla, m *pdf.Stream) rejilla {
	if g.nx > 0 {
		return g
	}
	r := rejilla{rx: 1, ry: 1}
	w, _ := pdf.Int(it.doc.Resolver(m.Dict["Width"]))
	h, _ := pdf.Int(it.doc.Resolver(m.Dict["Height"]))
	if g.mx > 0 {
		r.rx, r.ry = max(w/g.mx, 1), max(h/g.my, 1)
	}
	if w/r.rx > maxMascaraEntera/max(h/r.ry, 1) {
		r.rx, r.ry = max(r.rx, w/ladoMascara), max(r.ry, h/ladoMascara)
	}
	return r
}

// ampliar pasa la imagen a w x h muestras, al vecino más cercano.
func (m *imagenDec) ampliar(w, h int) {
	px := make([]float32, 4*w*h)
	for y := range h {
		o := px[4*y*w : 4*(y+1)*w]
		if y > 0 && y*m.h/h == (y-1)*m.h/h {
			copy(o, px[4*(y-1)*w:])
			continue
		}
		fila := m.px[4*(y*m.h/h)*m.w:]
		for x := range w {
			*(*[4]float32)(o[4*x:]) = [4]float32(fila[4*(x*m.w/w):])
		}
	}
	poolPix.guardar(m.px) // aún no la tiene nadie más
	m.w, m.h, m.px = w, h, px
}

// quitarMate deshace la mezcla previa de los colores con el mate m (11.6.5.3): c = m + (c' - m) / alfa.
func (m *imagenDec) quitarMate(mate [3]float32) {
	for i := 0; i+3 < len(m.px); i += 4 {
		if a := m.px[i+3]; a > 0 && a < 1 {
			for k, q := range mate {
				m.px[i+k] = min(max(q+(m.px[i+k]-q)/a, 0), 1)
			}
		}
	}
}

func esDecodeNormal(dmin, dmax []float64) bool {
	for c := range dmin {
		if dmin[c] != 0 || dmax[c] != 1 {
			return false
		}
	}
	return true
}

// media del canal c en el rectángulo [u0, u1) x [v0, v1), en muestras de m.
func (m *imagenDec) media(c int, u0, u1, v0, v1 float64) float32 {
	var suma, peso float64
	for j := int(v0); j < m.h && float64(j) < v1; j++ {
		fj := min(v1, float64(j+1)) - max(v0, float64(j))
		for i := int(u0); i < m.w && float64(i) < u1; i++ {
			f := fj * (min(u1, float64(i+1)) - max(u0, float64(i)))
			suma += f * float64(m.px[4*(j*m.w+i)+c])
			peso += f
		}
	}
	if peso <= 0 {
		return 0
	}
	return float32(suma / peso)
}

// aplicarMascaraImagen multiplica el alfa de img por la máscara m (remuestreada al vecino más cercano o, si img se
// redujo de forma exacta y m no, promediando el trozo de máscara que cae en cada píxel).
func aplicarMascaraImagen(img, m *imagenDec, esStencil bool) {
	img.opaca = false
	if !img.exacta && !m.exacta && (m.w > img.w || m.h > img.h) && img.cx.n() == len(img.cx.de) && img.cy.n() == len(img.cy.de) {
		// La máscara es más fina que la imagen: se pasa la imagen a su resolución para no perder el contorno.
		img.ampliar(max(m.w, img.w), max(m.h, img.h))
	}
	canal := 0 // gris
	if esStencil {
		canal = 3 // ya invertido: 1 donde se pinta
	}
	reducida := img.cx.n() != len(img.cx.de) || img.cy.n() != len(img.cy.de)
	if !m.exacta && (img.exacta || reducida && (m.w != img.w || m.h != img.h)) {
		// Cada píxel lleva la opacidad media de su trozo de máscara, no la de un punto.
		for y := 0; y < img.h; y++ {
			v0, v1 := img.cy.fraccion(y, m.h)
			for x := 0; x < img.w; x++ {
				if o := &img.px[4*(y*img.w+x)+3]; *o > 0 {
					u0, u1 := img.cx.fraccion(x, m.w)
					*o *= m.media(canal, u0, u1, v0, v1)
				}
			}
		}
		return
	}
	for y := 0; y < img.h; y++ {
		o, k := img.px[4*y*img.w:4*(y+1)*img.w], m.px[4*(y*m.h/img.h)*m.w:][:4*m.w]
		if m.w == img.w {
			for i := canal; i < len(k); i += 4 {
				o[i|3] *= k[i]
			}
			continue
		}
		for x := 0; x < img.w; x++ {
			o[4*x+3] *= k[4*(x*m.w/img.w)+canal]
		}
	}
}

func leerMuestra(fila []byte, i, bpc int) uint32 {
	switch bpc {
	case 8:
		if i < len(fila) {
			return uint32(fila[i])
		}
		return 0
	case 16:
		if 2*i+1 < len(fila) {
			return uint32(fila[2*i])<<8 | uint32(fila[2*i+1])
		}
		return 0
	}
	bit := i * bpc
	b := bit >> 3
	if b >= len(fila) {
		return 0
	}
	sh := 8 - bpc - (bit & 7)
	return uint32(fila[b]>>uint(sh)) & (1<<uint(bpc) - 1)
}

// leerJPEG decodifica un JPEG. Si lleva basura detrás de los datos o le falta el final, vale lo que haya.
func leerJPEG(b []byte) (image.Image, error) {
	if k := bytes.Index(b[:min(len(b), 1024)], []byte{0xFF, 0xD8}); k > 0 {
		b = b[k:] // algo delante de la marca de inicio
	}
	im, err := jpeg.Decode(bytes.NewReader(b))
	if err == nil {
		return im, nil
	}
	// Se recorren los segmentos y sus datos hasta el primer marcador que no puede ir ahí, y se acaba en él.
	i, datos, reinicios := 2, false, false
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			if !datos {
				break
			}
			i++
			continue
		}
		m := b[i+1]
		switch {
		case m == 0xFF:
			i++
			continue
		case datos && (m == 0 || m >= 0xD0 && m <= 0xD7):
			i += 2
			continue
		case m >= 0xC0 && m <= 0xFE && (m < 0xD0 || m > 0xD9):
			largo := int(b[i+2])<<8 | int(b[i+3])
			if largo < 2 || i+2+largo > len(b) {
				break
			}
			datos = m == 0xDA
			reinicios = reinicios || m == 0xDD
			i += 2 + largo
			continue
		}
		break
	}
	i = min(i, len(b))
	cola := []byte{0xFF, 0xD9}
	if !reinicios { // los bloques que falten, a cero
		cola = append(make([]byte, 1<<16), cola...)
	}
	if im, err2 := jpeg.Decode(bytes.NewReader(append(b[:i:i], cola...))); err2 == nil {
		return im, nil
	}
	return nil, err
}

func pixelesJPEG(im image.Image) ([]byte, int, int, int) {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	switch v := im.(type) {
	case *image.Gray:
		out := make([]byte, w*h)
		for y := 0; y < h; y++ {
			copy(out[y*w:], v.Pix[y*v.Stride:y*v.Stride+w])
		}
		return out, 1, w, h
	case *image.CMYK:
		out := make([]byte, 4*w*h)
		for y := 0; y < h; y++ {
			copy(out[4*y*w:], v.Pix[y*v.Stride:y*v.Stride+4*w])
		}
		return out, 4, w, h
	}
	out := make([]byte, 3*w*h)
	yc, _ := im.(*image.YCbCr)
	paralelo(0, h, 8*w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := out[3*w*y : 3*w*(y+1)]
			if yc != nil {
				lum := yc.Y[yc.YOffset(b.Min.X, b.Min.Y+y):][:w]
				for x, l := range lum {
					c := yc.COffset(b.Min.X+x, b.Min.Y+y)
					fila[3*x], fila[3*x+1], fila[3*x+2] = color.YCbCrToRGB(l, yc.Cb[c], yc.Cr[c])
				}
				continue
			}
			for x := range w {
				r, g, bb, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
				fila[3*x], fila[3*x+1], fila[3*x+2] = byte(r>>8), byte(g>>8), byte(bb>>8)
			}
		}
	})
	return out, 3, w, h
}

// abreviaturaEspacio traduce los nombres abreviados de las imágenes en línea.
func abreviaturaEspacio(o any) any {
	if n, ok := o.(pdf.Name); ok {
		switch n {
		case "G":
			return pdf.Name("DeviceGray")
		case "RGB":
			return pdf.Name("DeviceRGB")
		case "CMYK":
			return pdf.Name("DeviceCMYK")
		case "I":
			return pdf.Name("Indexed")
		}
	}
	if a, ok := o.(pdf.Array); ok && len(a) > 0 {
		if n, ok := a[0].(pdf.Name); ok && n == "I" {
			b := append(pdf.Array{pdf.Name("Indexed")}, a[1:]...)
			if len(b) > 1 {
				b[1] = abreviaturaEspacio(b[1])
			}
			return b
		}
	}
	return o
}

// imagenEnLinea lee BI ... ID datos EI y la dibuja. Devuelve la posición tras EI.
func (it *Interprete) imagenEnLinea(b []byte, i int) int {
	it.pintarFondo() // no pasa por operador
	it.vaciarPend()
	it.dest.vaciarCola()
	dic := pdf.Dict{}
	for i < len(b) {
		i = pdf.SaltarBlancos(b, i)
		if i+1 < len(b) && b[i] == 'I' && b[i+1] == 'D' && (i+2 >= len(b) || !pdf.EsRegular(b[i+2])) {
			i += 2
			break
		}
		if i >= len(b) {
			break
		}
		if b[i] != '/' {
			i++
			continue
		}
		k, j := pdf.LeerNombre(b, i)
		v, j2 := pdf.ObjetoDirecto(b, j)
		if j2 <= j {
			j2 = j + 1
		}
		dic[k] = v
		i = j2
	}
	if i+1 < len(b) && b[i] == '\r' && b[i+1] == '\n' {
		i += 2
	} else if i < len(b) && pdf.EsBlanco(b[i]) {
		i++
	}
	ini := min(i, len(b))
	// Fin: "EI" rodeado de blancos.
	fin := -1
	desde := ini
	filtro := dic["F"]
	if filtro == nil {
		filtro = dic["Filter"]
	}
	if a, ok := filtro.(pdf.Array); ok && len(a) == 1 {
		filtro = a[0]
	}
	if f, _ := abreviaturaFiltro(filtro).(pdf.Name); f == "DCTDecode" {
		if k := bytes.Index(b[ini:], []byte{0xFF, 0xD9}); k >= 0 {
			desde = ini + k + 2 // en un JPEG, después de su marca de fin
		}
	}
	sinEI := -1 // dónde acaban los datos, para cuando falta el EI
	if filtro == nil {
		// Sin filtro se sabe cuánto ocupan, y dentro puede haber cualquier cosa, también un «EI».
		k := ini + it.largoEnLinea(dic)
		if k >= ini {
			sinEI = min(k, len(b))
		}
		if k >= ini && k <= len(b) {
			if e := pdf.SaltarBlancos(b, k); e+1 < len(b) && b[e] == 'E' && b[e+1] == 'I' && (e+2 == len(b) || !pdf.EsRegular(b[e+2])) {
				desde = e
				fin = e
			}
		}
	}
	if a, ok := filtro.(pdf.Array); ok && len(a) > 0 {
		filtro = a[0]
	}
	if f, _ := abreviaturaFiltro(filtro).(pdf.Name); f == "FlateDecode" {
		// Los datos comprimidos dicen dónde acaban, y dentro también puede haber un «EI».
		if n := it.largoEnLinea(dic); n >= 0 {
			if k := pdf.FinFlate(b[ini:], 2*n+1<<16); k > 0 {
				sinEI = ini + k
				if e := pdf.SaltarBlancos(b, ini+k); e+1 < len(b) && b[e] == 'E' && b[e+1] == 'I' && (e+2 == len(b) || !pdf.EsRegular(b[e+2])) {
					desde, fin = e, e
				}
			}
		}
	}
	// Si ya se ha buscado un EI hasta el final de este contenido y no estaba, tampoco está más adelante.
	if len(b) > 0 && it.sinEI == &b[len(b)-1] {
		desde = len(b)
	}
	for k := desde; fin < 0 && k+1 < len(b); k++ {
		if b[k] == 'E' && b[k+1] == 'I' && (k == desde || pdf.EsBlanco(b[k-1])) && (k+2 >= len(b) || pdf.EsBlanco(b[k+2])) && esContenido(b[k+2:]) {
			fin = k
			break
		}
	}
	// Hay quien no deja ningún blanco entre los datos y el EI.
	for k := desde; fin < 0 && k+1 < len(b); k++ {
		if b[k] == 'E' && b[k+1] == 'I' && (k+2 >= len(b) || pdf.EsBlanco(b[k+2])) && esContenido(b[k+2:]) {
			fin = k
		}
	}
	sigue := fin + 2
	if fin < 0 {
		if len(b) > 0 {
			it.sinEI = &b[len(b)-1]
		}
		if sinEI < 0 {
			return len(b)
		}
		fin, sigue = sinEI, sinEI
	}
	datos := b[ini:fin]
	// Filtros abreviados.
	if f, ok := dic["F"]; ok {
		dic["Filter"] = abreviaturaFiltro(f)
	}
	if p, ok := dic["DP"]; ok {
		dic["DecodeParms"] = p
	}
	st := &pdf.Stream{Dict: dic, Raw: datos}
	ctm := it.gs.CTM
	if !it.enGlifo {
		ctm = ajustarPixeles(ctm)
	}
	pix := Rect{0, 0, 1, 1}.Transformar(ctm).Pixeles()
	if lim := it.limite().Interseca(pix); !lim.Vacio() && it.oculto == 0 {
		// Una imagen en línea no se guarda para otra vez: puede reducirse justo para su sitio aunque sea pequeña, que
		// es lo que necesitan las letras de mapa de bits para leerse.
		w, h := it.entero(dic, "Width", "W"), it.entero(dic, "Height", "H")
		g := rejillaBloques(w, h, math.Hypot(ctm[0], ctm[1]), math.Hypot(ctm[2], ctm[3]))
		if inv, ok := ctm.Inversa(); ok {
			if ge, ok := rejillaExacta(w, h, ctm, inv, pix, 0); ok {
				g = ge
			}
			g = g.asomar(w, h, it.entero(dic, "BitsPerComponent", "BPC"), inv, lim)
		}
		if img := it.decodificar(st, dic, g, it.recursos); img != nil {
			it.dibujarImagen(img, ctm, ctm, lim, pix)
		}
	}
	return sigue
}

// esContenido: lo que sigue a un EI parece contenido y no los datos de la imagen, donde EI puede salir por azar.
// largoEnLinea son los octetos que ocupan los datos de una imagen en línea sin filtro; negativo si no se sabe.
func (it *Interprete) largoEnLinea(dic pdf.Dict) int {
	get := func(corto, largo pdf.Name) any {
		if v, ok := dic[corto]; ok {
			return v
		}
		return dic[largo]
	}
	w, _ := pdf.Int(get("W", "Width"))
	h, _ := pdf.Int(get("H", "Height"))
	bpc, n := 1, 1
	if m, _ := get("IM", "ImageMask").(bool); !m {
		bpc, _ = pdf.Int(get("BPC", "BitsPerComponent"))
		cs := get("CS", "ColorSpace")
		if cs == nil {
			return -1
		}
		n = it.c.espacio(it.doc, abreviaturaEspacio(cs), it.recursos).N()
	}
	if w <= 0 || h <= 0 || bpc <= 0 || bpc > 16 || w > 1<<20 || h > 1<<20 {
		return -1
	}
	return (w*n*bpc + 7) / 8 * h
}

func esContenido(b []byte) bool {
	for _, c := range b[:min(len(b), 12)] {
		if c >= 0x7F || c < ' ' && !pdf.EsBlanco(c) {
			return false
		}
	}
	return true
}

func abreviaturaFiltro(o any) any {
	mapa := map[pdf.Name]pdf.Name{"AHx": "ASCIIHexDecode", "A85": "ASCII85Decode", "LZW": "LZWDecode",
		"Fl": "FlateDecode", "RL": "RunLengthDecode", "CCF": "CCITTFaxDecode", "DCT": "DCTDecode"}
	switch v := o.(type) {
	case pdf.Name:
		if m, ok := mapa[v]; ok {
			return m
		}
		return v
	case pdf.Array:
		out := pdf.Array{}
		for _, x := range v {
			out = append(out, abreviaturaFiltro(x))
		}
		return out
	}
	return o
}

// flateSimple: el flujo lleva un único FlateDecode, sin predictor o con uno PNG para w muestras de n octetos.
func flateSimple(d *pdf.Doc, s *pdf.Stream, w, n int) bool {
	f := d.Resolver(s.Dict["Filter"])
	if a, ok := f.(pdf.Array); ok {
		if len(a) != 1 {
			return false
		}
		f = d.Resolver(a[0])
	}
	if nm, ok := f.(pdf.Name); !ok || (nm != "FlateDecode" && nm != "Fl") {
		return false
	}
	_, p := d.UltimoFiltro(s)
	num := func(k pdf.Name, def int) int {
		if v, ok := pdf.Int(d.Resolver(p[k])); ok {
			return v
		}
		return def
	}
	switch pred := num("Predictor", 1); {
	case pred <= 1:
		return true
	case pred == 2:
		return false
	}
	return num("Colors", 1) == n && num("BitsPerComponent", 8) == 8 && num("Columns", 1) == w
}

func conPredictor(d *pdf.Doc, s *pdf.Stream) bool {
	_, p := d.UltimoFiltro(s)
	v, ok := pdf.Int(d.Resolver(p["Predictor"]))
	return ok && v > 1
}

// reducirParalelo descomprime en paralelo una imagen de 8 bits (n = 1 o 3 componentes) y la reduce
// directamente en img, con sus cortes. png: las filas llevan predictor PNG.
func reducirParalelo(raw []byte, img *imagenDec, w, h, n int, png bool) bool {
	ow, oh := img.w, img.h
	cx, cy := img.cx, img.cy
	bytesFila := int64(w * n)
	suma := make([]uint64, oh*n*ow)
	cerrojos := make([]sync.Mutex, oh)
	piscina := sync.Pool{New: func() any { s := make([]uint64, n*ow); return &s }}
	// sumar añade los octetos b de la fila y, desde el ini.
	sumar := func(y, ini int, b []byte, loc []uint64) {
		o0, o1 := cx.sumarFila(b, ini, n, loc)
		for v, p := range [2]int32{cy.p[y], cy.siguiente(y)} {
			if p <= 0 {
				continue
			}
			oy := int(cy.de[y]) + v
			cerrojos[oy].Lock()
			fila := suma[oy*n*ow : (oy+1)*n*ow]
			for i := n * o0; i < n*o1; i++ {
				fila[i] += loc[i] * uint64(p)
			}
			cerrojos[oy].Unlock()
		}
		clear(loc[n*o0 : n*o1])
	}
	if png {
		des := pdf.NuevoDesfiltroPNG(w*n, n, h, func(y int, b []byte) {
			lp := piscina.Get().(*[]uint64)
			sumar(y, 0, b, *lp)
			piscina.Put(lp)
		})
		if _, err := pdf.InflarParalelo(raw, des.Poner); err != nil || !des.Completo() {
			return false
		}
	} else {
		total, err := pdf.InflarParalelo(raw, func(off int64, b []byte) {
			lp := piscina.Get().(*[]uint64)
			for len(b) > 0 {
				y := off / bytesFila
				if y >= int64(h) {
					break
				}
				ini := off - y*bytesFila
				k := min(int64(len(b)), bytesFila-ini)
				sumar(int(y), int(ini), b[:k], *lp)
				off += k
				b = b[k:]
			}
			piscina.Put(lp)
		})
		if err != nil || total < bytesFila*int64(h) {
			return false
		}
	}
	for oy := 0; oy < oh; oy++ {
		volcarSumas(img.px[4*oy*ow:4*(oy+1)*ow], suma[oy*n*ow:(oy+1)*n*ow], cx, cy.peso(oy), n)
	}
	return true
}

// sumarCanales suma los bytes de p por canal (p[0] es del canal c0) en acc.
func sumarCanales(p []byte, c0, n int, acc []uint32) {
	if n == 1 {
		s, i := sumarGris(p)
		for _, v := range p[i:] {
			s += uint32(v)
		}
		acc[0] += s
		return
	}
	i := 0
	for c := c0; c%3 != 0 && i < len(p); c++ {
		acc[c] += uint32(p[i])
		i++
	}
	var t [3]uint32
	i += sumarRGB(p[i:], &t)
	r, g, b := t[0], t[1], t[2]
	for ; i+2 < len(p); i += 3 {
		r += uint32(p[i])
		g += uint32(p[i+1])
		b += uint32(p[i+2])
	}
	for c := 0; i < len(p); c++ {
		acc[c] += uint32(p[i])
		i++
	}
	acc[0] += r
	acc[1] += g
	acc[2] += b
}
