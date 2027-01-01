package pdf

import (
	"math"
	"sync"
	"sync/atomic"
)

// Flujo es el contenido de una página que se descomprime mientras otro lo va leyendo: los bytes
// [0, listo) ya son definitivos y no cambian. Si el búfer se queda corto se sustituye por otro más
// grande con los mismos bytes delante, así que lo ya devuelto sigue valiendo.
type Flujo struct {
	mu     sync.Mutex
	cond   sync.Cond
	b      []byte
	listo  int
	fin    bool
	hechos map[int]int  // trozos terminados que aún no tocan el prefijo listo: inicio -> largo
	est    atomic.Int64 // tamaño estimado del contenido entero
	tras   int          // de él, lo que toca a las partes que van detrás de la que se descomprime
}

// Hasta espera a que haya al menos n bytes definitivos, o a que termine, y devuelve los que hay.
func (f *Flujo) Hasta(n int) []byte {
	f.mu.Lock()
	for f.listo < n && !f.fin {
		f.cond.Wait()
	}
	b := f.b[:f.listo]
	f.mu.Unlock()
	return b
}

// Todo espera a que termine y devuelve el contenido entero.
func (f *Flujo) Todo() []byte { return f.Hasta(math.MaxInt) }

// Estimado: tamaño aproximado del contenido entero (para repartir el trabajo antes de tenerlo). Se va afinando según
// se descomprime.
func (f *Flujo) Estimado() int { return int(f.est.Load()) }

// marcar da por terminados los bytes [ini, ini+n). Con f.mu cogido.
func (f *Flujo) marcar(ini, n int) {
	if n <= 0 {
		return
	}
	if ini != f.listo {
		f.hechos[ini] = n
		return
	}
	f.listo += n
	for {
		m, ok := f.hechos[f.listo]
		if !ok {
			break
		}
		delete(f.hechos, f.listo)
		f.listo += m
	}
	f.cond.Broadcast()
}

// asegurar deja sitio para n bytes. Solo entre partes, sin nadie escribiendo: lo que haya en el búfer
// (también lo que aún no es prefijo) pasa al nuevo.
func (f *Flujo) asegurar(n int) {
	if n <= len(f.b) {
		return
	}
	nb := make([]byte, max(n, len(f.b)+len(f.b)/2))
	f.mu.Lock()
	copy(nb, f.b)
	f.b = nb
	f.mu.Unlock()
}

// poner copia b en off y lo da por terminado.
func (f *Flujo) poner(off int, b []byte) {
	f.asegurar(off + len(b))
	copy(f.b[off:], b)
	f.mu.Lock()
	f.marcar(off, len(b))
	f.mu.Unlock()
}

// ContenidoFlujo devuelve el contenido de la página como Flujo si tiene algún stream Flate grande (que
// se descomprime en paralelo); si no, nil, y vale Contenido. Junta las partes igual que Contenido.
func (d *Doc) ContenidoFlujo(p *Pagina) *Flujo {
	var partes []*Stream
	varias := false
	switch c := d.Resolver(p.Dict["Contents"]).(type) {
	case *Stream:
		partes = []*Stream{c}
	case Array:
		varias = true
		vistos := make(map[*Stream]bool, min(len(c), 64))
		for _, x := range c {
			if s := d.Str(x); s != nil {
				if vistos[s] {
					return nil // Contenido lo descomprime una vez
				}
				vistos[s] = true
				partes = append(partes, s)
			}
		}
	default:
		return nil
	}
	grande := false
	est := 0
	for i, s := range partes {
		s = d.soloFlate(s)
		partes[i] = s
		grande = grande || len(s.Raw) > umbralParalelo && d.flateRapido(s)
		est += d.estimar(s)
	}
	if !grande {
		return nil
	}
	return d.flujoDe(partes, varias, est)
}

// holguraFlujo: cuántas veces lo estimado se reserva (con un tope de 4 GB de más).
const holguraFlujo = 4

// flujoDe empieza a descomprimir partes (juntándolas como Contenido) en un búfer de est bytes, que crece
// si no basta.
func (d *Doc) flujoDe(partes []*Stream, varias bool, est int) *Flujo {
	// Con holgura: la memoria que no se llega a tocar no cuesta nada, y lo que no cabe no se entrega hasta el final.
	f := &Flujo{b: make([]byte, min(est*holguraFlujo, est+4<<30)), hechos: map[int]int{}}
	f.est.Store(int64(est))
	f.cond.L = &f.mu
	if d == nil {
		go f.producir(d, partes, varias)
		return f
	}
	d.enCurso.Add(1)
	go func() {
		defer d.enCurso.Done()
		f.producir(d, partes, varias)
	}()
	return f
}

// estimar: lo que puede ocupar s descomprimido.
func (d *Doc) estimar(s *Stream) int {
	if d.flateRapido(s) {
		return 6*len(s.Raw) + 1
	}
	return 4*len(s.Raw) + 1
}

