package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"os"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"gopdf/pdf"
)

// Recorte: zona donde se puede pintar. Cov nil significa el rectángulo R entero.
type Recorte struct {
	R   IRect
	Cov *Cobertura
	// Con tr, el recorte son intervalos exactos por subfila y Cov se calcula cuando hace falta.
	tr         *tramos
	repuesto   *tramos
	dueño      *Interprete
	compartido bool
	multihilo  bool // lo leen varios hilos (ver compartirRecorte): no se toca
	// Intersecciones aplazadas: el recorte es tr ∩ cada una de ops, en orden (ver clipaplazado.go). R es
	// entonces una caja que lo contiene, no la ajustada. mu protege la aplicación de ops.
	ops       []opRecorte
	nPtos     int
	holgada   IRect // la R de antes de aplicar ops, si era mayor: quien pregunta puede tener aún esa (ver lleno)
	mu        sync.Mutex
	muCov     sync.Mutex                  // para calcular Cov una sola vez
	lista     atomic.Pointer[Cobertura]   // Cov, ya calculada
	filas     atomic.Pointer[filasLlenas] // ver lleno
	preguntas atomic.Int32                // ver lleno
	// Un rectángulo con bordes a mitad de píxel: marco son sus intervalos, dentro los píxeles que cubre del
	// todo y copia el mismo recorte con tr (ver marco.go).
	marco  *tramos
	hecho  *marcoHecho
	dentro IRect
	copia  *Recorte
	// El trazado de un recorte que no está dentro de otro: su cobertura es su área, como la de un relleno (ver recorteexacto.go).
	fuera  int // cuántos padres tiene, como mucho (ver padreDe)
	figura *figuraRecorte
	origen *Recorte // el marco del que es copia, mientras no se estreche: comparten la cobertura, con lo pintado en su borde
	recto  bool     // es el rectángulo q (sin contar lo que se ve del lienzo)
	q      Rect
	lado   IRect      // el que comparten, en píxeles
	vecino *Cobertura // la del recorte con el que se pintó justo antes que con este (ver anotarRecorte)
	padre  *Recorte   // el recorte dentro del que se hizo este, si no era un rectángulo de píxeles enteros (ver bordes.go)
}

// Color de relleno o de trazo.
type Color struct {
	Esp     EspacioColor
	C       []float64
	Patron  *Patron
	r, g, b float32
}

// fijar pone el color de componentes v en el espacio esp (len(v) == esp.N() > 0). Los componentes no se
// guardan: lo único que se usa de ellos es su RGB, y guardarlos costaba memoria nueva por cada operador de
// color (un millón en un plano enorme).
func (c *Color) fijar(esp EspacioColor, v []float64) {
	*c = Color{Esp: esp}
	c.r, c.g, c.b = esp.RGB(v)
}

// fijarColor pone en col, sin cambiarle el espacio, el color de componentes v.
func (it *Interprete) fijarColor(col *Color, v []float64) {
	e := col.Esp
	if !cambiaConIntento(e) {
		col.fijar(e, v)
		return
	}
	// Se guardan por si el propósito cambia antes de pintar. De una pieza grande, para no pedir memoria en cada color.
	if len(it.componentes) < len(v) {
		it.componentes = make([]float64, 512)
	}
	n := copy(it.componentes, v)
	*col = Color{Esp: e, C: it.componentes[:n:n]}
	it.componentes = it.componentes[n:]
	col.actualizar(it.gs.Intento)
}

// actualizar rehace el color con el propósito i a partir de sus componentes, si las tiene.
func (c *Color) actualizar(i uint8) {
	e := c.Esp
	if p, ok := e.(esPatron); ok {
		e = p.base
	}
	if e == nil || e.N() == 0 || len(c.C) < e.N() {
		return
	}
	c.r, c.g, c.b = conIntento(e, i).RGB(c.C)
}

// ponerIntento: el propósito vale para lo que se pinte desde ahora, también con los colores ya puestos (8.6.5.8).
func (it *Interprete) ponerIntento(n pdf.Name) {
	gs := &it.gs
	if i := leerIntento(n); i != gs.Intento {
		gs.Intento = i
		gs.Relleno.actualizar(i)
		gs.Trazo.actualizar(i)
	}
}

// Estado gráfico.
type Estado struct {
	recPropio bool // en la pila: el recorte no estaba compartido antes de este q
	// recCortado: el recorte solo está compartido por haber empezado un trozo (ver interpar.go).
	recCortado bool
	sinGuardar int // los q que no han cabido en la pila (ver maxPila): a cada uno le toca su Q
	CTM        Matriz
	Rec        *Recorte
	Relleno    Color
	Trazo      Color
	Estilo     Estilo
	AlfaR      float32
	AlfaT      float32
	Modo       Fusion
	Mascara    *Cobertura
	Intento    uint8          // el propósito del color (ver conIntento)
	SinTK      bool           // /TK false (ver letraspisadas.go)
	Trans      *transferencia // /TR o /TR2; nil, la identidad
	Texto      EstadoTexto
}

// Interprete ejecuta un stream de contenido sobre un lienzo.
type Interprete struct {
	ultBT busquedaBT // ver opacasConOtras
	// fondo: el lienzo de la página aún no tiene su blanco. Se pinta antes de lo primero que pinte, salvo
	// si eso es un relleno opaco que cubre la página entera: entonces se llena directamente con su color
	// (una pasada de memoria en vez de dos). Solo en el intérprete de la página (ver DibujarPagina).
	fondo *Lienzo
	// enBandas: dibuja una banda de la página (ver dibujarPorBandas). Las cachés cuyo contenido depende de
	// quién las llena primero (grupos, teselas) no se usan: ver salirDeBandas.
	enBandas  *controlBandas
	vecesHora int              // operadores desde que empezó la banda (ver mirarHora)
	enCopia   bool             // dibuja una copia para las cachés (ver copiaBandas)
	liso      rellenoLiso      // ver juntas.go
	soloAlfa  bool             // sin modos de fusión: solo importa la opacidad (ver grupoFundido)
	parte     *parteTinta      // los colores van en esta parte de un espacio que no es RGB; nil, en RGB (ver tinta.go)
	comunes   *mascarasComunes // las de lo que se dibuja una vez por parte
	sinTrans  bool             // dentro de algo que no es opaco: ver transferencia.go
	soloForma bool             // sin opacidades, máscaras ni modos (ver exclusionforma.go)
	puntos    int              // si no es cero, la página se dibuja punto a punto, con estos de lado por píxel (ver puntoapunto.go)
	alDoble   bool             // dentro de un grupo que ya se dibuja al doble (ver grupoDoble)
	// En una banda, lo que se puede saltar del contenido en curso, o lo que se va apuntando de él (ver saltos.go).
	saltos *saltosContenido
	apunte *apunteSaltos
	// filasT3: las filas que tocan los glifos Type 3 que ya se han dibujado, en una banda.
	filasT3 map[claveT3]filasT3
	covs    *covsBanda    // las de los recortes, para devolver su memoria al acabar
	guia    *guiaSaltos   // la del contenido de la página, hasta que empieza
	espera  time.Duration // lo que se ha estado parado esperándola
	// unaSola: lo que la banda ha gastado (o esperado) en lo que solo se hace una vez por página, en nanosegundos.
	unaSola *atomic.Int64
	// colaParaQuienLlama: al acabar el contenido no se vacía la cola del lienzo; la pinta quien llama (la
	// página la pinta y la convierte a RGB en una sola pasada, ver Lienzo.vaciarYConvertir).
	colaParaQuienLlama bool

	porDefecto [5]EspacioColor // ver dispositivo

	hueco *Cobertura // lo que el relleno en curso no debe pintar, porque lo tapará su trazo (ver rellenarYTrazar)

	lienzoVacio bool    // el destino no tiene nada pintado todavía (ver formulario)
	lineas      Lineas  // búfer de segmentos que se reutiliza entre trazados
	trBase      *tramos // ver rectBase
	rBase       IRect
	trTemp      *tramos        // intervalos de un trazado de recorte, antes de intersecarlos
	marcos      [4]*marcoHecho // los últimos recortes rectangulares (ver recortarMarco)
	sigMarco    int
	doc         *pdf.Doc
	dest        *Lienzo
	gs          Estado
	pila        []Estado
	recursos    pdf.Dict
	padre       *Interprete // el del contenido que usa este (un formulario, un patrón...); nil en la página
	// Contenido marcado abierto (true si es una sección /OC oculta) y cuántas ocultas hay abiertas.
	marcas    []bool
	oculto    int
	tr        Trazado
	recPend   int // 0 nada, 1 no nulo, 2 par-impar
	prof      int
	activos   *activo       // ver entrar
	trabajo   *atomic.Int64 // ver gastar
	vistos    *sync.Map     // contenidos anidados que ya se han ejecutado
	pisados   *cuentaPisados
	fundido   *cuentaFundido // ver patronConFondo
	enTiras   bool           // ver bytesNivel
	enGlifo   bool           // dentro de un glifo Type 3: sus mapas de bits no se ajustan a píxeles enteros
	c         *Caches
	txt       textoActivo
	guardadas letrasGuardadas // ver letraspisadas.go
	enTrozos  bool            // un contenido enorme, que se interpreta por trozos: no se buscan recortes vecinos ni letras que se pisen
	ultRec    *Recorte        // el recorte con el que se ha pintado lo último (ver anotarRecorte)
	// Para grupos de transparencia: el lienzo donde está todo el dispositivo.
	pagina IRect
	// borde: dónde acaba la página en dest, en píxeles (ver escalas), o cero si dest no es el lienzo de la página.
	borde [2]float64
	// Espacio por defecto del contenido actual (para las matrices de los patrones).
	baseFija *Matriz
	// Relleno opaco aplazado (ver clipspans.go).
	pend *pinturaPend
	// Cuántas veces más fino que el dispositivo real es este lienzo (copias canónicas de grupos).
	sobre float64
	// Lienzo del intérprete padre: si es el mismo, la cola de pintura la vacía él.
	destPadre *Lienzo
	// directas: celdas de cada patrón ya dibujadas en su sitio en esta página (ver mejorDirecto). nil en los
	// trozos que se interpretan en paralelo, que no tienen un orden: ahí no se usa.
	directas map[*pdf.Stream]float64
	// formaPunto: la del último trazo de longitud cero (ver trazoPunto).
	formaPunto *formaPunto
	numsColor  [32]float64 // componentes de sc, scn... (ver operadorColor)
	polMin     [64]float64 // memoria de trabajo de rellenoMinimo
	numsOp     [6]float64  // operandos numéricos del operador en curso (ver operador)
	// Último espacio de color con nombre (cs/CS) y última fuente (Tf): en el contenido se repiten
	// seguidos y así no se buscan otra vez en los recursos ni en las cachés compartidas.
	componentes []float64 // ver fijarColor
	ultCs       struct {
		nombre []byte
		esp    EspacioColor
		ini    []float64
	}
	ultTf struct {
		nombre []byte
		f      *Tipo
	}
	// Última combinación de recorte y máscara suave (grupos cacheados).
	memoMasc struct {
		rc  *Recorte
		m   *Cobertura
		res *Cobertura
	}
	// Últimas máscaras suaves de este contenido: suele elegir la misma varias veces seguidas (ver mascaraSuave).
	ultMasc [2]mascHecha
	// Interpretación por trozos (ver interpar.go). soloEstado: la pasada que solo lleva el estado, sin
	// pintar. prefijo: las partes del trazado actual hechas en trozos anteriores, que se juntan con
	// it.tr cuando hace falta su geometría.
	soloEstado     bool
	completos      map[*pdf.Stream]pdf.Dict // ver completar.go
	recorteCortado bool                     // se ha estrechado un recorte con recCortado
	// colorFijo: dentro de un glifo Type 3 que empieza con d1, o de un patrón sin color, los colores no cuentan.
	colorFijo   bool
	prefijo     []*parteTrazado
	reinicios   int                   // trazados acabados (finTrazado)
	gastoCampos int                   // ver maxCampos
	letrasCampo map[string]letraCampo // ver ampliar
	sinEI       *byte                 // el último octeto del contenido en el que ya no queda ningún EI (ver imagenEnLinea)
}

