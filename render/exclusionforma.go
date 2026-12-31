package render

import "gopdf/pdf"

// Grupos dentro de un grupo de exclusión (knockout), ISO 32000-1 11.4.6.
//
// Un grupo de dentro sustituye a lo anterior en la medida de su forma, no de su opacidad, y si no es aislado se funde con
// el fondo inicial del de fuera. La forma no se puede sacar del dibujo del grupo: se dibuja otra vez sin opacidades,
// máscaras ni modos (soloForma), y su alfa es la forma. Solo hace falta si dentro hay algo de eso.

// grupoEnExclusion dibuja el grupo en it.dest, que es de exclusión.
func (it *Interprete) grupoEnExclusion(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye, aislado bool) {
	if lim = lim.Interseca(it.dest.R); lim.Vacio() {
		return
	}
	preparar := func(forma bool) *Interprete {
		h := it.subinterprete(nil, it.estadoGrupo(ctm, it.gs.Rec), recursos)
		h.borde, h.baseFija, h.soloForma = it.borde, &ctm, forma
		return h
	}
	h, hf := preparar(false), preparar(true)
	// Si el grupo se funde y lo de dentro también, al color hay que quitarle el fondo, con la opacidad del grupo solo (ver
	// grupoFundido).
	var ha *Interprete
	if !aislado && it.gs.Modo != FNormal && it.usaFusion(recursos) {
		ha = preparar(false)
		ha.soloAlfa = true
	}
	alfa, modo, masc := it.gs.AlfaR, it.gs.Modo, it.gs.Mascara
	masc.retener()
	conFondo := !aislado && modo == FNormal
	it.aplazaPatrones(recursos)
	it.dest.directo(func(d *Lienzo) {
		w := lim.W()
		var base []float32
		if (conFondo || ha != nil) && d.baseKO != nil {
			if lim == d.R {
				base = d.baseKO // nadie la cambia
			} else {
				base = make([]float32, 4*w*lim.H())
			}
			for y := lim.Y0; y < lim.Y1 && lim != d.R; y++ {
				copy(base[4*(y-lim.Y0)*w:][:4*w], d.baseKO[4*((y-d.R.Y0)*d.R.W()+lim.X0-d.R.X0):])
			}
		}
		dibujar := func(h *Interprete, g *Lienzo) {
			h.dest = g
			h.recortarCaja(caja)
			h.Ejecutar(contenido)
			h.vaciarPend()
			g.vaciarCola()
		}
		g := NuevoLienzo(lim)
		copy(g.P, base)
		g.ko, g.baseKO = excluye, base
		dibujar(h, g)
		f := NuevoLienzo(lim) // después: con muchos anidados, no están todos a la vez
		dibujar(hf, f)
		var a *Lienzo
		if ha != nil && !sinTinta(base) { // sin fondo no hay nada que quitar, y la opacidad es la de g
			a = NuevoLienzo(lim)
			a.ko = excluye
			dibujar(ha, a)
		}
		paralelo(lim.Y0, lim.Y1, 2*w*lim.H(), func(ya, yb int) {
			for y := ya; y < yb; y++ {
				dst := d.P[4*((y-d.R.Y0)*d.R.W()+lim.X0-d.R.X0):]
				for x := range w {
					i := 4 * ((y-lim.Y0)*w + x)
					forma := min(f.P[i+3], 1)
					if forma <= 0 {
						continue
					}
					k := alfa
					if masc != nil {
						if mx := x + lim.X0; mx < masc.R.X0 || mx >= masc.R.X1 || y < masc.R.Y0 || y >= masc.R.Y1 {
							k = 0
						} else {
							k *= masc.A[(y-masc.R.Y0)*masc.R.W()+mx-masc.R.X0]
						}
					}
					s := g.P[i : i+4 : i+4]
					if conFondo {
						for c := range 4 {
							b := float32(0)
							if base != nil {
								b = base[i+c]
							}
							dst[4*x+c] = dst[4*x+c]*(1-forma) + b*forma + (s[c]-b)*k
						}
						continue
					}
					var cs [3]float32
					if s[3] > 0 {
						cs = [3]float32{s[0] / s[3], s[1] / s[3], s[2] / s[3]}
					}
					ag := s[3]
					if a != nil {
						if ag = min(a.P[i+3], 1); ag > 0 && base != nil {
							cs = sinFondo(cs, base[i:i+4], ag)
						}
					}
					d.excluir(x+lim.X0, y, cs, forma, min(ag*k/forma, 1), modo)
				}
			}
		})
		g.baseKO = nil
		g.Liberar()
		f.Liberar()
		if a != nil {
			a.Liberar()
		}
	})
}

// usaOpacidad dice si un contenido con esos recursos puede pintar algo que no sea opaco, además de por su cobertura.
func usaOpacidad(d *pdf.Doc, recursos pdf.Dict) bool {
	return usaEstado(d, recursos, map[*pdf.Stream]bool{}, func(e pdf.Dict) bool {
		return !estadoOpaco(d, e)
	})
}

// estadoOpaco dice si un /ExtGState no pone ninguna opacidad ni máscara.
func estadoOpaco(d *pdf.Doc, e pdf.Dict) bool {
	for _, k := range []pdf.Name{"ca", "CA"} {
		if v, ok := d.Num(e[k]); ok && v < 1 {
			return false
		}
	}
	return d.Dic(e["SMask"]) == nil
}

// estadoNormal dice si un /ExtGState no pone ningún modo de fusión.
func estadoNormal(d *pdf.Doc, e pdf.Dict) bool {
	return modoFusion(d, e["BM"]) == FNormal
}

// sinTinta dice si unos píxeles son todos transparentes.
func sinTinta(p []float32) bool {
	for i := 3; i < len(p); i += 4 {
		if p[i] != 0 {
			return false
		}
	}
	return true
}
