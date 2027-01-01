package render

import (
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"

	"gopdf/pdf"
)

// Caches compartidas durante el dibujo de una página (y entre páginas del mismo documento).
type Caches struct {
	mu         sync.Mutex
	contenidos map[*pdf.Stream]*contenidoDec
	guionesGS  map[*any][]float64 // los de los /ExtGState, ya leídos; nil, si no valen
	funciones  map[any]Funcion
	espacios   map[any]EspacioColor
	usos       map[claveUso]valorUso // ver usos.go
	tintas     map[*esICC]*tinta     // ver tinta.go
	faltan     sync.Map              // de *pdf.Stream a []nombreUsado (ver completar.go)
	completos  map[claveCompletar]recursosCompletos
	// SeDevuelve dice que quien llama a DibujarPagina le devuelve cada imagen con DevolverSalida cuando acaba con ella:
	// la memoria sirve para la página siguiente, y no tiene que ser del montón de Go.
	SeDevuelve bool
	salida     []byte // la devuelta, si no se está usando
	partida    bool   // las salidas son de memoriaPartida

	fuentes        map[any]*Tipo
	directos       map[claveDirecto]any // ver deDirecto
	imagenes       map[imgClave]*imagenDec
	fotosTinta     map[fotoClave]*fotoComun // ver fotoDe
	teselas        map[teselaClave]*tesela
	pesoTes        int // octetos de teselas, más o menos (ver guardada)
	grupos         map[grupoClave]*Lienzo
	gruposRem      map[grupoRemClave]*Lienzo
	mallas         map[mallaClave]*Lienzo
	degradados     map[claveDegradado]*tablaDegradado
	transferencias map[[4]Funcion]*transferencia
	envueltos      map[enTinta]EspacioColor // ver envuelto

	// Lo que se está haciendo ahora, por su clave; el canal se cierra al acabar (ver unaVez).
	haciendo map[any]chan struct{}

	estadoCapas *estadoCapas

	pag uint32 // páginas empezadas (ver nuevaPagina)
}

// usada: la última página que usó una entrada (con Caches.mu cogido).
type usada struct{ pag uint32 }

type contenidoDec struct {
	usada
	b     []byte
	veces atomic.Int32
	una   sync.Once
	corto []byte // ver sinHuecos
}

// maxBytesCaches: lo que pueden guardar las cachés de una página para otra. Sin tope, un documento con una foto por
// página las retendría todas hasta cerrarlo. Lo que comparten las páginas (fondos, logotipos) se usa en todas y no se va;
// con más sitio, en 300 documentos enteros, no se gana tiempo y se gasta un tercio más de memoria.
var maxBytesCaches = 32 << 20

// podar quita de m lo que se usó por última vez en la página pag.
func podar[K comparable, V any](m map[K]V, pag uint32, uso func(V) uint32) {
	for k, v := range m {
		if uso(v) == pag {
			delete(m, k)
		}
	}
}

func usoLienzo(l *Lienzo) uint32 {
	if l == nil {
		return 0
	}
	return l.pag
}

func usoImagen(i *imagenDec) uint32 {
	if i == nil {
		return 0
	}
	return i.pag
}

// nuevaPagina se llama al empezar a dibujar una página: si las cachés pasan de maxBytesCaches suelta lo que hace más
// páginas que no se usa. Lo de la página anterior se queda siempre: es lo que hace falta al volver a dibujarla (zoom).
func (c *Caches) nuevaPagina() {
	c.mu.Lock()
	defer c.mu.Unlock()
	peso := map[uint32]int{}
	total := 0
	suma := func(pag uint32, n int) {
		peso[pag] += n
		total += n
	}
	for _, v := range c.contenidos {
		suma(v.pag, len(v.b))
	}
	for _, v := range c.imagenes {
		if v != nil {
			suma(v.pag, 4*cap(v.px))
			if v.bits != nil {
				suma(v.pag, len(v.bits.datos)/4)
				if o := v.bits.oct; o != nil {
					suma(v.pag, o.n*v.w*v.h)
				}
			}
		}
	}
	c.pesoTes = 0
	for _, v := range c.teselas {
		n := v.bytes()
		c.pesoTes += n
		suma(v.pag, n)
	}
	for _, v := range c.grupos {
		suma(v.pag, 4*cap(v.P))
	}
	for _, v := range c.gruposRem {
		suma(v.pag, 4*cap(v.P))
	}
	for _, v := range c.mallas {
		if v != nil {
			suma(v.pag, 4*cap(v.P))
		}
	}
	if total > maxBytesCaches {
		for _, pag := range slices.Sorted(maps.Keys(peso)) {
			if total <= maxBytesCaches || pag == c.pag {
				break
			}
			podar(c.contenidos, pag, func(v *contenidoDec) uint32 { return v.pag })
			podar(c.imagenes, pag, usoImagen)
			podar(c.teselas, pag, func(v *tesela) uint32 { return v.pag })
			podar(c.grupos, pag, usoLienzo)
			podar(c.gruposRem, pag, usoLienzo)
			podar(c.mallas, pag, usoLienzo)
			total -= peso[pag]
		}
	}
	clear(c.fotosTinta) // las que solo quiso una parte
	c.pag++
}

