package render

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"gopdf/pdf"
)

// Caja de la página en puntos ya rotada y con /UserUnit aplicado.
func TamPagina(p *pdf.Pagina) (w, h float64) {
	b := cajaVisible(p)
	uu := p.UserUnit
	if uu <= 0 {
		uu = 1
	}
	w, h = (b[2]-b[0])*uu, (b[3]-b[1])*uu
	if r := rotacion(p); r == 90 || r == 270 {
		w, h = h, w
	}
	return
}

func rotacion(p *pdf.Pagina) int {
	r := p.Rotate % 360
	if r < 0 {
		r += 360
	}
	return (r / 90) * 90
}

func cajaVisible(p *pdf.Pagina) [4]float64 {
	m := norm(p.MediaBox)
	c := norm(p.CropBox)
	if c[2] > c[0] && c[3] > c[1] {
		x0, y0 := max(m[0], c[0]), max(m[1], c[1])
		x1, y1 := min(m[2], c[2]), min(m[3], c[3])
		if x1 > x0 && y1 > y0 {
			return [4]float64{x0, y0, x1, y1}
		}
	}
	if m[2] <= m[0] || m[3] <= m[1] {
		return [4]float64{0, 0, 612, 792}
	}
	return m
}

func norm(b [4]float64) [4]float64 {
	return [4]float64{min(b[0], b[2]), min(b[1], b[3]), max(b[0], b[2]), max(b[1], b[3])}
}

// Encajar da el tamaño en píxeles con el lado mayor a lado.
func Encajar(w, h float64, lado int) (int, int) {
	var wpx, hpx int
	if w >= h {
		wpx = lado
		hpx = int(float64(lado)*h/w + 0.5)
	} else {
		hpx = lado
		wpx = int(float64(lado)*w/h + 0.5)
	}
	return max(wpx, 1), max(hpx, 1)
}

// escalas da los píxeles por punto en cada eje de una página de w x h puntos en wpx x hpx píxeles. Es la misma en los
// dos, la del lado mayor, si lo que falta o sobra en el otro es solo el redondeo a píxeles enteros: estirar la página
// para que encaje desplazaría el dibujo hasta medio píxel. Con otras proporciones, la página se estira.
func escalas(w, h float64, wpx, hpx int) (kx, ky float64) {
	kx, ky = float64(wpx)/w, float64(hpx)/h
	k := kx
	if h > w {
		k = ky
	}
	if math.Abs(w*k-float64(wpx)) <= 0.5+1e-6 && math.Abs(h*k-float64(hpx)) <= 0.5+1e-6 {
		return k, k
	}
	return kx, ky
}