func (d *Doc) flateRapido(s *Stream) bool {
	fs, ps := d.filtros(s)
	return len(fs) == 1 && (fs[0] == "FlateDecode" || fs[0] == "Fl") && sinPredictor(d, ps[0])
}

func (f *Flujo) producir(d *Doc, partes []*Stream, varias bool) {
	base := 0
	defer func() {
		// Pase lo que pase, quien espera tiene que despertar con lo que haya.
		f.mu.Lock()
		f.b = f.b[:base]
		f.listo = base
		f.fin = true
		f.cond.Broadcast()
		f.mu.Unlock()
	}()
	// El primer stream grande empieza ya, aunque aún no se sepa dónde va: espera a saberlo quien entrega lo primero
	// (ver inflarEn). Los de delante, pequeños, se descomprimen mientras tanto, cada uno en su hilo.
	sig := 0 // primera parte sin adelantar
	adelantadas := make(chan *parteFlujo, partesAdelantadas)
	adelantar := func() {
		for sig < len(partes) && len(adelantadas) < cap(adelantadas) {
			p := &parteFlujo{s: partes[sig], hecho: make(chan struct{})}
			sig++
			adelantadas <- p
			if p.grande = d.flateRapido(p.s) && len(p.s.Raw) > umbralParalelo; p.grande {
				p.base = make(chan int, 1)
				go func() {
					defer close(p.hecho)
					p.n, p.ok = f.inflarEn(p.base, p.s.Raw)
				}()
				return // de uno en uno: ya usa todos los núcleos
			}
			go func() {
				defer close(p.hecho)
				p.b, p.err = Decodificar(p.s, d)
			}()
		}
	}
	for _, s := range partes {
		f.tras += d.estimar(s)
	}
	for adelantar(); len(adelantadas) > 0; {
		p := <-adelantadas
		f.tras -= d.estimar(p.s)
		if p.grande {
			p.base <- base
		}
		<-p.hecho
		n, ok := p.n, p.ok
		if !ok {
			// Como Decodificar: lo que no sea Flate grande, o si el inflador rápido falla (entonces el
			// camino lento da los mismos bytes al principio y solo se copia lo que falte).
			if p.grande {
				p.b, p.err = Decodificar(p.s, d)
			}
			if p.err == nil {
				f.mu.Lock()
				hay := max(0, f.listo-base)
				clear(f.hechos)
				f.mu.Unlock()
				if hay < len(p.b) {
					f.poner(base+hay, p.b[hay:])
				}
			}
			n = len(p.b)
			ok = p.err == nil
		}
		if ok {
			base += n
			if varias {
				f.poner(base, []byte{'\n'})
				base++
			}
		}
		if p.grande || len(adelantadas) == 0 {
			adelantar()
		}
	}
}

// partesAdelantadas: cuántas partes se descomprimen a la vez como mucho.
const partesAdelantadas = 8

// parteFlujo: una parte del contenido que se descomprime por adelantado.
type parteFlujo struct {
	s      *Stream
	grande bool
	base   chan int // para las grandes: dónde va, cuando se sabe
	n      int
	ok     bool
	b      []byte
	err    error
	hecho  chan struct{}
}

// inflarEn descomprime raw en paralelo dejándolo en el búfer desde la posición que llegue por donde (cuando estén
// hechas las partes de delante). Devuelve el largo y si fue bien.
func (f *Flujo) inflarEn(donde chan int, raw []byte) (int, bool) {
	var base int
	var b []byte // el búfer: no cambia desde que se sabe la base, solo crece entre partes
	situar := sync.OnceFunc(func() { base = <-donde; b = f.b })
	var fuera sobrante
	total, err := inflarParalelo(raw, func(off int64, n int) []byte {
		situar()
		if o := base + int(off); o+n <= len(b) {
			return b[o : o+n]
		}
		return nil
	}, func(off int64, p []byte) {
		situar()
		o := base + int(off)
		if o+len(p) <= len(b) {
			if len(p) > 0 && &b[o] != &p[0] {
				copy(b[o:], p)
			}
			f.mu.Lock()
			f.marcar(o, len(p))
			f.mu.Unlock()
			return
		}
		fuera.guardar(off, p)
	}, func(leido, salido int64) {
		situar()
		f.est.Store(int64(base+f.tras) + int64(float64(salido)*float64(len(raw))/float64(max(1, leido))))
	})
	situar()
	if err != nil {
		return 0, false
	}
	if fuera.tirado || fuera.partes != nil {
		f.asegurar(base + int(total))
		if err := fuera.poner(f.b[base:base+int(total)], f.listo-base, raw); err != nil {
			return 0, false
		}
		f.mu.Lock()
		clear(f.hechos)
		f.listo = base + int(total)
		f.cond.Broadcast()
		f.mu.Unlock()
	}
	return int(total), true
}
