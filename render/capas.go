package render

import (
	"gopdf/pdf"
)

// Contenido opcional (ISO 32000-1, 8.11). Lo marcado con /OC —en un BDC del contenido o en la entrada /OC
// de un XObject— solo se pinta si su grupo (OCG) o su diccionario de pertenencia (OCMD) está visible según
// la configuración por defecto del documento (/OCProperties /D).

// estadoCapas: grupos con estado distinto del de base.
type estadoCapas struct {
	baseApagada bool
	distintos   map[pdf.Ref]bool
}

func leerEstadoCapas(d *pdf.Doc) *estadoCapas {
	e := &estadoCapas{distintos: map[pdf.Ref]bool{}}
	cat := d.Catalogo()
	if cat == nil {
		return e
	}
	def := d.Dic(d.Dic(cat["OCProperties"])["D"])
	if def == nil {
		return e
	}
	e.baseApagada = d.Nombre(def["BaseState"]) == "OFF"
	lista := "OFF"
	if e.baseApagada {
		lista = "ON"
	}
	for _, o := range d.Arr(def[pdf.Name(lista)]) {
		if r, ok := o.(pdf.Ref); ok {
			e.distintos[r] = true
		}
	}
	return e
}

// capas devuelve el estado de las capas del documento (se lee una vez).
func (c *Caches) capas(d *pdf.Doc) *estadoCapas {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.estadoCapas == nil {
		c.estadoCapas = leerEstadoCapas(d)
	}
	return c.estadoCapas
}

// grupoVisible: estado de un OCG por su referencia.
func (e *estadoCapas) grupoVisible(r pdf.Ref) bool {
	return e.baseApagada == e.distintos[r]
}

// visibleOC dice si se ve el contenido con /OC o (una referencia o un diccionario, OCG u OCMD). Lo que no
// se entiende se ve.
func (it *Interprete) visibleOC(o any) bool {
	return it.visibleOCProf(o, 0)
}

func (it *Interprete) visibleOCProf(o any, prof int) bool {
	if prof > 32 {
		return true
	}
	d := it.doc
	e := it.c.capas(d)
	dic := d.Dic(o)
	if dic == nil {
		return true
	}
	switch d.Nombre(dic["Type"]) {
	case "OCG":
		if r, ok := o.(pdf.Ref); ok {
			return e.grupoVisible(r)
		}
		return true
	case "OCMD":
		if ve := d.Arr(dic["VE"]); len(ve) > 0 {
			return it.expresionOC(ve, prof+1)
		}
		var grupos []any
		switch g := dic["OCGs"].(type) {
		case pdf.Ref:
			if a, ok := d.Resolver(g).(pdf.Array); ok {
				grupos = a
			} else {
				grupos = []any{g}
			}
		case pdf.Array:
			grupos = g
		}
		if len(grupos) == 0 {
			return true
		}
		algunoOn, algunoOff := false, false
		for _, g := range grupos {
			if it.visibleOCProf(g, prof+1) {
				algunoOn = true
			} else {
				algunoOff = true
			}
		}
		switch d.Nombre(dic["P"]) {
		case "AllOn":
			return !algunoOff
		case "AnyOff":
			return algunoOff
		case "AllOff":
			return !algunoOn
		default: // AnyOn
			return algunoOn
		}
	}
	return true
}

// expresionOC evalúa una expresión de visibilidad (/VE): [/And ...], [/Or ...], [/Not x], con OCG como hojas.
func (it *Interprete) expresionOC(ve pdf.Array, prof int) bool {
	if prof > 32 || len(ve) == 0 {
		return true
	}
	d := it.doc
	val := func(o any) bool {
		if a, ok := d.Resolver(o).(pdf.Array); ok {
			return it.expresionOC(a, prof+1)
		}
		return it.visibleOCProf(o, prof+1)
	}
	args := ve[1:]
	switch d.Nombre(ve[0]) {
	case "Not":
		if len(args) == 0 {
			return true
		}
		return !val(args[0])
	case "And":
		for _, a := range args {
			if !val(a) {
				return false
			}
		}
		return true
	case "Or":
		for _, a := range args {
			if val(a) {
				return true
			}
		}
		return len(args) == 0
	}
	return true
}

// marcaContenido trata BMC, BDC y EMC: lleva la cuenta de las secciones /OC ocultas abiertas.
func (it *Interprete) marcaContenido(op string, ops []operando) {
	switch op {
	case "BMC":
		it.marcas = append(it.marcas, false)
	case "BDC":
		oculta := false
		if n := len(ops); n >= 2 && ops[n-2].t == tNombre && string(ops[n-2].s) == "OC" {
			switch p := ops[n-1]; p.t {
			case tNombre:
				// Sin resolver: los OCG se identifican por su referencia.
				oculta = !it.visibleOC(it.doc.Dic(it.recursos["Properties"])[pdf.Name(p.s)])
			case tObj:
				oculta = !it.visibleOC(p.o)
			}
		}
		it.marcas = append(it.marcas, oculta)
		if oculta {
			it.oculto++
		}
	case "EMC":
		if n := len(it.marcas); n > 0 {
			if it.marcas[n-1] {
				it.oculto--
			}
			it.marcas = it.marcas[:n-1]
		}
	}
}

// operadorOculto trata un operador dentro de contenido oculto: lo que pinta no pinta (pero los trazados se
// cierran, el recorte se aplica y el texto avanza). Devuelve si ya lo ha tratado.
func (it *Interprete) operadorOculto(op []byte, ops []operando) bool {
	switch string(op) {
	case "f", "F", "f*", "S", "s", "B", "B*", "b", "b*":
		it.finTrazado()
		return true
	case "sh", "Do":
		return true
	case "Tj", "TJ", "'", "\"":
		ts := &it.gs.Texto
		modo := ts.Tr
		if modo >= 4 {
			ts.Tr = 7
		} else {
			ts.Tr = 3
		}
		it.operadorTexto(string(op), ops)
		ts.Tr = modo
		return true
	}
	return false
}