// DibujarPagina dibuja la página en un lienzo de wpx x hpx y devuelve los píxeles RGB de 8 bits.
func DibujarPagina(d *pdf.Doc, p *pdf.Pagina, wpx, hpx int, c *Caches) []byte {
	c.nuevaPagina()
	b := cajaVisible(p)
	x0, y0, x1, y1 := b[0], b[1], b[2], b[3]
	var m Matriz
	var kx, ky float64
	rot := rotacion(p)
	if rot == 90 || rot == 270 {
		kx, ky = escalas(y1-y0, x1-x0, wpx, hpx)
	} else {
		kx, ky = escalas(x1-x0, y1-y0, wpx, hpx)
	}
	borde := [2]float64{(x1 - x0) * kx, (y1 - y0) * ky}
	switch rot {
	case 90:
		m = Matriz{0, ky, kx, 0, -y0 * kx, -x0 * ky}
	case 180:
		m = Matriz{-kx, 0, 0, ky, x1 * kx, -y0 * ky}
	case 270:
		m = Matriz{0, -ky, -kx, 0, y1 * kx, x1 * ky}
	default:
		m = Matriz{kx, 0, 0, -ky, -x0 * kx, y1 * ky}
	}
	if rot == 90 || rot == 270 {
		borde = [2]float64{(y1 - y0) * kx, (x1 - x0) * ky}
	}
	r := IRect{0, 0, wpx, hpx}
	recursos := p.Recursos
	if recursos == nil {
		recursos = pdf.Dict{}
	}
	if n := tamContenido(d, p); n >= 0 && n <= maxContenidoBandas {
		// Con un contenido grande, no: la memoria de las fuentes se adelantaría a la de su búfer (ver flujo).
		c.adelantarFuentes(d, recursos)
	}
	if t := c.tintaPagina(d, p, recursos); t != nil {
		if out := dibujarPorBandas(d, p, wpx, hpx, m, borde, recursos, c, t); out != nil {
			return out
		}
		return dibujarEnTinta(t, d, p, wpx, hpx, m, borde, recursos, c)
	}
	if out := dibujarPorPuntos(d, p, wpx, hpx, m, borde, recursos, c); out != nil {
		return out
	}
	if out := dibujarPorBandas(d, p, wpx, hpx, m, borde, recursos, c, nil); out != nil {
		return out
	}
	t0 := time.Now()
	// Un contenido grande se empieza a ejecutar mientras se descomprime. Antes que el lienzo: así su búfer
	// (cientos de MB) se reserva antes de que el recolector deje páginas usadas libres en el montón, y Go no
	// tiene que ponerlo a cero entero (decenas de ms en los que no se hace nada más).
	var flujo *pdf.Flujo
	if !sinFlujo {
		flujo = d.ContenidoFlujo(p)
	}
	tl := time.Now()
	// El blanco se aplaza (ver Interprete.fondo): sus píxeles se escriben antes de cualquier lectura.
	aislada := paginaAislada(d, recursos) // el papel se pone al convertir
	l := &Lienzo{R: r, bordes: !sinBordes, P: tomarPix(4*r.W()*r.H(), aislada)}
	if sinFondoAplazado && !aislada {
		l.Llenar(1, 1, 1)
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "lienzo:", time.Since(tl))
	}
	var contenido []byte
	if flujo == nil {
		contenido, _ = d.Contenido(p)
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "contenido:", len(contenido)>>20, "MB en", time.Since(t0))
	}
	if n := tamContenido(d, p); n >= 0 && n <= maxContenidoBandas {
		b := contenido
		c.adelantarImagenes(d, func() []byte {
			if flujo != nil {
				b = flujo.Todo()
			}
			return b
		}, recursos, m, r, nil)
	}
	it := nuevoInterprete(d, l, m, nil, recursos, c, r)
	it.tomarMemoria()
	it.borde = borde
	base := m
	it.baseFija = &base
	if !sinFondoAplazado && !aislada {
		it.fondo = l
	}
	it.colaParaQuienLlama = true
	t1 := time.Now()
	if flujo != nil {
		it.EjecutarFlujo(flujo)
	} else {
		it.Ejecutar(contenido)
	}
	if tiempos {
		fmt.Fprintln(os.Stderr, "ejecutar:", time.Since(t1), "recortes:", tRecorte, "pasos PS:", cuentaPasos.Load(), "carriles:", cuentaCarriles.Load())
		fmt.Fprintf(os.Stderr, "componer: %d veces, %.1f Mpx; lienzos: %d veces, %.1f Mpx\n", cuentaComponer.Load(), float64(pixComponer.Load())/1e6, cuentaLienzo.Load(), float64(pixLienzo.Load())/1e6)
		fmt.Fprintf(os.Stderr, "píxeles nuevos: %d lienzos, %.1f MB\n", fallosPool.Load(), float64(bytesPool.Load())/1e6)
	}
	it.pintarFondo() // página sin nada pintado: se encola y se pinta al convertir
	if p.Dict["Annots"] != nil {
		if aislada {
			l.ponerPapel()
		}
		ia := nuevoInterprete(d, l, m, nil, recursos, c, r)
		ia.borde = borde
		ia.baseFija = &base
		ia.anotaciones(p)
	}
	t2 := time.Now()
	if tiempos {
		defer func() { fmt.Fprintln(os.Stderr, "convertir:", time.Since(t2)) }()
	}
	out := c.tomarSalida(3 * wpx * hpx)
	l.vaciarYConvertir(out)
	it.devolverMemoria()
	// Los píxeles vuelven al almacén: la página siguiente (pasar páginas) los reutiliza ya tocados, sin un
	// fallo de página cada 16 KB.
	l.Liberar()
	return out
}

