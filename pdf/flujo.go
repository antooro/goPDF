package pdf

import (
	"math"
	"sync"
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
	hechos map[int]int // trozos terminados que aún no tocan el prefijo listo: inicio -> largo
	est    int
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

// Estimado: tamaño aproximado del contenido entero (para repartir el trabajo antes de tenerlo).
func (f *Flujo) Estimado() int { return f.est }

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
		for _, x := range c {
			if s := d.Str(x); s != nil {
				partes = append(partes, s)
			}
		}
	default:
		return nil
	}
	grande := false
	est := 0
	for _, s := range partes {
		if d.flateRapido(s) {
			est += 6 * len(s.Raw)
			if len(s.Raw) > umbralParalelo {
				grande = true
			}
		} else {
			est += 4 * len(s.Raw)
		}
		est++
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
	f := &Flujo{b: make([]byte, min(est*holguraFlujo, est+4<<30)), hechos: map[int]int{}, est: est}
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
	for _, s := range partes {
		var n int
		ok := false
		if d.flateRapido(s) && len(s.Raw) > umbralParalelo {
			n, ok = f.inflarEn(base, s.Raw)
		}
		if !ok {
			// Como Decodificar: lo que no sea Flate grande, o si el inflador rápido falla (entonces el
			// camino lento da los mismos bytes al principio y solo se copia lo que falte).
			b, err := Decodificar(s, d)
			if err != nil {
				continue
			}
			f.mu.Lock()
			hay := max(0, f.listo-base)
			clear(f.hechos)
			f.mu.Unlock()
			if hay < len(b) {
				f.poner(base+hay, b[hay:])
			}
			n = len(b)
		}
		base += n
		if varias {
			f.poner(base, []byte{'\n'})
			base++
		}
	}
}

// inflarEn descomprime raw en paralelo dejándolo en el búfer desde base. Devuelve el largo y si fue bien.
func (f *Flujo) inflarEn(base int, raw []byte) (int, bool) {
	b := f.b // no cambia mientras dura: solo crece entre partes
	var fuera sobrante
	total, err := inflarParalelo(raw, func(off int64, n int) []byte {
		if o := base + int(off); o+n <= len(b) {
			return b[o : o+n]
		}
		return nil
	}, func(off int64, p []byte) {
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
	})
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
