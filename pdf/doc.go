package pdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
)

// Entrada de la tabla xref. tipo 1: off es la posición en el fichero; tipo 2: off es el número del object
// stream e idx el índice dentro de él.
type entrada struct {
	off  int64
	idx  int32
	tipo uint8
}

type objStm struct {
	datos []byte
	offs  []int32 // posición de cada objeto dentro de datos
	nums  []int32
	err   error
	once  sync.Once
}

// Doc es un documento abierto. Es seguro usarlo desde varias goroutines.
type Doc struct {
	Datos   []byte
	Trailer Dict
	xref    []entrada

	mu    sync.Mutex
	cache map[int]any
	// Los que se piden a menudo, para leerlos sin cerrojo: un «gs» en cada trazo, con una banda por hilo, son miles por
	// segundo desde todos los hilos.
	repetidos [256]atomic.Pointer[objRepetido]
	stms      map[int]*objStm
	mapeo     bool
	enCurso   sync.WaitGroup // hilos que siguen leyendo Datos por su cuenta (ver flujoDe)
	cif       *cifrado       // nil si no está cifrado
	indice    sync.Once      // ver buscarObj
	donde     map[int]int
	mirados   atomic.Int64 // octetos leídos por leerDirecto (ver topeMirados)

	// PasosFuentes: los que llevan dados los programas de sus fuentes TrueType. Los cuenta quien los ejecuta.
	PasosFuentes atomic.Int64
	paginas      *arbol
	Aparte       sync.Map     // lo que quiera guardar por objeto quien dibuja
	grandes      atomic.Int64 // cosas leídas en objetos enormes (ver maxElems)

	// Tras PrecargarObjStms: object streams por número de objeto.
	precarga sync.Once
	stmDir   []*objStm
	nodos    []nodoIdx // índice de nodos del árbol de páginas, por número de objeto (tras la precarga)
}