func NuevasCaches() *Caches {
	return &Caches{
		contenidos: map[*pdf.Stream]*contenidoDec{},
		guionesGS:  map[*any][]float64{},
		funciones:  map[any]Funcion{},
		espacios:   map[any]EspacioColor{},
		fuentes:    map[any]*Tipo{},
		directos:   map[claveDirecto]any{},
		imagenes:   map[imgClave]*imagenDec{},
		fotosTinta: map[fotoClave]*fotoComun{},
		teselas:    map[teselaClave]*tesela{},
		grupos:     map[grupoClave]*Lienzo{},
		gruposRem:  map[grupoRemClave]*Lienzo{},
		mallas:     map[mallaClave]*Lienzo{},
		degradados: map[claveDegradado]*tablaDegradado{},
	}
}

// unaVez devuelve m[k] y, si no está, lo hace y lo guarda. Si otro hilo (otra banda) lo está haciendo, espera a que
// acabe: si no, una foto que cruza varias bandas se decodificaría en todos los hilos a la vez. hacer no puede acabar
// pidiendo la misma clave. usar se llama siempre con c.mu cogido.
func unaVez[K comparable, V any](c *Caches, m map[K]V, k K, hacer func() V, usar func(V)) V {
	c.mu.Lock()
	for {
		if v, ok := m[k]; ok {
			usar(v)
			c.mu.Unlock()
			return v
		}
		fin := c.haciendo[k]
		if fin == nil {
			break
		}
		c.mu.Unlock()
		<-fin
		c.mu.Lock()
	}
	fin := make(chan struct{})
	if c.haciendo == nil {
		c.haciendo = map[any]chan struct{}{}
	}
	c.haciendo[k] = fin
	c.mu.Unlock()
	var v V
	hecho := false
	defer func() {
		c.mu.Lock()
		if hecho { // si no, hacer ha fallado: que lo intente quien esperaba
			usar(v)
			m[k] = v
		}
		delete(c.haciendo, k)
		c.mu.Unlock()
		close(fin)
	}()
	v = hacer()
	hecho = true
	return v
}

// contenido devuelve los bytes descomprimidos de un stream de contenido (formularios, patrones).
// maxContenidoForm: lo que se guarda, como mucho, del contenido de un formulario, un patrón o un glifo.
const maxContenidoForm = 2 << 30

func (c *Caches) contenido(d *pdf.Doc, s *pdf.Stream) []byte {
	v := unaVez(c, c.contenidos, s, func() *contenidoDec {
		b, _ := pdf.DecodificarHasta(s, d, maxContenidoForm)
		return &contenidoDec{b: b}
	}, func(v *contenidoDec) { v.pag = c.pag })
	if len(v.b) < minSinHuecos || v.veces.Add(1) == 1 {
		return v.b
	}
	v.una.Do(func() { v.corto = sinHuecos(v.b) })
	return v.corto
}

// minSinHuecos: los contenidos de menos no merecen que se les quiten los huecos.
const minSinHuecos = 1 << 16