func (it *Interprete) base() Matriz {
	if it.baseFija != nil {
		return *it.baseFija
	}
	return Identidad
}

// Profundidad máxima de formularios y patrones anidados. La norma no pone tope; lo que cuestan lo mide gastar.
const profMax = 1024

// profHonda: a partir de aquí, lo que se rellena cuenta como trabajo (ver gastar). Con unos pocos niveles que se llaman diez veces
// cada uno, el contenido no llega al tope y los rellenos tardan minutos. La primera vez que se ejecuta cada contenido no cuenta:
// eso no crece más que el fichero.
const profHonda = 5

func nuevoInterprete(doc *pdf.Doc, dest *Lienzo, ctm Matriz, rec *Recorte, recursos pdf.Dict, c *Caches, pagina IRect) *Interprete {
	it := &Interprete{doc: doc, dest: dest, recursos: recursos, c: c, pagina: pagina, trabajo: new(atomic.Int64), vistos: new(sync.Map), pisados: new(cuentaPisados), fundido: &cuentaFundido{tope: maxFundido}, directas: map[*pdf.Stream]float64{}}
	it.gs = estadoInicial(ctm, rec)
	it.txt.tm, it.txt.tlm = Identidad, Identidad // hay quien escribe sin BT
	// Como un q antes del contenido: una Q de más vuelve al estado inicial (y las siguientes no hacen nada).
	it.pila = append(it.pila, it.gs)
	return it
}

// memoriaInterprete: las listas de trabajo de un intérprete (el trazado, su aplanado y sus segmentos), que
// crecen con el dibujo. Pasan de un intérprete a otro: al dibujar por bandas, o varias páginas, si cada uno
// empezara con ellas vacías volvería a pedir y copiar lo mismo una y otra vez.
type memoriaInterprete struct {
	ops    []uint8
	p      []float64
	bufP   []float64
	bufOut []Polilinea
	segs   []float64
}

var poolMemoria = sync.Pool{New: func() any { return new(memoriaInterprete) }}

// tomarMemoria da a it las listas de otro que acabó, si las hay.
func (it *Interprete) tomarMemoria() {
	m := poolMemoria.Get().(*memoriaInterprete)
	it.tr.Ops, it.tr.P, it.tr.bufP, it.tr.bufOut, it.lineas.S = m.ops, m.p, m.bufP, m.bufOut, m.segs
	*m = memoriaInterprete{}
	poolMemoria.Put(m)
}

// maxMemoria: elementos de una lista a partir de los que no se guarda (dibujos enormes).
const maxMemoria = 4 << 20

// devolverMemoria guarda las listas de it, que ya no se puede usar.
func (it *Interprete) devolverMemoria() {
	m := poolMemoria.Get().(*memoriaInterprete)
	*m = memoriaInterprete{}
	if max(cap(it.tr.Ops), cap(it.tr.P), cap(it.tr.bufP), cap(it.tr.bufOut), cap(it.lineas.S)) <= maxMemoria {
		clear(it.tr.bufOut[:cap(it.tr.bufOut)])
		*m = memoriaInterprete{it.tr.Ops[:0], it.tr.P[:0], it.tr.bufP[:0], it.tr.bufOut[:0], it.lineas.S[:0]}
	}
	it.tr, it.lineas = Trazado{}, Lineas{}
	poolMemoria.Put(m)
}

// pagadoUnaVez apunta que lo hecho desde t no se repite en cada banda.
func (it *Interprete) pagadoUnaVez(t time.Time) {
	if it.unaSola != nil && !it.enCopia {
		it.unaSola.Add(int64(time.Since(t)))
	}
}

// covsBanda: las coberturas de los recortes de intervalos que se han hecho en una banda.
type covsBanda struct {
	mu sync.Mutex
	l  []*Cobertura
}

// soltarMarcos devuelve la cobertura de los recortes de it. Solo cuando ya no queda nada por pintar con
// ellos: lo hace cada banda al acabar.
func (it *Interprete) soltarMarcos() {
	for i, m := range it.marcos {
		if m != nil && m.cov != nil {
			m.cov.Soltar()
			it.marcos[i] = nil
		}
	}
	if it.covs != nil {
		for _, c := range it.covs.l {
			c.Soltar()
		}
		it.covs.l = nil
	}
}

func estadoInicial(ctm Matriz, rec *Recorte) Estado {
	return Estado{
		CTM:     ctm,
		Rec:     rec,
		Relleno: Color{Esp: esGray{}, C: []float64{0}},
		Trazo:   Color{Esp: esGray{}, C: []float64{0}},
		Estilo:  Estilo{Ancho: 1, Inglete: 10},
		AlfaR:   1,
		AlfaT:   1,
		Texto:   EstadoTexto{Tz: 1},
	}
}

// operando de la pila del intérprete de contenidos.
var operandosLibres prestados[[64]operando]

type operando struct {
	t uint8 // 0 número, 1 nombre, 2 cadena, 3 objeto, 4 otro
	n float64
	s []byte
	o any
}

const (
	tNum = iota
	tNombre
	tCadena
	tObj
	tOtro
	tLista // un array de cadenas y números, tal cual en el contenido (ver listaCruda)
)

// Ejecutar interpreta un stream de contenido.
func (it *Interprete) Ejecutar(b []byte) {
	if len(b) >= umbralLexPar && !sinLexPar {
		it.ejecutarParalelo(b)
		return
	}
	if it.ejecutarConSaltos(b) {
		return
	}
	it.ejecutarSeguido(b)
}

// ejecutarSeguido ejecuta b de principio a fin.
func (it *Interprete) ejecutarSeguido(b []byte) {
	ops := operandosLibres.tomar()
	it.ejecutarDesde(b, 0, ops, 0)
	clear(ops[:])
	operandosLibres.devolver(ops)
}

var sinLexPar = os.Getenv("GOPDF_SINLEXPAR") != ""

// ejecutarDesde interpreta b desde i, con n operandos ya pendientes en ops.
func (it *Interprete) ejecutarDesde(b []byte, i int, opsP *[64]operando, n int) {
	ops := opsP
	// En una banda (ver saltos.go): el próximo salto y dónde empieza.
	prox, k := math.MaxInt, 0
	if it.saltos != nil {
		i, k, prox = it.saltar(i, 0)
	}
	for i < len(b) {
		if i >= prox {
			if i, k, prox = it.saltar(i, k); i >= len(b) {
				break
			}
		}
		c := b[i]
		if pdf.EsBlanco(c) {
			i++
			continue
		}
		switch {
		case c == '%':
			i = finComentario(b, i)
			continue
		case c == '/':
			nm, j := pdf.LeerNombre(b, i)
			i = j
			if n < len(ops) {
				ops[n] = operando{t: tNombre, s: []byte(nm)}
				n++
			}
			continue
		case c == '(':
			s, j := pdf.LeerLiteral(b, i)
			i = j
			if n < len(ops) {
				ops[n] = operando{t: tCadena, s: []byte(s)}
				n++
			}
			continue
		case c == '<':
			if i+1 < len(b) && b[i+1] == '<' {
				o, j := leerObjetoContenido(b, i)
				i = j
				if n < len(ops) {
					ops[n] = operando{t: tObj, o: o}
					n++
				}
				continue
			}
			s, j := pdf.LeerHex(b, i)
			i = j
			if n < len(ops) {
				ops[n] = operando{t: tCadena, s: []byte(s)}
				n++
			}
			continue
		case c == '[':
			if j := listaCruda(b, i); j > 0 {
				if n < len(ops) {
					ops[n] = operando{t: tLista, s: b[i:j:j]}
					n++
				}
				i = j
				continue
			}
			o, j := leerObjetoContenido(b, i)
			i = j
			if n < len(ops) {
				ops[n] = operando{t: tObj, o: o}
				n++
			}
			continue
		case c == ']' || c == '>' || c == ')' || c == '{' || c == '}':
			i++
			continue
		case c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9'):
			v, j := leerNumeroRapido(b, i)
			i = j
			if n < len(ops) {
				ops[n] = operando{t: tNum, n: v}
				n++
			}
			continue
		}
		// Operador.
		j := i
		for j < len(b) && pdf.EsRegular(b[j]) {
			j++
		}
		op := b[i:j]
		i = j
		if len(op) == 0 {
			i++
			continue
		}
		if len(op) == 2 && op[0] == 'B' && op[1] == 'I' {
			if a := it.apunte; a != nil {
				a.imagenEnLinea(it)
			}
			it.liso.vale = false
			it.ultRec = nil
			i = it.imagenEnLinea(b, i)
			if a := it.apunte; a != nil {
				a.previo = int32(i)
			}
			n = 0
			continue
		}
		switch string(op) {
		case "true", "false", "null":
			if n < len(ops) {
				ops[n] = operando{t: tOtro, n: b2f(string(op) == "true")}
				n++
			}
			continue
		}
		if len(op) == 2 && op[0] == 'B' && op[1] == 'T' {
			it.txt.todas = it.opacasConOtras(b, i)
		}
		if it.apunte != nil {
			it.operadorApuntado(op, ops[:n], i)
		} else {
			it.operador(op, ops[:n])
		}
		it.mirarHora()
		n = 0
	}
	it.vaciarPend()
	it.vaciarColaPropia()
}

