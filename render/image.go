package render

import (
	"bufio"
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"math"
	"sync"

	"gopdf/pdf"
)

type imgClave struct {
	s      *pdf.Stream
	rx, ry int
}

// imagenDec es una imagen decodificada (quizá reducida): RGBA no premultiplicado.
type imagenDec struct {
	w, h    int
	px      []float32
	mascara bool // máscara de esténcil: solo alfa, el color es el de relleno
}

// imagen dibuja un Image XObject con la CTM actual.
func (it *Interprete) imagen(s *pdf.Stream) {
	ctm := it.gs.CTM
	if !ctm.Finita() || ctm.Det() == 0 {
		return
	}
	lim := it.limite()
	caja := Rect{0, 0, 1, 1}.Transformar(ctm)
	lim = lim.Interseca(caja.Pixeles())
	if lim.Vacio() {
		return
	}
	d := it.doc
	w, _ := pdf.Int(d.Resolver(s.Dict["Width"]))
	h, _ := pdf.Int(d.Resolver(s.Dict["Height"]))
	if w <= 0 || h <= 0 {
		return
	}
	// Reducción: la imagen no necesita más resolución que la que ocupa en el dispositivo.
	fw := math.Hypot(ctm[0], ctm[1])
	fh := math.Hypot(ctm[2], ctm[3])
	rx, ry := 1, 1
	if fw >= 0.5 && float64(w) > 2*fw {
		rx = int(float64(w) / fw)
	}
	if fh >= 0.5 && float64(h) > 2*fh {
		ry = int(float64(h) / fh)
	}
	if fw < 0.5 {
		rx = w
	}
	if fh < 0.5 {
		ry = h
	}
	img := it.decodificarImagen(s, rx, ry)
	if img == nil {
		return
	}
	it.dibujarImagen(img, ctm, lim)
}

