package render

import "slices"

// Letras transparentes que se pisan (ISO 32000-1, 9.3.8). Salvo que el parámetro TK del estado gráfico sea falso, las
// letras de un objeto de texto (BT ... ET) son un solo objeto para la transparencia: donde dos se pisan se ve la última
// sobre el fondo, no una a través de la otra, como en un grupo de exclusión.
//
// Las letras con transparencia se guardan hasta que acaba el objeto de texto. Las que no tocan a ninguna otra se pintan
// como siempre. De las demás se junta la cobertura, quitándole a cada una lo que tapan las siguientes, y se pinta de una
// vez lo que comparte color.
//
// En un contenido enorme, que se interpreta por trozos, no se hace: un trozo puede acabar a mitad de un objeto de texto.

type letraGuardada struct {
	tr   *Trazado
	m    Matriz
	modo int
	caja IRect
	gs   int // en letrasGuardadas.gs
}

type letrasGuardadas struct {
	l  []letraGuardada
	gs []Estado
}

// maxLetrasGuardadas: con más, se pintan las que hay.
const maxLetrasGuardadas = 1 << 15

// transparente dice si lo que pinta una letra en este modo deja ver lo de debajo.
func (gs *Estado) transparente(modo int) bool {
	return gs.Modo != FNormal || gs.Mascara != nil || modo != 1 && modo != 5 && gs.AlfaR < 1 || modo%4 != 0 && gs.AlfaT < 1
}

// guardarLetra deja para luego una letra que ocupa caja. false: hay que pintarla ya.
func (it *Interprete) guardarLetra(tr *Trazado, m Matriz, modo int, caja IRect) bool {
	gs, g := &it.gs, &it.guardadas
	if len(g.l) == 0 && (gs.SinTK || it.enTrozos || !it.txt.dentro || it.dest.ko || !gs.transparente(modo)) {
		return false
	}
	n := len(g.gs)
	if n == 0 || !mismaPintura(&g.gs[n-1], gs) {
		if gs.Rec != nil {
			gs.Rec.compartido = true
		}
		gs.Mascara.retener()
		g.gs = append(g.gs, *gs)
		n++
	}
	g.l = append(g.l, letraGuardada{tr, m, modo, caja, n - 1})
	if len(g.l) >= maxLetrasGuardadas {
		it.pintarGuardadas()
	}
	return true
}

func mismaPintura(a, b *Estado) bool {
	color := func(a, b *Color) bool {
		return a.r == b.r && a.g == b.g && a.b == b.b && a.Patron == b.Patron && a.Esp == b.Esp
	}
	return a.Rec == b.Rec && a.CTM == b.CTM && a.Mascara == b.Mascara && a.Modo == b.Modo && a.AlfaR == b.AlfaR && a.AlfaT == b.AlfaT &&
		color(&a.Relleno, &b.Relleno) && color(&a.Trazo, &b.Trazo) && a.Estilo.Ancho == b.Estilo.Ancho && a.Estilo.Cap == b.Estilo.Cap &&
		a.Estilo.Join == b.Estilo.Join && a.Estilo.Inglete == b.Estilo.Inglete && a.Estilo.Fase == b.Estilo.Fase && slices.Equal(a.Estilo.Guiones, b.Estilo.Guiones)
}

// pintarGuardadas pinta las letras guardadas, si las hay.
func (it *Interprete) pintarGuardadas() {
	g := it.guardadas
	if len(g.l) == 0 {
		return
	}
	it.guardadas = letrasGuardadas{}
	it.vaciarPend()
	previo := it.gs
	defer func() { it.gs = previo }()
	for _, grupo := range juntarPisadas(g.l) {
		if len(grupo) > 1 {
			it.pintarPisadas(g.gs, grupo)
			continue
		}
		x := &grupo[0]
		it.gs = g.gs[x.gs]
		it.pintarLetra(x.tr, x.m, x.modo, x.caja, it.limite())
	}
}

// juntarPisadas reparte las letras en grupos cuyas cajas no se tocan, cada uno en el orden de l.
func juntarPisadas(l []letraGuardada) [][]letraGuardada {
	padre := make([]int, len(l))
	orden := make([]int, len(l))
	for i := range l {
		padre[i], orden[i] = i, i
	}
	raiz := func(i int) int {
		for padre[i] != i {
			padre[i] = padre[padre[i]]
			i = padre[i]
		}
		return i
	}
	slices.SortFunc(orden, func(a, b int) int { return l[a].caja.X0 - l[b].caja.X0 })
	for k, i := range orden {
		for _, j := range orden[k+1:] {
			if l[j].caja.X0 >= l[i].caja.X1 {
				break
			}
			if l[i].caja.Y0 < l[j].caja.Y1 && l[j].caja.Y0 < l[i].caja.Y1 {
				if a, b := raiz(i), raiz(j); a != b {
					padre[max(a, b)] = min(a, b)
				}
			}
		}
	}
	var r [][]letraGuardada
	cual := make([]int, len(l))
	for i := range l {
		if p := raiz(i); p == i {
			cual[i] = len(r)
			r = append(r, []letraGuardada{l[i]})
		} else {
			r[cual[p]] = append(r[cual[p]], l[i])
		}
	}
	return r
}