// Abrir mapea el fichero en memoria y lee su tabla xref.
func Abrir(ruta string) (doc *Doc, err error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	n := st.Size()
	if n == 0 {
		return nil, errors.New("fichero vacío")
	}
	datos, err := syscall.Mmap(int(f.Fd()), 0, int(n), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return abrir(&Doc{Datos: datos, cache: map[int]any{}, stms: map[int]*objStm{}, mapeo: true})
}

// AbrirDatos abre un PDF que ya está en memoria. Los datos no deben cambiar mientras se use.
func AbrirDatos(datos []byte) (*Doc, error) {
	if len(datos) == 0 {
		return nil, errors.New("fichero vacío")
	}
	return abrir(&Doc{Datos: datos, cache: map[int]any{}, stms: map[int]*objStm{}})
}

func abrir(d *Doc) (doc *Doc, err error) {
	d.paginas = new(arbol)
	defer func() {
		if doc == nil {
			d.Cerrar() // no se pudo abrir (o reventó): quien llama no tiene cómo soltar el mapa
		}
	}()
	if err := d.leerXref(); err != nil || d.Trailer["Root"] == nil {
		if err2 := d.reconstruir(); err2 != nil {
			if err == nil {
				err = err2
			}
			return nil, fmt.Errorf("xref: %v", err)
		}
	}
	if d.Trailer["Encrypt"] != nil {
		if err := d.prepararCifrado(); err != nil {
			return nil, err
		}
		if d.cif != nil {
			// Lo leído hasta ahora no se había descifrado.
			d.olvidar()
			d.stms = map[int]*objStm{}
		}
	}
	return d, nil
}

// Cerrar libera el mapa del fichero. Espera antes a lo que se esté descomprimiendo aún (si una página se deja a medias,
// su contenido sigue llegando): leer el mapa ya liberado tumbaría el proceso.
func (d *Doc) Cerrar() {
	d.enCurso.Wait()
	if d.mapeo {
		syscall.Munmap(d.Datos)
		d.mapeo = false
	}
}

// EnSegundoPlano hace f en otro hilo mientras se sigue con lo demás; Cerrar espera a que acabe. Si f falla, no pasa nada: es
// trabajo adelantado, y quien lo necesite lo hará.
func (d *Doc) EnSegundoPlano(f func()) {
	d.enCurso.Add(1)
	go func() {
		defer d.enCurso.Done()
		defer func() { _ = recover() }()
		f()
	}()
}

// maxObjs: el número más alto que puede tener un objeto. La norma pone el tope en 8.388.607 (anexo C); un fichero enorme
// puede llevar más, pero no más que lo que ocupa. Una tabla para números disparatados se llevaría toda la memoria.
func (d *Doc) maxObjs() int { return max(1<<23, len(d.Datos)/4) }

// reservar deja sitio en la tabla para el objeto num.
func (d *Doc) reservar(num int) {
	if num > d.maxObjs() {
		return
	}
	if num >= len(d.xref) {
		n := len(d.xref)*2 + 16
		if n <= num {
			n = num + 16
		}
		nx := make([]entrada, n)
		copy(nx, d.xref)
		d.xref = nx
	}
}

func (d *Doc) leerXref() error {
	b := d.Datos
	ini := len(b) - 2048
	if ini < 0 {
		ini = 0
	}
	k := bytes.LastIndex(b[ini:], []byte("startxref"))
	if k < 0 {
		return errors.New("sin startxref")
	}
	off, _, ok := LeerNumero(b, SaltarBlancos(b, ini+k+9))
	o, ok2 := off.(int)
	if !ok || !ok2 {
		return errors.New("startxref inválido")
	}
	vistos := map[int]bool{}
	pos := o
	rota := false // falta parte de la tabla
	for n := 0; n < 1000; n++ {
		if pos <= 0 || vistos[pos] {
			break
		}
		if pos >= len(b) {
			rota = true
			break
		}
		vistos[pos] = true
		var tr Dict
		var err error
		i := SaltarBlancos(b, pos)
		var libres []int
		if bytes.HasPrefix(b[i:], []byte("xref")) {
			tr, libres, err = d.xrefClasica(i + 4)
		} else {
			tr, err = d.xrefStream(i)
		}
		if err != nil {
			if d.Trailer == nil {
				return err
			}
			rota = true
			break
		}
		if d.Trailer == nil {
			d.Trailer = tr
		}
		if xs, ok := tr["XRefStm"].(int); ok {
			// Fichero híbrido (7.5.8.4): los objetos que solo están en este flujo figuran como libres en la tabla, para los
			// lectores que no lo entienden.
			for _, n := range libres {
				d.xref[n].tipo = 0
			}
			if _, err := d.xrefStream(xs); err != nil {
				rota = true
			}
			for _, n := range libres {
				if d.xref[n].tipo == 0 {
					d.xref[n].tipo = 3
				}
			}
		}
		prev, ok := Int(tr["Prev"])
		if r, mal := tr["Prev"].(Ref); mal { // «/Prev 1234 0 R»: el número es la posición
			prev, ok = r.N, true
		}
		if !ok {
			break
		}
		pos = prev
	}
	if d.Trailer == nil {
		return errors.New("sin trailer")
	}
	if rota && d.Trailer["Root"] != nil {
		d.completarXref()
	}
	return nil
}

// completarXref busca por el fichero los objetos que debían estar en la parte de la tabla que no se puede leer. Lo que ya se
// sabe, manda.
func (d *Doc) completarXref() {
	xref, trailer := d.xref, d.Trailer
	if d.reconstruir() == nil {
		if len(d.xref) < len(xref) {
			d.xref = append(d.xref, make([]entrada, len(xref)-len(d.xref))...)
		}
		for n, e := range xref {
			if e.tipo != 0 {
				d.xref[n] = e
			}
		}
	} else {
		d.xref = xref
	}
	d.Trailer = trailer
	d.mu.Lock()
	d.olvidar()
	d.stms = map[int]*objStm{}
	d.mu.Unlock()
}

// xrefClasica lee una tabla y su trailer. Devuelve también los objetos que da por libres.
func (d *Doc) xrefClasica(i int) (tr Dict, libres []int, err error) {
	b := d.Datos
	for {
		i = SaltarBlancos(b, i)
		if i >= len(b) {
			return nil, nil, errors.New("xref truncada")
		}
		if bytes.HasPrefix(b[i:], []byte("trailer")) {
			p := &parser{b: b, i: i + 7}
			o, err := p.objeto(0)
			if err != nil {
				return nil, nil, err
			}
			tr, ok := o.(Dict)
			if !ok {
				return nil, nil, errors.New("trailer inválido")
			}
			return tr, libres, nil
		}
		a, j, ok := LeerNumero(b, i)
		if !ok {
			return nil, nil, errors.New("subsección xref inválida")
		}
		c, j2, ok2 := LeerNumero(b, SaltarBlancos(b, j))
		primero, okA := a.(int)
		cuenta, okC := c.(int)
		if !ok2 || !okA || !okC || cuenta < 0 || primero < 0 || primero > 1<<31-cuenta {
			return nil, nil, errors.New("subsección xref inválida")
		}
		i = j2
		if cuenta > 0 {
			d.reservar(primero + min(cuenta, (len(b)-i)/4+1) - 1) // cada entrada ocupa algo
		}
		for k := 0; k < cuenta; k++ {
			i = SaltarBlancos(b, i)
			// "oooooooooo ggggg n" (lo leemos con tolerancia por si no mide 20 bytes)
			ov, j, ok := LeerNumero(b, i)
			if !ok {
				return nil, nil, errors.New("entrada xref inválida")
			}
			j = SaltarBlancos(b, j)
			_, j, _ = LeerNumero(b, j)
			j = SaltarBlancos(b, j)
			if j >= len(b) {
				return nil, nil, errors.New("xref truncada")
			}
			tipo := b[j]
			i = j + 1
			ofs, _ := Int(ov)
			if k == 0 && primero == 1 && ofs == 0 && tipo == 'f' {
				primero = 0 // la lista empieza por el objeto 0 aunque diga que por el 1
			}
			num := primero + k
			if num == 0 {
				continue
			}
			if tipo == 'n' && num < len(d.xref) && d.xref[num].tipo == 0 {
				d.xref[num] = entrada{off: int64(ofs), tipo: 1}
			} else if tipo == 'f' && num < len(d.xref) && d.xref[num].tipo == 0 {
				d.xref[num].tipo = 3 // libre: bloquea entradas más antiguas
				libres = append(libres, num)
			}
		}
	}
}

func (d *Doc) xrefStream(i int) (Dict, error) {
	b := d.Datos
	// "n g obj"
	_, j, ok := LeerNumero(b, SaltarBlancos(b, i))
	if !ok {
		return nil, errors.New("xref stream: sin número")
	}
	_, j, ok = LeerNumero(b, SaltarBlancos(b, j))
	if !ok {
		return nil, errors.New("xref stream: sin generación")
	}
	j = SaltarBlancos(b, j)
	if !bytes.HasPrefix(b[j:], []byte("obj")) {
		return nil, errors.New("xref stream: sin obj")
	}
	p := &parser{b: b, i: j + 3, doc: nil}
	o, err := p.objeto(0)
	if err != nil {
		return nil, err
	}
	s, ok := o.(*Stream)
	if !ok {
		return nil, errors.New("xref stream: no es un stream")
	}
	datos, err := DecodificarAcotado(s, nil)
	if err != nil {
		return nil, err
	}
	w, ok := s.Dict["W"].(Array)
	if !ok || len(w) < 3 {
		return nil, errors.New("xref stream: /W inválido")
	}
	var ws [3]int
	total := 0
	for k := 0; k < 3; k++ {
		ws[k], _ = Int(w[k])
		if ws[k] < 0 || ws[k] > 8 {
			return nil, errors.New("xref stream: /W inválido")
		}
		total += ws[k]
	}
	if total == 0 {
		return nil, errors.New("xref stream: /W vacío")
	}
	size, _ := Int(s.Dict["Size"])
	indice := []int{0, size}
	if ix, ok := s.Dict["Index"].(Array); ok && len(ix) >= 2 {
		indice = indice[:0]
		for _, v := range ix {
			n, _ := Int(v)
			indice = append(indice, n)
		}
	}
	campo := func(p []byte) int64 {
		var v int64
		for _, c := range p {
			v = v<<8 | int64(c)
		}
		return v
	}
	pos := 0
	for k := 0; k+1 < len(indice); k += 2 {
		primero, cuenta := indice[k], indice[k+1]
		if cuenta > 0 {
			d.reservar(primero + min(cuenta, (len(datos)-pos)/total) - 1)
		}
		for n := 0; n < cuenta; n++ {
			if pos+total > len(datos) {
				break
			}
			fila := datos[pos : pos+total]
			pos += total
			tipo := int64(1)
			if ws[0] > 0 {
				tipo = campo(fila[:ws[0]])
			}
			f1 := campo(fila[ws[0] : ws[0]+ws[1]])
			f2 := campo(fila[ws[0]+ws[1]:])
			num := primero + n
			if num <= 0 || num >= len(d.xref) || d.xref[num].tipo != 0 {
				continue
			}
			switch tipo {
			case 0:
				d.xref[num].tipo = 3
			case 1:
				d.xref[num] = entrada{off: f1, tipo: 1}
			case 2:
				d.xref[num] = entrada{off: f1, idx: int32(f2), tipo: 2}
			}
		}
	}
	return s.Dict, nil
}

// cortado dice si b se acaba a medias de un diccionario.
func cortado(b []byte) bool {
	p := &parser{b: b}
	o, err := p.objeto(0)
	_, dic := o.(Dict)
	return err != nil || dic && !bytes.HasSuffix(bytes.TrimRight(b[:min(p.i, len(b))], "\x00\t\n\f\r "), []byte(">>"))
}

// finDatos da dónde acaban los datos del stream cuyo objeto empieza en i, si su /Length es un número y cuadra; si no, i.
func finDatos(b []byte, i int) int {
	cab := b[i:min(i+2048, len(b))]
	k := bytes.Index(cab, []byte("stream"))
	if k < 0 || bytes.Contains(cab[:k], []byte("endobj")) {
		return i
	}
	l := bytes.LastIndex(cab[:k], []byte("/Length"))
	if l < 0 {
		return i
	}
	n, _, ok := leerEntero(cab, SaltarBlancos(cab, l+7))
	if ini := i + k + 6; ok && n > 0 && n < len(b)-ini {
		if e := SaltarBlancos(b, ini+n); bytes.HasPrefix(b[e:], []byte("endstream")) {
			return e
		}
	}
	return i
}

// objetosDelFichero llama a f con el número y la posición de cada «n g obj» que hay en el fichero, en orden. No mira dentro
// de los datos de los streams, que pueden ser otro PDF. Dice también si el fichero se corta antes de que el objeto acabe:
// entonces, si hay otro con ese número, vale más.
func (d *Doc) objetosDelFichero(f func(num, pos int, corto bool)) {
	b, tope := d.Datos, d.maxObjs()
	// Solo el último puede estar cortado: lo está si detrás no acaba ninguno.
	ultimo := bytes.LastIndex(b, []byte("obj"))
	for i := 0; i < len(b); {
		k := bytes.Index(b[i:], []byte("obj"))
		if k < 0 {
			break
		}
		k += i
		i = k + 3
		// Retrocede: blancos, generación, blancos, número.
		j := k - 1
		for j >= 0 && esBlanco[b[j]] {
			j--
		}
		fg := j + 1
		for j >= 0 && b[j] >= '0' && b[j] <= '9' {
			j--
		}
		if j+1 == fg {
			continue
		}
		fn := j
		for j >= 0 && esBlanco[b[j]] {
			j--
		}
		if j == fn {
			continue
		}
		fin := j + 1
		for j >= 0 && b[j] >= '0' && b[j] <= '9' {
			j--
		}
		if j+1 == fin {
			continue
		}
		num := 0
		for _, c := range b[j+1 : fin] {
			if num = num*10 + int(c-'0'); num > tope {
				break
			}
		}
		if num > 0 && num <= tope {
			f(num, j+1, k == ultimo && cortado(b[i:]))
			i = finDatos(b, i)
		}
	}
}

// reconstruir busca "n g obj" en todo el fichero cuando la xref está rota.
func (d *Doc) reconstruir() error {
	b := d.Datos
	d.xref = nil
	d.Trailer = nil
	var tr Dict
	d.objetosDelFichero(func(num, pos int, corto bool) {
		d.reservar(num)
		if corto && d.xref[num].tipo != 0 {
			return
		}
		d.xref[num] = entrada{off: int64(pos), tipo: 1}
	})
	// Vale el último trailer con catálogo. Cada uno se lee como mucho hasta el siguiente: si no, miles de ellos sin
	// cerrar se leerían enteros hasta el final del fichero.
	for fin := len(b); tr == nil; {
		k := bytes.LastIndex(b[:fin], []byte("trailer"))
		if k < 0 {
			break
		}
		p := &parser{b: b[:fin], i: k + 7}
		if o, err := p.objeto(0); err == nil {
			if t, ok := o.(Dict); ok && t["Root"] != nil {
				tr = t
			}
		}
		fin = k
	}
	tr = d.recuperarComprimidos(tr)
	if tr == nil {
		// Busca un catálogo a mano.
		for n := range d.xref {
			if d.xref[n].tipo == 0 {
				continue
			}
			if dd, ok := d.Obj(n).(Dict); ok && dd["Type"] == Name("Catalog") {
				tr = Dict{"Root": Ref{n, 0}}
				break
			}
		}
	}
	if tr == nil {
		return errors.New("no se encuentra el catálogo")
	}
	d.Trailer = tr
	d.mirados.Store(0) // lo gastado en rehacer la tabla no cuenta para la página
	return nil
}

// recuperarComprimidos completa la xref rehecha con lo que hay dentro de los object streams, y si no hay trailer (tr) lo
// saca del diccionario del último xref stream. De un objeto que esté en varios sitios vale el que va más tarde en el
// fichero, que es como se actualiza un PDF.
func (d *Doc) recuperarComprimidos(tr Dict) Dict {
	var stms []int
	var posTr int64 = -1
	conTrailer := tr != nil
	for n, e := range d.xref {
		if e.tipo != 1 {
			continue
		}
		cab := d.Datos[e.off:min(e.off+2048, int64(len(d.Datos)))]
		if k := bytes.Index(cab, []byte("stream")); k >= 0 {
			cab = cab[:k]
		}
		if k := bytes.Index(cab, []byte("endobj")); k >= 0 {
			cab = cab[:k] // lo que sigue es de otro objeto
		}
		if bytes.Contains(cab, []byte("ObjStm")) {
			stms = append(stms, n)
		} else if !conTrailer && e.off > posTr && bytes.Contains(cab, []byte("XRef")) {
			if s, ok := d.Obj(n).(*Stream); ok && s.Dict["Root"] != nil {
				tr, posTr = s.Dict, e.off
			}
		}
	}
	if len(stms) == 0 {
		return tr
	}
	if tr != nil && tr["Encrypt"] != nil && d.cif == nil {
		// Los object streams van cifrados. Si falta la contraseña ya lo dirá quien abre el documento.
		d.Trailer = tr
		if d.prepararCifrado() != nil {
			return tr
		}
		d.mu.Lock()
		d.olvidar()
		d.stms = map[int]*objStm{}
		d.mu.Unlock()
	}
	sort.Slice(stms, func(i, j int) bool { return d.xref[stms[i]].off < d.xref[stms[j]].off })
	esStm := make(map[int]bool, len(stms))
	for _, n := range stms {
		esStm[n] = true
	}
	for _, n := range stms {
		st, off := d.objStream(n), d.xref[n].off
		if st.err != nil {
			continue
		}
		for k, m := range st.nums {
			m := int(m)
			if m <= 0 || m > d.maxObjs() || esStm[m] {
				continue // un object stream no puede ir dentro de otro
			}
			d.reservar(m)
			if e := d.xref[m]; e.tipo != 1 || e.off < off {
				d.xref[m] = entrada{off: int64(n), idx: int32(k), tipo: 2}
			}
		}
	}
	d.mu.Lock()
	d.olvidar() // lo leído hasta ahora podía ser una versión anterior
	d.mu.Unlock()
	return tr
}

// NumObjetos es el tamaño de la tabla xref.
func (d *Doc) NumObjetos() int { return len(d.xref) }

// objRepetido es un objeto que ya se ha pedido más de una vez.
type objRepetido struct {
	n int
	o any
}

// olvidar vacía la caché de objetos. Se llama con d.mu cogido.
func (d *Doc) olvidar() {
	d.cache = map[int]any{}
	for i := range d.repetidos {
		d.repetidos[i].Store(nil)
	}
}

// Obj devuelve el objeto indirecto número n (nil si no existe).
func (d *Doc) Obj(n int) any {
	if d == nil || n <= 0 || n >= len(d.xref) {
		return nil
	}
	hueco := &d.repetidos[n%len(d.repetidos)]
	if r := hueco.Load(); r != nil && r.n == n {
		return r.o
	}
	d.mu.Lock()
	if o, ok := d.cache[n]; ok {
		if hueco.Load() == nil { // con el cerrojo cogido, como al vaciarlos
			hueco.Store(&objRepetido{n, o})
		}
		d.mu.Unlock()
		return o
	}
	d.mu.Unlock()
	o := d.leerObj(n)
	d.mu.Lock()
	d.cache[n] = o
	d.mu.Unlock()
	return o
}

// cabeceraObj lee "n g obj" en i: el número, la generación y dónde empieza el objeto.
func (d *Doc) cabeceraObj(i int) (num, gen, j int, ok bool) {
	b := d.Datos
	if i < 0 || i >= len(b) {
		return 0, 0, 0, false
	}
	if num, j, ok = leerEntero(b, SaltarBlancos(b, i)); !ok {
		return 0, 0, 0, false
	}
	if gen, j, ok = leerEntero(b, SaltarBlancos(b, j)); !ok {
		return 0, 0, 0, false
	}
	j = SaltarBlancos(b, j)
	return num, gen, j, bytes.HasPrefix(b[j:], []byte("obj"))
}

// buscarObj da dónde está en el fichero el objeto n (el último, que es el vigente) cuando la xref señala mal. -1 si no está.
func (d *Doc) buscarObj(n int) int {
	d.indice.Do(func() {
		d.donde = map[int]int{}
		d.objetosDelFichero(func(num, pos int, corto bool) {
			if _, ya := d.donde[num]; !ya || !corto {
				d.donde[num] = pos
			}
		})
	})
	if i, ok := d.donde[n]; ok {
		return i
	}
	return -1
}

// leerDirecto lee el objeto n, que está tal cual en el fichero (tipo 1). Con sinStms no carga ningún object
// stream (ver parser.sinStms).
func (d *Doc) leerDirecto(n int, sinStms bool) any {
	e := d.xref[n]
	b := d.Datos
	num, gen, j, ok := d.cabeceraObj(int(e.off))
	if !ok || num != n { // no hay ningún objeto, o hay otro
		if _, gen, j, ok = d.cabeceraObj(d.buscarObj(n)); !ok {
			return nil
		}
	}
	// Un objeto sin cerrar se lee hasta el final del fichero; con miles de ellos no se acabaría nunca.
	tope := d.mirados.Load() > 3*int64(len(b))+topeMirados
	if tope {
		b = b[:min(len(b), j+largoTrasTope)]
	}
	p := &parser{b: b, i: j + 3, doc: d, sinStms: sinStms}
	o, err := p.objeto(0)
	d.mirados.Add(int64(p.i - j - p.saltado))
	if err != nil || tope && p.i >= len(b) && len(b) < len(d.Datos) {
		return nil
	}
	if s, ok := o.(*Stream); ok {
		s.Ref = Ref{n, 0}
	}
	if d.cif != nil && n != d.cif.num {
		o = d.cif.objeto(o, n, gen)
	}
	return o
}

// topeMirados: lo que se lee en busca de objetos, además de tres veces el fichero, antes de dar por perdidos los
// que no acaban en largoTrasTope octetos. En un fichero sano cada octeto se mira una o dos veces.
const (
	topeMirados   = 4 << 20
	largoTrasTope = 4096
)

func (d *Doc) leerObj(n int) any {
	e := d.xref[n]
	switch e.tipo {
	case 1:
		return d.leerDirecto(n, false)
	case 4:
		p := &parser{b: d.stmDir[e.off].datos, i: int(e.idx), doc: d}
		o, err := p.objeto(0)
		if err != nil {
			return nil
		}
		return o
	case 2:
		return d.objStream(int(e.off)).objeto(d, n, int(e.idx))
	}
	return nil
}

// objeto lee del object stream el objeto n, que según la tabla es el k-ésimo.
func (st *objStm) objeto(d *Doc, n, k int) any {
	if st.err != nil {
		return nil
	}
	if k < 0 || k >= len(st.offs) || int(st.nums[k]) != n {
		// El índice no cuadra: búsqueda lineal.
		k = -1
		for t, m := range st.nums {
			if int(m) == n {
				k = t
				break
			}
		}
		if k < 0 {
			return nil
		}
	}
	p := &parser{b: st.datos, i: int(st.offs[k]), doc: d}
	o, err := p.objeto(0)
	if err != nil {
		return nil
	}
	return o
}

func (d *Doc) objStream(n int) *objStm {
	d.mu.Lock()
	st := d.stms[n]
	if st == nil {
		st = &objStm{}
		d.stms[n] = st
	}
	d.mu.Unlock()
	st.once.Do(func() {
		quedan := maxRefsStm
		st.cargar(d, n, nil, &quedan)
	})
	return st
}

// sinCola quita los blancos del final, sin retener su memoria si son casi todo: se guardan los datos de todos los leídos.
func sinCola(b []byte) []byte {
	n := len(b)
	for n > 0 && esBlanco[b[n-1]] {
		c := b[n-1]
		n--
		if w := uint64(c) * 0x0101010101010101; n >= 8 {
			for n >= 8 && binary.LittleEndian.Uint64(b[n-8:]) == w {
				n -= 8
			}
		}
	}
	if n++; n >= len(b) { // se deja uno
		return b
	}
	if len(b)-n > 1<<16 && n < len(b)/2 {
		return bytes.Clone(b[:n])
	}
	return b[:n]
}

// maxStmsAnidados: object streams que hay que leer para poder leer otro, como mucho.
const maxStmsAnidados = 4

// maxRefsStm: referencias que se siguen para leer uno (con las de los que necesita), como mucho.
const maxRefsStm = 256

// valorStm resuelve lo que hay en el diccionario de un object stream que se está cargando. No puede pasar por
// Resolver: si el valor está dentro del propio stream (o de otro que necesita este), se esperaría a sí mismo. Los
// streams que hagan falta se cargan aparte, y lo que lleva a uno de los que ya se están cargando (vistos) es nil.
func (d *Doc) valorStm(o any, vistos []int, prof int, quedan *int) any {
	if prof > 8 {
		return nil
	}
	switch v := o.(type) {
	case Ref:
		if *quedan--; *quedan < 0 || v.N <= 0 || v.N >= len(d.xref) {
			return nil
		}
		switch e := d.xref[v.N]; e.tipo {
		case 1:
			o = d.leerDirecto(v.N, true)
		case 2:
			m := int(e.off)
			if len(vistos) >= maxStmsAnidados || slices.Contains(vistos, m) {
				return nil
			}
			st := &objStm{}
			st.cargar(d, m, vistos, quedan)
			o = st.objeto(d, v.N, int(e.idx))
		default:
			o = d.leerObj(v.N)
		}
		return d.valorStm(o, vistos, prof+1, quedan)
	case Array:
		r := make(Array, len(v))
		for i, x := range v {
			r[i] = d.valorStm(x, vistos, prof+1, quedan)
		}
		return r
	case Dict:
		r := make(Dict, len(v))
		for k, x := range v {
			r[k] = d.valorStm(x, vistos, prof+1, quedan)
		}
		return r
	}
	return o
}

// cargar lee el object stream n; vistos son los que se están cargando y lo necesitan.
func (st *objStm) cargar(d *Doc, n int, vistos []int, quedan *int) {
	// Un object stream no puede ir dentro de otro: siempre está tal cual en el fichero.
	var s *Stream
	if n > 0 && n < len(d.xref) && d.xref[n].tipo == 1 {
		s, _ = d.leerDirecto(n, true).(*Stream)
	}
	if s == nil {
		st.err = errors.New("object stream ausente")
		return
	}
	vistos = append(vistos[:len(vistos):len(vistos)], n)
	dic := make(Dict, len(s.Dict))
	for k, v := range s.Dict {
		switch k {
		case "N", "First", "Filter", "F", "DecodeParms", "DP":
			v = d.valorStm(v, vistos, 0, quedan)
		}
		dic[k] = v
	}
	copia := *s
	s = &copia
	s.Dict = dic
	datos, err := DecodificarAcotado(s, d)
	if err != nil {
		st.err = err
		return
	}
	datos = sinCola(datos)
	first, _ := Int(dic["First"])
	dichos, _ := Int(dic["N"])
	if first < 0 || first > len(datos) {
		st.err = errors.New("object stream inválido")
		return
	}
	st.datos = datos
	// Si /N falta o se queda corto, los que quepan antes del primer objeto (cada uno, al menos "n p ").
	dichos = min(max(dichos, 0), 1<<24)
	cuantos := max(dichos, first/4+1)
	cabida := min(cuantos, len(datos)/4+1) // cada uno, al menos "n p "
	st.offs = make([]int32, 0, cabida)
	st.nums = make([]int32, 0, cabida)
	i := 0
	for k := 0; k < cuantos; k++ {
		if k >= dichos && SaltarBlancos(datos, i) >= first {
			break
		}
		na, j, ok := leerEntero(datos, SaltarBlancos(datos, i))
		if !ok {
			a, j1, ok := LeerNumero(datos, SaltarBlancos(datos, i))
			if !ok {
				break
			}
			na, _ = Int(a)
			j = j1
		}
		nb, j2, ok := leerEntero(datos, SaltarBlancos(datos, j))
		if !ok {
			b, j3, ok := LeerNumero(datos, SaltarBlancos(datos, j))
			if !ok {
				break
			}
			nb, _ = Int(b)
			j2 = j3
		}
		i = j2
		pos := first + nb
		if nb < 0 || nb > len(datos) || pos > len(datos) {
			pos = len(datos) // fuera: no hay objeto
		}
		if na < 0 || na > math.MaxInt32 {
			na = 0
		}
		st.nums = append(st.nums, int32(na))
		st.offs = append(st.offs, int32(pos))
	}
}

// PrecargarObjStms descomprime en paralelo todos los object streams del documento. Sirve cuando hay que
// recorrer muchos objetos repartidos por ellos (árboles de páginas enormes).
func (d *Doc) PrecargarObjStms() {
	d.precarga.Do(d.precargar)
}

func (d *Doc) precargar() {
	vistos := make([]bool, len(d.xref))
	var lista []int
	for _, e := range d.xref {
		if e.tipo == 2 && e.off > 0 && int(e.off) < len(vistos) && !vistos[e.off] {
			vistos[e.off] = true
			lista = append(lista, int(e.off))
		}
	}
	if len(lista) < 8 {
		return
	}
	var wg sync.WaitGroup
	trabajos := make(chan int, len(lista))
	for _, n := range lista {
		trabajos <- n
	}
	close(trabajos)
	nodos := make([]nodoIdx, len(d.xref))
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range trabajos {
				// Cada stream se indexa nada más descomprimirlo, mientras sigue en la caché.
				indexarStm(d.objStream(n), nodos)
			}
		}()
	}
	wg.Wait()
	d.nodos = nodos
	// Acceso directo: cada entrada de un objeto comprimido apunta ya a su posición dentro de los datos
	// descomprimidos (tipo 4), sin cerrojo ni búsqueda.
	dir := make([]*objStm, len(d.xref))
	for _, n := range lista {
		if st := d.stms[n]; st != nil && st.err == nil {
			dir[n] = st
		}
	}
	// Cada entrada es independiente: la tabla (millones de entradas) se reparte entre los hilos.
	nh := runtime.NumCPU()
	for h := 0; h < nh; h++ {
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			for n := a; n < b; n++ {
				e := d.xref[n]
				ok := e.tipo == 2 && int(e.off) < len(dir)
				var st *objStm
				k := int(e.idx)
				if ok {
					st = dir[e.off]
					ok = st != nil && k >= 0 && k < len(st.offs) && int(st.nums[k]) == n
				}
				if !ok {
					// Un nodo indexado desde un stream que la tabla no reconoce como suyo (una revisión
					// posterior lo cambió, por ejemplo) no vale: así el recorrido no tiene que mirar la tabla
					// en cada salto.
					if n < len(nodos) && nodos[n].fl != 0 {
						nodos[n] = nodoIdx{}
					}
					continue
				}
				d.xref[n] = entrada{off: e.off, idx: st.offs[k], tipo: 4}
			}
		}(len(d.xref)*h/nh, len(d.xref)*(h+1)/nh)
	}
	wg.Wait()
	d.stmDir = dir
}