// Bandas: una página grande con poco contenido (ampliar) se dibuja por franjas horizontales. Cada hilo
// ejecuta el contenido entero recortado a su franja en un lienzo pequeño que reutiliza, y lo pasa a RGB
// directamente: el lienzo de la página entera (16 bytes por píxel, cientos de MB a 4000 px) no llega a
// existir, ni sus fallos de página ni sus pasadas por memoria. Cada píxel recibe lo mismo y en el mismo
// orden que en el lienzo entero (el recorte a la franja no cambia la cobertura de un píxel).
var (
	minPixBandas       = 4 << 20               // píxeles de la página para ir por bandas
	minPixCopias       = 1 << 19               // lo mismo, si lleva imágenes, grupos o patrones (ver recursosBandas)
	maxPocosBandas     = 30 * time.Millisecond // lo que se prueba así una página de menos de minPixBandas
	pocosPorOcteto     = 25 * time.Nanosecond  // y si el contenido es largo, según lo que mida: lo que cuesta leerlo una vez
	maxContenidoBandas = 1 << 20               // bytes de contenido (comprimido) como mucho: se ejecuta una vez por banda
	// La segunda banda se cronometra: si (su tiempo x bandas / hilos) pasa de esto, el
	// contenido es caro de ejecutar (repetirlo por banda saldría peor) y se dibuja la página entera.
	maxEstimadoBandas = 100 * time.Millisecond
	bytesBanda        = 4 << 20 // tamaño del lienzo de una banda, o la mitad (ver recursosBandas)
	sinBandas         = os.Getenv("GOPDF_SINBANDAS") != ""
	sinGuia           = os.Getenv("GOPDF_SINGUIA") != ""
)

func init() {
	if v, err := strconv.Atoi(os.Getenv("GOPDF_BANDA_KB")); err == nil && v > 0 {
		bytesBanda = v << 10
	}
}

// tamContenido suma los bytes (comprimidos) de los flujos de contenido de la página; -1 si no se sabe.
func tamContenido(d *pdf.Doc, p *pdf.Pagina) int {
	switch c := d.Resolver(p.Dict["Contents"]).(type) {
	case *pdf.Stream:
		return len(c.Raw)
	case pdf.Array:
		n := 0
		for _, x := range c {
			if s := d.Str(x); s != nil {
				n += len(s.Raw)
			}
		}
		return n
	}
	return -1
}

// abortoBandas: pánico con el que una banda deja de dibujarse (ver salirDeBandas).
type abortoBandas struct{}

// controlBandas es lo que comparten las bandas de una página.
type controlBandas struct {
	salir   atomic.Bool  // se usó una caché que depende del orden: la página, entera
	copias  atomic.Int32 // teselas y grupos guardados (ver copiaBandas)
	pixeles float64      // los de la página
	hasta   time.Time    // si no es cero: pasada esta hora, la página, entera
	saltos  almacenSaltos
}

// maxCopiasBandas: cada copia se guarda con su transformación exacta, sin compartirla con las parecidas. Con muchas, la
// página se dibuja entera, que las aprovecha mejor.
const maxCopiasBandas = 256

// copiaBandas da m[k], la copia de un patrón o de un grupo, y la hace si no está. En bandas la hace una y las demás
// esperan, salvo la que ya está haciendo otra copia: dos que se necesitasen la una a la otra no acabarían nunca.
func copiaBandas[K comparable, V any](it *Interprete, m map[K]V, k K, hacer func() V, usar func(V)) V {
	c := it.c
	nueva := hacer
	if it.enBandas != nil {
		nueva = func() V {
			if it.enBandas.copias.Add(1) > maxCopiasBandas {
				it.salirDeBandas()
			}
			return hacer()
		}
		if !it.enCopia {
			defer it.pagadoUnaVez(time.Now())
			return unaVez(c, m, k, nueva, usar)
		}
	}
	c.mu.Lock()
	v, ok := m[k]
	if ok {
		usar(v)
	}
	c.mu.Unlock()
	if ok {
		return v
	}
	v = nueva()
	c.mu.Lock()
	usar(v)
	m[k] = v
	c.mu.Unlock()
	return v
}

// claveExacta es la transformación con la que se hace una copia en bandas. Las claves de siempre la redondean, y la
// copia sale según quién la pida primero: en bandas, según qué hilo llegue antes. Fuera de ellas es cero.
func (it *Interprete) claveExacta(m Matriz) Matriz {
	if it.enBandas == nil {
		return Matriz{}
	}
	return m
}

// mirarHora deja las bandas si la página ya ha gastado lo que tenía para ir así. Se llama tras cada operador.
func (it *Interprete) mirarHora() {
	b := it.enBandas
	if b == nil || b.hasta.IsZero() {
		return
	}
	if it.vecesHora++; it.vecesHora&15 == 0 && time.Now().After(b.hasta) {
		it.salirDeBandas()
	}
}

