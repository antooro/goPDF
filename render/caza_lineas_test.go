package render

import (
	"math"
	"math/rand"
	"testing"
)

// cobLineas da la cobertura (por filas, 60x60) de un trazo por los dos caminos que lo pintan: directo y por la cola.
func cobLineas(t *testing.T, tr *Trazado, m Matriz, e Estilo) []float64 {
	t.Helper()
	lim := IRect{0, 0, 60, 60}
	l := NuevasLineas()
	tinta := Trazar(tr, m, e, l, lim)
	it := &Interprete{}
	modo := it.modoTrazo(l, lim)
	a := make([]float64, 60*60)
	if cov := it.coberturaPisada(l, lim, modo); cov != nil {
		for y := cov.R.Y0; y < cov.R.Y1; y++ {
			for x := cov.R.X0; x < cov.R.X1; x++ {
				a[y*60+x] = float64(cov.A[(y-cov.R.Y0)*cov.R.W()+x-cov.R.X0]) * tinta
			}
		}
	}
	d := NuevoLienzo(lim)
	if d.encolarLineasT(l, lim, modo, Solida{0, 0, 0}, float32(tinta), false, nil) {
		d.vaciarCola()
		for i := range a {
			if v := float64(d.P[4*i+3]); math.Abs(v-a[i]) > 1e-3 {
				t.Fatalf("en %d,%d la cola da %.3f y directo %.3f", i%60, i/60, v, a[i])
			}
		}
	}
	return a
}

// exactaLineas mira en 16x16 puntos por píxel si caen dentro.
func exactaLineas(dentro func(x, y float64) bool) []float64 {
	const n = 16
	a := make([]float64, 60*60)
	for i := range a {
		s := 0
		for k := range n * n {
			if dentro(float64(i%60)+(float64(k%n)+0.5)/n, float64(i/60)+(float64(k/n)+0.5)/n) {
				s++
			}
		}
		a[i] = float64(s) / (n * n)
	}
	return a
}

func compararLineas(t *testing.T, nombre string, a, b []float64) {
	t.Helper()
	compararLineasTol(t, nombre, a, b, 0.09)
}

func compararLineasTol(t *testing.T, nombre string, a, b []float64, tol float64) {
	t.Helper()
	peor, k := 0.0, 0
	for i := range a {
		if d := math.Abs(a[i] - b[i]); d > peor {
			peor, k = d, i
		}
	}
	if peor > tol {
		t.Errorf("%s: en %d,%d da %.2f y debe ser %.2f", nombre, k%60, k/60, a[k], b[k])
	}
}

func caminoLineas(p ...float64) *Trazado {
	t := &Trazado{}
	t.Mover(p[0], p[1])
	for i := 2; i+1 < len(p); i += 2 {
		t.Linea(p[i], p[i+1])
	}
	return t
}

// La línea de ancho 0 mide un píxel en todas las direcciones aunque la matriz estire solo un eje.
func TestLineasPeloMatrizDesigual(t *testing.T) {
	m := Matriz{10, 0, 0, 0.5, 0, 0}
	a := cobLineas(t, caminoLineas(1, 20, 1, 100, 5, 100), m, Estilo{Inglete: 10})
	compararLineas(t, "pelo", a, exactaLineas(func(x, y float64) bool {
		return x > 9.5 && x < 10.5 && y > 10 && y < 50.5 || y > 49.5 && y < 50.5 && x > 9.5 && x < 50
	}))
	// Con guiones, que se miden en el espacio de usuario.
	a = cobLineas(t, caminoLineas(1, 20.5, 5, 20.5), m, Estilo{Inglete: 10, Guiones: []float64{1}})
	compararLineas(t, "pelo con guiones", a, exactaLineas(func(x, y float64) bool {
		return y > 9.75 && y < 10.75 && (x > 10 && x < 20 || x > 30 && x < 40)
	}))
}

