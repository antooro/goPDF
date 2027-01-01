package render

import "math"

// Contorno de un trazo. Va por los dos lados de la línea, de unión en unión, y en el lado de dentro de cada esquina por donde
// se cruzan los dos bordes: así ningún trozo cuenta dos veces, que en los píxeles que el trazo tapa solo en parte se notaría.

// tolArco: lo que se aparta de su círculo un arco de una unión o un remate, en píxeles.
const tolArco = 0.04

// pisaMinimo: área, en píxeles, que se pueden pisar dos tramos en una esquina sin que se note.
const pisaMinimo = 0.1

// giroCurva: lo que giran como mucho los tramos seguidos de una curva para una pluma ancha; cosCurva es el coseno de algo más,
// y un giro menor se tiene por parte de una curva.
const (
	giroCurva = 0.3
	cosCurva  = 0.95
)

// bordeTrazo es por dónde va uno de los lados del contorno.
type bordeTrazo struct {
	x, y float64 // en píxeles
	come float64 // cuánto del principio del tramo actual se ha quedado la esquina de antes, por este lado
	// Si fuera, desde (fx, fy) va por encima, o por debajo, de las filas que se ven, y aún no se ha puesto (ver soltar).
	fuera  bool
	fx, fy float64
}

// plumaTrazo hace los contornos de un trazo: radio hw en el espacio del trazado, que m lleva a píxeles.
type plumaTrazo struct {
	l       *Lineas
	m       Matriz
	hw, esc float64
	join    int
	pisado  float64 // píxeles que quizá se pisan en las esquinas
	// Largo del tramo de antes y del de después de la esquina si ahí acaba la línea; si sigue, infinito.
	cabo0, cabo1 float64
	inglete      float64
	cuerdas      float64 // por media vuelta, como mucho
	recorta      bool    // y vy0, vy1: ver Estilo
	vy0, vy1     float64
	alReves      bool // para que en píxeles el área salga siempre positiva, como en poligono
}

func nuevaPluma(l *Lineas, m Matriz, hw, esc float64, e *Estilo) plumaTrazo {
	return plumaTrazo{l: l, m: m, hw: hw, esc: esc, join: e.Join, inglete: e.Inglete, cuerdas: e.cuerdas(), alReves: m.Det() < 0, recorta: e.recorta, vy0: e.vy0, vy1: e.vy1}
}

// recta añade el lado del contorno de (x0, y0) a (x1, y1), en píxeles.
func (p *plumaTrazo) recta(x0, y0, x1, y1 float64) {
	if p.alReves {
		p.l.Add(x1, y1, x0, y0)
	} else {
		p.l.Add(x0, y0, x1, y1)
	}
}

// hasta lleva el lado derecho (que va con la línea) o el izquierdo (que vuelve) al punto (x, y) del espacio del trazado.
func (p *plumaTrazo) hasta(b *bordeTrazo, izquierdo bool, x, y float64) {
	x, y = p.m.Aplicar(x, y)
	if p.recorta && (y < p.vy0 && b.y < p.vy0 || y > p.vy1 && b.y > p.vy1) {
		p.l.resumir(b.y, y)
		if !b.fuera {
			b.fuera, b.fx, b.fy = true, b.x, b.y
		}
		b.x, b.y = x, y
		return
	}
	p.soltar(b, izquierdo)
	if izquierdo {
		p.recta(x, y, b.x, b.y)
	} else {
		p.recta(b.x, b.y, x, y)
	}
	b.x, b.y = x, y
}

// soltar pone lo que b lleva fuera de las filas que se ven como una sola recta: no las toca, y da las mismas vueltas que el
// borde a lo que tiene debajo, que es lo que cuenta quien mida de arriba abajo (ver corregirSolapes).
func (p *plumaTrazo) soltar(b *bordeTrazo, izquierdo bool) {
	if !b.fuera {
		return
	}
	b.fuera = false
	p.l.resumidos--
	p.l.altoResumido -= math.Abs(b.y - b.fy)
	if izquierdo {
		p.recta(b.x, b.y, b.fx, b.fy)
	} else {
		p.recta(b.fx, b.fy, b.x, b.y)
	}
}