// salirDeBandas, en una banda, la abandona: lo que viene usa una caché cuyo contenido depende de quién la
// llena primero (en la página entera, el orden del contenido; en bandas, la carrera entre hilos). Se marca
// *enBandas y la página se dibuja entera, como si no hubiera bandas.
func (it *Interprete) salirDeBandas() {
	if it.enBandas != nil {
		it.enBandas.salir.Store(true)
		panic(abortoBandas{})
	}
}

// recursosBandas es lo que hay que saber de los recursos de una página, y de los de sus formularios, para ir por bandas.
type recursosBandas struct {
	// Hay imágenes, patrones, grupos de transparencia o máscaras suaves. Pintarlos recorre el lienzo varias veces, y va
	// mejor si la banda cabe en la caché del núcleo. En lo demás casi todo el tiempo es estrenar memoria y repetir el
	// contenido, y cuantas menos bandas, mejor.
	copias bool
	// Hay algo que cada banda tendría que repetir casi entero, y que en la página entera ya se reparte entre los hilos:
	// mallas, degradados que son una función de cada píxel o formularios y patrones unos dentro de otros a muchos niveles.
	repite bool

	vistos map[*pdf.Stream]bool
}

const maxNivelesBandas = 4

func (b *recursosBandas) mirar(d *pdf.Doc, recursos pdf.Dict, nivel int) {
	if nivel > maxNivelesBandas {
		b.repite = true
		return
	}
	sombra := func(o any) {
		dic := d.Dic(o)
		if s := d.Str(o); s != nil {
			dic = s.Dict
		}
		if t, _ := pdf.Num(d.Resolver(dic["ShadingType"])); t == 1 || t >= 4 {
			b.repite = true
		}
	}
	for _, o := range d.Dic(recursos["Shading"]) {
		sombra(o)
	}
	for _, o := range d.Dic(recursos["Pattern"]) {
		if s := d.Str(o); s != nil {
			b.copias = true
			if !b.vistos[s] && len(b.vistos) < 256 {
				b.vistos[s] = true
				b.mirar(d, d.Dic(s.Dict["Resources"]), nivel+1)
			}
		} else if p := d.Dic(o); p != nil {
			sombra(p["Shading"])
		}
	}
	for _, o := range d.Dic(recursos["ExtGState"]) {
		if d.Dic(d.Dic(o)["SMask"]) != nil {
			b.copias = true
		}
	}
	for _, o := range d.Dic(recursos["XObject"]) {
		s := d.Str(o)
		if s == nil || b.vistos[s] || len(b.vistos) >= 256 {
			continue
		}
		b.vistos[s] = true
		if d.Nombre(s.Dict["Subtype"]) != "Form" {
			b.copias = true
			continue
		}
		if s.Dict["Group"] != nil {
			b.copias = true
		}
		b.mirar(d, d.Dic(s.Dict["Resources"]), nivel+1)
	}
}