// Lo que un trazo pisa dos veces se pinta una: ida y vuelta, esquinas, cruces y guiones que se tocan.
func TestLineasPisadas(t *testing.T) {
	banda := func(x0, x1, y0, y1 float64) []float64 {
		return exactaLineas(func(x, y float64) bool { return x > x0 && x < x1 && y > y0 && y < y1 })
	}
	quiero := banda(10, 50, 20.3, 20.7)
	e := Estilo{Ancho: 0.4, Inglete: 10}
	cerrada := caminoLineas(10, 20.5, 50, 20.5)
	cerrada.Cerrar()
	compararLineas(t, "m l h", cobLineas(t, cerrada, Identidad, e), quiero)
	compararLineas(t, "ida y vuelta", cobLineas(t, caminoLineas(10, 20.5, 50, 20.5, 10, 20.5), Identidad, e), quiero)
	plano := &Trazado{}
	plano.Rect(10, 20.5, 40, 0)
	compararLineas(t, "re de alto 0", cobLineas(t, plano, Identidad, e), quiero)
	g := Estilo{Ancho: 6, Inglete: 10, Cap: 2, Guiones: []float64{5, 3}}
	compararLineas(t, "guiones pegados", cobLineas(t, caminoLineas(10, 20.5, 47, 20.5), Identidad, g), banda(7, 50, 17.5, 23.5))
	g = Estilo{Ancho: 0.5, Inglete: 10, Guiones: []float64{5, 0}}
	compararLineas(t, "sin huecos", cobLineas(t, caminoLineas(10, 20.5, 50, 20.5), Identidad, g), banda(10, 50, 20.25, 20.75))
	g = Estilo{Ancho: 0.4, Inglete: 10, Guiones: []float64{5, 3}}
	compararLineas(t, "m l h con guiones", cobLineas(t, cerrada, Identidad, g), exactaLineas(func(x, y float64) bool {
		return y > 20.3 && y < 20.7 && x > 10 && x < 50 && (math.Mod(x-10, 8) < 5 || math.Mod(90-x, 8) < 5)
	}))
	cruz := caminoLineas(10, 30.5, 50, 30.5)
	cruz.Mover(30.5, 10)
	cruz.Linea(30.5, 50)
	compararLineas(t, "cruz", cobLineas(t, cruz, Identidad, Estilo{Ancho: 0.5, Inglete: 10}), exactaLineas(func(x, y float64) bool {
		return x > 10 && x < 50 && y > 30.25 && y < 30.75 || y > 10 && y < 50 && x > 30.25 && x < 30.75
	}))
}

// Dentro de una curva no hay uniones: con uniones redondas y remates a ras, la punta es recta y los bordes, limpios.
func TestLineasCurvaConUnionRedonda(t *testing.T) {
	const k = 0.5522847498
	arco := &Trazado{}
	arco.Mover(30, 8)
	arco.Curva(30+22*k, 8, 52, 30-22*k, 52, 30)
	for join := range 3 {
		a := cobLineas(t, arco, Identidad, Estilo{Ancho: 9, Inglete: 10, Join: join})
		compararLineas(t, "arco", a, exactaLineas(func(x, y float64) bool {
			r := math.Hypot(x-30, y-30)
			return x > 30 && y < 30 && r > 17.5 && r < 26.5
		}))
	}
	// Muy cerrada y gorda: el borde de fuera es un arco, no un polígono, aunque la curva mida poco.
	chica := &Trazado{}
	chica.Mover(30, 28.5)
	chica.Curva(30+1.5*k, 28.5, 31.5, 30-1.5*k, 31.5, 30)
	for join := range 3 {
		a := cobLineas(t, chica, Identidad, Estilo{Ancho: 40, Inglete: 10, Join: join})
		compararLineasTol(t, "curva cerrada", a, exactaLineas(func(x, y float64) bool {
			r := math.Hypot(x-30, y-30)
			return x > 30 && y < 30 && r < 21.5 || x < 30 && y > 30 && r < 18.5
		}), 0.25) // en el centro se juntan todos los tramos
	}
}

func pintaLineas(t *testing.T, contenido string) *Lienzo {
	t.Helper()
	d := NuevoLienzo(IRect{0, 0, 60, 60})
	it := nuevoInterprete(nil, d, Identidad, nil, nil, NuevasCaches(), d.R)
	it.Ejecutar([]byte(contenido))
	d.vaciarCola()
	return d
}

