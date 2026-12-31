package render

import (
	"math"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"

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
	puntosMascara = 4         // de lado, los que comparten valor de una máscara
	minCopiaPunto = 1024      // y se guarda al menos con estos
)

var ladoPuntosFijo, _ = strconv.Atoi(os.Getenv("GOPDF_PUNTOS")) // para comparar: 1, nunca

var doXObjeto = regexp.MustCompile(`/([^\s/<>\[\](){}%]+)(?:\s|%[^\r\n]*)+Do\b`)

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

// gruposFundidos dice si en esos recursos, o en los de sus formularios, hay algún grupo con otros fundidos dentro, y así
// hasta nivelesPuntos.
func gruposFundidos(d *pdf.Doc, recursos pdf.Dict, mirados map[*pdf.Stream]bool, dics recursosVistos) bool {
	for _, v := range dics.nuevos(d.Dic(recursos["XObject"])) {
		s := d.Str(v)
		if s == nil || mirados[s] || len(mirados) >= maxMirarNiveles || d.Nombre(s.Dict["Subtype"]) != "Form" {
			continue
		}
		mirados[s] = true
		suyos := d.Dic(s.Dict["Resources"])
		if d.Nombre(d.Dic(s.Dict["Group"])["S"]) == "Transparency" &&
			nivelesFundidos(d, suyos, nivelesPuntos, map[*pdf.Stream]nivelesVistos{}) >= nivelesPuntos || gruposFundidos(d, suyos, mirados, dics) {
			return true
		}
	}
	return false
}

// puntosPorPixel da cuántos puntos de lado lleva cada píxel de la página; 1 si se dibuja como siempre.
func puntosPorPixel(d *pdf.Doc, recursos pdf.Dict, contenido func() []byte, pixeles int, c *Caches) int {
	if ladoPuntosFijo == 1 || !gruposFundidos(d, recursos, map[*pdf.Stream]bool{}, recursosVistos{}) {
		return 1
	}
	if !usaModo(d, recursos, map[*pdf.Stream]bool{}, func(m Fusion) bool { return m != FNormal }) {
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
			it.borde, it.baseFija, it.puntos, it.gs.Estilo.fino = borde, &base, k, float64(k)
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
	if !aislado || len(caja) < 4 || it.heredaPatron() {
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
	k := grupoRemClave{s, e, it.huellaHeredada(s, recursos), Matriz{0, float64(it.puntos)}}
	g := unaVez(it.c, it.c.gruposRem, k, func() *Lienzo {
		g := NuevoLienzo(IRect{0, 0, W, H})
		g.recursos = recursos
		h := it.subinterprete(g, it.estadoGrupo(can, nil), recursos)
		h.baseFija = &can
		h.enCopia, h.fundido = true, fundidoCopia()
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		g.vaciarCola()
		return g
	}, func(g *Lienzo) { g.pag = it.c.pag })
	zona := lim.Interseca(it.dest.R)
	if zona.Vacio() {
		return true
	}
	mascara := it.mascaraConRecorte()
	if it.dest.grab == nil && !it.dest.ko {
		it.dest.componerPuntos(g, inv.Mul(can), it.gs.AlfaR, it.gs.Modo, mascara, zona)
		return true
	}
	tmp := NuevoLienzo(zona)
	leerPuntos(tmp, g, inv.Mul(can))
	it.dest.ComponerLienzo(tmp, it.gs.AlfaR, it.gs.Modo, mascara, zona)
	tmp.Liberar()
	return true
}

// componerPuntos es leerPuntos y ComponerLienzo a la vez, sin pasar por otro lienzo.
func (c *Lienzo) componerPuntos(src *Lienzo, m Matriz, alfa float32, modo Fusion, mascara *Cobertura, zona IRect) {
	c.vaciarCola()
	c.ultimo = nil
	if mascara != nil {
		zona = zona.Interseca(mascara.R)
	}
	if zona.Vacio() {
		return
	}
	w, sw, sh := zona.W(), src.R.W(), src.R.H()
	const uno = 1 << 32
	du, dv := int64(m[0]*uno), int64(m[1]*uno)
	var unos []float32
	if mascara == nil {
		unos = tomarPix(w, false)
		for i := range unos {
			unos[i] = 1
		}
	}
	paralelo(zona.Y0, zona.Y1, w*zona.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			u0, v0 := m.Aplicar(float64(zona.X0)+0.5, float64(y)+0.5)
			xa, xb := tramoDentro(u0, m[0], 0, float64(sw), 0, w)
			xa, xb = tramoDentro(v0, m[1], 0, float64(sh), xa, xb)
			// En coma fija, los extremos pueden caer una milésima fuera.
			u, v := int64(u0*uno)+int64(xa)*du, int64(v0*uno)+int64(xa)*dv
			fuera := func(u, v int64) bool { return u < 0 || v < 0 || u>>32 >= int64(sw) || v>>32 >= int64(sh) }
			for xa < xb && fuera(u, v) {
				xa, u, v = xa+1, u+du, v+dv
			}
			for xa < xb && fuera(u+int64(xb-xa-1)*du, v+int64(xb-xa-1)*dv) {
				xb--
			}
			if xa >= xb {
				continue
			}
			f := filaPuntos{d: &c.P[4*((y-c.R.Y0)*c.R.W()+zona.X0-c.R.X0+xa)], s: &src.P[0], n: xb - xa,
				u: u, v: v, du: du, dv: dv, sw: sw, alfa: alfa, luz: pesosLuz}
			if mascara != nil {
				f.mk = &mascara.A[(y-mascara.R.Y0)*mascara.R.W()+zona.X0-mascara.R.X0+xa]
			} else {
				f.mk = &unos[xa]
			}
			f.componer(modo)
		}
	})
	if unos != nil {
		(&Lienzo{P: unos}).Liberar()
	}
}