// leerNumeroRapido lee un número de un contenido como float64.
func leerNumeroRapido(b []byte, i int) (float64, int) {
	j := i
	neg := false
	if b[j] == '+' || b[j] == '-' {
		neg = b[j] == '-'
		j++
		// "--1" y similares: se toleran.
		for j < len(b) && (b[j] == '-' || b[j] == '+') {
			j++
		}
	}
	var ent uint64
	dig := 0
	if j+8 <= len(b) {
		// Hasta 8 cifras de una vez (lo normal); si son 8, sigue el bucle con las demás.
		dig, ent = cifras8(b, j)
		j += dig
		if dig < 8 {
			goto finEnt
		}
	}
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		if dig < 19 {
			ent = ent*10 + uint64(b[j]-'0')
		}
		dig++
		j++
	}
finEnt:
	v := float64(ent)
	if dig > 19 {
		v *= math.Pow10(dig - 19)
	}
	if j < len(b) && b[j] == '.' {
		j++
		var frac uint64
		fd := 0
		if j+8 <= len(b) {
			n, x := cifras8(b, j)
			frac, fd, j = x, n, j+n
			if n < 8 {
				goto finFrac
			}
		}
		for j < len(b) && b[j] >= '0' && b[j] <= '9' {
			if fd < 18 {
				frac = frac*10 + uint64(b[j]-'0')
				fd++
			}
			j++
		}
	finFrac:
		if fd > 0 {
			if dig+fd <= 15 {
				// Exacto: entero de hasta 15 cifras entre potencia de 10 exacta.
				v = float64(ent*pow10uT[fd]+frac) / pow10f[fd]
			} else {
				pv, _, ok := pdf.LeerNumero(b, i)
				if ok {
					if f, ok := pdf.Num(pv); ok {
						for j < len(b) && pdf.EsRegular(b[j]) {
							j++
						}
						return f, j
					}
				}
				v += float64(frac) / pow10f[fd]
			}
		}
	}
	// Basura pegada al número (p. ej. "1.2.3"): se ignora.
	for j < len(b) && pdf.EsRegular(b[j]) {
		j++
	}
	if neg {
		v = -v
	}
	return v, j
}

// cifras8: cuántas cifras seguidas empiezan en b[j] mirando solo b[j:j+8] (8 si lo son todos) y su valor.
// Sin bucles (SWAR): una máscara marca los bytes que no son cifra y tres multiplicaciones juntan las cifras
// de dos en dos, de cuatro en cuatro y de ocho en ocho. Necesita j+8 <= len(b).
func cifras8(b []byte, j int) (int, uint64) {
	v := binary.LittleEndian.Uint64(b[j:])
	// Por byte c: c-'0' se pasa por debajo si c < '0' y c+0x46 llega a 0x80 si c > '9' (los préstamos y
	// acarreos solo afectan a bytes por encima del primero que no es cifra, que no se miran).
	t := v - 0x3030303030303030
	no := (t | (v + 0x4646464646464646)) & 0x8080808080808080
	n := bits.TrailingZeros64(no) >> 3
	if n == 0 {
		return 0, 0
	}
	// Las n cifras arriba y ceros debajo (ceros a la izquierda); la primera cifra es el byte más bajo.
	x := t << (64 - 8*uint(n))
	x = (x * (10<<8 + 1)) >> 8
	x = ((x & 0x00FF00FF00FF00FF) * (100<<16 + 1)) >> 16
	x = ((x & 0x0000FFFF0000FFFF) * (10000<<32 + 1)) >> 32
	return n, x & 0xFFFFFFFF
}

var pow10uT = [...]uint64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18}

var pow10f = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18}

// leerObjetoContenido lee un array o diccionario dentro de un contenido.
func leerObjetoContenido(b []byte, i int) (any, int) {
	o, j := pdf.ObjetoDirecto(b, i)
	if j <= i {
		j = i + 1
	}
	return o, j
}

func (it *Interprete) nums(ops []operando, k int) bool {
	if len(ops) < k {
		return false
	}
	for _, o := range ops[len(ops)-k:] {
		if o.t != tNum {
			return false
		}
	}
	return true
}

// espiaOperador, si no es nil, ve cada operador con sus operandos antes de ejecutarlo (para las pruebas).
var espiaOperador func(op []byte, ops []operando)

// dispositivo es el espacio de los operadores g, rg y k (n componentes): el del dispositivo, salvo que los recursos
// digan otro con /DefaultGray, /DefaultRGB o /DefaultCMYK (8.6.5.6).
func (it *Interprete) dispositivo(n int) EspacioColor {
	if e := it.porDefecto[n]; e != nil {
		return e
	}
	e := it.parte.envolver(it.c.espacio(it.doc, [...]pdf.Name{1: "DeviceGray", 3: "DeviceRGB", 4: "DeviceCMYK"}[n], it.recursos))
	it.porDefecto[n] = e
	return e
}

// operadorColor ejecuta un operador de color.
func (it *Interprete) operadorColor(op string, ops []operando) {
	gs := &it.gs
	a := func(k int) []float64 {
		if !it.nums(ops, k) {
			return nil
		}
		r := it.numsOp[:k]
		for i := 0; i < k; i++ {
			r[i] = ops[len(ops)-k+i].n
		}
		return r
	}
	switch op {
	case "g":
		if v := a(1); v != nil {
			gs.Relleno.fijar(it.dispositivo(1), v)
		}
	case "G":
		if v := a(1); v != nil {
			gs.Trazo.fijar(it.dispositivo(1), v)
		}
	case "rg":
		if v := a(3); v != nil {
			gs.Relleno.fijar(it.dispositivo(3), v)
		}
	case "RG":
		if v := a(3); v != nil {
			gs.Trazo.fijar(it.dispositivo(3), v)
		}
	case "k":
		if v := a(4); v != nil {
			gs.Relleno.fijar(it.dispositivo(4), v)
		}
	case "K":
		if v := a(4); v != nil {
			gs.Trazo.fijar(it.dispositivo(4), v)
		}
	case "cs", "CS":
		if len(ops) >= 1 {
			var col Color
			if u := &it.ultCs; ops[len(ops)-1].t == tNombre && u.esp != nil && bytes.Equal(u.nombre, ops[len(ops)-1].s) {
				col = Color{Esp: u.esp, C: u.ini}
			} else {
				var o any
				if ops[len(ops)-1].t == tNombre {
					o = pdf.Name(ops[len(ops)-1].s)
				} else {
					o = ops[len(ops)-1].o
				}
				esp := it.c.espacio(it.doc, o, it.recursos)
				if !espacioValido(it.doc, o, it.recursos, esp) {
					return
				}
				esp = it.parte.envolver(esp)
				col = Color{Esp: esp, C: esp.Inicial()}
				if ops[len(ops)-1].t == tNombre {
					u.nombre = append(u.nombre[:0], ops[len(ops)-1].s...)
					u.esp, u.ini = esp, col.C
				}
			}
			col.actualizar(gs.Intento)
			if op[0] == 'c' {
				gs.Relleno = col
			} else {
				gs.Trazo = col
			}
		}
	case "sc", "scn", "SC", "SCN":
		col := &gs.Relleno
		if op[0] == 'S' {
			col = &gs.Trazo
		}
		if len(ops) > 0 && ops[len(ops)-1].t == tNombre {
			pe, ok := col.Esp.(esPatron)
			if !ok {
				return // solo hay patrones en el espacio /Pattern
			}
			p := it.patron(pdf.Name(ops[len(ops)-1].s))
			if p == nil {
				return // no está o no vale: sigue el color que había, como hacen los demás lectores
			}
			ops = ops[:len(ops)-1]
			if pe.base != nil {
				v := []float64{}
				for _, o := range ops {
					if o.t == tNum {
						v = append(v, o.n)
					}
				}
				if len(v) < pe.base.N() {
					if pt, _ := pdf.Int(it.doc.Resolver(p.Dict["PaintType"])); p.Tipo == 2 || pt != 2 {
						col.Patron = p // no le hace falta el color
					}
					return
				}
				col.C = v
				col.r, col.g, col.b = conIntento(pe.base, gs.Intento).RGB(v)
			}
			col.Patron = p
			return
		}
		// Búfer del intérprete, no de la pila: por la interfaz del espacio se escaparía, y serían 256 bytes
		// por cada cambio de color.
		v := it.numsColor[:0]
		for _, o := range ops {
			if o.t == tNum {
				v = append(v, o.n)
			}
		}
		if col.Esp != nil && len(v) >= col.Esp.N() && col.Esp.N() > 0 {
			it.fijarColor(col, v[len(v)-col.Esp.N():])
		}
	}
}