// arco lleva un lado desde c+(ax, ay) hasta c+(bx, by) girando ang (con signo) alrededor de c.
func (p *plumaTrazo) arco(b *bordeTrazo, izquierdo bool, cx, cy, ax, ay, bx, by, ang float64) {
	n := pasosArco(math.Abs(ang), p.hw*p.esc, p.cuerdas)
	if n > 1 {
		// Los puntos, algo hacia fuera: las cuerdas encierran lo mismo que el arco.
		s, c := math.Sincos(ang / float64(n))
		k := math.Sqrt(ang / float64(n) / s)
		for range n - 1 {
			ax, ay = ax*c-ay*s, ax*s+ay*c
			p.hasta(b, izquierdo, cx+ax*k, cy+ay*k)
		}
	}
	p.hasta(b, izquierdo, cx+bx, cy+by)
}

// Cuerdas de un arco de media vuelta. Solo se llega a ellas con plumas de miles de píxeles; si además hay muchas esquinas o
// remates, menos, para que entre todas no pasen de maxCuerdas.
const (
	maxCuerdasArco = 4096
	minCuerdasArco = 256
	maxCuerdas     = 1 << 22
)

// repartirCuerdas mira cuántas esquinas y puntas hay en ps.
func (e *Estilo) repartirCuerdas(ps []Polilinea) {
	n := 0
	for _, p := range ps {
		n += len(p.P)/2 + 2
	}
	e.puntas = n
}

func (e *Estilo) cuerdas() float64 {
	return min(maxCuerdasArco, max(minCuerdasArco, maxCuerdas/float64(max(e.puntas, 1))))
}

// plumaDisparate: píxeles de radio a partir de los que la curva del borde no se afina: una página no abarca ni una milésima.
const plumaDisparate = 1 << 20

// pasosArco: en cuántas cuerdas se parte un arco de ang radianes y rd píxeles de radio, si a media vuelta le tocan tope como
// mucho.
func pasosArco(ang, rd, tope float64) int {
	paso := math.Pi / 4
	if rd > tolArco*4 {
		paso = min(paso, 2*math.Sqrt(2*tolArco/rd))
	}
	// El tope es de cuerdas por media vuelta, y no por arco: una curva enorme tiene miles de esquinas, cada una con el suyo.
	if rd > plumaDisparate {
		tope = min(tope, 64)
	}
	paso = max(paso, math.Pi/tope)
	return int(min(math.Ceil(ang/paso-1e-9), 2*tope))
}

// circulo añade el círculo entero de centro (cx, cy).
func (p *plumaTrazo) circulo(cx, cy float64) {
	var b bordeTrazo
	b.x, b.y = p.m.Aplicar(cx+p.hw, cy)
	p.arco(&b, false, cx, cy, p.hw, 0, p.hw, 0, 2*math.Pi)
	p.soltar(&b, false)
}

