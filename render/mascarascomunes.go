package render

import (
	"reflect"
	"sync"
)

// mascarasComunes: las máscaras de lo que se dibuja dos veces, una por cada parte de una tinta (ver tinta.go). Son las mismas
// en las dos, y la segunda en llegar espera a la primera.
type mascarasComunes struct {
	mu sync.Mutex
	l  []*mascaraComun // las últimas que aún no han usado las dos
}

// maxMascarasComunes: si una parte va muy por delante de la otra, no se guarda todo lo que lleva.
const maxMascarasComunes = 8

type claveMascara struct {
	sm, recursos uintptr
	ctm, base    Matriz
	lim          IRect
	puntos       int
}

type mascaraComun struct {
	k     claveMascara
	lista chan struct{}
	cov   *Cobertura
	bien  bool
}

// nuevasMascarasComunes da nil si de t solo hay una parte.
func nuevasMascarasComunes(t *tinta) *mascarasComunes {
	if t == nil || len(t.partes) < 2 {
		return nil
	}
	return &mascarasComunes{}
}

// una da la máscara h. Dentro de una máscara no hay comunes, así que quien la hace no puede acabar esperándose a sí mismo.
func (c *mascarasComunes) una(it *Interprete, h mascHecha) *Cobertura {
	if c == nil {
		return it.dibujarMascara(h.sm)
	}
	k := claveMascara{reflect.ValueOf(h.sm).Pointer(), reflect.ValueOf(it.recursos).Pointer(), h.ctm, it.base(), h.lim, it.puntos}
	c.mu.Lock()
	for i, m := range c.l {
		if m.k == k {
			c.l = append(c.l[:i:i], c.l[i+1:]...)
			c.mu.Unlock()
			if <-m.lista; m.bien {
				return m.cov
			}
			return it.dibujarMascara(h.sm)
		}
	}
	m := &mascaraComun{k: k, lista: make(chan struct{})}
	if c.l = append(c.l, m); len(c.l) > maxMascarasComunes {
		c.l = c.l[1:]
	}
	c.mu.Unlock()
	defer close(m.lista) // también si falla: la otra la hace por su cuenta
	m.cov = it.dibujarMascara(h.sm)
	m.bien = true
	return m.cov
}