func (it *Interprete) operador(op []byte, ops []operando) {
	if espiaOperador != nil {
		espiaOperador(op, ops)
	}
	gs := &it.gs
	// Atajo para operadores con k números (hasta 6): a es el primero. Van en un búfer del intérprete, que
	// vale hasta el siguiente operador: quien los guarde, los copia (guardarNums).
	a := func(k int) []float64 {
		if !it.nums(ops, k) {
			return nil
		}
		r := it.numsOp[:k]
		for i := 0; i < k; i++ {
			r[i] = ops[len(ops)-k+i].n
		}
		return r
	}
	if it.oculto > 0 && it.operadorOculto(op, ops) {
		return
	}
	if it.fondo != nil && !opSinPintura(op) {
		it.pintarFondo()
	}
	if len(it.guardadas.l) > 0 && !opSinPintura(op) && !opMuestra(op) {
		it.pintarGuardadas()
	}
	if !opSinPintura(op) {
		it.anotarRecorte()
	}
	if it.pend != nil && !opSinPintura(op) {
		it.vaciarPend()
	}
	if it.liso.vale && !opSinPintura(op) {
		it.liso.vale = false
	}
	switch string(op) {
	// ------------------------------------------------ trazados
	case "m":
		if v := a(2); v != nil {
			it.tr.Mover(v[0], v[1])
		}
	case "l":
		if v := a(2); v != nil && it.tr.hay { // sin punto actual no hay línea
			it.tr.Linea(v[0], v[1])
		}
	case "c":
		if v := a(6); v != nil && it.tr.hay {
			it.tr.Curva(v[0], v[1], v[2], v[3], v[4], v[5])
		}
	case "v":
		if v := a(4); v != nil && it.tr.hay {
			x, y, _ := it.tr.Actual()
			it.tr.Curva(x, y, v[0], v[1], v[2], v[3])
		}
	case "y":
		if v := a(4); v != nil && it.tr.hay {
			it.tr.Curva(v[0], v[1], v[2], v[3], v[2], v[3])
		}
	case "h":
		it.tr.Cerrar()
	case "re":
		if v := a(4); v != nil {
			it.tr.Rect(v[0], v[1], v[2], v[3])
		}
	case "f", "F":
		it.rellenar(false)
		it.finTrazado()
	case "f*":
		it.rellenar(true)
		it.finTrazado()
	case "S":
		it.trazar()
		it.finTrazado()
	case "s":
		it.tr.Cerrar()
		it.trazar()
		it.finTrazado()
	case "B":
		it.rellenarYTrazar(false)
		it.finTrazado()
	case "B*":
		it.rellenarYTrazar(true)
		it.finTrazado()
	case "b":
		it.tr.Cerrar()
		it.rellenarYTrazar(false)
		it.finTrazado()
	case "b*":
		it.tr.Cerrar()
		it.rellenarYTrazar(true)
		it.finTrazado()
	case "n":
		it.finTrazado()
	case "W":
		it.recPend = 1
	case "W*":
		it.recPend = 2
	// ------------------------------------------------ estado
	case "q":
		marcado := gs.Rec != nil && !gs.Rec.compartido
		if marcado {
			gs.Rec.compartido = true
		}
		if len(it.pila) < maxPila && (!it.enTrozos || len(it.pila) < maxPilaTrozos) {
			it.pila = append(it.pila, *gs)
			it.pila[len(it.pila)-1].recPropio = marcado || gs.recCortado
			gs.recCortado = false
			// (Los guiones se comparten: nadie cambia una lista ya puesta, d y gs ponen otra.)
		} else {
			gs.sinGuardar++
		}
	case "Q":
		if gs.sinGuardar > 0 {
			gs.sinGuardar--
		} else if len(it.pila) > 0 {
			it.gs = it.pila[len(it.pila)-1]
			it.pila = it.pila[:len(it.pila)-1]
			// El recorte solo era de dos por este q: vuelve a ser de uno.
			if rc := it.gs.Rec; it.gs.recPropio && rc != nil {
				if rc.multihilo {
					it.gs.recCortado = true
				} else {
					rc.compartido = false
				}
			}
			it.gs.recPropio = false
		}
	case "cm":
		if v := a(6); v != nil {
			m := Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
			gs.CTM = m.Mul(gs.CTM)
		}
	case "w":
		if v := a(1); v != nil {
			gs.Estilo.Ancho = math.Abs(v[0])
		}
	case "J":
		if v := a(1); v != nil && ceroUnoDos(v[0]) {
			gs.Estilo.Cap = int(v[0])
		}
	case "j":
		if v := a(1); v != nil && ceroUnoDos(v[0]) {
			gs.Estilo.Join = int(v[0])
		}
	case "M":
		if v := a(1); v != nil {
			gs.Estilo.Inglete = v[0]
		}
	case "d":
		if len(ops) >= 2 && (ops[len(ops)-2].t == tObj || ops[len(ops)-2].t == tLista) {
			o := ops[len(ops)-2]
			if o.t == tLista {
				o.o, _ = leerObjetoContenido(o.s, 0)
			}
			arr, _ := o.o.(pdf.Array)
			g := []float64{}
			todosCero := true
			for _, x := range arr {
				f, _ := pdf.Num(x)
				if f < 0 {
					return // no puede ser: el operador no vale
				}
				if f != 0 {
					todosCero = false
				}
				g = append(g, f)
			}
			if todosCero {
				g = nil
			}
			gs.Estilo.Guiones = g
			gs.Estilo.Fase = ops[len(ops)-1].n
		}
	case "gs":
		if len(ops) >= 1 && ops[len(ops)-1].t == tNombre {
			it.estadoExterno(pdf.Name(ops[len(ops)-1].s))
		}
	case "ri":
		if len(ops) >= 1 && ops[len(ops)-1].t == tNombre {
			it.ponerIntento(pdf.Name(ops[len(ops)-1].s))
		}
	case "i":
	// ------------------------------------------------ color
	case "g", "G", "rg", "RG", "k", "K", "cs", "CS", "sc", "scn", "SC", "SCN":
		if !it.colorFijo {
			it.operadorColor(string(op), ops)
		}
	// ------------------------------------------------ objetos externos
	case "Do":
		if len(ops) >= 1 && ops[len(ops)-1].t == tNombre && !it.soloEstado {
			it.xobjeto(pdf.Name(ops[len(ops)-1].s))
		}
	case "sh":
		if len(ops) >= 1 && ops[len(ops)-1].t == tNombre && !it.soloEstado {
			it.sombreado(pdf.Name(ops[len(ops)-1].s))
		}
	// ------------------------------------------------ texto
	case "BT", "ET", "Tc", "Tw", "Tz", "TL", "Tf", "Tr", "Ts", "Td", "TD", "Tm", "T*", "Tj", "TJ", "'", "\"":
		it.operadorTexto(string(op), ops)
	case "d0", "d1":
		it.colorFijo = string(op) == "d1" && it.enGlifo // fuera de un glifo no dice nada
		it.operadorTexto(string(op), ops)
	// ------------------------------------------------ contenido marcado
	case "BMC", "BDC", "EMC":
		it.marcaContenido(string(op), ops)
	}
}

// maxPila: estados guardados como mucho; maxPilaTrozos, en un contenido que se interpreta por trozos, donde cada uno se lleva
// una copia.
const (
	maxPila       = 1 << 18
	maxPilaTrozos = 1 << 13
)

func (it *Interprete) finTrazado() {
	if it.recPend != 0 {
		it.materializar()
		if it.tr.hay { // sin trazado no se recorta nada
			it.recortar(it.recPend == 2)
		}
		it.recPend = 0
	}
	it.tr.Reset()
	it.prefijo = nil
	it.reinicios++
}

// limite es la zona de dispositivo donde se puede pintar ahora mismo. Con intersecciones aplazadas en el recorte (ver
// Recorte.ops) las aplica antes: su caja es solo aproximada, y al preguntarle por su forma se estrecha; lo que queda entre
// las dos parecería libre de recorte.
func (it *Interprete) limite() IRect {
	if rc := it.gs.Rec; rc != nil {
		if len(rc.ops) > 0 {
			rc.tramos()
		}
		return it.dest.R.Interseca(rc.R)
	}
	return it.dest.R
}

// limiteHolgado contiene a limite, sin aplicar nada: para descartar lo que cae fuera.
func (it *Interprete) limiteHolgado() IRect {
	r := it.dest.R
	if it.gs.Rec != nil {
		r = r.Interseca(it.gs.Rec.R)
	}
	return r
}

// tolerancia de aplanado en píxeles.
const tolAplanado = 0.03

func (it *Interprete) lineasRelleno() *Lineas {
	l := NuevasLineas()
	LineasRelleno(it.tr.Aplanar(it.gs.CTM, tolAplanado), l)
	return l
}

// rellenarYTrazar hace B, B*, b y b*. Con transparencia, el relleno y el trazo son un solo objeto (ISO 32000-1,
// 11.7.4.4: como en un grupo de exclusión): bajo el trazo se ve el fondo y no el relleno, así que este se pinta sin lo
// que el trazo va a cubrir.
func (it *Interprete) rellenarYTrazar(parImpar bool) {
	if !it.soloEstado && it.porExclusion() {
		it.materializar()
		if it.tr.Vacio() {
			return
		}
		e := &it.gs.Estilo
		ext := max(e.Ancho*it.gs.CTM.EscalaMax(), 1)*(max(e.Inglete, 1)+1) + 2
		c := it.tr.Caja(it.gs.CTM)
		it.comoExclusion(Rect{c.X0 - ext, c.Y0 - ext, c.X1 + ext, c.Y1 + ext}.Pixeles(), func(h *Interprete) {
			h.rellenar(parImpar)
			h.trazar()
		})
		return
	}
	corto := false
	if !it.soloEstado && it.trazoTransparente() {
		it.hueco, corto = it.coberturaTrazo()
	}
	it.rellenar(parImpar)
	if it.pend != nil {
		it.vaciarPend() // el relleno se ha aplazado, y va debajo del trazo
	}
	hueco := it.hueco
	it.hueco = nil
	if hueco == nil || !corto {
		hueco.Soltar()
		it.trazar()
		return
	}
	// El trazo ya está hecho.
	final := it.conRecorte(hueco)
	it.pintar(final, &it.gs.Trazo, it.gs.AlfaT)
	hueco.Soltar()
	if final != hueco {
		final.Soltar()
	}
}

// trazoTransparente dice si por debajo de un trazo se ve algo.
func (it *Interprete) trazoTransparente() bool {
	return it.gs.AlfaT < 1 && !it.dest.ko
}

// porExclusion dice si un relleno con su trazo hay que pintarlo de verdad como un grupo de exclusión: con un modo de fusión o
// una máscara, donde el trazo cubre parte del píxel no basta con quitarle algo al relleno. (Si el lienzo ya es de uno, sale solo.)
func (it *Interprete) porExclusion() bool {
	return (it.gs.Modo != FNormal || it.gs.Mascara != nil) && !it.dest.ko
}

// comoExclusion pinta, en la zona r, varias cosas que se funden cada una con lo que hay ahora y no con las de antes.
func (it *Interprete) comoExclusion(r IRect, pintar func(h *Interprete)) {
	if r = r.Interseca(it.limite()); r.Vacio() {
		return
	}
	h := it.subinterprete(nil, it.gs, it.recursos)
	h.prof, h.borde, h.soloAlfa = it.prof, it.borde, it.soloAlfa
	h.tr = Trazado{Ops: slices.Clone(it.tr.Ops), P: slices.Clone(it.tr.P), hay: it.tr.hay}
	it.gs.Mascara.retener()
	it.dest.directo(func(d *Lienzo) {
		w := 4 * r.W()
		g := &Lienzo{R: r, P: tomarPix(w*r.H(), false), ko: true, baseKO: tomarPix(w*r.H(), false)}
		for y := r.Y0; y < r.Y1; y++ {
			copy(g.P[(y-r.Y0)*w:][:w], d.P[4*((y-d.R.Y0)*d.R.W()+r.X0-d.R.X0):])
		}
		copy(g.baseKO, g.P)
		h.dest = g
		pintar(h)
		h.vaciarPend()
		g.vaciarCola()
		for y := r.Y0; y < r.Y1; y++ {
			copy(d.P[4*((y-d.R.Y0)*d.R.W()+r.X0-d.R.X0):][:w], g.P[(y-r.Y0)*w:])
		}
		poolPix.guardar(g.baseKO)
		g.baseKO = nil
		g.Liberar()
	})
}