// sinHuecos da un contenido que se va a repetir sin los huecos largos entre sus fichas, si son más de la mitad.
func sinHuecos(b []byte) []byte {
	const largo = 64
	var r []byte
	hecho := 0
	for i := 0; i < len(b); {
		switch c := b[i]; {
		case pdf.EsBlanco(c):
			j := i
			for j < len(b) && pdf.EsBlanco(b[j]) {
				if j = pdf.SaltarBlancos(b[:len(b):len(b)], j); j < len(b) && b[j] == '%' {
					break
				}
			}
			if j-i >= largo {
				r = append(append(r, b[hecho:i]...), '\n')
				hecho = j
			}
			i = j
		case c == '%':
			for i < len(b) && b[i] != '\n' && b[i] != '\r' {
				i++
			}
		case c == '(':
			for prof := 0; i < len(b); i++ {
				if b[i] == '\\' {
					i++
				} else if b[i] == '(' {
					prof++
				} else if b[i] == ')' {
					if prof--; prof == 0 {
						i++
						break
					}
				}
			}
			i = min(i, len(b))
		case pdf.EsRegular(c):
			j := i
			for j < len(b) && pdf.EsRegular(b[j]) {
				j++
			}
			if string(b[i:j]) == "BI" {
				return b // los datos de una imagen no se tocan
			}
			i = j
		default:
			i++
		}
		if len(r) > len(b)/2 {
			return b
		}
	}
	if r = append(r, b[hecho:]...); len(r) > len(b)/2 {
		return b
	}
	return r
}