// esquina une en (x, y) el tramo de dirección (d0x, d0y) y largo l0 con el de (d1x, d1y) y largo l1. Deja los dos lados al
// principio del segundo.
func (p *plumaTrazo) esquina(der, izq *bordeTrazo, x, y, d0x, d0y, l0, d1x, d1y, l1 float64) {
	hw := p.hw
	cruz, punto := d0x*d1y-d0y*d1x, d0x*d1x+d0y*d1y
	if math.Abs(cruz) < 1e-12 && punto > 0 {
		der.come, izq.come = max(0, der.come-l0), max(0, izq.come-l0)
		return
	}
	if punto > cosCurva && (l0 < tramoPunta*l1 || l1 < tramoPunta*l0) {
		// La punta de una curva (ver aplanarParaPluma): manda la dirección del tramo cortísimo, y los bordes van derechos de su
		// escuadra a la siguiente. Salvo que el otro tramo gire tanto que por dentro vuelva hacia atrás.
		nx, ny, largo := d0x, d0y, l1
		if l1 < l0 {
			nx, ny, largo = d1x, d1y, l0-max(der.come, izq.come)
		}
		if 2*hw*math.Abs(cruz) < largo {
			p.hasta(der, false, x+ny*hw, y-nx*hw)
			p.hasta(izq, true, x-ny*hw, y+nx*hw)
			der.come, izq.come = 0, 0
			if l0 < l1 {
				der.come, izq.come = hw*math.Abs(cruz), hw*math.Abs(cruz)
			}
			return
		}
	}
	// Fuera queda el lado derecho si gira a la izquierda.
	fuera, dentro, fueraIzq := der, izq, false
	s := hw
	if cruz < 0 {
		fuera, dentro, fueraIzq = izq, der, true
		s = -hw
	}
	n0x, n0y, n1x, n1y := d0y*s, -d0x*s, d1y*s, -d1x*s // hacia fuera
	cos := math.Sqrt(max(0, (1+punto)/2))              // del medio giro
	// La bisectriz, que llega a donde se cruzan los bordes: por fuera (el inglete) y, al otro lado, por dentro.
	bx, by, cruce := 0.0, 0.0, cos > 1e-9
	if cruce {
		k := 1 / (2 * cos * cos)
		bx, by = (n0x+n1x)*k, (n0y+n1y)*k
	}
	switch {
	case cruce && ((1/cos-1)*hw*p.esc < tolArco/2 || p.join == 0 && 1/cos <= p.inglete):
		p.hasta(fuera, fueraIzq, x+bx, y+by)
	case p.join == 1:
		p.hasta(fuera, fueraIzq, x+n0x, y+n0y)
		p.arco(fuera, fueraIzq, x, y, n0x, n0y, n1x, n1y, math.Atan2(cruz, punto))
	default:
		p.hasta(fuera, fueraIzq, x+n0x, y+n0y)
		p.hasta(fuera, fueraIzq, x+n1x, y+n1y)
	}
	fuera.come = 0
	// Por dentro, si los dos tramos llegan al cruce y la punta de cada uno no asoma más allá del otro. Si no, por el vértice: lo
	// que se pisen cuenta dos veces.
	t := math.Inf(1)
	if cruce {
		t = hw * math.Sqrt(max(0, (1-punto)/2)) / cos
	}
	margen := 0.0
	if punto > cosCurva {
		margen = 0.5 / p.esc // en una curva aplanada, tramos de largos distintos; lo que asoma lo tapan los demás
	}
	if t+dentro.come <= l0 && t <= l1 && hw*math.Abs(cruz) <= min(l0, l1)*(1+1e-6)+margen {
		p.hasta(dentro, !fueraIzq, x-bx, y-by)
		dentro.come = t
	} else {
		// Lo que se pisan, por lo alto: en la punta de la línea, nada más allá de ella.
		if p.pisado += min(t, 2*p.cabo0, 2*p.cabo1) * hw * p.esc * p.esc; p.pisado > pisaMinimo {
			p.l.pisa = true
		}
		p.hasta(dentro, !fueraIzq, x-n0x, y-n0y)
		p.hasta(dentro, !fueraIzq, x, y)
		p.hasta(dentro, !fueraIzq, x-n1x, y-n1y)
		if punto > cosCurva {
			// Es una curva más cerrada que la pluma: lo que barre por dentro también se pinta.
			p.hasta(dentro, !fueraIzq, x-n0x, y-n0y)
			p.hasta(dentro, !fueraIzq, x, y)
			p.hasta(dentro, !fueraIzq, x-n1x, y-n1y)
		}
		dentro.come = 0
	}
}