func igualesLineas(t *testing.T, nombre, a, b string) {
	t.Helper()
	p, q := pintaLineas(t, a), pintaLineas(t, b)
	tinta := float32(0)
	for i := range p.P {
		tinta += p.P[i]
		if absF(p.P[i]-q.P[i]) > 0.01 {
			t.Errorf("%s: %q y %q no salen igual en %d,%d", nombre, a, b, i/4%60, i/240)
			return
		}
	}
	if tinta == 0 {
		t.Errorf("%s: %q no pinta nada", nombre, a)
	}
}

// Los valores que no valen no borran el trazo ni cambian la forma que había.
func TestLineasValoresNoValidos(t *testing.T) {
	v := " 10 45 m 30 15 l 50 45 l S"
	igualesLineas(t, "límite de inglete negativo", "6 w -10 M"+v, "6 w 2 j"+v)
	igualesLineas(t, "límite de inglete 0", "6 w 0 M"+v, "6 w 2 j"+v)
	igualesLineas(t, "remate 5", "6 w 1 J 5 J"+v, "6 w 1 J"+v)
	igualesLineas(t, "remate -1", "6 w 2 J -1 J"+v, "6 w 2 J"+v)
	igualesLineas(t, "unión 3", "6 w 1 j 3 j"+v, "6 w 1 j"+v)
}

// Las letras trazadas siguen las mismas reglas: guiones más finos que un píxel y lo que se pisa.
func TestLineasLetras(t *testing.T) {
	letra := func(p *Trazado, e Estilo) []float64 {
		it := nuevoInterprete(nil, NuevoLienzo(IRect{0, 0, 60, 60}), Identidad, nil, nil, NuevasCaches(), IRect{0, 0, 60, 60})
		it.gs.Estilo = e
		a := make([]float64, 60*60)
		cov := it.trazoLetra(p, Identidad, IRect{0, 0, 60, 60})
		for i := range a {
			if x, y := i%60, i/60; cov != nil && x >= cov.R.X0 && x < cov.R.X1 && y >= cov.R.Y0 && y < cov.R.Y1 {
				a[i] = float64(cov.A[(y-cov.R.Y0)*cov.R.W()+x-cov.R.X0])
			}
		}
		return a
	}
	a := letra(caminoLineas(10, 30, 50, 30), Estilo{Ancho: 6, Inglete: 10, Guiones: []float64{0.02, 0.02}})
	if v := a[30*60+30]; math.Abs(v-0.5) > 0.05 {
		t.Errorf("guiones de 0,02: cubre %.2f y debe ser 0,5", v)
	}
	a = letra(caminoLineas(10, 20.5, 50, 20.5, 10, 20.5), Estilo{Ancho: 0.4, Inglete: 10})
	compararLineas(t, "letra ida y vuelta", a, exactaLineas(func(x, y float64) bool { return x > 10 && x < 50 && y > 20.3 && y < 20.7 }))
}

// Si puedePisarse dice que no, corregir lo pisado no cambia nada: se prueba con caminos al azar.
func TestLineasPuedePisarse(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	lim := IRect{0, 0, 60, 60}
	no := 0
	for i := range 4000 {
		var p []float64
		for range 2 + r.Intn(8) {
			p = append(p, 5+r.Float64()*50, 5+r.Float64()*50)
		}
		tr := caminoLineas(p...)
		if i%2 == 0 {
			tr.Cerrar()
		}
		l := NuevasLineas()
		Trazar(tr, Identidad, Estilo{Ancho: 0.3 + 3*r.Float64(), Inglete: 4, Join: i % 3, Cap: i / 3 % 3}, l, lim)
		if l.pisa {
			continue
		}
		no++
		it := &Interprete{}
		a, b := it.coberturaPisada(l, lim, modoNoNulo), it.coberturaPisada(l, lim, modoPisado)
		if a == nil || b == nil {
			continue
		}
		for k := range a.A {
			if d := a.A[k] - b.A[k]; d > 0.2 {
				t.Fatalf("camino %d: %v se pisa (%.2f de más) y no se ha visto", i, p, d)
			}
		}
	}
	if no < 200 {
		t.Errorf("solo %d caminos sin pisarse: la prueba no mide nada", no)
	}
}
