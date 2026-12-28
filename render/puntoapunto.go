package render

import (
	"math"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"

	"gopdf/pdf"
)

// Punto a punto. El color de la página se define en cada punto (ISO 32000, 11.2), y el de un píxel es la media de los
// de sus puntos. Los modos de fusión no son lineales, así que fundir medias no es hacer la media de lo fundido: medio
// píxel blanco y medio negro, en Difference con lo contrario, dan blanco; sus medias, negro. En un dibujo corriente solo
// se nota en algún borde. En uno hecho de cientos de copias de grupos fundidos unos dentro de otros, donde cada copia
// acaba siendo menor que un píxel, cambia el color de zonas enteras. Una página así se dibuja con ladoPuntos² puntos por
// píxel, las copias se leen en el punto que toca, sin promediar, y solo se promedia al final, ya sobre el papel.

const (
	ladoPuntosMax = 16
	ladoPuntosMin = 4         // con menos, no compensa
	maxPuntos     = 300 << 20 // los de una página, como mucho
	azulejo       = 32        // píxeles de lado de cada trozo de página
	copiasPuntos  = 256       // copias de grupos fundidos que tiene que haber
	nivelesPuntos = 4         // y niveles de unos dentro de otros
	maxCopiaPunto = 2048      // una copia de más puntos de lado se dibuja en su sitio
	minCopiaPunto = 1024      // y se guarda al menos con estos
)

var ladoPuntosFijo, _ = strconv.Atoi(os.Getenv("GOPDF_PUNTOS")) // para comparar: 1, nunca

var doXObjeto = regexp.MustCompile(`/([^\s/<>\[\](){}%]+)\s+Do\b`)

// copiasFundidas cuenta las veces que se dibuja algún grupo aislado dentro de s, y cuántos niveles hay.
type copiasFundidas struct {
	c      *Caches
	d      *pdf.Doc
	hechas map[*pdf.Stream][2]int
}

func (f *copiasFundidas) contar(contenido []byte, recursos pdf.Dict) (n, niveles int) {
	xs := f.d.Dic(recursos["XObject"])
	if len(xs) == 0 || len(contenido) > 1<<16 {
		return 0, 0
	}
	for _, m := range doXObjeto.FindAllSubmatch(contenido, 1024) {
		s := f.d.Str(xs[pdf.Name(m[1])])
		if s == nil || f.d.Nombre(s.Dict["Subtype"]) != "Form" {
			continue
		}
		r, ok := f.hechas[s]
		if !ok {
			if len(f.hechas) >= 64 {
				return 0, 0
			}
			f.hechas[s] = [2]int{} // si se contiene a sí mismo, no cuenta
			a, b := f.contar(f.c.contenido(f.d, s), f.d.Dic(s.Dict["Resources"]))
			if ais, _ := f.d.Resolver(f.d.Dic(s.Dict["Group"])["I"]).(bool); ais {
				a, b = a+1, b+1
			}
			r = [2]int{a, b}
			f.hechas[s] = r
		}
		n, niveles = min(n+r[0], 1<<20), max(niveles, r[1])
	}
	return n, niveles
}

// puntosPorPixel da cuántos puntos de lado lleva cada píxel de la página; 1 si se dibuja como siempre.
func puntosPorPixel(d *pdf.Doc, recursos pdf.Dict, contenido func() []byte, pixeles int, c *Caches) int {
	if ladoPuntosFijo == 1 || nivelesFundidos(d, recursos, nivelesPuntos+1, map[*pdf.Stream]int{}) < nivelesPuntos {
		return 1
	}
	if !usaModo(d, recursos, map[*pdf.Stream]bool{}, func(n pdf.Name) bool { return nombresFusion[string(n)] != FNormal }) {
		return 1
	}
	f := copiasFundidas{c, d, map[*pdf.Stream][2]int{}}
	if n, niveles := f.contar(contenido(), recursos); n < copiasPuntos || niveles < nivelesPuntos {
		return 1
	}
	k := min(ladoPuntosMax, int(math.Sqrt(maxPuntos/float64(pixeles))))
	if ladoPuntosFijo > 0 {
		k = ladoPuntosFijo
	}
	if k < ladoPuntosMin {
		return 1
	}
	return k
}

