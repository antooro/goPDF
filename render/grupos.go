package render

import "gopdf/pdf"

// Grupos de transparencia no aislados y de exclusión (knockout), ISO 32000-1 11.4.

// componerExcluyente es Componer en un lienzo de un grupo de exclusión: cada elemento se compone con el fondo
// inicial del grupo (c.baseKO, o transparente si es nil), no con los elementos anteriores, y sustituye a lo
// que hubiera en la medida de su forma (la cobertura). La opacidad (alfa, máscara) no es forma: un elemento a
// medio transparente también borra los de debajo.
func (c *Lienzo) componerExcluyente(cov *Cobertura, r IRect, p Pintura) {
	src := make([]float32, 4*r.W())
	for y := r.Y0; y < r.Y1; y++ {
		p.Fuente.Fila(y, r.X0, r.X1, src)
		for x := r.X0; x < r.X1; x++ {
			f := float32(1)
			if cov != nil {
				f = cov.A[(y-cov.R.Y0)*cov.R.W()+(x-cov.R.X0)]
			}
			s := src[4*(x-r.X0) : 4*(x-r.X0)+4]
			q := p.Alfa * s[3]
			if p.Mascara != nil {
				q *= p.Mascara.A[(y-p.Mascara.R.Y0)*p.Mascara.R.W()+(x-p.Mascara.R.X0)]
			}
			c.excluir(x, y, [3]float32{s[0], s[1], s[2]}, min(f, 1), q, p.Modo)
		}
	}
}

// excluir pone en el píxel (x, y) el color cs con forma f y opacidad q sobre el fondo inicial del grupo.
func (c *Lienzo) excluir(x, y int, cs [3]float32, f, q float32, modo Fusion) {
	if f <= 0 {
		return
	}
	i := 4 * ((y-c.R.Y0)*c.R.W() + (x - c.R.X0))
	var t [4]float32
	if c.baseKO != nil {
		copy(t[:], c.baseKO[i:i+4])
	}
	if q > 0 {
		mezclar(t[:], cs, min(q, 1), modo)
	}
	d := c.P[i : i+4 : i+4]
	for k := range d {
		d[k] = d[k]*(1-f) + t[k]*f
	}
}

// grupoSobreFondo dibuja un grupo no aislado: sus elementos se funden con lo que ya hay debajo. Se pinta sobre
// una copia del fondo y el resultado se mezcla con él según el alfa y la máscara del grupo, que en modo
// Normal equivale a componer el grupo sin su fondo.
func (it *Interprete) grupoSobreFondo(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye bool) {
	lim = lim.Interseca(it.dest.R)
	if lim.Vacio() {
		return
	}
	h := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	h.borde = it.borde
	h.baseFija = &ctm
	alfa, masc := it.gs.AlfaR, it.gs.Mascara
	masc.retener()
	it.dest.directo(func(d *Lienzo) {
		g := &Lienzo{R: lim, P: tomarPix(4*lim.W()*lim.H(), false)}
		w := 4 * lim.W()
		for y := lim.Y0; y < lim.Y1; y++ {
			copy(g.P[(y-lim.Y0)*w:(y-lim.Y0+1)*w], d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):])
		}
		if excluye {
			g.ko, g.baseKO = true, append([]float32(nil), g.P...)
		}
		h.dest = g
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		h.vaciarPend()
		g.vaciarCola()
		for y := lim.Y0; y < lim.Y1; y++ {
			dst := d.P[4*((y-d.R.Y0)*d.R.W()+(lim.X0-d.R.X0)):]
			src := g.P[(y-lim.Y0)*w : (y-lim.Y0+1)*w]
			for x := lim.X0; x < lim.X1; x++ {
				k := alfa
				if masc != nil {
					if x < masc.R.X0 || x >= masc.R.X1 || y < masc.R.Y0 || y >= masc.R.Y1 {
						continue
					}
					k *= masc.A[(y-masc.R.Y0)*masc.R.W()+(x-masc.R.X0)]
				}
				i := 4 * (x - lim.X0)
				for c := i; c < i+4; c++ {
					dst[c] += (src[c] - dst[c]) * k
				}
			}
		}
		g.Liberar()
	})
}

// usaFusion dice si un contenido con esos recursos puede pintar en un modo de fusión que no sea Normal (mira
// también los formularios y patrones que usa).
func usaFusion(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool) bool {
	for _, v := range d.Dic(recursos["ExtGState"]) {
		bm := d.Resolver(d.Dic(v)["BM"])
		if a, ok := bm.(pdf.Array); ok && len(a) > 0 {
			bm = d.Resolver(a[0])
		}
		if n, ok := bm.(pdf.Name); ok && n != "Normal" && n != "Compatible" {
			return true
		}
	}
	for _, k := range []pdf.Name{"XObject", "Pattern"} {
		for _, v := range d.Dic(recursos[k]) {
			s := d.Str(v)
			if s == nil || vistos[s] {
				continue
			}
			vistos[s] = true
			if r := d.Dic(s.Dict["Resources"]); r != nil && len(vistos) < 1000 && usaFusion(d, r, vistos) {
				return true
			}
		}
	}
	return false
}