// linea traza pts, dos puntos o más y sin repetidos seguidos.
func (p *plumaTrazo) linea(pts []float64, cerrada bool, remate int) {
	n := len(pts) / 2
	hw := p.hw
	if cerrada && n == 2 {
		// Ida y vuelta: la misma línea dos veces, y en las puntas, uniones que dan la vuelta entera.
		cerrada = false
		if remate = 0; p.join == 1 {
			remate = 1
		}
	}
	tramo := func(k int) (dx, dy, largo float64) {
		j := k + 1
		if j == n {
			j = 0
		}
		dx, dy = pts[2*j]-pts[2*k], pts[2*j+1]-pts[2*k+1]
		largo = math.Hypot(dx, dy)
		return dx / largo, dy / largo, largo
	}
	var der, izq bordeTrazo
	d0x, d0y, l0 := tramo(0)
	x, y := pts[0], pts[1]
	p.cabo0, p.cabo1 = math.Inf(1), math.Inf(1)
	if cerrada {
		// Se empieza en medio del primer tramo.
		fx, fy, fl := d0x, d0y, l0/2
		x, y = x+d0x*fl, y+d0y*fl
		der.x, der.y = p.m.Aplicar(x+d0y*hw, y-d0x*hw)
		izq.x, izq.y = p.m.Aplicar(x-d0y*hw, y+d0x*hw)
		l0 = fl
		for k := 1; k <= n; k++ {
			d1x, d1y, l1 := fx, fy, fl
			i := k
			if k == n {
				i = 0
			} else {
				d1x, d1y, l1 = tramo(k)
			}
			p.esquina(&der, &izq, pts[2*i], pts[2*i+1], d0x, d0y, l0, d1x, d1y, l1)
			d0x, d0y, l0 = d1x, d1y, l1
		}
		p.hasta(&der, false, x+d0y*hw, y-d0x*hw)
		p.hasta(&izq, true, x-d0y*hw, y+d0x*hw)
		p.soltar(&der, false)
		p.soltar(&izq, true)
		return
	}
	// Tan fino, del semicírculo solo cuenta su área: un rectángulo que mide lo mismo.
	sale := 0.0
	redondo := false
	switch remate {
	case 1:
		if redondo = hw*p.esc >= 0.25; !redondo {
			sale = hw * math.Pi / 4
		}
	case 2:
		sale = hw
	}
	ax, ay := x-d0x*sale, y-d0y*sale
	der.x, der.y = p.m.Aplicar(ax+d0y*hw, ay-d0x*hw)
	izq.x, izq.y = p.m.Aplicar(ax-d0y*hw, ay+d0x*hw)
	if punta := izq; redondo {
		p.arco(&punta, false, x, y, -d0y*hw, d0x*hw, d0y*hw, -d0x*hw, math.Pi)
		p.soltar(&punta, false)
	} else {
		p.recta(izq.x, izq.y, der.x, der.y)
	}
	for k := 1; k < n-1; k++ {
		d1x, d1y, l1 := tramo(k)
		if p.cabo0, p.cabo1 = math.Inf(1), math.Inf(1); k == 1 {
			p.cabo0 = l0
		}
		if k == n-2 {
			p.cabo1 = l1
		}
		p.esquina(&der, &izq, pts[2*k], pts[2*k+1], d0x, d0y, l0, d1x, d1y, l1)
		d0x, d0y, l0 = d1x, d1y, l1
	}
	x, y = pts[2*n-2], pts[2*n-1]
	bx, by := x+d0x*sale, y+d0y*sale
	p.hasta(&der, false, bx+d0y*hw, by-d0x*hw)
	p.hasta(&izq, true, bx-d0y*hw, by+d0x*hw)
	if redondo {
		p.arco(&der, false, x, y, d0y*hw, -d0x*hw, -d0y*hw, d0x*hw, math.Pi)
	} else {
		p.recta(der.x, der.y, izq.x, izq.y)
	}
	p.soltar(&der, false)
	p.soltar(&izq, true)
}