// longitud resuelve el /Length de un stream. Si es una referencia, el objeto se lee sin resolver a su vez
// el /Length de lo que encuentre: un /Length que apunta a su propio stream (o a otro que apunta al primero)
// no lleva a una recursión sin fin.
// Con sinStms, uno que esté dentro de un object stream se da por desconocido (ver parser.sinStms).
func (d *Doc) longitud(o any, sinStms bool) any {
	r, ok := o.(Ref)
	if !ok {
		return o
	}
	n := r.N
	if n <= 0 || n >= len(d.xref) {
		return nil
	}
	d.mu.Lock()
	v, ok := d.cache[n]
	d.mu.Unlock()
	if ok {
		return v
	}
	var b []byte
	i := 0
	switch e := d.xref[n]; e.tipo {
	case 1:
		bb, j, ok := d.bytesObj(n)
		if !ok {
			return nil
		}
		b, i = bb, j
	case 4:
		b, i = d.stmDir[e.off].datos, int(e.idx)
	default:
		if sinStms {
			return nil
		}
		return d.Resolver(o)
	}
	p := &parser{b: b, i: i}
	v, err := p.objeto(0)
	if err != nil {
		return nil
	}
	return v
}

// Resolver sigue las referencias indirectas.
func (d *Doc) Resolver(o any) any {
	for k := 0; k < 32; k++ {
		r, ok := o.(Ref)
		if !ok {
			return o
		}
		o = d.Obj(r.N)
	}
	return nil
}

// Atajos para leer valores ya resueltos.
func (d *Doc) Dic(o any) Dict {
	switch v := d.Resolver(o).(type) {
	case Dict:
		return v
	case *Stream:
		return v.Dict
	}
	return nil
}

func (d *Doc) Arr(o any) Array {
	a, _ := d.Resolver(o).(Array)
	return a
}

func (d *Doc) Num(o any) (float64, bool) { return Num(d.Resolver(o)) }

func (d *Doc) Nombre(o any) Name {
	n, _ := d.Resolver(o).(Name)
	return n
}

func (d *Doc) Str(o any) *Stream {
	s, _ := d.Resolver(o).(*Stream)
	return s
}

// Nums lee un array de números.
func (d *Doc) Nums(o any) []float64 {
	a := d.Arr(o)
	out := make([]float64, 0, len(a))
	for _, v := range a {
		f, _ := d.Num(v)
		out = append(out, f)
	}
	return out
}

// Catalogo devuelve el diccionario /Root.
func (d *Doc) Catalogo() Dict { return d.Dic(d.Trailer["Root"]) }