// guiones lee los de un /ExtGState. Pueden ser miles, y elegirse el mismo un millón de veces.
func (c *Caches) guiones(d *pdf.Doc, o any) ([]float64, bool) {
	leer := func() []float64 {
		g := d.Nums(o)
		if slices.ContainsFunc(g, func(x float64) bool { return x < 0 }) {
			return nil
		}
		return append([]float64{}, g...)
	}
	a := d.Arr(o)
	if len(a) < 16 {
		g := leer()
		return g, g != nil
	}
	g := unaVez(c, c.guionesGS, &a[0], leer, func([]float64) {})
	return g, g != nil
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

// Lo que se lee de un diccionario o una lista escritos dentro de los recursos, sin número de objeto: se reconoce por ser el
// mismo (la clave lo retiene, así que su sitio no se reutiliza).
type claveDirecto struct {
	donde unsafe.Pointer
	por   sustitutos // solo en los espacios de color
}

// maxDirectos: cuántos se guardan.
const maxDirectos = 256

// deDirecto da lo que sale de hacer con o, que viene del documento y no cambia; se hace una vez.
func deDirecto[V any](c *Caches, o any, por sustitutos, hacer func() V) V {
	k := claveDirecto{por: por}
	switch x := o.(type) {
	case pdf.Dict:
		k.donde = reflect.ValueOf(x).UnsafePointer()
	case pdf.Array:
		if len(x) > 0 {
			k.donde = unsafe.Pointer(&x[0])
		}
	}
	if k.donde == nil {
		return hacer()
	}
	c.mu.Lock()
	g := c.directos[k]
	c.mu.Unlock()
	if v, ok := g.(V); ok {
		return v
	}
	v := hacer()
	c.mu.Lock()
	if len(c.directos) >= maxDirectos {
		clear(c.directos)
	}
	c.directos[k] = v
	c.mu.Unlock()
	return v
}

func (c *Caches) funcion(d *pdf.Doc, o any) Funcion {
	k, ok := claveObj(o)
	if !ok {
		return deDirecto(c, o, sustitutos{}, func() Funcion { return LeerFuncion(d, o) })
	}
	c.mu.Lock()
	f, hay := c.funciones[k]
	c.mu.Unlock()
	if hay {
		return f
	}
	f = LeerFuncion(d, o)
	c.mu.Lock()
	c.funciones[k] = f
	c.mu.Unlock()
	return f
}

// sustituto da el espacio que los recursos ponen en lugar del de dispositivo e, o el mismo si no ponen ninguno que valga.
func (c *Caches) sustituto(d *pdf.Doc, nombre pdf.Name, e EspacioColor, recursos pdf.Dict) EspacioColor {
	if recursos == nil {
		return e
	}
	o, ok := d.Dic(recursos["ColorSpace"])[nombre]
	if !ok {
		return e
	}
	if s := c.espacioFijo(d, o, nil); s.N() == e.N() {
		return s
	}
	return e
}

// espacioCon: un espacio leído con unos recursos que sustituyen los de dispositivo.
type espacioCon struct {
	r   pdf.Ref
	por sustitutos
}

// sustitutos distingue unos espacios de sustitución de otros: la referencia o el nombre de cada uno o, si está escrito ahí
// mismo, dónde está su primer elemento.
type sustitutos [3]any

// claveSustitutos: s es de soloSustitutos.
func claveSustitutos(s pdf.Dict) (k sustitutos) {
	if s == nil {
		return
	}
	for i, n := range []pdf.Name{"DefaultGray", "DefaultRGB", "DefaultCMYK"} {
		switch x := s["ColorSpace"].(pdf.Dict)[n].(type) {
		case pdf.Ref, pdf.Name:
			k[i] = x
		case pdf.Array:
			if len(x) > 0 {
				k[i] = &x[0]
			}
		}
	}
	return
}

// soloSustitutos da unos recursos que solo tienen los espacios que ocupan el lugar de los de dispositivo; nil si no hay.
func soloSustitutos(d *pdf.Doc, recursos pdf.Dict) pdf.Dict {
	if recursos == nil {
		return nil
	}
	cs := d.Dic(recursos["ColorSpace"])
	var s pdf.Dict
	for _, n := range []pdf.Name{"DefaultGray", "DefaultRGB", "DefaultCMYK"} {
		if x, ok := cs[n]; ok {
			if s == nil {
				s = pdf.Dict{}
			}
			s[n] = x
		}
	}
	if s == nil {
		return nil
	}
	return pdf.Dict{"ColorSpace": s}
}

// espacioFijo es como espacio, con un o que viene del documento y no cambia.
func (c *Caches) espacioFijo(d *pdf.Doc, o any, recursos pdf.Dict) EspacioColor {
	if _, ok := o.(pdf.Array); !ok {
		return c.espacio(d, o, recursos)
	}
	return deDirecto(c, o, claveSustitutos(soloSustitutos(d, recursos)), func() EspacioColor { return c.espacio(d, o, recursos) })
}

func (c *Caches) espacio(d *pdf.Doc, o any, recursos pdf.Dict) EspacioColor {
	// Los nombres dependen de los recursos: solo se cachean los de dispositivo y las referencias.
	switch v := o.(type) {
	case pdf.Name:
		// G, RGB y CMYK solo son abreviaturas en las imágenes en línea: si los recursos tienen un espacio que se llame así, es ese.
		if v == "G" || v == "RGB" || v == "CMYK" {
			if x, ok := d.Dic(recursos["ColorSpace"])[v]; ok {
				return c.espacio(d, x, nil)
			}
		}
		switch v {
		case "DeviceGray", "G":
			return c.sustituto(d, "DefaultGray", esGray{}, recursos)
		case "DeviceRGB", "RGB":
			return c.sustituto(d, "DefaultRGB", esRGB{}, recursos)
		case "DeviceCMYK", "CMYK":
			return c.sustituto(d, "DefaultCMYK", esCMYK{}, recursos)
		case "Pattern":
			return esPatron{}
		}
		if recursos != nil {
			if cs := d.Dic(recursos["ColorSpace"]); cs != nil {
				if x, ok := cs[v]; ok {
					return c.espacioFijo(d, x, soloSustitutos(d, recursos))
				}
			}
		}
		return espacioBase(d, o, recursos, 0)
	case pdf.Ref:
		var k any = v
		if s := soloSustitutos(d, recursos); s != nil {
			k = espacioCon{v, claveSustitutos(s)}
		}
		c.mu.Lock()
		e, hay := c.espacios[k]
		c.mu.Unlock()
		if hay {
			return e
		}
		e = espacioBase(d, o, recursos, 0)
		c.mu.Lock()
		c.espacios[k] = e
		c.mu.Unlock()
		return e
	}
	return espacioBase(d, o, recursos, 0)
}

const minSalidaPartida = 4 << 20 // octetos

// tomarSalida da n octetos para la imagen de una página. Quien los pide los escribe todos.
func (c *Caches) tomarSalida(n int) []byte {
	if !c.SeDevuelve {
		return make([]byte, n)
	}
	b := c.salida
	c.salida = nil
	if cap(b) >= n {
		return b[:n]
	}
	if c.partida {
		soltarPartida(b)
	}
	c.partida = false
	if n >= minSalidaPartida {
		if b = memoriaPartida(n); b != nil {
			c.partida = true
			return b
		}
	}
	return make([]byte, n)
}

// DevolverSalida devuelve la imagen que dio DibujarPagina, que ya no se puede usar. Solo con SeDevuelve.
func (c *Caches) DevolverSalida(b []byte) {
	if c.SeDevuelve && c.salida == nil {
		c.salida = b
	}
}

// Soltar devuelve al sistema la memoria que no es del montón de Go. Las cachés no se pueden usar después.
func (c *Caches) Soltar() {
	if c.partida {
		soltarPartida(c.salida)
	}
	c.salida, c.partida = nil, false
}