// giroPluma: cuánto pueden girar como mucho los tramos seguidos de una curva aplanada para una pluma de rd píxeles de radio:
// los bordes van a rd de la línea, y lo que gira ella los mueve. 0 si es tan fina que da igual.
func giroPluma(rd float64, guiones bool) (giro float64) {
	if !(rd > 0.5) {
		return 0
	}
	giro = min(giroCurva, math.Sqrt(8*tolArco/rd))
	if guiones {
		giro = min(giro, 0.5/rd) // cada guion acaba a escuadra con la curva
	}
	switch {
	case rd > plumaDisparate:
		return giroCurva
	case rd > plumaEnorme:
		return max(giro, 1e-2) // su borde queda a muchas páginas de la línea: aun así va a menos de media décima por cada mil
	}
	return max(giro, 1e-3)
}

// tangentePunta: qué parte de la curva (en t) es el primer tramo y el último.
const tangentePunta = 1e-4

// tramoPunta: por debajo de esta parte del siguiente, un tramo es de esos.
const tramoPunta = 1e-2

// aplanarParaPluma es aplanarCubica sin que dos tramos seguidos giren más de giro, y con un tramo cortísimo en cada punta con
// la dirección exacta de la curva, que es la del remate y con la que se mide el ángulo de la unión.
func aplanarParaPluma(cur []float64, x0, y0, x1, y1, x2, y2, x3, y3, tol, giro float64) []float64 {
	if (x1 == x0 && y1 == y0 || x1 == x3 && y1 == y3) && (x2 == x3 && y2 == y3 || x2 == x0 && y2 == y0) {
		return append(cur, x3, y3)
	}
	ax, ay, bx, by, cx, cy := x1-x0, y1-y0, x2-x1, y2-y1, x3-x2, y3-y2
	n := math.Sqrt(6 * math.Hypot(max(math.Abs(bx-ax), math.Abs(cx-bx)), max(math.Abs(by-ay), math.Abs(cy-by))) / (8 * tol))
	n = math.Ceil(max(1, min(n, 1000)))
	// Dirección de la curva en t; en los extremos, si el punto de control está en ellos, hacia el siguiente.
	dir := func(t float64) (dx, dy float64) {
		u := 1 - t
		dx, dy = u*u*ax+2*u*t*bx+t*t*cx, u*u*ay+2*u*t*by+t*t*cy
		if dx == 0 && dy == 0 {
			switch t {
			case 0:
				if dx, dy = bx, by; dx == 0 && dy == 0 {
					dx, dy = cx, cy
				}
			case 1:
				if dx, dy = bx, by; dx == 0 && dy == 0 {
					dx, dy = ax, ay
				}
			}
		}
		return dx, dy
	}
	// En las puntas, menos: el tramo acaba a escuadra con su cuerda y no con la curva, y sobresaldría del remate.
	s, sp := math.Sin(min(giro, 1)), math.Sin(min(giro, 1)/8)
	// Cada punto va hacia fuera (ver aplanarCubica) según el menor de sus dos tramos: con el del largo, un tramo cortísimo al
	// lado, de los que hay donde la curva dobla mucho, cambiaría de dirección.
	punto := func(t, dt float64) {
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		e, f := u*dt*dt/2, t*dt*dt/2
		cur = append(cur, a*x0+b*x1+c*x2+d*x3-e*(bx-ax)-f*(cx-bx), a*y0+b*y1+c*y2+d*y3-e*(by-ay)-f*(cy-by))
	}
	tp, dp := 0.0, 0.0 // el último punto, aún sin poner
	en := func(t float64) (x, y float64) {
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		return a*x0 + b*x1 + c*x2 + d*x3, a*y0 + b*y1 + c*y2 + d*y3
	}
	largo := func(ta, tb float64) (l float64) {
		x, y := en(ta)
		for k := 1.0; k <= 8; k++ {
			nx, ny := en(ta + (tb-ta)*k/8)
			l += math.Hypot(nx-x, ny-y)
			x, y = nx, ny
		}
		return l
	}
	// pico: la curva da la vuelta en menos de lo que se ve. Que el giro sea continuo o no depende ya del redondeo de las
	// coordenadas: es una esquina, y no el medio círculo que barrería la pluma al girar ahí.
	pico := func(ta, tb, ux, uy, vx, vy float64) {
		a, b := ta, tb
		for range 40 { // donde va más despacio está la punta
			m1, m2 := a+(b-a)/3, b-(b-a)/3
			ax, ay := dir(m1)
			bx, by := dir(m2)
			if ax*ax+ay*ay < bx*bx+by*by {
				b = m2
			} else {
				a = m1
			}
		}
		x, y := en((a + b) / 2)
		// Llega y se va por el mismo sitio: la vuelta es entera y no lleva inglete.
		lu, lv := math.Hypot(ux, uy), math.Hypot(vx, vy)
		dx, dy := ux/lu-vx/lv, uy/lu-vy/lv
		e := 1e-3 * tol / math.Hypot(dx, dy)
		cur = append(cur, x-dx*e, y-dy*e, x, y, x-dx*e, y-dy*e)
		tp = 0 // los puntos de ta y tb caen tan cerca de la punta que la recta hasta ella iría en cualquier dirección
	}
	var partir func(ta, tb, ux, uy, vx, vy float64, prof int)
	partir = func(ta, tb, ux, uy, vx, vy float64, prof int) {
		if prof < 16 {
			s := s
			if ta == 0 || tb == 1 {
				s = sp
			}
			if c, p := ux*vy-uy*vx, ux*vx+uy*vy; p < 0 || c*c > s*s*(c*c+p*p) {
				if p < -0.95*math.Sqrt(c*c+p*p) && largo(ta, tb) < 0.02*tol {
					pico(ta, tb, ux, uy, vx, vy)
					return
				}
				tm := (ta + tb) / 2
				mx, my := dir(tm)
				if mx == 0 && my == 0 { // un pico justo ahí
					tm += (tb - ta) / 64
					mx, my = dir(tm)
				}
				partir(ta, tm, ux, uy, mx, my, prof+1)
				partir(tm, tb, mx, my, vx, vy, prof+1)
				return
			}
		}
		if tp > 0 {
			punto(tp, min(dp, tb-ta))
		}
		tp, dp = tb, tb-ta
	}
	ta := 0.0
	ux, uy := dir(0)
	cur = append(cur, x0+ux*tangentePunta, y0+uy*tangentePunta)
	for k := 1.0; k <= n; k++ {
		tb := k / n
		vx, vy := dir(tb)
		if vx == 0 && vy == 0 && k < n {
			tb += 1 / (64 * n)
			vx, vy = dir(tb)
		}
		partir(ta, tb, ux, uy, vx, vy, 0)
		ta, ux, uy = tb, vx, vy
	}
	return append(cur, x3-ux*tangentePunta, y3-uy*tangentePunta, x3, y3)
}