// dibujarPorPuntos dibuja así la página, por azulejos. Da nil si no es de esas.
func dibujarPorPuntos(d *pdf.Doc, p *pdf.Pagina, wpx, hpx int, m Matriz, borde [2]float64, recursos pdf.Dict, c *Caches) []byte {
	if t := tamContenido(d, p); t < 0 || t > maxContenidoBandas || wpx*hpx > maxPuntos/(ladoPuntosMin*ladoPuntosMin) {
		return nil
	}
	var contenido []byte
	k := puntosPorPixel(d, recursos, func() []byte { contenido, _ = d.Contenido(p); return contenido }, wpx*hpx, c)
	if k == 1 {
		return nil
	}
	m = m.Mul(Matriz{float64(k), 0, 0, float64(k), 0, 0})
	borde[0], borde[1] = borde[0]*float64(k), borde[1]*float64(k)
	pagina := IRect{0, 0, wpx * k, hpx * k}
	aislada := paginaAislada(d, recursos)
	out := c.tomarSalida(3 * wpx * hpx)
	nx, ny := (wpx+azulejo-1)/azulejo, (hpx+azulejo-1)/azulejo
	dibujar := func(i int, buf []float32) {
		x0, y0 := i%nx*azulejo, i/nx*azulejo
		x1, y1 := min(x0+azulejo, wpx), min(y0+azulejo, hpx)
		l := &Lienzo{R: IRect{x0 * k, y0 * k, x1 * k, y1 * k}, serie: true, bordes: !sinBordes}
		l.P = buf[:4*l.R.W()*l.R.H()]
		clear(l.P)
		if !aislada {
			l.Llenar(1, 1, 1)
		}
		base := m
		nuevo := func() *Interprete {
			it := nuevoInterprete(d, l, m, nil, recursos, c, pagina)
			it.borde, it.baseFija, it.puntos = borde, &base, k
			return it
		}
		nuevo().Ejecutar(contenido)
		l.ponerPapel()
		if p.Dict["Annots"] != nil {
			nuevo().anotaciones(p)
			l.vaciarCola()
		}
		w, peso := l.R.W(), 1/float32(k*k)
		var fila [azulejo][3]float32
		for y := y0; y < y1; y++ {
			clear(fila[:])
			for j := range k {
				q := l.P[4*((y-y0)*k+j)*w:][:4*w]
				for x := range x1 - x0 {
					var r, g, b float32
					t := q[4*x*k : 4*(x+1)*k]
					for i := 0; i+3 < len(t); i += 4 {
						r, g, b = r+t[i], g+t[i+1], b+t[i+2]
					}
					fila[x][0], fila[x][1], fila[x][2] = fila[x][0]+r, fila[x][1]+g, fila[x][2]+b
				}
			}
			o := out[3*(y*wpx+x0):]
			for x := range x1 - x0 {
				o[3*x], o[3*x+1], o[3*x+2] = aByte(fila[x][0]*peso), aByte(fila[x][1]*peso), aByte(fila[x][2]*peso)
			}
		}
	}
	var sig atomic.Int64
	var fallo atomic.Value
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), nx*ny) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if e := recover(); e != nil {
					fallo.CompareAndSwap(nil, &e)
				}
			}()
			buf := tomarPix(4*azulejo*azulejo*k*k, false)
			for i := int(sig.Add(1)) - 1; i < nx*ny && fallo.Load() == nil; i = int(sig.Add(1)) - 1 {
				dibujar(i, buf)
			}
			(&Lienzo{P: buf}).Liberar()
		}()
	}
	wg.Wait()
	if e := fallo.Load(); e != nil {
		panic(*e.(*any))
	}
	return out
}

// grupoPorPuntos dibuja un grupo aislado leyendo, en cada punto, una copia hecha una vez por escala. Falso si no puede.
func (it *Interprete) grupoPorPuntos(s *pdf.Stream, ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64) bool {
	aislado, _ := it.doc.Resolver(it.doc.Dic(s.Dict["Group"])["I"]).(bool)
	if !aislado || len(caja) < 4 {
		return false
	}
	r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	escala, lado := ctm.EscalaMax(), max(r.X1-r.X0, r.Y1-r.Y0)
	inv, ok := ctm.Inversa()
	if !ok || !(escala > 0) || !(lado > 0) || escala*lado > maxCopiaPunto {
		return false
	}
	// Al menos un punto de la copia por cada uno de los que se leen, y nunca pocos: el color de una copia menor que un
	// punto es el de uno cualquiera de los suyos, y tiene que haber donde elegir.
	e := int(math.Ceil(2 * math.Log2(max(escala, minCopiaPunto/lado))))
	sb := math.Pow(2, float64(e)/2)
	W, H := max(1, int(math.Ceil((r.X1-r.X0)*sb))), max(1, int(math.Ceil((r.Y1-r.Y0)*sb)))
	can := Matriz{sb, 0, 0, -sb, -sb * r.X0, sb * r.Y1}
	k := grupoRemClave{s, e, it.huellaHeredada(), Matriz{0, float64(it.puntos)}}
	g := unaVez(it.c, it.c.gruposRem, k, func() *Lienzo {
		g := NuevoLienzo(IRect{0, 0, W, H})
		h := it.subinterprete(g, it.estadoGrupo(can, nil), recursos)
		h.baseFija = &can
		h.enCopia = true
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		g.vaciarCola()
		return g
	}, func(g *Lienzo) { g.pag = it.c.pag })
	zona := lim.Interseca(it.dest.R)
	if zona.Vacio() {
		return true
	}
	tmp := NuevoLienzo(zona)
	leerPuntos(tmp, g, inv.Mul(can))
	it.dest.ComponerLienzo(tmp, it.gs.AlfaR, it.gs.Modo, it.mascaraConRecorte(), zona)
	tmp.Liberar()
	return true
}

// leerPuntos llena dst con el píxel de src en el que cae el centro de cada uno de los suyos (m va de dst a src).
func leerPuntos(dst, src *Lienzo, m Matriz) {
	w, sw, sh := dst.R.W(), src.R.W(), src.R.H()
	du, dv := m[0], m[1]
	paralelo(dst.R.Y0, dst.R.Y1, w*dst.R.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := dst.P[4*(y-dst.R.Y0)*w:][:4*w]
			u0, v0 := m.Aplicar(float64(dst.R.X0)+0.5, float64(y)+0.5)
			xa, xb := tramoDentro(u0, du, 0, float64(sw), 0, w)
			xa, xb = tramoDentro(v0, dv, 0, float64(sh), xa, xb)
			clear(fila[:4*xa])
			clear(fila[4*xb:])
			for x := xa; x < xb; x++ {
				i := int(v0+float64(x)*dv)*sw + int(u0+float64(x)*du)
				*(*[4]float32)(fila[4*x:]) = *(*[4]float32)(src.P[4*i:])
			}
		}
	})
}
