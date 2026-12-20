package render

import (
	"math"
	"runtime"
	"sync"
)

const (
	opMover uint8 = iota
	opLinea
	opCurva
	opCerrar
	opNada = 255 // ninguna orden (ver Trazado.ultima)
)

// Trazado en espacio de usuario.
type Trazado struct {
	Ops []uint8
	P   []float64
	// punto actual y comienzo del subtrazado
	cx, cy, sx, sy float64
	hay            bool
	// Para interpretar por trozos (ver interpar.go). pre: 1 + la última orden de un trazado que viene de
	// antes de Ops (de trozos anteriores; 0 si no hay). quitarPre: el primer Mover de Ops sustituye al Mover
	// con el que acaba lo de antes. ligero: solo se lleva la cola (punto actual, comienzo del subtrazado,
	// última orden, si hay alguna) sin guardar la geometría; nl y ultL son entonces las órdenes y la última.
	pre       uint8
	quitarPre bool
	ligero    bool
	nl        int
	ultL      uint8
	// Memoria que Aplanar reutiliza: su resultado vale hasta la siguiente llamada.
	bufP   []float64
	bufOut []Polilinea
	// Lo mismo por trozo, para aplanar en paralelo los trazados enormes.
	bufPPar [][]float64
}

func (t *Trazado) Reset() {
	t.Ops = t.Ops[:0]
	t.P = t.P[:0]
	t.hay = false
	t.pre = 0
	t.quitarPre = false
	t.nl = 0
}

// Vacio: no hay órdenes en Ops (lo que venga de antes, pre, no cuenta).
func (t *Trazado) Vacio() bool {
	if t.ligero {
		return t.nl == 0
	}
	return len(t.Ops) == 0
}

// ultima es la última orden del trazado, contando lo de antes.
func (t *Trazado) ultima() uint8 {
	if t.ligero {
		if t.nl > 0 {
			return t.ultL
		}
	} else if n := len(t.Ops); n > 0 {
		return t.Ops[n-1]
	}
	return t.pre - 1 // opNada si no hay nada antes
}

func (t *Trazado) Mover(x, y float64) {
	// Un moveto tras otro sustituye al anterior.
	if t.ligero {
		if t.ultima() != opMover {
			t.nl++
			t.ultL = opMover
		}
	} else if n := len(t.Ops); n > 0 && t.Ops[n-1] == opMover {
		t.P[len(t.P)-2], t.P[len(t.P)-1] = x, y
	} else {
		if n == 0 && t.pre == opMover+1 {
			t.quitarPre = true
		}
		t.Ops = append(t.Ops, opMover)
		t.P = append(t.P, x, y)
	}
	t.cx, t.cy, t.sx, t.sy = x, y, x, y
	t.hay = true
}

func (t *Trazado) Linea(x, y float64) {
	if !t.hay {
		t.Mover(x, y)
		return
	}
	if t.ligero {
		t.nl++
		t.ultL = opLinea
	} else {
		t.Ops = append(t.Ops, opLinea)
		t.P = append(t.P, x, y)
	}
	t.cx, t.cy = x, y
}

func (t *Trazado) Curva(x1, y1, x2, y2, x3, y3 float64) {
	if !t.hay {
		t.Mover(x1, y1)
	}
	if t.ligero {
		t.nl++
		t.ultL = opCurva
	} else {
		t.Ops = append(t.Ops, opCurva)
		t.P = append(t.P, x1, y1, x2, y2, x3, y3)
	}
	t.cx, t.cy = x3, y3
}

func (t *Trazado) Cerrar() {
	if !t.hay || t.ultima() == opCerrar {
		return
	}
	if t.ligero {
		t.nl++
		t.ultL = opCerrar
	} else {
		t.Ops = append(t.Ops, opCerrar)
	}
	t.cx, t.cy = t.sx, t.sy
}

func (t *Trazado) Rect(x, y, w, h float64) {
	t.Mover(x, y)
	t.Linea(x+w, y)
	t.Linea(x+w, y+h)
	t.Linea(x, y+h)
	t.Cerrar()
}

func (t *Trazado) Actual() (float64, float64, bool) { return t.cx, t.cy, t.hay }

// Polilinea es un subtrazado aplanado: puntos x y seguidos y si está cerrado.
type Polilinea struct {
	P       []float64
	Cerrada bool
}

// Aplanar convierte el trazado en polilíneas en el espacio que da m, con tolerancia tol (en ese espacio).
func (t *Trazado) Aplanar(m Matriz, tol float64) []Polilinea {
	if nh := runtime.NumCPU(); len(t.Ops) >= 1<<17 && nh > 1 {
		return t.aplanarParalelo(m, tol, nh)
	}
	out, buf := t.aplanarOps(t.Ops, t.P, m, tol, t.bufOut[:0], t.bufP[:0])
	t.bufP, t.bufOut = buf, out
	return out
}

// AplanarAparte es Aplanar sin la memoria del trazado: para trazados que comparten varios hilos (glifos).
func (t *Trazado) AplanarAparte(m Matriz, tol float64) []Polilinea {
	out, _ := t.aplanarOps(t.Ops, t.P, m, tol, nil, nil)
	return out
}