// bordeLejos dice si todo lo visible queda por dentro del círculo que la pluma, de radio hw, dibuja alrededor de cada punto del
// trazado: del contorno solo se ven entonces las escuadras de las puntas y las esquinas, y no hace falta que las curvas vayan
// tan finas como pide el borde.
func (t *Trazado) bordeLejos(ctm Matriz, hw, esc float64, lim IRect) bool {
	if hw*esc < float64(max(lim.W(), lim.H())) || len(t.P) < 2 {
		return false
	}
	inv, ok := ctm.Inversa()
	if !ok {
		return false
	}
	v := Rect{float64(lim.X0), float64(lim.Y0), float64(lim.X1), float64(lim.Y1)}.Transformar(inv)
	c := Rect{t.P[0], t.P[1], t.P[0], t.P[1]}
	for i := 0; i+1 < len(t.P); i += 2 {
		c.X0, c.X1 = min(c.X0, t.P[i]), max(c.X1, t.P[i])
		c.Y0, c.Y1 = min(c.Y0, t.P[i+1]), max(c.Y1, t.P[i+1])
	}
	// De la esquina más lejana de una caja a la de la otra. Las cuerdas de un giro de giroCurva pasan algo por dentro del arco.
	return math.Hypot(max(v.X1-c.X0, c.X1-v.X0), max(v.Y1-c.Y0, c.Y1-v.Y0)) < 0.95*hw
}