// finComentario da dónde acaba el comentario que empieza en b[i].
func finComentario(b []byte, i int) int {
	for n := 64; i < len(b); n *= 2 {
		v := b[i:min(i+n, len(b))]
		if k := bytes.IndexByte(v, '\n'); k >= 0 {
			v = v[:k+1]
		}
		if k := bytes.IndexByte(v, '\r'); k >= 0 {
			return i + k
		}
		if i += len(v); v[len(v)-1] == '\n' {
			return i - 1
		}
	}
	return i
}

// coberturaTrazo es lo que cubriría el trazo del trazado actual, sin recortar; nil si nada. corto dice si trazar pintaría justo
// eso: los largos los hace de otras maneras.
func (it *Interprete) coberturaTrazo() (cov *Cobertura, corto bool) {
	it.materializar()
	lim := it.limite()
	if it.tr.Vacio() || lim.Vacio() {
		return nil, false
	}
	l := it.lineas.Reiniciar()
	tinta := float32(Trazar(&it.tr, it.gs.CTM, it.gs.Estilo, l, lim))
	corto = l.largo() < minSegsSolape && len(l.Trozos) == 0 && len(it.tr.Ops) > 2
	cov = it.coberturaPisada(l, lim, it.modoTrazo(l, lim))
	if cov != nil && tinta < 1 {
		for i := range cov.A {
			cov.A[i] *= tinta
		}
	}
	return cov, corto
}

// quitar resta de a lo que cubre b: a·(1-b).
func quitar(a, b *Cobertura) {
	r := a.R.Interseca(b.R)
	for y := r.Y0; y < r.Y1; y++ {
		fa := a.A[(y-a.R.Y0)*a.R.W()+(r.X0-a.R.X0):][:r.W()]
		fb := b.A[(y-b.R.Y0)*b.R.W()+(r.X0-b.R.X0):]
		for x := range fa {
			fa[x] *= 1 - min(fb[x], 1)
		}
	}
}

// quitarTrazo resta del relleno, a, lo que cubre su trazo, b, que se pinta después: a·(1-b). Donde el trazo cubre solo una
// parte del píxel, al pintarlo encima se lleva también b·alfa de lo que ya hay, que es relleno de la otra parte: se compensa.
func (it *Interprete) quitarTrazo(a, b *Cobertura) {
	alfa := it.gs.AlfaT
	r := a.R.Interseca(b.R)
	for y := r.Y0; y < r.Y1; y++ {
		fa := a.A[(y-a.R.Y0)*a.R.W()+(r.X0-a.R.X0):][:r.W()]
		fb := b.A[(y-b.R.Y0)*b.R.W()+(r.X0-b.R.X0):]
		for x := range fa {
			if k := fb[x]; k >= 1 {
				fa[x] = 0
			} else if k > 0 {
				a := alfa
				if mk := it.gs.Mascara; mk != nil {
					a *= mk.en(x+r.X0, y)
				}
				fa[x] *= (1 - k) / (1 - k*a)
			}
		}
	}
}

func (it *Interprete) rellenar(parImpar bool) {
	if it.soloEstado {
		return
	}
	it.materializar()
	if it.tr.Vacio() {
		return
	}
	it.anotarRecorte()
	conLiso := it.liso.vale
	it.liso.vale = false
	if it.fondo != nil {
		if it.hueco == nil && it.rellenoDeFondo() {
			return
		}
		it.pintarFondo()
	}
	if !parImpar && it.hueco == nil && it.rellenoMinimo() {
		return
	}
	if it.hueco == nil && it.rellenoAplazable() {
		it.aplazarRelleno()
		return
	}

	it.vaciarPend()
	if !parImpar && it.hueco == nil && it.rellenoDiminuto() {
		return
	}
	lim := it.limiteHolgado()
	if lim.Vacio() {
		return
	}
	// Caja rápida: si el trazado cae fuera, nada.
	toca := it.tr.Caja(it.gs.CTM).Pixeles().Interseca(lim)
	if toca.Vacio() {
		return
	}
	lim = it.limite()
	if it.prof >= profHonda && (it.activos == nil || it.activos.repe) && !it.gastar(int64(toca.W()*toca.H()/32)) {
		return
	}
	var t0, t1, t2, t3 time.Time
	if tiempos {
		t0 = time.Now()
	}
	ps := it.tr.Aplanar(it.gs.CTM, tolAplanado)
	if tiempos {
		t1 = time.Now()
	}
	modo := modoNoNulo
	var solape chan bool // nil: no es geometría fina
	seSolapa, anuladas := false, false
	var gruesas []Polilinea
	if parImpar {
		modo = modoParImpar
	} else if areas, fina, media := medirFinura(ps); fina {
		if ps, gruesas = separarGruesas(ps); gruesas != nil {
			areas, _, _ = medirFinura(ps)
		}
		if seAnulan(ps, areas) {
			// Hay piezas del revés sobre otras, y lo que dan entre las dos es no pintar: se miden las vueltas.
			anuladas = true
		} else {
			orientarPiezas(ps, areas)
			ps = simplificarAristas(ps)
			// El solape se mide mientras se preparan las líneas (las dos cosas solo leen ps).
			solape = make(chan bool, 1)
			go func() { solape <- solapeFino(ps) < maxSinSolape }()
		}
	} else if media && solapeFino(ps) < maxSinSolape {
		seSolapa, modo = true, modoDensidad
	}
	l := it.lineas.Reiniciar()
	LineasRelleno(ps, l)
	if solape != nil {
		if seSolapa = <-solape; seSolapa {
			modo = modoDensidad
		} else if gruesas != nil { // sin solapes, todo junto es exacto
			LineasRelleno(gruesas, l)
			gruesas = nil
		}
	}
	if tiempos {
		t2 = time.Now()
	}
	var ver *cuentaPisados
	if solape == nil && !seSolapa && !simple(ps) && it.pisados.cabe(l) {
		ver = it.pisados
	}
	if col, rec, ok := it.pinturaEnCola(&it.gs.Relleno, cajaLineas(l), false); ok && !seSolapa && !anuladas && it.hueco == nil {
		if it.liso.vale = conLiso; conLiso {
			it.antesDeLiso(ps, lim, rec)
			it.liso.vale = false
		}
		if it.dest.encolarLineasT(l, lim, modo, col, it.gs.AlfaR, false, rec, ver) {
			it.trasLiso(ps, col)
			return
		}
	} else {
		it.dest.vaciarCola()
	}
	cov := RasterizarModo(l, lim, modo)
	if cov != nil && (anuladas && len(l.Trozos) == 0 || ver != nil && ver.rellenoPisado(l.S, lim)) {
		corregirRegla(l.S, cov, parImpar)
	}
	if seSolapa && cov != nil {
		corregirSolapes(ps, cov)
	}
	if gruesas != nil {
		l = it.lineas.Reiniciar()
		LineasRelleno(gruesas, l)
		cov = unirAlAzar(cov, RasterizarModo(l, lim, modoNoNulo))
	}
	if cov == nil {
		return
	}
	if it.hueco != nil {
		it.quitarTrazo(cov, it.hueco)
	}
	if tiempos {
		t3 = time.Now()
	}
	final := it.conRecorte(cov)
	it.pintar(final, &it.gs.Relleno, it.gs.AlfaR)
	if tiempos && len(it.tr.P) > 1<<16 {
		fmt.Fprintf(os.Stderr, "  relleno %d puntos: aplanar %v líneas %v raster %v pintar %v\n", len(it.tr.P)/2, t1.Sub(t0), t2.Sub(t1), t3.Sub(t2), time.Since(t3))
	}
	cov.Soltar()
	if final != cov {
		final.Soltar()
	}
}

// geometriaFina dice si un relleno no nulo está hecho de piezas mucho más finas que un píxel: grosor medio
// (2·área / perímetro) por debajo de un cuarto de píxel, con bastante perímetro para que importe. Las
// piezas se orientan todas igual (ver orientarPiezas).
func geometriaFina(ps []Polilinea) bool {
	areas, fina, _ := medirFinura(ps)
	if fina {
		orientarPiezas(ps, areas)
	}
	return fina
}

// medirFinura da el área con signo de cada pieza y si el conjunto es de geometría fina. O media: más gruesa, pero aún de
// piezas que no llenan sus píxeles, y todas en el mismo sentido (con otro grosor, una del revés puede ser un agujero). En
// las dos lo que se pisa contaría varias veces en la suma de áreas.
func medirFinura(ps []Polilinea) (areas []float64, fina, media bool) {
	area, perim := 0.0, 0.0
	areas = make([]float64, len(ps))
	mas, menos := false, false
	for i, p := range ps {
		n := len(p.P) / 2
		if n < 3 {
			continue
		}
		a := 0.0
		for k := 0; k < n; k++ {
			j := k + 1
			if j == n {
				j = 0
			}
			a += p.P[2*k]*p.P[2*j+1] - p.P[2*j]*p.P[2*k+1]
			dx, dy := p.P[2*j]-p.P[2*k], p.P[2*j+1]-p.P[2*k+1]
			perim += math.Sqrt(dx*dx + dy*dy) // (math.Hypot, varias veces más lenta, solo evita desbordes)
		}
		areas[i] = a / 2
		area += math.Abs(a / 2)
		mas, menos = mas || a > 0, menos || a < 0
	}
	muchas, grosor := perim >= 1e5, 2*area/perim
	return areas, muchas && grosor <= maxGrosorFino, muchas && grosor <= maxGrosorMedio && mas != menos
}

// orientarPiezas da la vuelta a las piezas de área negativa: con esa finura, dos de sentido contrario casi nunca se
// pisan de verdad, pero en la suma de áreas de un píxel se anularían.
func orientarPiezas(ps []Polilinea, areas []float64) {
	for i, p := range ps {
		if areas[i] < 0 {
			n := len(p.P) / 2
			for a, b := 0, n-1; a < b; a, b = a+1, b-1 {
				p.P[2*a], p.P[2*b] = p.P[2*b], p.P[2*a]
				p.P[2*a+1], p.P[2*b+1] = p.P[2*b+1], p.P[2*a+1]
			}
		}
	}
}