// aplanarParalelo corta los operadores en trozos que empiezan en un mover (cada uno empieza su propio
// subtrazado sin nada de antes), los aplana a la vez y junta las polilíneas en orden: lo mismo que en
// secuencia.
func (t *Trazado) aplanarParalelo(m Matriz, tol float64, nh int) []Polilinea {
	cortes, usa := t.tramos(nh)
	nt := len(cortes) - 1
	var wg sync.WaitGroup
	for len(t.bufPPar) < nt {
		t.bufPPar = append(t.bufPPar, nil)
	}
	outs := make([][]Polilinea, nt)
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			outs[c], t.bufPPar[c] = t.aplanarOps(t.Ops[cortes[c]:cortes[c+1]], t.P[usa[c]:usa[c+1]], m, tol, nil, t.bufPPar[c][:0])
		}(c)
	}
	wg.Wait()
	total := 0
	for _, o := range outs {
		total += len(o)
	}
	out := t.bufOut[:0]
	if cap(out) < total {
		out = make([]Polilinea, 0, total)
	}
	for _, o := range outs {
		out = append(out, o...)
	}
	t.bufOut = out
	return out
}

// tramos reparte los operadores en hasta nh tramos seguidos que empiezan en un moveto (cada uno, subtrazados
// enteros): el tramo c son los operadores [cortes[c], cortes[c+1]) con los números P[usa[c]:usa[c+1]].
func (t *Trazado) tramos(nh int) (cortes, usa []int) {
	n := len(t.Ops)
	cortes = []int{0}
	for h := 1; h < nh; h++ {
		k := max(cortes[len(cortes)-1]+1, n*h/nh)
		for k < n && t.Ops[k] != opMover {
			k++
		}
		if k >= n {
			break
		}
		cortes = append(cortes, k)
	}
	cortes = append(cortes, n)
	nt := len(cortes) - 1
	// Cuántos números de P consume cada tramo.
	usa = make([]int, nt+1)
	var wg sync.WaitGroup
	for c := 0; c < nt; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			usa[c+1] = numerosOps(t.Ops[cortes[c]:cortes[c+1]])
		}(c)
	}
	wg.Wait()
	for c := 1; c <= nt; c++ {
		usa[c] += usa[c-1]
	}
	return cortes, usa
}

// numerosOps: cuántos números de P usan los operadores ops.
func numerosOps(ops []uint8) int {
	s := 0
	for _, op := range ops {
		switch op {
		case opMover, opLinea:
			s += 2
		case opCurva:
			s += 6
		}
	}
	return s
}

// aplanarOps aplana los operadores ops (con sus puntos P) en out y buf.
func (t *Trazado) aplanarOps(ops []uint8, P []float64, m Matriz, tol float64, out []Polilinea, buf []float64) ([]Polilinea, []float64) {
	// Todos los puntos van seguidos en buf; cada polilínea es un trozo. Si buf crece y cambia de sitio,
	// los trozos ya cerrados siguen apuntando a la copia vieja, que no cambia.
	ini := 0
	cerrar := func(c bool) {
		if len(buf)-ini >= 2 {
			out = append(out, Polilinea{P: buf[ini:len(buf):len(buf)], Cerrada: c})
		} else {
			buf = buf[:ini]
		}
		ini = len(buf)
	}
	i := 0
	var lx, ly float64
	for _, op := range ops {
		switch op {
		case opMover:
			cerrar(false)
			x, y := m.Aplicar(P[i], P[i+1])
			i += 2
			buf = append(buf, x, y)
			lx, ly = x, y
		case opLinea:
			x, y := m.Aplicar(P[i], P[i+1])
			i += 2
			buf = append(buf, x, y)
			lx, ly = x, y
		case opCurva:
			x1, y1 := m.Aplicar(P[i], P[i+1])
			x2, y2 := m.Aplicar(P[i+2], P[i+3])
			x3, y3 := m.Aplicar(P[i+4], P[i+5])
			i += 6
			buf = aplanarCubica(buf, lx, ly, x1, y1, x2, y2, x3, y3, tol)
			lx, ly = x3, y3
		case opCerrar:
			if len(buf)-ini >= 2 {
				sx, sy := buf[ini], buf[ini+1]
				cerrar(true)
				buf = append(buf, sx, sy)
				lx, ly = sx, sy
			}
		}
	}
	cerrar(false)
	return out, buf
}

func aplanarCubica(cur []float64, x0, y0, x1, y1, x2, y2, x3, y3, tol float64) []float64 {
	ddx := max(math.Abs(x0-2*x1+x2), math.Abs(x1-2*x2+x3))
	ddy := max(math.Abs(y0-2*y1+y2), math.Abs(y1-2*y2+y3))
	dd := math.Hypot(ddx, ddy)
	n := 1
	if dd > 0 {
		f := math.Sqrt(6 * dd / (8 * tol))
		if f > 1 {
			if f > 1000 {
				f = 1000
			}
			n = int(math.Ceil(f))
		}
	}
	if n == 1 {
		return append(cur, x3, y3)
	}
	dt := 1 / float64(n)
	for k := 1; k < n; k++ {
		t := float64(k) * dt
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		cur = append(cur, a*x0+b*x1+c*x2+d*x3, a*y0+b*y1+c*y2+d*y3)
	}
	return append(cur, x3, y3)
}

// LineasRelleno convierte polilíneas (ya en dispositivo) en segmentos para rellenar: cada subtrazado
// se cierra.
func LineasRelleno(ps []Polilinea, l *Lineas) {
	for _, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		for k := 0; k+1 < n; k++ {
			l.Add(p.P[2*k], p.P[2*k+1], p.P[2*k+2], p.P[2*k+3])
		}
		l.Add(p.P[2*n-2], p.P[2*n-1], p.P[0], p.P[1])
	}
}

// CajaUsuario devuelve la caja del trazado (con los puntos de control) transformada por m.
func (t *Trazado) Caja(m Matriz) Rect {
	r := Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for k := 0; k+1 < len(t.P); k += 2 {
		x, y := m.Aplicar(t.P[k], t.P[k+1])
		r.X0 = min(r.X0, x)
		r.X1 = max(r.X1, x)
		r.Y0 = min(r.Y0, y)
		r.Y1 = max(r.Y1, y)
	}
	return r
}