func (it *Interprete) dibujarImagen(img *imagenDec, ctm Matriz, lim IRect) {
	inv, ok := ctm.Inversa()
	if !ok {
		return
	}
	// Cobertura del paralelogramo de la imagen (bordes suavizados) y del recorte.
	tr := &Trazado{}
	tr.Rect(0, 0, 1, 1)
	l := NuevasLineas()
	LineasRelleno(tr.Aplanar(ctm, tolAplanado), l)
	cov := Rasterizar(l, lim, false)
	if cov == nil {
		return
	}
	cov = it.conRecorte(cov)
	if cov == nil {
		return
	}
	f := &fuenteImagen{img: img, inv: inv}
	if img.mascara {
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
	it.dest.Componer(cov, cov.R, Pintura{Fuente: f, Alfa: it.gs.AlfaR, Modo: it.gs.Modo, Mascara: it.gs.Mascara})
}

type fuenteImagen struct {
	img *imagenDec
	inv Matriz
	col [3]float32
}

func (f *fuenteImagen) Fila(y, x0, x1 int, out []float32) {
	im := f.img
	py := float64(y) + 0.5
	W, H := float64(im.w), float64(im.h)
	for x := x0; x < x1; x++ {
		u, v := f.inv.Aplicar(float64(x)+0.5, py)
		// La fila 0 de la imagen está arriba (v = 1).
		fx := u*W - 0.5
		fy := (1-v)*H - 0.5
		o := out[4*(x-x0) : 4*(x-x0)+4]
		// Bilineal.
		ix := int(math.Floor(fx))
		iy := int(math.Floor(fy))
		ax := float32(fx - float64(ix))
		ay := float32(fy - float64(iy))
		var acc [4]float32
		for dy := 0; dy < 2; dy++ {
			yy := iy + dy
			if yy < 0 {
				yy = 0
			}
			if yy >= im.h {
				yy = im.h - 1
			}
			wy := ay
			if dy == 0 {
				wy = 1 - ay
			}
			for dx := 0; dx < 2; dx++ {
				xx := ix + dx
				if xx < 0 {
					xx = 0
				}
				if xx >= im.w {
					xx = im.w - 1
				}
				wx := ax
				if dx == 0 {
					wx = 1 - ax
				}
				p := im.px[4*(yy*im.w+xx):]
				wgt := wx * wy * p[3]
				acc[0] += p[0] * wgt
				acc[1] += p[1] * wgt
				acc[2] += p[2] * wgt
				acc[3] += wgt
			}
		}
		if acc[3] <= 0 {
			o[3] = 0
			continue
		}
		if im.mascara {
			o[0], o[1], o[2], o[3] = f.col[0], f.col[1], f.col[2], acc[3]
			continue
		}
		o[0], o[1], o[2], o[3] = acc[0]/acc[3], acc[1]/acc[3], acc[2]/acc[3], acc[3]
	}
}

// decodificarImagen lee la imagen reduciéndola rx x ry por promedio de bloques.
func (it *Interprete) decodificarImagen(s *pdf.Stream, rx, ry int) *imagenDec {
	k := imgClave{s, rx, ry}
	it.c.mu.Lock()
	img, ok := it.c.imagenes[k]
	it.c.mu.Unlock()
	if ok {
		return img
	}
	img = it.decodificar(s, s.Dict, rx, ry, nil)
	it.c.mu.Lock()
	it.c.imagenes[k] = img
	it.c.mu.Unlock()
	return img
}

// decodificar lee una imagen (de XObject o en línea). datos, si no es nil, son los bytes en línea.
func (it *Interprete) decodificar(s *pdf.Stream, dic pdf.Dict, rx, ry int, recursos pdf.Dict) *imagenDec {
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
	if rx < 1 {
		rx = 1
	}
	if ry < 1 {
		ry = 1
	}
	if rx > w {
		rx = w
	}
	if ry > h {
		ry = h
	}
	esMascara, _ := get("ImageMask", "IM").(bool)
	bpc, _ := pdf.Int(get("BitsPerComponent", "BPC"))
	if esMascara {
		bpc = 1
	}
	var esp EspacioColor = esGray{}
	if !esMascara {
		cso := get("ColorSpace", "CS")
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
	if filtro == "DCTDecode" || filtro == "DCT" {
		r, err = d.Lector(s)
		if err != nil {
			return nil
		}
		raw, _ := io.ReadAll(r)
		im, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil
		}
		var px []byte
		var nc int
		px, nc, w, h = pixelesJPEG(im)
		bpc = 8
		r = bytes.NewReader(px)
		if nc == 3 {
			esp = esRGB{}
			jpegRGB = true
		} else if nc == 1 {
			esp = esGray{}
		} else {
			esp = esCMYK{}
			// Los JPEG CMYK de Adobe van invertidos.
			if bytes.Contains(raw[:min(len(raw), 4096)], []byte("Adobe")) {
				for i := range px {
					px[i] = 255 - px[i]
				}
			}
		}
		_ = jpegRGB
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
		if !esMascara {
			esp = esGray{}
		}
	} else if filtro == "JPXDecode" || filtro == "JBIG2Decode" {
		// Sin soporte: un gris neutro.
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
	n := esp.N()
	if n <= 0 {
		n = 1
		esp = esGray{}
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
		}
		if len(dec) >= 2*c+2 {
			dmin[c], dmax[c] = dec[2*c], dec[2*c+1]
		}
	}
	ow := (w + rx - 1) / rx
	oh := (h + ry - 1) / ry
	img := &imagenDec{w: ow, h: oh, px: make([]float32, 4*ow*oh), mascara: esMascara}
	bytesFila := (w*n*bpc + 7) / 8
	br := bufio.NewReaderSize(r, 1<<20)
	fila := make([]byte, bytesFila)
	acc := make([]float64, 4*ow)
	cnt := make([]float64, ow)
	comp := make([]float64, n)
	// Atajo: 8 bits RGB o gris sin Decode raro y sin reducir de más: se acumulan bytes enteros.
	rapido := bpc == 8 && !indexado && (n == 3 || n == 1) && esDecodeNormal(dmin, dmax)
	if _, ok := esp.(esRGB); n == 3 && !ok {
		rapido = false
	}
	if _, ok := esp.(esGray); n == 1 && !ok {
		rapido = false
	}
	var accI []uint32
	if rapido {
		accI = make([]uint32, 3*ow)
	}
	// Colores precalculados para índices de 8 bits o menos.
	var tablaIdx [][3]float32
	if indexado && bpc <= 8 {
		tablaIdx = make([][3]float32, int(maxv)+1)
		for v := range tablaIdx {
			r, g, b := esp.RGB([]float64{dmin[0] + float64(v)*(dmax[0]-dmin[0])/maxv})
			tablaIdx[v] = [3]float32{r, g, b}
		}
	}
	if rapido && s != nil && len(s.Raw) > 32<<20 && flateSimple(d, s) {
		if reducirParalelo(s.Raw, img, w, h, n, rx, ry) {
			return img
		}
		// Si falla, se sigue por el camino normal (que ya sabe tratar datos rotos).
		clear(img.px)
	}
	oy := 0
	filasEnBloque := 0
	volcar := func() {
		if filasEnBloque == 0 || oy >= oh {
			return
		}
		o := img.px[4*oy*ow:]
		for x := 0; x < ow; x++ {
			if rapido {
				// Ancho real del bloque.
				bw := rx
				if (x+1)*rx > w {
					bw = w - x*rx
				}
				den := float32(bw*filasEnBloque) * 255
				if n == 3 {
					o[4*x], o[4*x+1], o[4*x+2] = float32(accI[3*x])/den, float32(accI[3*x+1])/den, float32(accI[3*x+2])/den
				} else {
					v := float32(accI[3*x]) / den
					o[4*x], o[4*x+1], o[4*x+2] = v, v, v
				}
				o[4*x+3] = 1
				continue
			}
			c := cnt[x]
			a := acc[4*x+3]
			if c == 0 || a <= 0 {
				continue
			}
			o[4*x] = float32(acc[4*x] / a)
			o[4*x+1] = float32(acc[4*x+1] / a)
			o[4*x+2] = float32(acc[4*x+2] / a)
			o[4*x+3] = float32(a / c)
		}
		clear(acc)
		clear(cnt)
		clear(accI)
		oy++
		filasEnBloque = 0
	}
	for y := 0; y < h; y++ {
		if _, err := io.ReadFull(br, fila); err != nil {
			// Datos truncados: lo que falte queda transparente.
			break
		}
		if rapido {
			if n == 3 {
				for x := 0; x < ow; x++ {
					a, b := x*rx, min((x+1)*rx, w)
					var sr, sg, sb uint32
					p := fila[3*a : 3*b]
					for i := 0; i+2 < len(p); i += 3 {
						sr += uint32(p[i])
						sg += uint32(p[i+1])
						sb += uint32(p[i+2])
					}
					accI[3*x] += sr
					accI[3*x+1] += sg
					accI[3*x+2] += sb
				}
			} else {
				for x := 0; x < ow; x++ {
					a, b := x*rx, min((x+1)*rx, w)
					var sv uint32
					for _, v := range fila[a:b] {
						sv += uint32(v)
					}
					accI[3*x] += sv
				}
			}
		} else {
			for x := 0; x < w; x++ {
				ox := x / rx
				var cr, cg, cb, ca float32
				if esMascara {
					bit := leerMuestra(fila, x, 1)
					v := float64(bit)
					if len(dec) >= 2 && dec[0] == 1 {
						v = 1 - v
					}
					// Muestra 0: se pinta.
					ca = float32(1 - v)
				} else if tablaIdx != nil {
					t := tablaIdx[leerMuestra(fila, x, bpc)]
					cr, cg, cb, ca = t[0], t[1], t[2], 1
				} else {
					for c := 0; c < n; c++ {
						raw := float64(leerMuestra(fila, x*n+c, bpc))
						comp[c] = dmin[c] + raw*(dmax[c]-dmin[c])/maxv
					}
					cr, cg, cb = esp.RGB(comp)
					ca = 1
				}
				acc[4*ox] += float64(cr * ca)
				acc[4*ox+1] += float64(cg * ca)
				acc[4*ox+2] += float64(cb * ca)
				acc[4*ox+3] += float64(ca)
				cnt[ox]++
			}
		}
		filasEnBloque++
		if filasEnBloque == ry {
			volcar()
		}
	}
	if filasEnBloque > 0 {
		volcar()
	}
	// Máscara suave o máscara explícita.
	if !esMascara && s != nil {
		if sm := d.Str(dic["SMask"]); sm != nil {
			m := it.decodificar(sm, sm.Dict, 1, 1, recursos)
			if m != nil {
				aplicarMascaraImagen(img, m, false)
			}
		} else if mk := d.Str(dic["Mask"]); mk != nil {
			m := it.decodificar(mk, mk.Dict, 1, 1, recursos)
			if m != nil {
				aplicarMascaraImagen(img, m, true)
			}
		} else if rango := d.Nums(dic["Mask"]); len(rango) >= 2*n && !rapido {
			_ = rango // clave de color: sin soporte todavía
		}
	}
	return img
}

func esDecodeNormal(dmin, dmax []float64) bool {
	for c := range dmin {
		if dmin[c] != 0 || dmax[c] != 1 {
			return false
		}
	}
	return true
}

// aplicarMascaraImagen multiplica el alfa de img por la máscara m (remuestreada al vecino más cercano).
func aplicarMascaraImagen(img, m *imagenDec, esStencil bool) {
	for y := 0; y < img.h; y++ {
		my := y * m.h / img.h
		for x := 0; x < img.w; x++ {
			mx := x * m.w / img.w
			p := m.px[4*(my*m.w+mx):]
			var a float32
			if esStencil {
				a = p[3] // ya invertido: 1 donde se pinta
			} else {
				a = p[0] // gris
			}
			img.px[4*(y*img.w+x)+3] *= a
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
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bb, _ := im.At(x, y).RGBA()
			out[i], out[i+1], out[i+2] = byte(r>>8), byte(g>>8), byte(bb>>8)
			i += 3
		}
	}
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
	if i < len(b) && pdf.EsBlanco(b[i]) {
		i++
	}
	ini := i
	// Fin: "EI" rodeado de blancos.
	fin := -1
	for k := ini; k+1 < len(b); k++ {
		if b[k] == 'E' && b[k+1] == 'I' && (k == 0 || pdf.EsBlanco(b[k-1])) && (k+2 >= len(b) || pdf.EsBlanco(b[k+2])) {
			fin = k
			break
		}
	}
	if fin < 0 {
		return len(b)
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
	lim := it.limite().Interseca(Rect{0, 0, 1, 1}.Transformar(ctm).Pixeles())
	if !lim.Vacio() {
		img := it.decodificar(st, dic, 1, 1, it.recursos)
		if img != nil {
			if it.oculto == 0 {
				it.dibujarImagen(img, ctm, lim)
			}
		}
	}
	return fin + 2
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

// flateSimple: el flujo lleva un único FlateDecode sin predictor.
func flateSimple(d *pdf.Doc, s *pdf.Stream) bool {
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
	parms := d.Resolver(s.Dict["DecodeParms"])
	if a, ok := parms.(pdf.Array); ok && len(a) > 0 {
		parms = d.Resolver(a[0])
	}
	if pd, ok := parms.(pdf.Dict); ok {
		if pr, ok := pdf.Int(d.Resolver(pd["Predictor"])); ok && pr > 1 {
			return false
		}
	}
	return true
}

// reducirParalelo descomprime en paralelo una imagen de 8 bits (n = 1 o 3 componentes) y la reduce por
// promedio de bloques rx x ry directamente en img.
func reducirParalelo(raw []byte, img *imagenDec, w, h, n, rx, ry int) bool {
	ow, oh := img.w, img.h
	bytesFila := int64(w * n)
	suma := make([]uint32, oh*n*ow)
	cerrojos := make([]sync.Mutex, oh)
	piscina := sync.Pool{New: func() any { s := make([]uint32, n*ow); return &s }}
	total, err := pdf.InflarParalelo(raw, func(off int64, b []byte) {
		lp := piscina.Get().(*[]uint32)
		loc := *lp
		for len(b) > 0 {
			y := off / bytesFila
			if y >= int64(h) {
				break
			}
			ini := off - y*bytesFila
			k := min(int64(len(b)), bytesFila-ini)
			seg := b[:k]
			// Sumar el segmento por columnas de salida.
			x0 := int(ini) / n
			x1 := int(ini+k+int64(n)-1) / n
			for ox := x0 / rx; ox <= (x1-1)/rx && ox < ow; ox++ {
				a := int64(ox*rx*n) - ini
				z := int64(min((ox+1)*rx, w)*n) - ini
				a = max(a, 0)
				z = min(z, k)
				if a >= z {
					continue
				}
				c0 := int((ini + a) % int64(n))
				sumarCanales(seg[a:z], c0, n, loc[n*ox:n*ox+n])
			}
			oy := int(y) / ry
			cerrojos[oy].Lock()
			fila := suma[oy*n*ow : (oy+1)*n*ow]
			for i := n * (x0 / rx); i < min(n*((x1-1)/rx+1), n*ow); i++ {
				fila[i] += loc[i]
				loc[i] = 0
			}
			cerrojos[oy].Unlock()
			off += k
			b = b[k:]
		}
		piscina.Put(lp)
	})
	if err != nil || total < bytesFila*int64(h) {
		return false
	}
	for oy := 0; oy < oh; oy++ {
		bh := min(ry, h-oy*ry)
		for ox := 0; ox < ow; ox++ {
			bw := min(rx, w-ox*rx)
			den := float32(bw*bh) * 255
			o := img.px[4*(oy*ow+ox):]
			f := suma[(oy*ow+ox)*n:]
			if n == 3 {
				o[0], o[1], o[2] = float32(f[0])/den, float32(f[1])/den, float32(f[2])/den
			} else {
				v := float32(f[0]) / den
				o[0], o[1], o[2] = v, v, v
			}
			o[3] = 1
		}
	}
	return true
}

// sumarCanales suma los bytes de p por canal (p[0] es del canal c0) en acc.
func sumarCanales(p []byte, c0, n int, acc []uint32) {
	if n == 1 {
		var s uint32
		for _, v := range p {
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
	var r, g, b uint32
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