// solapeFino mide cuánto se solapan las piezas de un relleno no nulo: en unas cuantas líneas horizontales,
// la longitud exacta cubierta (donde el número de vueltas no es cero) entre la suma de lo que cubre cada
// pieza (el número de vueltas, en valor absoluto). Es 1 si no se pisan (un mosaico) y baja cuanto más se
// cruzan. Cada línea se mira en una ventana: lo que queda a su izquierda solo cuenta para las vueltas.
func solapeFino(ps []Polilinea) float64 {
	union, suma, _ := medirSolape(ps, nil)
	if suma <= 0 {
		return 1
	}
	return union / suma
}

// seAnulan dice si, en esas mismas líneas, las piezas cubren bastante menos que si girasen todas al mismo lado. areas son las
// suyas, con signo.
func seAnulan(ps []Polilinea, areas []float64) bool {
	mas, menos := 0., 0.
	for _, a := range areas {
		mas, menos = mas+max(a, 0), menos-min(a, 0)
	}
	if min(mas, menos) < 0.01*(mas+menos) {
		return false
	}
	union, _, giradas := medirSolape(ps, areas)
	return union < 0.95*giradas
}

// medirSolape da lo que cubren las piezas en unas líneas, lo que suman las vueltas y, si se dan sus areas, lo que cubrirían todas
// en el mismo sentido.
func medirSolape(ps []Polilinea, areas []float64) (union, suma, giradas float64) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range ps {
		for k := 0; k+1 < len(p.P); k += 2 {
			x0, x1 = min(x0, p.P[k]), max(x1, p.P[k])
			y0, y1 = min(y0, p.P[k+1]), max(y1, p.P[k+1])
		}
	}
	if !(x1 > x0 && y1 > y0) {
		return 0, 0, 0
	}
	const lineas = 8
	ventana := min(32, x1-x0)
	type corte struct {
		x float64
		d int32
		g int32 // lo mismo, con la pieza girada
	}
	var ys, xas, xbs [lineas]float64
	var bases, basesG [lineas]int32
	var cortes [lineas][]corte
	for k := range lineas {
		// Posiciones repartidas, apartadas de valores redondos para no caer justo en vértices.
		ys[k] = y0 + (float64(k)+0.5+0.0123)/lineas*(y1-y0)
		xas[k] = x0 + (float64(k)+0.37)/lineas*(x1-x0-ventana)
		xbs[k] = xas[k] + ventana
	}
	// Una sola pasada por las aristas: cada una se mira en las líneas que cruza.
	esc := lineas / (y1 - y0)
	for q, p := range ps {
		n := len(p.P) / 2
		if n < 2 {
			continue
		}
		giro := int32(1)
		if areas != nil && areas[q] < 0 {
			giro = -1
		}
		for i := 0; i < n; i++ {
			if p.Sueltas && i&1 == 1 {
				continue
			}
			j := i + 1
			if j == n {
				j = 0
			}
			ay, by := p.P[2*i+1], p.P[2*j+1]
			d := int32(1)
			if by < ay {
				ay, by = by, ay
				d = -1
			}
			ka := max(0, int((ay-y0)*esc-0.6))
			kb := min(lineas-1, int((by-y0)*esc))
			for k := ka; k <= kb; k++ {
				y := ys[k]
				if !(y >= ay && y < by) {
					continue
				}
				ax, bx := p.P[2*i], p.P[2*j]
				x := ax + (bx-ax)*(y-p.P[2*i+1])/(p.P[2*j+1]-p.P[2*i+1])
				switch {
				case x < xas[k]:
					bases[k] += d
					basesG[k] += d * giro
				case x < xbs[k]:
					cortes[k] = append(cortes[k], corte{x, d, d * giro})
				}
			}
		}
	}
	for k := range lineas {
		c := cortes[k]
		sort.Slice(c, func(a, b int) bool { return c[a].x < c[b].x })
		v, g, ant := bases[k], basesG[k], xas[k]
		for _, e := range c {
			if g != 0 {
				giradas += e.x - ant
			}
			g += e.g
			if v != 0 {
				union += e.x - ant
				suma += math.Abs(float64(v)) * (e.x - ant)
			}
			v += e.d
			ant = e.x
		}
		if v != 0 {
			union += xbs[k] - ant
			suma += math.Abs(float64(v)) * (xbs[k] - ant)
		}
		if g != 0 {
			giradas += xbs[k] - ant
		}
	}
	return union, suma, giradas
}

func (it *Interprete) trazar() {
	if it.soloEstado {
		return
	}
	it.materializar()
	if it.tr.Vacio() || it.trazoPunto() {
		return
	}
	if t := it.tr.sinRepetidos(); t != nil {
		entero := it.tr
		it.tr = *t
		defer func() { it.tr = entero }()
	}
	lim := it.limite()
	if lim.Vacio() {
		return
	}
	ext := it.gs.Estilo.Ancho*it.gs.CTM.EscalaMax()/2 + it.gs.Estilo.Ancho*it.gs.CTM.EscalaMax()*max(it.gs.Estilo.Inglete, 1) + 2
	caja := it.tr.Caja(it.gs.CTM)
	caja = Rect{caja.X0 - ext, caja.Y0 - ext, caja.X1 + ext, caja.Y1 + ext}
	if caja.Pixeles().Interseca(lim).Vacio() {
		return
	}
	if it.trazarAparte(lim, caja.Pixeles()) {
		return
	}
	l := it.lineas.Reiniciar()
	var t0, t1, t2 time.Time
	if tiempos {
		t0 = time.Now()
	}
	tinta := Trazar(&it.tr, it.gs.CTM, it.gs.Estilo, l, lim)
	if tiempos {
		t1 = time.Now()
	}
	hondo := it.trazoHondo(l)
	pisado, sePisa := []Polilinea(nil), hondo != nil
	modo := it.modoTrazo(l, lim)
	if !sePisa && modo != modoTrazoPisado {
		pisado, sePisa = it.trazoPisado(l)
	}
	if col, rec, ok := it.pinturaEnCola(&it.gs.Trazo, cajaLineas(l), tinta < 1); ok && !sePisa {
		if it.dest.encolarLineasT(l, lim, modo, col, it.gs.AlfaT*float32(tinta), tinta < 1, rec, nil) {
			return
		}
	} else {
		it.dest.vaciarCola()
	}
	cov := it.coberturaPisada(l, lim, modo)
	if cov == nil {
		return
	}
	if hondo != nil {
		cubrirHondo(hondo, cov)
	} else if sePisa {
		quitarPisado(pisado, cov)
	}
	if tiempos {
		t2 = time.Now()
	}
	final := it.conRecorte(cov)
	it.pintar(final, &it.gs.Trazo, it.gs.AlfaT*float32(tinta))
	if tiempos && len(it.tr.P) > 1<<16 {
		fmt.Fprintf(os.Stderr, "  trazo %d puntos: contorno %v raster %v pintar %v\n", len(it.tr.P)/2, t1.Sub(t0), t2.Sub(t1), time.Since(t2))
	}
	cov.Soltar()
	if final != cov {
		final.Soltar()
	}
}

// minTrazoAparte: puntos a partir de los cuales un trazo se hace en otro hilo (ver trazarAparte).
const minTrazoAparte = 1 << 16

var sinTrazoAparte = os.Getenv("GOPDF_SINTRAZOAPARTE") != ""

// trazarAparte hace un trazo enorme (contorno y rasterizado) en otra goroutine mientras el intérprete sigue,
// y deja en la cola del lienzo un elemento que espera su cobertura: cualquier cosa que lea o pinte el lienzo
// vacía antes la cola, así que el orden de pintura es el mismo. El trazado se cede entero (el intérprete
// empieza otro), así que solo vale si después no hace falta (sin recorte pendiente).
// casiPunto: largo en píxeles por debajo del que un trazo de remates redondos se pinta como un punto. A uno de un píxel de
// ancho le falta como mucho ese área: menos de un nivel de 255 por cada 1/256.
const casiPunto = 1.0 / 128

// trazoPunto pinta el trazado actual si es un solo punto (un trazo de longitud cero) de pocos píxeles: hay
// planos que rellenan zonas con millones de ellos. Falso si no lo es, y entonces no ha hecho nada.
func (it *Interprete) trazoPunto() bool {
	p, o := it.tr.P, it.tr.Ops
	if len(o) != 2 || o[0] != opMover || o[1] != opLinea {
		return false
	}
	gs := &it.gs
	px, py := p[0], p[1]
	if px != p[2] || py != p[3] {
		// Con remates redondos, uno más corto que casiPunto no se distingue del punto que cae en su centro.
		dx, dy := p[2]-px, p[3]-py
		if gs.Estilo.Cap != 1 || !(math.Abs(dx*gs.CTM[0]+dy*gs.CTM[2])+math.Abs(dx*gs.CTM[1]+dy*gs.CTM[3]) < casiPunto) ||
			!(gs.Estilo.Ancho/2*gs.CTM.EscalaMax() < radioPunto) {
			return false
		}
		px, py = px+dx/2, py+dy/2
	} else if gs.Estilo.Cap != 1 {
		return true // solo pinta con remates redondos (ver trazarPoli)
	}
	f := it.formaPunto
	if f != nil && !(f.ancho == gs.Estilo.Ancho && f.remate == gs.Estilo.Cap && f.ctm == [4]float64{gs.CTM[0], gs.CTM[1], gs.CTM[2], gs.CTM[3]}) {
		f = nil
	}
	if f != nil && len(gs.Estilo.Guiones) == 0 && it.diminutoPintable(&gs.Trazo) {
		x, y := gs.CTM.Aplicar(px, py)
		if it.pintarPunto(f, x, y) {
			return true
		}
	}
	esc := gs.CTM.EscalaMax()
	rd := gs.Estilo.Ancho / 2 * esc
	if len(gs.Estilo.Guiones) > 0 || !(rd > 1e-3 && rd < radioPunto) || !it.diminutoPintable(&gs.Trazo) {
		return false
	}
	var u, q [16]float64
	pts := puntoDeTrazo(u[:0], px, py, gs.Estilo.Ancho/2, rd, gs.Estilo.Cap)
	for k := 0; k+1 < len(pts); k += 2 {
		q[k], q[k+1] = gs.CTM.Aplicar(pts[k], pts[k+1])
	}
	if f == nil { // si no, está fuera del recorte o en su borde
		it.formaPunto = nuevaFormaPunto(gs.CTM, gs.Estilo.Ancho, rd, gs.Estilo.Cap)
	}
	return it.pintarDiminuto(q[:len(pts)], &gs.Trazo, gs.AlfaT)
}

