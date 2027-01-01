package render

import (
	"math"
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
// no depende del color. Así vale para cualquier forma de componer en modo Normal, y si lo que se pinta solo cubre u del
// píxel, a es la opacidad por u. Salvo que su borde sea el mismo del recorte: entonces lo suyo cae todo dentro, y se
// queda como siempre. En un recorte rectangular casi siempre es eso (la caja de un campo, su fondo y su marco).

// sinBordes: componer los bordes de los recortes como siempre (para comparar).
var sinBordes = os.Getenv("GOPDF_SINBORDES") != ""

// mismoBorde: lo que pueden diferir dos coberturas parciales para tenerlas por la del mismo borde.
const mismoBorde = 1.0 / 64

// maxPadres: cuántos recortes de fuera se miran (ver fondoInicial).
const maxPadres = 8

// fondoBorde: los píxeles del borde de un recorte, por filas, y su B.
type fondoBorde struct {
	padre  *Recorte   // el recorte dentro del que se hizo
	vecino *Cobertura // ver anotarRecorte
	lado   IRect      // los píxeles del que comparten
	antes  int        // cuántos vecinos se enlazan
	recto  bool       // un rectángulo derecho (el recorte, no solo lo que se ve de él en el lienzo)
	*pixelesBorde
}

// pixelesBorde: lo de un fondoBorde que también miran los recortes de dentro.
type pixelesBorde struct {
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

// comoMascara da la cobertura de un recorte para pintar con ella tal cual.
func (rec *Cobertura) comoMascara() *Cobertura {
	c := &Cobertura{R: rec.R, A: rec.A, Fil: rec.Fil, rec: rec}
	c.retenida.Store(rec.retenida.Load())
	return c
}

func (rec *Cobertura) bordes() *fondoBorde {
	f := rec.fb
	f.una.Do(func() {
		w, h := rec.R.W(), rec.R.H()
		llenas := nuevasFilasLlenas(rec).x
		f.ini = make([]int32, h+1)
		trozos := make([][]int32, h)
		paralelo(0, h, w*h/4, func(ya, yb int) {
			var xs []int32
			for y := ya; y < yb; y++ {
				a, n := rec.A[y*w:][:w], len(xs)
				lado := func(x0, x1 int) {
					for x, k := range a[x0:x1] {
						if k > 0 && k < 1 {
							xs = append(xs, int32(x0+x))
						}
					}
				}
				q := llenas[y]
				lado(0, int(q[0]))
				lado(int(q[1]), w)
				f.ini[y+1] = int32(len(xs) - n)
			}
			trozos[ya] = xs
		})
		for y := range h {
			f.ini[y+1] += f.ini[y]
		}
		f.x = make([]int32, 0, f.ini[h])
		for _, xs := range trozos {
			f.x = append(f.x, xs...)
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
		// u: lo que cubre lo que se pinta, sin el recorte.
		u := min(cv[x]/k, 1)
		a := alfa
		v := u // y lo mismo contando la opacidad de la fuente, que puede ser un grupo ya suavizado
		if src != nil {
			a *= src[4*x+3]
			v *= src[4*x+3]
		}
		mismo := u < 1-1e-3 && f.recto || v < 1-1e-3 && v-k < mismoBorde && k-v < mismoBorde
		if mk != nil {
			a *= mk[x]
		}
		if a <= 0 {
			continue
		}
		p := (*[4]float32)(d[4*x:])
		if !f.visto[i] {
			f.visto[i] = true
			if b, ok := f.delVecino(*p, k, int(f.x[i])+rec.R.X0, y); ok {
				f.b[i] = b
			} else {
				f.b[i] = f.fondoInicial(*p, k, int(f.x[i])+rec.R.X0, y)
			}
		}
		b := &f.b[i]
		if mismo || *b == *p {
			continue
		}
		q := min(a, 1) * u * (1 - k)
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

// maxVecinos: cuántos recortes se enlazan como mucho, que cada uno guarda la memoria del anterior.
const maxVecinos = 8

// anotarRecorte apunta que se va a pintar con el recorte actual. Si es la primera vez, el de antes puede ser su vecino: dos
// rectángulos que comparten un lado se reparten sus píxeles, y lo que en ellos no es de este no es fondo, sino de aquel.
func (it *Interprete) anotarRecorte() {
	rc := it.gs.Rec
	if rc == it.ultRec || it.enTrozos {
		return
	}
	u := it.ultRec
	it.ultRec = rc
	if u == nil || rc == nil || rc.dueño != it || u.dueño != it || rc.multihilo || u.multihilo || rc.vecino != nil || !rc.recto || !u.recto || rc.lista.Load() != nil {
		return
	}
	lado, ok := ladoVecino(rc.q, u.q)
	if c := u.lista.Load(); ok && c != nil && c.fb != nil && c.fb.antes < maxVecinos {
		rc.vecino, rc.lado = c, lado
	}
}

// ladoVecino da los píxeles del lado que comparten dos rectángulos, uno a cada lado de él.
func ladoVecino(a, b Rect) (IRect, bool) {
	igual := func(x, y float64) bool { return math.Abs(x-y) < tolPegados }
	r := Rect{max(a.X0, b.X0), max(a.Y0, b.Y0), min(a.X1, b.X1), min(a.Y1, b.Y1)}
	if (igual(a.X1, b.X0) || igual(b.X1, a.X0)) && r.Y1 > r.Y0 {
		x := int(math.Floor((r.X0 + r.X1) / 2))
		return IRect{x, int(math.Floor(max(r.Y0, -1e9))), x + 1, int(math.Ceil(min(r.Y1, 1e9)))}, true
	}
	if (igual(a.Y1, b.Y0) || igual(b.Y1, a.Y0)) && r.X1 > r.X0 {
		y := int(math.Floor((r.Y0 + r.Y1) / 2))
		return IRect{int(math.Floor(max(r.X0, -1e9))), y, int(math.Ceil(min(r.X1, 1e9))), y + 1}, true
	}
	return IRect{}, false
}

// delVecino es B para un píxel que ahora vale d, si es del lado que rec comparte con su vecino: el vecino cubrió 1-k y el
// píxel es (1-k)·S + k·Bv, así que B es S, lo que pintó él.
func (f *fondoBorde) delVecino(d [4]float32, k float32, x, y int) ([4]float32, bool) {
	c := f.vecino
	if c == nil || x < f.lado.X0 || x >= f.lado.X1 || y < f.lado.Y0 || y >= f.lado.Y1 || y < c.R.Y0 || y >= c.R.Y1 {
		return d, false
	}
	kv := c.en(x, y)
	if kv < 1.0/64 || math.Abs(float64(k+kv-1)) > tolPegados {
		return d, false
	}
	g := c.bordes()
	i, z := int(g.ini[y-c.R.Y0]), int(g.ini[y-c.R.Y0+1])
	i += sort.Search(z-i, func(j int) bool { return int(g.x[i+j]) >= x-c.R.X0 })
	if i >= z || int(g.x[i]) != x-c.R.X0 || !g.visto[i] {
		return d, false
	}
	for j := range d {
		d[j] = min(max((d[j]-(1-kv)*g.b[i][j])/kv, 0), 1)
	}
	return d, true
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
	return rc.sinLosDeMasAfuera()
}

// sinLosDeMasAfuera da rc o, si lleva muchos por fuera, una copia solo con los que se miran (ver fondoInicial).
func (rc *Recorte) sinLosDeMasAfuera() *Recorte {
	if rc.fuera < 2*maxPadres {
		return rc
	}
	// Una copia de los que se van a mirar, sin los de más afuera: con miles de recortes uno dentro de otro, las coberturas de
	// todos serían gigas.
	var primero, ultimo *Recorte
	for r, n := rc, 0; r != nil && n < maxPadres; r, n = r.padre, n+1 {
		v := &Recorte{R: r.R, fuera: maxPadres - 1 - n}
		if c := r.lista.Load(); c != nil && c.fb != nil {
			// Sus mismos píxeles, pero sin lo que lleve él por fuera.
			v.lista.Store(&Cobertura{R: c.R, A: c.A, Fil: c.Fil, llenas: c.llenas, fb: &fondoBorde{recto: c.fb.recto, pixelesBorde: c.fb.pixelesBorde}})
		}
		if ultimo == nil {
			primero = v
		} else {
			ultimo.padre = v
		}
		ultimo = v
	}
	return primero
}

// fueraDe cuenta los recortes que lleva uno por fuera, si padre es el siguiente.
func fueraDe(padre *Recorte) int {
	if padre == nil {
		return 0
	}
	return padre.fuera + 1
}

// olvidarCov: el recorte se va a estrechar en el sitio. Lo que ya se ha pintado con él, si algo, se hizo con la cobertura
// de ahora, que queda como la de un recorte de fuera.
func (rc *Recorte) olvidarCov() {
	rc.figura = nil
	c := rc.lista.Load()
	if c == nil && rc.origen != nil {
		c = rc.origen.lista.Load()
	}
	rc.origen = nil
	if c != nil && c.fb != nil {
		v := &Recorte{R: rc.R, padre: rc.padre, fuera: fueraDe(rc.padre)}
		v.lista.Store(c)
		rc.padre = v.sinLosDeMasAfuera()
		rc.fuera = fueraDe(rc.padre)
	}
	rc.Cov = nil
	rc.lista.Store(nil)
}
