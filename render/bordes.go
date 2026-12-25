package render

import (
	"os"
	"sort"
	"sync"
)

// Bordes de los recortes.
//
// Un píxel que el recorte cubre en parte, k, debe acabar siendo k·S + (1-k)·B: S es lo que saldría sin recorte y B lo que
// había antes de pintar nada con él. Multiplicando por k la cobertura de cada cosa que se pinta sale eso con la primera,
// pero la segunda, aunque tape la primera del todo, deja ver (1-k)·k de ella. Aquí se guarda B la primera vez que se toca
// cada píxel del borde, y lo que lo cubre entero se compone como toca: pintar el color c con opacidad a es ir una parte a
// hacia k·c + (1-k)·B.
//
// Se hace corrigiendo lo que sale de componer como siempre con la cobertura a·k, D + a·k·(c-D): falta a·(1-k)·(B-D), que
// no depende del color. Así vale para cualquier forma de componer en modo Normal. Lo que solo cubre una parte del píxel
// se queda como siempre: muchas veces es el mismo borde del recorte (la caja de un campo, su fondo y su marco), y no se
// sabe qué parte de lo suyo cae dentro.

// sinBordes: componer los bordes de los recortes como siempre (para comparar).
var sinBordes = os.Getenv("GOPDF_SINBORDES") != ""

// maxPadres: cuántos recortes de fuera se miran (ver fondoInicial).
const maxPadres = 8

// fondoBorde: los píxeles del borde de un recorte, por filas, y su B.
type fondoBorde struct {
	padre *Recorte // el recorte dentro del que se hizo
	una   sync.Once
	ini   []int32 // los de la fila f son x[ini[f]:ini[f+1]]
	x     []int32 // columnas, relativas a la caja del recorte
	b     [][4]float32
	visto []bool
}

// arregloBorde: lo que hay que sumar a un píxel tras componer.
type arregloBorde struct {
	p *[4]float32
	v [4]float32
}

func (rec *Cobertura) bordes() *fondoBorde {
	f := rec.fb
	f.una.Do(func() {
		w, h := rec.R.W(), rec.R.H()
		f.ini = make([]int32, h+1)
		for y := range h {
			for x, k := range rec.A[y*w:][:w] {
				if k > 0 && k < 1 {
					f.x = append(f.x, int32(x))
				}
			}
			f.ini[y+1] = int32(len(f.x))
		}
		f.b = make([][4]float32, len(f.x))
		f.visto = make([]bool, len(f.x))
	})
	return f
}

// antesDeBorde apunta en l los arreglos de la fila y desde la columna x0, que se va a componer en modo Normal con la
// cobertura cv (ya multiplicada por el recorte rec) por alfa, por el alfa de src (colores sin premultiplicar, o nil) y por
// mk (o nil). Quien llama compone y luego los suma con sumarArreglos.
func (c *Lienzo) antesDeBorde(rec *Cobertura, y, x0 int, cv []float32, alfa float32, src, mk []float32, l []arregloBorde) []arregloBorde {
	f := rec.bordes()
	fila := y - rec.R.Y0
	i, z := int(f.ini[fila]), int(f.ini[fila+1])
	dx := x0 - rec.R.X0
	if i < z && int(f.x[i]) < dx {
		i += sort.Search(z-i, func(j int) bool { return int(f.x[i+j]) >= dx })
	}
	ks := rec.A[fila*rec.R.W():]
	d := c.P[4*((y-c.R.Y0)*c.R.W()+x0-c.R.X0):]
	for ; i < z; i++ {
		x := int(f.x[i]) - dx
		if x >= len(cv) {
			break
		}
		if cv[x] <= 0 {
			continue
		}
		k := ks[f.x[i]]
		entero := cv[x] >= k*(1-1e-3)
		a := alfa
		if src != nil {
			a *= src[4*x+3]
		}
		if mk != nil {
			a *= mk[x]
		}
		if a <= 0 {
			continue
		}
		p := (*[4]float32)(d[4*x:])
		if !f.visto[i] {
			f.visto[i] = true
			f.b[i] = f.fondoInicial(*p, k, int(f.x[i])+rec.R.X0, y)
		}
		b := &f.b[i]
		if !entero || *b == *p {
			continue
		}
		q := min(a, 1) * (1 - k)
		l = append(l, arregloBorde{p, [4]float32{q * (b[0] - p[0]), q * (b[1] - p[1]), q * (b[2] - p[2]), q * (b[3] - p[3])}})
	}
	return l
}

func sumarArreglos(l []arregloBorde) {
	for i := range l {
		for j, v := range l[i].v {
			l[i].p[j] += v
		}
	}
}

// fondoInicial es B para un píxel que el recorte cubre en k y que ahora vale d. Si algún recorte de fuera también lo cubre
// en parte, ko, y ya se ha pintado con él, d es ko·S + (1-ko)·Bo; de lo de fuera, el de dentro deja ver 1 - k/ko, y
// (1-k)·B es lo que queda sin el color nuevo.
func (f *fondoBorde) fondoInicial(d [4]float32, k float32, x, y int) [4]float32 {
	r := f.padre
	for n := 0; r != nil && n < maxPadres; r, n = r.padre, n+1 {
		c := r.lista.Load()
		if c == nil || c.fb == nil || x < c.R.X0 || x >= c.R.X1 || y < c.R.Y0 || y >= c.R.Y1 {
			continue
		}
		ko := c.A[(y-c.R.Y0)*c.R.W()+x-c.R.X0]
		if ko <= 0 || ko >= 1 {
			continue
		}
		g := c.bordes()
		i, z := int(g.ini[y-c.R.Y0]), int(g.ini[y-c.R.Y0+1])
		i += sort.Search(z-i, func(j int) bool { return int(g.x[i+j]) >= x-c.R.X0 })
		if i >= z || int(g.x[i]) != x-c.R.X0 || !g.visto[i] {
			continue
		}
		q := min(k/ko, 1)
		for j := range d {
			d[j] = ((1-q)*d[j] + max(q-k, 0)*g.b[i][j]) / (1 - k)
		}
		return d
	}
	return d
}

// padreDe: rc como recorte de fuera de uno nuevo.
func padreDe(rc *Recorte) *Recorte {
	if rc.esRect() {
		return nil
	}
	return rc
}

// olvidarCov: el recorte se va a estrechar en el sitio. Lo que ya se ha pintado con él, si algo, se hizo con la cobertura
// de ahora, que queda como la de un recorte de fuera.
func (rc *Recorte) olvidarCov() {
	if c := rc.lista.Load(); c != nil && c.fb != nil {
		v := &Recorte{R: rc.R, padre: rc.padre}
		v.lista.Store(c)
		rc.padre = v
	}
	rc.Cov = nil
	rc.lista.Store(nil)
}