// formaPunto: el polígono de un trazo de longitud cero (ver puntoDeTrazo), en píxeles y con el centro en el
// origen. Los puntos de una misma pluma la comparten: de cada uno solo se guarda dónde está.
type formaPunto struct {
	ctm    [4]float64
	ancho  float64
	remate int
	p      []float64
	area   float32
	mx, my float64 // hasta dónde llega desde el centro
}

func nuevaFormaPunto(m Matriz, ancho, rd float64, remate int) *formaPunto {
	f := &formaPunto{ctm: [4]float64{m[0], m[1], m[2], m[3]}, ancho: ancho, remate: remate}
	u := puntoDeTrazo(nil, 0, 0, ancho/2, rd, remate)
	for k := 0; k+1 < len(u); k += 2 {
		x, y := u[k]*m[0]+u[k+1]*m[2], u[k]*m[1]+u[k+1]*m[3]
		f.p = append(f.p, x, y)
		f.mx, f.my = max(f.mx, math.Abs(x)), max(f.my, math.Abs(y))
	}
	f.area = float32(math.Abs(areaDoble(f.p)) / 2)
	return f
}

// pintarPunto encola la forma f con el centro en (x, y). Falso si toca un borde o no se puede encolar.
func (it *Interprete) pintarPunto(f *formaPunto, x, y float64) bool {
	if f.mx > 1 || f.my > 1 || !(math.Abs(x) < 1<<30 && math.Abs(y) < 1<<30) {
		return false
	}
	r := IRect{int(math.Floor(x - f.mx)), int(math.Floor(y - f.my)), int(math.Floor(x+f.mx)) + 1, int(math.Floor(y+f.my)) + 1}
	lim := it.limite()
	if r.X0 >= lim.X1 || r.Y0 >= lim.Y1 || r.X1 <= lim.X0 || r.Y1 <= lim.Y0 {
		return true // no se ve
	}
	if r.X0 < lim.X0 || r.Y0 < lim.Y0 || r.X1 > lim.X1 || r.Y1 > lim.Y1 || !it.gs.Rec.libre(r) {
		return false
	}
	if it.gs.AlfaT <= 0 {
		return true
	}
	c := &it.gs.Trazo
	return it.dest.encolarPunto(r, f, x, y, it.solida(c), it.gs.AlfaT)
}

func (it *Interprete) trazarAparte(lim, caja IRect) bool {
	if sinTrazoAparte || len(it.tr.P) < 2*minTrazoAparte || it.recPend != 0 || it.gs.AlfaT <= 0 {
		return false
	}
	col, rec, ok := it.pinturaEnCola(&it.gs.Trazo, caja, false)
	if !ok {
		return false
	}
	fut := &futuroTrazo{listo: make(chan struct{})}
	if !it.dest.encolarFuturo(fut, lim, col, it.gs.AlfaT, rec) {
		return false
	}
	tr := Trazado{Ops: it.tr.Ops, P: it.tr.P, cx: it.tr.cx, cy: it.tr.cy, sx: it.tr.sx, sy: it.tr.sy, hay: it.tr.hay}
	it.tr = Trazado{}
	ctm, est := it.gs.CTM, it.gs.Estilo
	est.Guiones = append([]float64(nil), est.Guiones...)
	go func() {
		defer close(fut.listo)
		defer func() {
			if r := recover(); r != nil {
				fut.cov = nil // un trazo que revienta no se pinta (como en el hilo principal)
				if os.Getenv("GOPDF_PANICO") != "" {
					panic(r)
				}
			}
		}()
		if cov, ok := trazarDirecto(&tr, ctm, est, caja.Interseca(lim)); ok {
			fut.cov, fut.tinta = cov, 1
			return
		}
		l := NuevasLineas()
		fut.tinta = float32(Trazar(&tr, ctm, est, l, lim))
		fut.cov = Rasterizar(l, lim, false)
	}()
	return true
}

// conRecorte multiplica una cobertura por el recorte actual (la cobertura ya está dentro de su caja).
func (it *Interprete) conRecorte(cov *Cobertura) *Cobertura {
	rc := it.gs.Rec
	if cov == nil || rc.libre(cov.R) {
		return cov
	}
	r := rc.cobertura()
	if cov = multiplicar(cov, r); cov != nil {
		cov.rec = r
	}
	return cov
}

// multiplicar devuelve a*b sobre la intersección de sus cajas (a se modifica).
func multiplicar(a, b *Cobertura) *Cobertura {
	r := a.R.Interseca(b.R)
	if r.Vacio() {
		return nil
	}
	if r != a.R {
		// Recorta a a r.
		n := &Cobertura{R: r, A: make([]float32, r.W()*r.H())}
		for y := r.Y0; y < r.Y1; y++ {
			copy(n.A[(y-r.Y0)*r.W():(y-r.Y0+1)*r.W()], a.A[(y-a.R.Y0)*a.R.W()+(r.X0-a.R.X0):])
		}
		a = n
	}
	paralelo(r.Y0, r.Y1, r.W()*r.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fa := a.A[(y-r.Y0)*r.W() : (y-r.Y0+1)*r.W()]
			fb := b.A[(y-b.R.Y0)*b.R.W()+(r.X0-b.R.X0):]
			for x := range fa {
				fa[x] *= fb[x]
			}
		}
	})
	return a
}

// pintar compone el color (o el patrón) con la cobertura dada.
func (it *Interprete) pintar(cov *Cobertura, col *Color, alfa float32) {
	if cov == nil {
		return
	}
	var f Fuente
	if col.Patron != nil {
		if m := it.patronConFondo(col.Patron, cov.R); m != noSeFunde {
			it.pintarPatronConFondo(cov, col.Patron, col, alfa, m)
			return
		}
		if it.mejorDirecto(col.Patron, cov.R) {
			it.pintarPatronDirecto(cov, col.Patron, col, alfa)
			return
		}
		f = it.fuentePatron(col.Patron, col, cov.R)
		if f == nil {
			if col.Patron.Tipo == 1 {
				it.pintarPatronDirecto(cov, col.Patron, col, alfa)
			}
			return
		}
	} else if sinColor(col.Esp) {
		return
	} else {
		f = Solida{col.r, col.g, col.b}
	}
	if t := it.transfiere(alfa); t != nil {
		f = fuenteTransferida{f, t, it.parte}
	}
	p := Pintura{Fuente: f, Alfa: alfa, Modo: it.gs.Modo, Mascara: it.gs.Mascara, Forma: it.formaPatron(col.Patron)}
	if col.Patron != nil && col.Patron.Estado != nil && !it.soloForma {
		// Un sombreado se pinta con su propio estado, sobre lo que hay debajo (11.6.7), y el resultado, con el de ahora.
		e := col.Patron.Estado
		if v, ok := it.doc.Num(e["ca"]); ok {
			p.Alfa *= float32(recortar(v, 0, 1))
		}
		if p.Modo == FNormal && !it.soloAlfa {
			p.Modo = modoFusion(it.doc, e["BM"])
		}
	}
	if it.soloForma && p.Forma == formaDondeToca {
		p.Fuente = fuenteForma{f, p.Forma}
	}
	it.dest.Componer(cov, cov.R, p)
}

// recortar interseca el recorte con el trazado actual.
func (it *Interprete) recortar(parImpar bool) {
	it.liso.vale = false
	if rc := it.gs.Rec; it.gs.recCortado && (rc.tr != nil || rc.marco != nil) {
		it.recorteCortado = true
	}
	it.gs.recCortado = false
	lim := it.limiteHolgado()
	if lim.Vacio() {
		it.gs.Rec = &Recorte{R: IRect{}}
		return
	}
	// Un polígono convexo que contiene todo el recorte rectangular actual no lo cambia.
	if it.gs.Rec.esRect() && it.convexoContiene(lim) {
		return
	}
	// Rectángulo alineado con los píxeles: no hace falta máscara.
	q, recto := it.rectanguloRecto()
	if recto {
		if r, ok := q.alineado(); ok && it.gs.Rec.esRect() {
			it.gs.Rec = &Recorte{R: r.Interseca(lim)}
			return
		}
		if it.recortarMarco(q, lim) {
			return
		}
	}
	if rc := it.gs.Rec; recto && !rc.esRect() {
		recto = rc.recto
		q = q.Interseca(rc.q)
	}
	it.sinMarco()
	defer func() {
		if rc := it.gs.Rec; rc.dueño == it {
			rc.recto, rc.q = recto, q
		}
	}()
	if tiempos {
		t0 := time.Now()
		ok := it.recortarTramos(parImpar)
		tRecorte += time.Since(t0)
		if ok {
			return
		}
	} else if it.recortarTramos(parImpar) {
		return
	}
	ps := it.tr.Aplanar(it.gs.CTM, tolAplanado)
	l := NuevasLineas()
	LineasRelleno(ps, l)
	cov := it.pisados.rasterizarRecorte(ps, l, lim, parImpar)
	if cov == nil {
		it.gs.Rec = &Recorte{R: IRect{}}
		return
	}
	if !it.gs.Rec.esRect() {
		cov = multiplicar(cov, it.gs.Rec.cobertura())
		if cov == nil {
			it.gs.Rec = &Recorte{R: IRect{}}
			return
		}
	}
	it.gs.Rec = &Recorte{R: cov.R, Cov: cov, padre: padreDe(it.gs.Rec)}
	it.gs.Rec.fuera = fueraDe(it.gs.Rec.padre)
}

// alineado dice si r tiene los bordes en píxeles enteros.
func (r Rect) alineado() (IRect, bool) {
	// Bordes enteros (con tolerancia mínima).
	ent := func(v float64) bool { return math.Abs(v-math.Round(v)) < 1e-6 }
	if !ent(r.X0) || !ent(r.X1) || !ent(r.Y0) || !ent(r.Y1) {
		return IRect{}, false
	}
	return IRect{int(math.Round(r.X0)), int(math.Round(r.Y0)), int(math.Round(r.X1)), int(math.Round(r.Y1))}, true
}