// pintarPisadas pinta letras que se pisan.
func (it *Interprete) pintarPisadas(gs []Estado, l []letraGuardada) {
	type capa struct {
		gs    int
		trazo bool
		cov   *Cobertura
	}
	var capas []capa
	for i := range l {
		x := &l[i]
		it.gs = gs[x.gs]
		lim := it.limite()
		if x.caja.Interseca(lim).Vacio() {
			continue
		}
		covR, covT := it.coberturasLetra(x.tr, x.m, x.modo, lim)
		if covR != nil && covT != nil {
			quitar(covR, covT)
		}
		if n := len(capas); n == 0 || capas[n-1].gs != x.gs {
			// Una capa ocupa lo que todas las letras que quedan con su pintura.
			var caja IRect
			for j := i; j < len(l) && l[j].gs == x.gs; j++ {
				if j == i {
					caja = l[j].caja
				} else {
					c := l[j].caja
					caja = IRect{min(caja.X0, c.X0), min(caja.Y0, c.Y0), max(caja.X1, c.X1), max(caja.Y1, c.Y1)}
				}
			}
			caja = caja.Interseca(lim)
			for _, trazo := range []bool{false, true} {
				capas = append(capas, capa{x.gs, trazo, &Cobertura{R: caja, A: make([]float32, caja.W()*caja.H())}})
			}
		}
		for k := range capas {
			// La forma de la letra es la suma de las dos, que ya no se pisan.
			taparCon(capas[k].cov, covR, covT)
		}
		n := len(capas)
		sumarCobertura(capas[n-2].cov, covR)
		sumarCobertura(capas[n-1].cov, covT)
	}
	for _, c := range capas {
		it.gs = gs[c.gs]
		if c.trazo {
			it.pintar(it.conRecorte(c.cov), &it.gs.Trazo, it.gs.AlfaT)
		} else {
			it.pintar(it.conRecorte(c.cov), &it.gs.Relleno, it.gs.AlfaR)
		}
	}
}

// taparCon quita de a lo que cubre una letra de relleno b y trazo c, que no se pisan: a·(1-b-c).
func taparCon(a, b, c *Cobertura) {
	switch {
	case b == nil && c == nil:
	case c == nil:
		quitar(a, b)
	case b == nil:
		quitar(a, c)
	default:
		r := a.R.Interseca(IRect{min(b.R.X0, c.R.X0), min(b.R.Y0, c.R.Y0), max(b.R.X1, c.R.X1), max(b.R.Y1, c.R.Y1)})
		for y := r.Y0; y < r.Y1; y++ {
			for x := r.X0; x < r.X1; x++ {
				if v := &a.A[(y-a.R.Y0)*a.R.W()+x-a.R.X0]; *v != 0 {
					*v *= 1 - min(b.en(x, y)+c.en(x, y), 1)
				}
			}
		}
	}
}

func (c *Cobertura) en(x, y int) float32 {
	if x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
		return 0
	}
	return min(c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0], 1)
}

func sumarCobertura(a, b *Cobertura) {
	if b == nil {
		return
	}
	r := a.R.Interseca(b.R)
	for y := r.Y0; y < r.Y1; y++ {
		fa := a.A[(y-a.R.Y0)*a.R.W()+(r.X0-a.R.X0):][:r.W()]
		fb := b.A[(y-b.R.Y0)*b.R.W()+(r.X0-b.R.X0):]
		for x := range fa {
			fa[x] = min(fa[x]+min(fb[x], 1), 1)
		}
	}
}

// coberturasLetra: lo que cubren el relleno y el trazo de una letra (nil: nada).
func (it *Interprete) coberturasLetra(tr *Trazado, m Matriz, modo int, lim IRect) (relleno, trazo *Cobertura) {
	if modo != 1 && modo != 5 {
		l := it.lineas.Reiniciar()
		LineasRelleno(tr.Aplanar(m, tolGlifo(m)), l)
		relleno = Rasterizar(l, lim, false)
	}
	if modo%4 != 0 {
		trazo = it.trazoLetra(tr, m, lim)
	}
	return relleno, trazo
}
