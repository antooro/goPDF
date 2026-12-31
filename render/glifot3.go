package render

import "math"

// contornoT3 da el contorno de un glifo Type 3 que solo es eso, un trazado relleno del color del texto, o nil si hace
// cualquier otra cosa; y si se rellena con la regla par-impar. Así se dibuja sin leer su contenido cada vez que sale: con la
// regla normal, como los de las demás fuentes.
func (f *Tipo) contornoT3(code int, b []byte) (tr *Trazado, par bool) {
	if code < 0 || code > 255 {
		return nil, false
	}
	if g := f.rapidos[code].Load(); g != nil {
		return g.g.tr, g.g.par
	}
	tr, par = leerContornoT3(b)
	f.rapidos[code].Store(&glifoRapido{code, &glifo{tr: tr, par: par}})
	return tr, par
}

const maxContornoT3 = 64 << 10

func leerContornoT3(b []byte) (tr *Trazado, par bool) {
	if len(b) > maxContornoT3 {
		return nil, false
	}
	tr = &Trazado{}
	var v [6]float64
	n, m := 0, Identidad
	conD1, relleno, abiertos := false, false, 0
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == 0 || c == '\f':
			i++
			continue
		case c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.':
			x, j := leerNumeroRapido(b, i)
			if j <= i || n == len(v) || math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, false
			}
			v[n], i = x, j
			n++
			continue
		}
		j := i
		for j < len(b) && (b[j] >= 'a' && b[j] <= 'z' || b[j] >= 'A' && b[j] <= 'Z' || b[j] == '*' || j > i && b[j] >= '0' && b[j] <= '9') {
			j++
		}
		op := string(b[i:j])
		i = j
		pide := 0
		switch op {
		case "d1", "c", "cm":
			pide = 6
		case "m", "l":
			pide = 2
		case "v", "y", "re":
			pide = 4
		case "h", "f", "F", "f*", "q", "Q":
		default:
			return nil, false
		}
		// d1 va lo primero, y tras rellenar ya no se pinta nada más.
		if n != pide || conD1 == (op == "d1") || relleno && op != "Q" {
			return nil, false
		}
		if !tr.hay && (op == "l" || op == "c" || op == "v" || op == "y") {
			return nil, false // sin punto actual no hay línea
		}
		n = 0
		punto := func(k int) (float64, float64) { return m.Aplicar(v[k], v[k+1]) }
		switch op {
		case "d1":
			conD1 = true
		case "q":
			if abiertos++; !tr.Vacio() {
				return nil, false
			}
		case "Q":
			// Antes de rellenar desharía el cm.
			if abiertos--; abiertos < 0 || !relleno {
				return nil, false
			}
		case "cm":
			if !tr.Vacio() {
				return nil, false
			}
			m = Matriz(v).Mul(m)
		case "m":
			tr.Mover(punto(0))
		case "l":
			tr.Linea(punto(0))
		case "c", "v", "y":
			x1, y1 := punto(0)
			x2, y2 := punto(2)
			switch op {
			case "c":
				x3, y3 := punto(4)
				tr.Curva(x1, y1, x2, y2, x3, y3)
			case "v":
				x0, y0, _ := tr.Actual()
				tr.Curva(x0, y0, x1, y1, x2, y2)
			case "y":
				tr.Curva(x1, y1, x2, y2, x2, y2)
			}
		case "h":
			tr.Cerrar()
		case "re":
			if m[1] != 0 || m[2] != 0 {
				return nil, false
			}
			x, y := punto(0)
			tr.Rect(x, y, v[2]*m[0], v[3]*m[3])
		case "f", "F", "f*":
			relleno, par = true, op == "f*"
		}
	}
	if !relleno || n != 0 || !m.Finita() {
		return nil, false
	}
	return tr, par
}

// contornoParImpar es ejecutar en it el contenido del que se sacó tr. de es quien lo muestra, que presta su memoria.
func (it *Interprete) contornoParImpar(tr *Trazado, de *Interprete) {
	it.colorFijo = true // d1
	it.tr.bufP, it.tr.bufOut, de.tr.bufP, de.tr.bufOut = de.tr.bufP, de.tr.bufOut, nil, nil
	it.lineas, de.lineas = de.lineas, it.lineas
	it.tr.Ops, it.tr.P, it.tr.hay = tr.Ops, tr.P, tr.hay
	it.operador([]byte("f*"), nil)
	it.vaciarPend()
	it.vaciarColaPropia()
	it.lineas, de.lineas = de.lineas, it.lineas
	de.tr.bufP, de.tr.bufOut = it.tr.bufP, it.tr.bufOut
}