// rectanguloRecto dice si el trazado es un rectángulo paralelo a los ejes del dispositivo.
func (it *Interprete) rectanguloRecto() (Rect, bool) {
	t := &it.tr
	if len(t.Ops) < 4 || len(t.Ops) > 6 {
		return Rect{}, false
	}
	var p []float64
	for _, q := range t.Aplanar(it.gs.CTM, tolAplanado) {
		if len(q.P) < 6 {
			continue // el punto suelto que queda tras cerrar
		}
		if p != nil {
			return Rect{}, false
		}
		p = q.P
	}
	n := len(p) / 2
	if n > 4 && p[0] == p[2*n-2] && p[1] == p[2*n-1] {
		n--
	}
	if n != 4 {
		return Rect{}, false
	}
	r := Rect{min(p[0], p[4]), min(p[1], p[5]), max(p[0], p[4]), max(p[1], p[5])}
	for k := 0; k < 8; k += 2 {
		if p[k] != r.X0 && p[k] != r.X1 || p[k+1] != r.Y0 && p[k+1] != r.Y1 {
			return Rect{}, false
		}
	}
	if !(r.X0 < r.X1 && r.Y0 < r.Y1) {
		return Rect{}, false
	}
	return r, true
}

// estadoExterno aplica un diccionario /ExtGState.
func (it *Interprete) estadoExterno(nombre pdf.Name) {
	d := it.doc
	ext := d.Dic(d.Dic(it.recursos["ExtGState"])[nombre])
	if ext == nil {
		return
	}
	gs := &it.gs
	if t, ok := it.leerTransferencia(ext); ok {
		gs.Trans = t
	}
	if n := d.Nombre(ext["RI"]); n != "" {
		it.ponerIntento(n)
	}
	for k, v := range ext {
		if it.soloAlfa && k == "BM" {
			continue
		}
		if it.soloForma && (k == "CA" || k == "ca" || k == "BM" || k == "SMask") {
			continue
		}
		switch k {
		case "LW":
			if f, ok := d.Num(v); ok {
				gs.Estilo.Ancho = math.Abs(f)
			}
		case "LC":
			if f, ok := d.Num(v); ok && ceroUnoDos(f) {
				gs.Estilo.Cap = int(f)
			}
		case "LJ":
			if f, ok := d.Num(v); ok && ceroUnoDos(f) {
				gs.Estilo.Join = int(f)
			}
		case "ML":
			if f, ok := d.Num(v); ok {
				gs.Estilo.Inglete = f
			}
		case "D":
			arr := d.Arr(v)
			if len(arr) == 2 {
				g, ok := it.c.guiones(d, arr[0])
				if !ok {
					continue
				}
				f, _ := d.Num(arr[1])
				gs.Estilo.Guiones = g
				gs.Estilo.Fase = f
			}
		case "CA":
			if f, ok := d.Num(v); ok {
				gs.AlfaT = float32(recortar(f, 0, 1))
			}
		case "ca":
			if f, ok := d.Num(v); ok {
				gs.AlfaR = float32(recortar(f, 0, 1))
			}
		case "BM":
			gs.Modo = modoFusion(d, v)
		case "SMask":
			if d.Nombre(v) == "None" {
				gs.Mascara = nil
			} else if sm := d.Dic(v); sm != nil {
				gs.Mascara = it.mascaraSuave(sm)
			}
		case "TK":
			if b, ok := d.Resolver(v).(bool); ok {
				gs.SinTK = !b
			}
		case "Font":
			arr := d.Arr(v)
			if len(arr) == 2 {
				gs.Texto.Fuente = it.c.fuente(d, arr[0])
				gs.Texto.Tam, _ = d.Num(arr[1])
			}
		}
	}
}

// opMuestra: los que enseñan texto.
func opMuestra(op []byte) bool {
	switch string(op) {
	case "Tj", "TJ", "'", "\"":
		return true
	}
	return false
}

// opSinPintura: operadores que no pintan nada (no obligan a pintar el relleno aplazado).
func opSinPintura(op []byte) bool {
	switch string(op) {
	case "m", "l", "c", "v", "y", "h", "re", "W", "W*", "n", "q", "Q", "cm", "w", "J", "j", "M", "d", "i", "ri",
		"g", "G", "rg", "RG", "k", "K", "cs", "CS", "sc", "SC", "scn", "SCN", "f", "F", "f*",
		"gs", "BMC", "BDC", "EMC", "MP", "DP", "BX", "EX",
		"BT", "Tc", "Tw", "Tz", "TL", "Tf", "Tr", "Ts", "Td", "TD", "Tm", "T*":
		return true
	}
	return false
}

var tRecorte time.Duration

// pintarFondo pinta el blanco de la página si aún no lo tiene.
func (it *Interprete) pintarFondo() {
	if l := it.fondo; l != nil {
		it.fondo = nil
		if !l.encolarLleno(Solida{1, 1, 1}) {
			l.Llenar(1, 1, 1)
		}
	}
}

// rellenoDeFondo: con el fondo sin pintar, un relleno liso y opaco, en modo normal, sin máscara, que cubre
// todo el lienzo de la página (y el recorte es la página entera) deja cada píxel exactamente de su color:
// se llena el lienzo con él y no hace falta el blanco.
func (it *Interprete) rellenoDeFondo() bool {
	l := it.fondo
	if it.dest != l || it.gs.AlfaR != 1 || it.limite() != l.R {
		return false
	}
	col, ok := it.pinturaEncolable(&it.gs.Relleno, it.limite())
	if !ok || !it.convexoContiene(l.R) {
		return false
	}
	it.fondo = nil
	if !l.encolarLleno(col) {
		l.Llenar(col.R, col.G, col.B)
	}
	return true
}

// cajaLineas: los píxeles que puede tocar un relleno de l (con la columna de más de RasterizarModo).
func cajaLineas(l *Lineas) IRect {
	if l.Vacia() {
		return IRect{}
	}
	r := l.Caja().Pixeles()
	r.X1++
	return r
}

// pinturaEnCola es pinturaEncolable con cualquier recorte: si no es rectangular (en caja), devuelve también su
// cobertura. Con siempre, también si en caja no quita nada: los trazos de tinta parcial seguidos se componen juntos
// (ver componerGrupo) y tienen que llevar el mismo.
func (it *Interprete) pinturaEnCola(col *Color, caja IRect, siempre bool) (Solida, *Cobertura, bool) {
	gs := &it.gs
	if gs.Modo != FNormal || gs.Mascara != nil || col.Patron != nil || sinColor(col.Esp) {
		return Solida{}, nil, false
	}
	s := it.solida(col)
	if gs.Rec.esRect() || !siempre && gs.Rec.libre(caja) {
		return s, nil, true
	}
	return s, gs.Rec.cobertura(), true
}

// pinturaEncolable: color liso, modo normal, sin máscara y con recorte rectangular (o ninguno): se puede
// pintar más tarde desde la cola del lienzo.
func (it *Interprete) pinturaEncolable(col *Color, caja IRect) (Solida, bool) {
	gs := &it.gs
	if gs.Modo != FNormal || gs.Mascara != nil || !gs.Rec.libre(caja) || col.Patron != nil {
		return Solida{}, false
	}
	if sinColor(col.Esp) {
		return Solida{}, false
	}
	return it.solida(col), true
}

// convexoContiene dice si el trazado actual es un único polígono convexo que contiene el rectángulo r entero
// (y entonces lo cubre del todo, con cualquier regla de relleno).
func (it *Interprete) convexoContiene(r IRect) bool {
	var p []float64
	for _, q := range it.tr.Aplanar(it.gs.CTM, tolAplanado) {
		if len(q.P) < 6 {
			continue // subtrazados de un punto o una línea: no cubren nada
		}
		if p != nil {
			return false
		}
		p = q.P
	}
	n := len(p) / 2
	if n > 3 && p[0] == p[2*n-2] && p[1] == p[2*n-1] {
		n--
	}
	if n < 3 || n > 64 {
		return false
	}
	// Sentido de giro: todos los giros del mismo signo (convexo) y área no nula.
	signo := 0.0
	for k := 0; k < n; k++ {
		a, b, c := k, (k+1)%n, (k+2)%n
		cr := (p[2*b]-p[2*a])*(p[2*c+1]-p[2*b+1]) - (p[2*b+1]-p[2*a+1])*(p[2*c]-p[2*b])
		if cr == 0 {
			continue
		}
		if signo == 0 {
			signo = cr
		} else if (cr > 0) != (signo > 0) {
			return false
		}
	}
	if signo == 0 {
		return false
	}
	// Cada esquina de r del lado de dentro de todas las aristas (y el polígono da una sola vuelta). Una
	// esquina sobre una arista, o fuera por menos de una millonésima de píxel (el redondeo de un BBox que
	// cae justo en el borde de la página), también vale: la cobertura de esos píxeles no cambia.
	x0, y0, x1, y1 := float64(r.X0), float64(r.Y0), float64(r.X1), float64(r.Y1)
	// Lo que el último píxel sobresale de la página no cuenta: no hay nada que ver ahí.
	if b := it.borde; b[0] > 0 {
		if x1-b[0] < 1 {
			x1 = min(x1, b[0])
		}
		if y1-b[1] < 1 {
			y1 = min(y1, b[1])
		}
	}
	esq := [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}}
	for k := 0; k < n; k++ {
		j := (k + 1) % n
		ex, ey := p[2*j]-p[2*k], p[2*j+1]-p[2*k+1]
		largo := math.Hypot(ex, ey)
		if largo == 0 {
			continue
		}
		for _, q := range esq {
			cr := ex*(q[1]-p[2*k+1]) - ey*(q[0]-p[2*k])
			if signo < 0 {
				cr = -cr
			}
			if cr < -1e-6*largo {
				return false
			}
		}
	}
	return !r.Vacio() && unaVuelta(p[:2*n])
}

// unaVuelta: la suma de los giros exteriores de un polígono convexo es ±2*pi si da una sola vuelta.
func unaVuelta(p []float64) bool {
	n := len(p) / 2
	total := 0.0
	for k := 0; k < n; k++ {
		a, b, c := k, (k+1)%n, (k+2)%n
		a1 := math.Atan2(p[2*b+1]-p[2*a+1], p[2*b]-p[2*a])
		a2 := math.Atan2(p[2*c+1]-p[2*b+1], p[2*c]-p[2*b])
		d := a2 - a1
		for d > math.Pi {
			d -= 2 * math.Pi
		}
		for d < -math.Pi {
			d += 2 * math.Pi
		}
		total += d
	}
	return math.Abs(math.Abs(total)-2*math.Pi) < 1e-6
}

// ceroUnoDos: los únicos remates y uniones que hay (8.4.3.3 y 8.4.3.4). Con otro valor se queda el que había.
func ceroUnoDos(v float64) bool { return v == 0 || v == 1 || v == 2 }
