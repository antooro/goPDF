package render

import (
	"sync"

	"gopdf/pdf"
)

// Caches compartidas durante el dibujo de una página (y entre páginas del mismo documento).
type Caches struct {
	mu         sync.Mutex
	contenidos map[*pdf.Stream][]byte
	funciones  map[any]Funcion
	espacios   map[any]EspacioColor
	fuentes    map[any]*Tipo
	imagenes   map[imgClave]*imagenDec
	teselas    map[teselaClave]*tesela
	grupos     map[grupoClave]*Lienzo
	gruposRem  map[grupoRemClave]*Lienzo
	mallas     map[mallaClave]*Lienzo

	estadoCapas *estadoCapas
}

func NuevasCaches() *Caches {
	return &Caches{
		contenidos: map[*pdf.Stream][]byte{},
		funciones:  map[any]Funcion{},
		espacios:   map[any]EspacioColor{},
		fuentes:    map[any]*Tipo{},
		imagenes:   map[imgClave]*imagenDec{},
		teselas:    map[teselaClave]*tesela{},
		grupos:     map[grupoClave]*Lienzo{},
		gruposRem:  map[grupoRemClave]*Lienzo{},
		mallas:     map[mallaClave]*Lienzo{},
	}
}

// contenido devuelve los bytes descomprimidos de un stream de contenido (formularios, patrones).
func (c *Caches) contenido(d *pdf.Doc, s *pdf.Stream) []byte {
	c.mu.Lock()
	b, ok := c.contenidos[s]
	c.mu.Unlock()
	if ok {
		return b
	}
	b, _ = pdf.Decodificar(s, d)
	c.mu.Lock()
	c.contenidos[s] = b
	c.mu.Unlock()
	return b
}

// clave para objetos PDF: la referencia si la hay, si no el propio valor (punteros y mapas son comparables
// solo como puntero, así que para diccionarios directos no se cachea).
func claveObj(o any) (any, bool) {
	switch v := o.(type) {
	case pdf.Ref:
		return v, true
	case pdf.Name:
		return v, true
	case *pdf.Stream:
		return v, true
	}
	return nil, false
}

func (c *Caches) funcion(d *pdf.Doc, o any) Funcion {
	k, ok := claveObj(o)
	if ok {
		c.mu.Lock()
		f, hay := c.funciones[k]
		c.mu.Unlock()
		if hay {
			return f
		}
	}
	f := LeerFuncion(d, o)
	if ok {
		c.mu.Lock()
		c.funciones[k] = f
		c.mu.Unlock()
	}
	return f
}

func (c *Caches) espacio(d *pdf.Doc, o any, recursos pdf.Dict) EspacioColor {
	// Los nombres dependen de los recursos: solo se cachean los de dispositivo y las referencias.
	switch v := o.(type) {
	case pdf.Name:
		switch v {
		case "DeviceGray", "G":
			return esGray{}
		case "DeviceRGB", "RGB":
			return esRGB{}
		case "DeviceCMYK", "CMYK":
			return esCMYK{}
		case "Pattern":
			return esPatron{}
		}
		if recursos != nil {
			if cs := d.Dic(recursos["ColorSpace"]); cs != nil {
				if x, ok := cs[v]; ok {
					return c.espacio(d, x, nil)
				}
			}
		}
		return LeerEspacio(d, o, recursos)
	case pdf.Ref:
		c.mu.Lock()
		e, hay := c.espacios[v]
		c.mu.Unlock()
		if hay {
			return e
		}
		e = LeerEspacio(d, o, recursos)
		c.mu.Lock()
		c.espacios[v] = e
		c.mu.Unlock()
		return e
	}
	return LeerEspacio(d, o, recursos)
}