var pesosLuz = [4]float32{0.3, 0.59, 0.11, 0}

// filaPuntos: n píxeles seguidos de d sobre los que se componen los de s en (u, v), (u+du, v+dv)…, en coma fija de 32
// bits, con la opacidad alfa por la de mk. Los campos, en el orden que espera el ensamblador.
type filaPuntos struct {
	d, s, mk     *float32
	n            int
	u, v, du, dv int64
	sw           int // píxeles por fila de s
	alfa         float32
	luz          [4]float32 // lo que pesa cada canal en la luminosidad
}

func (f *filaPuntos) componer(modo Fusion) {
	if hayPuntosN {
		switch modo {
		case FNormal:
			puntosNormalN(f)
			return
		case FMultiply:
			puntosMultiplyN(f)
			return
		case FScreen:
			puntosScreenN(f)
			return
		case FDifference:
			puntosDifferenceN(f)
			return
		case FLuminosity:
			puntosLuminosityN(f)
			return
		}
	}
	f.componerGo(modo)
}

func (f *filaPuntos) componerGo(modo Fusion) {
	dst, mk := unsafe.Slice(f.d, 4*f.n), unsafe.Slice(f.mk, f.n)
	u, v := f.u, f.v
	for x := range f.n {
		s := (*[4]float32)(unsafe.Add(unsafe.Pointer(f.s), 16*(int(v>>32)*f.sw+int(u>>32))))
		u, v = u+f.du, v+f.dv
		k := f.alfa * mk[x]
		as := s[3] * k
		if as <= 0 {
			continue
		}
		// Con los dos colores premultiplicados no hace falta dividir: as·ab·B(cb, cs) sale directo.
		d := (*[4]float32)(dst[4*x:])
		r, g, b, ab := s[0]*k, s[1]*k, s[2]*k, d[3]
		q := 1 - as
		switch modo {
		case FNormal:
			d[0], d[1], d[2] = d[0]*q+r, d[1]*q+g, d[2]*q+b
		case FMultiply:
			p := 1 - ab
			d[0], d[1], d[2] = d[0]*(q+r)+r*p, d[1]*(q+g)+g*p, d[2]*(q+b)+b*p
		case FScreen:
			d[0], d[1], d[2] = d[0]+r-d[0]*r, d[1]+g-d[1]*g, d[2]+b-d[2]*b
		case FDifference:
			d[0], d[1], d[2] = d[0]+r-2*min(d[0]*as, r*ab), d[1]+g-2*min(d[1]*as, g*ab), d[2]+b-2*min(d[2]*as, b*ab)
		case FLuminosity:
			// setLum, todo por as·ab.
			t, p, l := as*ab, 1-ab, lum([3]float32{r, g, b})*ab
			x := [3]float32{d[0] * as, d[1] * as, d[2] * as}
			e := l - lum(x)
			x[0], x[1], x[2] = x[0]+e, x[1]+e, x[2]+e
			if n := min(x[0], x[1], x[2]); n < 0 {
				f := l / (l - n)
				x[0], x[1], x[2] = l+(x[0]-l)*f, l+(x[1]-l)*f, l+(x[2]-l)*f
			}
			if n := max(x[0], x[1], x[2]); n > t && n > l {
				f := (t - l) / (n - l)
				x[0], x[1], x[2] = l+(x[0]-l)*f, l+(x[1]-l)*f, l+(x[2]-l)*f
			}
			d[0], d[1], d[2] = d[0]*q+r*p+x[0], d[1]*q+g*p+x[1], d[2]*q+b*p+x[2]
		default:
			if ab > 0 {
				i, j := 1/ab, 1/s[3]
				l := fundir([3]float32{d[0] * i, d[1] * i, d[2] * i}, [3]float32{s[0] * j, s[1] * j, s[2] * j}, modo)
				p, t := 1-ab, as*ab
				d[0], d[1], d[2] = d[0]*q+r*p+l[0]*t, d[1]*q+g*p+l[1]*t, d[2]*q+b*p+l[2]*t
			} else {
				d[0], d[1], d[2] = r, g, b
			}
		}
		d[3] = ab*q + as
	}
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

// ampliar repite f×f veces cada valor de c.
func (c *Cobertura) ampliar(f int, r IRect) *Cobertura {
	w, n := r.W(), c.R.W()
	o := &Cobertura{R: r, A: make([]float32, w*r.H())}
	for y := 0; y < r.H(); y += f {
		fila := o.A[y*w:][:w]
		for x, v := range c.A[y/f*n:][:n] {
			q := fila[x*f:][:f]
			for i := range q {
				q[i] = v
			}
		}
		for j := 1; j < f; j++ {
			copy(o.A[(y+j)*w:][:w], fila)
		}
	}
	return o
}