// t es el espacio en el que se mezcla la página, si no es RGB: cada banda dibuja entonces sus partes, una detrás de otra (ver
// tinta.go).
func dibujarPorBandas(d *pdf.Doc, p *pdf.Pagina, wpx, hpx int, m Matriz, borde [2]float64, recursos pdf.Dict, c *Caches, t *tinta) []byte {
	if sinBandas || tiempos || wpx*hpx < minPixCopias {
		return nil
	}
	rec := recursosBandas{vistos: map[*pdf.Stream]bool{}}
	rec.mirar(d, recursos, 0)
	pocos := wpx*hpx < minPixBandas
	if pocos && t == nil && (!rec.copias || rec.repite) {
		return nil // en una página de texto pequeña se tarda menos en pintarla que en repartirla
	}
	if n := tamContenido(d, p); n < 0 || n > maxContenidoBandas {
		return nil
	}
	contenido, err := d.Contenido(p)
	if err != nil || len(contenido) > 4*maxContenidoBandas {
		return nil
	}
	c.adelantarImagenes(d, func() []byte { return contenido }, recursos, m, IRect{0, 0, wpx, hpx}, t)
	tam := bytesBanda
	if rec.copias {
		tam /= 2
	}
	if pocos {
		tam /= 2 // para que haya bandas que repartir
	}
	if t != nil {
		tam /= len(t.partes) // cada banda son tantos lienzos, y a la vez en la caché
	}
	alto := max(16, tam/(16*wpx))
	nb := (hpx + alto - 1) / alto
	nh := min(runtime.NumCPU(), nb)
	if nh < 2 {
		return nil
	}
	r := IRect{0, 0, wpx, hpx}
	aislada := t != nil || paginaAislada(d, recursos)
	partes := []*parteTinta{nil}
	if t != nil {
		partes = t.partes
	}
	pixBuf := 4 * wpx * alto * len(partes)
	out := c.tomarSalida(3 * wpx * hpx)
	var sig atomic.Int64
	var wg sync.WaitGroup
	var fallo atomic.Value
	var caras atomic.Bool // las bandas cuestan demasiado: la página, entera
	control := controlBandas{pixeles: float64(wpx) * float64(hpx)}
	if pocos {
		control.hasta = time.Now().Add(max(maxPocosBandas, time.Duration(len(contenido))*pocosPorOcteto))
	}
	// banda dibuja la banda k en buf y la pasa a RGB; false si se abandonó (ver salirDeBandas).
	// Las bandas van a la vez: la primera apunta lo que toca cada trozo del contenido y las demás la siguen (ver
	// guiaSaltos). Si no se puede apuntar, va sola: llena las cachés (fuentes, fotos descomprimidas...), que se pagan una
	// vez y valen igual para la página entera.
	var guia *guiaSaltos
	if !sinSaltos && !sinGuia && len(contenido) >= minContenidoSaltos {
		guia = nuevaGuiaSaltos()
	}
	banda := func(k int, buf []float32) (ok bool) {
		t0 := time.Now()
		defer func() {
			if e := recover(); e != nil {
				if _, es := e.(abortoBandas); !es {
					panic(e)
				}
				ok = false
			}
		}()
		y0, y1 := k*alto, min((k+1)*alto, hpx)
		n, base := 4*wpx*(y1-y0), m
		var l *Lienzo
		var its []*Interprete
		var espera time.Duration
		unaSola, comunes := new(atomic.Int64), nuevasMascarasComunes(t)
		for i, q := range partes {
			pl := &Lienzo{R: IRect{0, y0, wpx, y1}, P: buf[i*n : (i+1)*n : (i+1)*n], serie: true, bordes: !sinBordes}
			it := nuevoInterprete(d, pl, m, nil, recursos, c, r)
			it.tomarMemoria()
			it.borde = borde
			it.baseFija = &base
			if q != nil {
				it.parte, it.comunes = q, comunes
				it.gs.colores(q)
			}
			if aislada {
				clear(pl.P)
			} else {
				it.fondo = pl
			}
			it.enBandas = &control
			it.fundido.tope = maxFundido / float64((hpx+alto-1)/alto)
			it.colaParaQuienLlama = true
			if i == 0 || k > 0 { // la apunta una sola parte
				it.guia = guia
			}
			it.covs = &covsBanda{}
			it.unaSola = unaSola
			it.Ejecutar(contenido)
			it.pintarFondo()
			espera += it.espera
			its = append(its, it)
			if l == nil {
				l = pl
			}
			if t != nil {
				it.vaciarPend()
				pl.vaciarCola()
				if i > 0 {
					t.juntarPixeles(l.P, pl.P)
				}
			}
		}
		if p.Dict["Annots"] != nil {
			if aislada {
				l.ponerPapel()
			}
			ia := nuevoInterprete(d, l, m, nil, recursos, c, r)
			ia.borde = borde
			ia.baseFija = &base
			ia.enBandas = &control
			ia.fundido.tope = its[0].fundido.tope
			ia.anotaciones(p)
		}
		// Lo que sigue en la cola se pinta por franjas en un lienzo de paso: si es todo, buf ni se toca.
		l.vaciarYConvertir(out[3*wpx*y0 : 3*wpx*y1])
		for _, it := range its {
			it.soltarMarcos()
			it.devolverMemoria()
		}
		// Lo que costará cada banda lo dice la segunda, que va a la vez que las demás.
		if k == 1 && (time.Since(t0)-espera-time.Duration(unaSola.Load()))*time.Duration(nb)/time.Duration(nh) > maxEstimadoBandas {
			caras.Store(true)
		}
		return true
	}
	// Un búfer se devuelve al almacén solo si ninguna banda se abandonó (una abandonada puede dejar
	// pintura en vuelo hacia él).
	liberar := func(buf []float32) {
		if !control.salir.Load() {
			(&Lienzo{P: buf}).Liberar()
		}
	}
	trabajar := func(buf []float32) {
		defer func() {
			if e := recover(); e != nil {
				fallo.CompareAndSwap(nil, &e)
			}
		}()
		for {
			k := int(sig.Add(1)) - 1
			if k >= nb || fallo.Load() != nil || control.salir.Load() || caras.Load() || !banda(k, buf) {
				return
			}
		}
	}
	buf0 := tomarPix(pixBuf, false)
	primera := func() {
		defer func() {
			if guia != nil {
				guia.acabar()
			}
			if e := recover(); e != nil {
				fallo.CompareAndSwap(nil, &e)
			}
		}()
		if !banda(0, buf0) {
			control.salir.Store(true)
		}
	}
	sig.Store(1)
	if guia == nil {
		if primera(); control.salir.Load() || fallo.Load() != nil {
			nh = 1
		}
	}
	for h := 1; h < nh; h++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := tomarPix(pixBuf, false)
			trabajar(buf)
			liberar(buf)
		}()
	}
	if guia != nil {
		primera()
	}
	trabajar(buf0)
	liberar(buf0)
	wg.Wait()
	if e := fallo.Load(); e != nil {
		panic(*e.(*any))
	}
	if control.salir.Load() || caras.Load() {
		c.DevolverSalida(out)
		return nil
	}
	return out
}

func aByte(v float32) byte {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return byte(v*255 + 0.5)
}

var tiempos = os.Getenv("GOPDF_TIEMPOS") != ""

// sinFlujo: descomprimir el contenido entero antes de ejecutarlo (para comparar).
var sinFlujo = os.Getenv("GOPDF_SINFLUJO") != ""

// sinFondoAplazado pinta el blanco de la página al crear el lienzo (para comparar).
var sinFondoAplazado = os.Getenv("GOPDF_SINFONDO") != ""

// convertirRGB pasa píxeles RGBA premultiplicados a RGB de 8 bits sobre blanco: v = P + (1 - a), lo mismo
// que aByte, sin saltos y de cuatro en cuatro píxeles (doce bytes en tres escrituras).
func convertirRGB(P []float32, out []byte) {
	n := min(len(out)/3, len(P)/4)
	i := convertirVarios(P, out, n)
	for ; i+4 <= n; i += 4 {
		p := P[4*i : 4*i+16 : 4*i+16]
		o := out[3*i : 3*i+12 : 3*i+12]
		f0, f1, f2, f3 := 1-p[3], 1-p[7], 1-p[11], 1-p[15]
		b0 := uint32(aByteSinSaltos(p[0]+f0)) | uint32(aByteSinSaltos(p[1]+f0))<<8 | uint32(aByteSinSaltos(p[2]+f0))<<16 | uint32(aByteSinSaltos(p[4]+f1))<<24
		b1 := uint32(aByteSinSaltos(p[5]+f1)) | uint32(aByteSinSaltos(p[6]+f1))<<8 | uint32(aByteSinSaltos(p[8]+f2))<<16 | uint32(aByteSinSaltos(p[9]+f2))<<24
		b2 := uint32(aByteSinSaltos(p[10]+f2)) | uint32(aByteSinSaltos(p[12]+f3))<<8 | uint32(aByteSinSaltos(p[13]+f3))<<16 | uint32(aByteSinSaltos(p[14]+f3))<<24
		binary.LittleEndian.PutUint32(o[0:], b0)
		binary.LittleEndian.PutUint32(o[4:], b1)
		binary.LittleEndian.PutUint32(o[8:], b2)
	}
	for ; i < n; i++ {
		p := P[4*i : 4*i+4 : 4*i+4]
		o := out[3*i : 3*i+3 : 3*i+3]
		f := 1 - p[3]
		o[0] = aByteSinSaltos(p[0] + f)
		o[1] = aByteSinSaltos(p[1] + f)
		o[2] = aByteSinSaltos(p[2] + f)
	}
}

// aByteSinSaltos es aByte sin saltos: recorta a [0, 1] (max y min de coma flotante) y redondea. Un NaN pasa
// el recorte y la conversión a entero lo deja en 0 (arm64 y amd64), igual que aByte.
func aByteSinSaltos(v float32) byte {
	v = min(max(v, 0), 1)
	return byte(uint32(v*255 + 0.5))
}
