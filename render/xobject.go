package render

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"reflect"

	"gopdf/pdf"
)

// xobjeto dibuja el XObject /nombre de los recursos.
func (it *Interprete) xobjeto(nombre pdf.Name) {
	d := it.doc
	s := d.Str(d.Dic(it.recursos["XObject"])[nombre])
	if s == nil {
		return
	}
	if oc := s.Dict["OC"]; oc != nil && !it.visibleOC(oc) {
		return
	}
	switch d.Nombre(s.Dict["Subtype"]) {
	case "Form":
		it.formulario(s, nil)
		it.ultRec = nil
	case "Image":
		it.imagen(s)
	case "PS":
	}
}

// subinterprete crea un intérprete hijo que pinta en dest con el estado dado.
func (it *Interprete) subinterprete(dest *Lienzo, gs Estado, recursos pdf.Dict) *Interprete {
	if gs.Rec != nil && !gs.Rec.compartido {
		gs.Rec.compartido = true
	}
	gs.recCortado = false // lo de fuera sigue usando el recorte (y puede que dentro no haya ninguno)
	it.vaciarPend()
	h := &Interprete{doc: it.doc, dest: dest, gs: gs, recursos: recursos, padre: it, c: it.c, prof: it.prof + 1, pagina: it.pagina, baseFija: it.baseFija, sobre: it.sobre, destPadre: it.dest, enBandas: it.enBandas, enCopia: it.enCopia, alDoble: it.alDoble, unaSola: it.unaSola, directas: it.directas, colorFijo: it.colorFijo, puntos: it.puntos, parte: it.parte, comunes: it.comunes,
		sinTrans: it.sinTrans || !it.gs.opaco(it.gs.AlfaR)}
	if it.parte != nil {
		// El color inicial de un contenido que no hereda el estado.
		for _, col := range [2]*Color{&h.gs.Relleno, &h.gs.Trazo} {
			if col.Esp == (esGray{}) {
				col.Esp = it.parte.envolver(col.Esp)
				col.r, col.g, col.b = it.parte.de(col.r, col.g, col.b)
			}
		}
	}
	if dest == it.dest {
		h.borde = it.borde
	}
	h.txt.tm, h.txt.tlm = Identidad, Identidad
	h.enGlifo, h.enTiras = it.enGlifo, it.enTiras
	h.activos, h.trabajo, h.vistos, h.pisados, h.fundido = it.activos, it.trabajo, it.vistos, it.pisados, it.fundido
	return h
}

// recortarCaja interseca el recorte del intérprete con un rectángulo en su espacio de usuario.
func (h *Interprete) recortarCaja(caja []float64) {
	if len(caja) < 4 {
		return
	}
	x0, y0 := min(caja[0], caja[2]), min(caja[1], caja[3])
	x1, y1 := max(caja[0], caja[2]), max(caja[1], caja[3])
	h.tr.Reset()
	h.tr.Rect(x0, y0, x1-x0, y1-y0)
	h.recortar(false)
	h.tr.Reset()
}

// activo: un contenido (formulario, patrón, glifo o máscara) que se está ejecutando, y el que lo ha llamado.
type activo struct {
	s     *pdf.Stream
	padre *activo
	repe  bool // no es la primera vez que se ejecuta, o no lo es la del que lo ha llamado
}

// entrar anota que se va a ejecutar s. Devuelve false, y no hay que ejecutarlo, si ya se está ejecutando (se contiene
// a sí mismo, y no acabaría) o si hay demasiados anidados. Después hay que llamar a salir.
func (it *Interprete) entrar(s *pdf.Stream) bool {
	if it.prof >= profMax {
		return false
	}
	for a := it.activos; a != nil; a = a.padre {
		if a.s == s {
			return false
		}
	}
	if it.prof > 0 && !it.gastar(int64(len(s.Raw))+64) {
		return false
	}
	repe := it.activos != nil && it.activos.repe
	if it.vistos != nil {
		_, ya := it.vistos.LoadOrStore(s, true)
		repe = repe || ya
	}
	it.activos = &activo{s, it.activos, repe}
	return true
}

// maxTrabajo: octetos de contenidos anidados (más los píxeles de sus grupos) que se ejecutan en una página como mucho.
// Las normales no llegan a uno de cada cien; si cada nivel llama ocho veces al siguiente no se acabaría nunca, aunque
// ninguno se contenga a sí mismo.
const maxTrabajo = 1 << 26

// gastar apunta n de trabajo en contenidos anidados. Devuelve false si ya se ha gastado todo.
func (it *Interprete) gastar(n int64) bool {
	return it.trabajo == nil || it.trabajo.Add(n) <= maxTrabajo
}

func (it *Interprete) salir() { it.activos = it.activos.padre }

// formulario dibuja un Form XObject. extra, si no es nil, se ejecuta antes del contenido (para las máscaras).
func (it *Interprete) formulario(s *pdf.Stream, extra func(h *Interprete)) {
	if !it.entrar(s) {
		return
	}
	defer it.salir()
	d := it.doc
	m := Identidad
	if v := d.Nums(s.Dict["Matrix"]); len(v) == 6 {
		m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
	}
	ctm := m.Mul(it.gs.CTM)
	if !ctm.Finita() {
		return
	}
	caja := d.Nums(s.Dict["BBox"])
	if len(caja) < 4 {
		return // es obligatoria, y los demás lectores no dibujan el formulario sin ella
	}
	r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	lim := it.limite().Interseca(r.Transformar(ctm).Pixeles())
	if lim.Vacio() {
		return
	}
	contenido := it.c.contenido(d, s)
	recursos := d.Dic(s.Dict["Resources"])
	if recursos == nil {
		recursos = it.recursos
	}
	recursos = it.completar(s, contenido, recursos)
	grupo := d.Dic(s.Dict["Group"])
	esGrupo := grupo != nil && d.Nombre(grupo["S"]) == "Transparency"

	// Un grupo que se compone en modo normal, opaco y sin máscara sobre un lienzo aún vacío da lo mismo
	// que dibujarlo directamente (en un grupo no aislado el fondo también es transparente). Sin /K: en
	// un grupo de exclusión cada objeto borra los anteriores.
	vacio := it.lienzoVacio
	it.lienzoVacio = false
	// Tampoco hace falta en uno no aislado sin exclusión: sus elementos se componen con lo que hay debajo, igual
	// que si no hubiera grupo (11.4.4).
	excluye, aislado := false, true
	gs := it.gs
	gs.CTM = ctm
	gs.Estilo.Guiones = append([]float64(nil), gs.Estilo.Guiones...)
	if it.soloForma {
		esGrupo = false
	}
	var mezcla *tinta
	otra := false // se mezcla en otro espacio de color
	if esGrupo {
		excluye, _ = d.Resolver(grupo["K"]).(bool)
		aislado, _ = d.Resolver(grupo["I"]).(bool)
		if aislado && extra == nil && grupo["CS"] != nil {
			mezcla = it.espacioMezcla(grupo, recursos)
			otra = mezcla != it.parte.espacio()
		}
		if !otra && (vacio || !aislado) && !excluye && !it.dest.ko && extra == nil && it.gs.AlfaR >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil {
			esGrupo = false
			gs = it.estadoGrupo(ctm, it.gs.Rec)
		}
	}
	// Ni en uno opaco que se compone en modo normal si dentro no hay modos de fusión: da lo mismo poner sus elementos en el
	// grupo y este encima que ponerlos encima uno a uno. En uno de exclusión, además, si todo lo de dentro es opaco. Los
	// pequeños se repiten a menudo: esos se guardan.
	if esGrupo && !otra && !it.dest.ko && extra == nil && it.puntos == 0 && it.gs.AlfaR >= 1 && it.gs.Modo == FNormal && it.gs.Mascara == nil &&
		(excluye || lim.W() > maxRemuestreado || lim.H() > maxRemuestreado) && !it.usaFusion(recursos) &&
		!(excluye && (it.usaOpacidad(recursos) || it.usaMascaras(recursos))) {
		esGrupo = false
		gs = it.estadoGrupo(ctm, it.gs.Rec)
	}
	// Ni si solo tiene un objeto: se compone él con lo que se compondría el grupo.
	if esGrupo && !otra && !it.dest.ko && extra == nil && it.puntos == 0 && !it.soloAlfa && !it.heredaPatron() && unSoloObjeto(contenido) {
		esGrupo = false
		gs = it.estadoGrupo(ctm, it.gs.Rec)
		gs.AlfaR, gs.AlfaT, gs.Modo, gs.Mascara = it.gs.AlfaR, it.gs.AlfaR, it.gs.Modo, it.gs.Mascara
	}
	if !esGrupo {
		h := it.subinterprete(it.dest, gs, recursos)
		h.baseFija, h.soloForma, h.soloAlfa = &ctm, it.soloForma, it.soloAlfa
		h.recortarCaja(caja)
		if extra != nil {
			extra(h)
		}
		h.Ejecutar(contenido)
		return
	}
	// Grupo de transparencia: se dibuja aparte y se compone con el alfa, el modo y la máscara actuales.
	if it.gs.AlfaR <= 0 && !it.dest.ko {
		return
	}
	if it.prof > 0 && !it.gastar(int64(min(lim.W()*lim.H(), 1<<20)/16)) {
		return
	}
	aislado = aislado || it.soloAlfa // el fondo no cambia la opacidad del grupo
	// Cada nivel de grupos necesita su lienzo mientras se dibujan los de dentro: si no caben, se hace por tiras.
	if n := lim.W() * lim.H(); !it.enTiras && n > 1<<16 {
		bytes := n * bytesNivel * (1 + it.nivelesGrupos(recursos, 0))
		if aislado && bytes > maxNiveles/4 && it.alDobleCabe(lim, recursos) {
			bytes *= 4
		}
		tiras := 1
		if bytes > maxNiveles { // y ya puestos, con holgura: los búferes se redondean hacia arriba y se recogen tarde
			tiras = min((bytes+maxNiveles/4-1)/(maxNiveles/4), lim.H()/16)
		}
		if tiras > 1 {
			it.enTiras = true
			for k := range tiras {
				l := IRect{lim.X0, lim.Y0 + k*lim.H()/tiras, lim.X1, lim.Y0 + (k+1)*lim.H()/tiras}
				if otra {
					it.grupoEnTinta(mezcla, ctm, l, recursos, contenido, caja, excluye)
					continue
				}
				it.grupoTransparente(s, ctm, l, recursos, contenido, caja, excluye, aislado, extra)
			}
			it.enTiras = false
			return
		}
	}
	if otra {
		it.grupoEnTinta(mezcla, ctm, lim, recursos, contenido, caja, excluye)
		return
	}
	it.grupoTransparente(s, ctm, lim, recursos, contenido, caja, excluye, aislado, extra)
}

// maxNiveles: octetos que pueden ocupar a la vez los lienzos de grupos anidados; bytesNivel: los de un píxel de uno.
const (
	maxNiveles = 1 << 30
	bytesNivel = 16
)

// grupoTransparente dibuja el grupo s aparte, en la zona lim, y lo compone.
func (it *Interprete) grupoTransparente(s *pdf.Stream, ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64, excluye, aislado bool, extra func(h *Interprete)) {
	if extra == nil && it.dest.ko && (it.gs.AlfaR <= 0 || it.usaOpacidad(recursos) || it.usaMascaras(recursos) || !aislado && it.usaFusion(recursos)) {
		it.grupoEnExclusion(ctm, lim, recursos, contenido, caja, excluye, aislado)
		return
	}
	if !aislado && extra == nil && !it.dest.ko && it.gs.Modo == FNormal && (excluye || it.usaFusion(recursos)) {
		it.grupoSobreFondo(ctm, lim, recursos, contenido, caja, excluye, nil)
		return
	}
	if !aislado && extra == nil && !it.dest.ko && it.usaFusion(recursos) {
		it.grupoFundido(ctm, lim, recursos, contenido, caja, excluye, nil)
		return
	}
	repetible := !excluye && !it.soloAlfa && !(lim.W()*lim.H() <= 64 && hojaMinima(contenido)) && it.gs.Estilo.Ancho > 0 && !conPelo(contenido)
	if it.puntos > 0 {
		if extra == nil && repetible && (!it.dest.ko || it.gs.Rec.esRect()) && it.grupoPorPuntos(s, ctm, lim, recursos, contenido, caja) {
			return
		}
		repetible = false // las otras copias promedian
	}
	if extra == nil && repetible && it.grupoRemuestreado(s, ctm, lim, recursos, contenido, caja) {
		return
	}
	if repetible {
		if g := it.grupoCacheado(s, ctm, lim, recursos, contenido, caja); g != nil {
			it.componerCopia(g, lim)
			return
		}
	}
	if extra == nil && repetible && aislado && !it.dest.ko && it.grupoDoble(ctm, lim, recursos, contenido, caja) {
		return
	}
	g := NuevoLienzo(lim)
	g.ko = excluye
	h := it.subinterprete(g, it.estadoGrupo(ctm, it.gs.Rec), recursos)
	h.borde, h.soloAlfa = it.borde, it.soloAlfa
	h.baseFija = &ctm
	h.recortarCaja(caja)
	if extra != nil {
		extra(h)
	}
	h.Ejecutar(contenido)
	if it.puntos > 0 && it.dest.grab == nil && !it.dest.ko && !g.ko && !g.R.Vacio() {
		g.vaciarCola()
		it.dest.componerPuntos(g, Matriz{1, 0, 0, 1, -float64(g.R.X0), -float64(g.R.Y0)}, it.gs.AlfaR, it.gs.Modo, it.gs.Mascara, lim.Interseca(it.dest.R))
	} else {
		it.dest.ComponerLienzo(g, it.gs.AlfaR, it.gs.Modo, it.gs.Mascara, lim)
	}
	g.Liberar()
}

// factorCanonico: las copias canónicas de los grupos remuestreados se dibujan a entre 2√2 y 4 veces la escala real.
// Con menos, un grupo hecho de otros (fractales) se emborrona un poco en cada nivel; con más no mejora.
const factorCanonico = 2 * math.Sqrt2

// maxRemuestreado: un grupo de más píxeles de lado se dibuja en su sitio: sale nítido y no se repetirá mucho.
const maxRemuestreado = 300

// maxCanonica: píxeles de una copia canónica, como mucho.
const maxCanonica = 1 << 22

// mascHecha: la máscara cov de sm, hecha con esa CTM para los píxeles lim.
type mascHecha struct {
	sm  pdf.Dict
	ctm Matriz
	lim IRect
	cov *Cobertura
}

// mascaraSuave da la máscara de un /SMask de ExtGState con la CTM actual. Si es una de las últimas no se dibuja otra vez:
// con máscaras dentro de máscaras, cada nivel que la repite multiplicaría el trabajo de todos los de dentro.
func (it *Interprete) mascaraSuave(sm pdf.Dict) *Cobertura {
	h := mascHecha{sm: sm, ctm: it.gs.CTM, lim: it.limite()}
	for _, u := range it.ultMasc {
		if u.cov != nil && u.ctm == h.ctm && u.lim == h.lim && reflect.ValueOf(u.sm).Pointer() == reflect.ValueOf(sm).Pointer() {
			return u.cov
		}
	}
	h.cov = it.comunes.una(it, h)
	it.ultMasc[1], it.ultMasc[0] = it.ultMasc[0], h
	return h.cov
}

// sinNada: un contenido con nada más que q, Q y blancos.
func sinNada(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if c != 'q' && c != 'Q' && !pdf.EsBlanco(c) {
			return false
		}
	}
	return true
}

// dibujarMascara dibuja el grupo de sm y lo pasa a opacidades.
func (it *Interprete) dibujarMascara(sm pdf.Dict) *Cobertura {
	d := it.doc
	g := d.Str(sm["G"])
	if g == nil {
		return nil
	}
	lum := d.Nombre(sm["S"]) != "Alpha"
	// Basta con lo que deja ver el recorte: mientras valga esta máscara solo puede encoger, y Q devuelve los dos a la vez.
	todo := it.limite()
	lim := todo
	m := Identidad
	if v := d.Nums(g.Dict["Matrix"]); len(v) == 6 {
		m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
	}
	ctm := m.Mul(it.gs.CTM)
	if caja := d.Nums(g.Dict["BBox"]); len(caja) >= 4 {
		r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
		lim = lim.Interseca(r.Transformar(ctm).Pixeles())
	}
	var bc [3]float32
	if lum {
		cs := d.Dic(g.Dict["Group"])["CS"]
		esp := it.c.espacio(d, cs, it.recursos)
		if cs == nil {
			// El /BC va en el espacio del grupo: si no lo dice, los demás lectores no hacen caso del /BC.
		} else if v := d.Nums(sm["BC"]); len(v) > 0 {
			if esp != nil && esp.N() > 0 {
				for len(v) < esp.N() {
					v = append(v, 0) // los componentes que falten
				}
				bc[0], bc[1], bc[2] = esp.RGB(v)
			}
		} else if _, ok := esp.(esCMYK); ok && sinNada(it.c.contenido(d, g)) {
			// Sin /BC, el color inicial del espacio, que es el negro (11.6.5.2), también en CMYK. Pero hay programas que dejan
			// máscaras con un grupo CMYK que solo tiene q y Q, y los demás lectores no las aplican.
			bc = [3]float32{1, 1, 1}
		}
	}
	tr := it.c.funcion(d, sm["TR"])
	if d.Nombre(sm["TR"]) == "Identity" || tr != nil && tr.NumSalidas() != 1 {
		tr = nil
	}
	// Fuera de la caja del grupo solo está el fondo.
	fuera := lum3(bc)
	if tr != nil {
		var o [1]float64
		tr.Eval([]float64{float64(fuera)}, o[:])
		fuera = float32(recortar(o[0], 0, 1))
	}
	if fuera > 0 {
		lim = todo
	}
	if lim.Vacio() {
		return &Cobertura{R: IRect{}}
	}
	// Punto a punto, la máscara se hace con menos: es una opacidad, y lo compuesto con la media de unos puntos vecinos es
	// la media de lo compuesto.
	f, base := 1, it.gs.CTM
	if it.puntos >= 2*puntosMascara {
		f = puntosMascara
		base = base.Mul(Matriz{1. / puntosMascara, 0, 0, 1. / puntosMascara, 0, 0})
		lim = IRect{lim.X0 & -f, lim.Y0 & -f, (lim.X1 + f - 1) & -f, (lim.Y1 + f - 1) & -f}
	}
	l := NuevoLienzo(IRect{lim.X0 / f, lim.Y0 / f, lim.X1 / f, lim.Y1 / f})
	// Se dibuja el grupo con un estado limpio, sin la máscara que se está definiendo.
	gs := estadoInicial(base, nil)
	parte, comunes := it.parte, it.comunes
	it.parte, it.comunes = nil, nil // la luminosidad es la de los colores, no la de unas tintas
	h := it.subinterprete(l, gs, it.recursos)
	it.parte, it.comunes = parte, comunes
	h.sinTrans = true // de la máscara no se ve el color
	if f > 1 {
		patrones := it.base().Mul(Matriz{1. / puntosMascara, 0, 0, 1. / puntosMascara, 0, 0})
		h.baseFija, h.puntos = &patrones, 0
	}
	h.gs.Estilo.fino = float64(it.puntos / f)
	h.lienzoVacio = true
	h.formulario(g, nil)
	l.vaciarCola() // el formulario sin grupo pinta en l a través de la cola
	grande := lim
	lim = l.R
	cov := &Cobertura{R: lim, A: make([]float32, lim.W()*lim.H())}
	paralelo(0, lim.H(), lim.W()*lim.H(), func(ya, yb int) {
		ant, antTr := float32(-1), float32(0) // el último valor y lo que da en /TR: suele haber muchos seguidos iguales
		for i := ya * lim.W(); i < yb*lim.W(); i++ {
			p := l.P[4*i : 4*i+4]
			var v float32
			if lum {
				// Grupo compuesto sobre el fondo BC.
				a := p[3]
				r := p[0] + bc[0]*(1-a)
				gg := p[1] + bc[1]*(1-a)
				b := p[2] + bc[2]*(1-a)
				v = 0.3*r + 0.59*gg + 0.11*b
			} else {
				v = p[3]
			}
			if tr != nil {
				if v != ant {
					var o [1]float64
					tr.Eval([]float64{float64(v)}, o[:])
					ant, antTr = v, float32(o[0])
				}
				v = antTr
			}
			cov.A[i] = v
		}
	})
	l.Liberar()
	if f > 1 {
		cov = cov.ampliar(f, grande)
	}
	return cov
}

func lum3(c [3]float32) float32 { return 0.3*c[0] + 0.59*c[1] + 0.11*c[2] }

// ---------------------------------------------------------------- caché de grupos

// Un grupo aislado que se dibuja muchas veces con la misma parte lineal de la CTM (fractales, patrones
// repetidos) se dibuja una vez y se reutiliza, desplazado un número entero de píxeles.
type grupoClave struct {
	s          *pdf.Stream
	a, b, c, d int64
	fx, fy     int8
	heredado   estadoHeredado
	exacta     Matriz // ver claveExacta
}

// grupoRemClave: grupo dibujado una vez por escala (potencias de raíz de 2) y estado heredado.
type grupoRemClave struct {
	s        *pdf.Stream
	escala   int
	heredado estadoHeredado
	exacta   Matriz // ver claveExacta
}

// estadoGrupo es el estado con el que empieza un grupo de transparencia: hereda el del Do, salvo el alfa,
// el modo de fusión y la máscara suave, que se aplican al componer el grupo.
func (it *Interprete) estadoGrupo(ctm Matriz, rec *Recorte) Estado {
	g := it.gs
	g.CTM = ctm
	g.Rec = rec
	g.AlfaR, g.AlfaT = 1, 1
	g.Modo = FNormal
	g.Mascara = nil
	g.Estilo.Guiones = append([]float64(nil), g.Estilo.Guiones...)
	return g
}

// estadoHeredado es la parte del estado que un grupo hereda y puede usar sin fijarla. Lleva los patrones y la fuente, y no
// solo su dirección, para que mientras se guarde el grupo no la use otro.
type estadoHeredado struct {
	estilo         string
	relleno, trazo [3]float32
	espR, espT     string
	patR, patT     *Patron
	texto          EstadoTexto
	sinTK          bool
	tinta          *parteTinta
	trans          *transferencia
	sinTrans       bool
	colorFijo      bool
	recursos       uintptr // si no son los suyos
	intento        int
}

func (it *Interprete) huellaHeredada(s *pdf.Stream, recursos pdf.Dict) estadoHeredado {
	g := &it.gs
	e := g.Estilo
	e.fino = 0 // casi nunca importa, y separaría copias iguales
	h := estadoHeredado{relleno: [3]float32{g.Relleno.r, g.Relleno.g, g.Relleno.b}, trazo: [3]float32{g.Trazo.r, g.Trazo.g, g.Trazo.b},
		espR: huellaEspacio(g.Relleno.Esp), espT: huellaEspacio(g.Trazo.Esp), patR: g.Relleno.Patron, patT: g.Trazo.Patron,
		texto: g.Texto, sinTK: g.SinTK, colorFijo: it.colorFijo, intento: int(g.Intento), tinta: it.parte}
	if g.Trans != nil || it.usaTransferencias(recursos) {
		h.trans, h.sinTrans = g.Trans, it.sinTrans || !g.opaco(g.AlfaR)
	}
	if e.Ancho != 1 || e.Cap != 0 || e.Join != 0 || e.Inglete != 10 || e.Guiones != nil || e.Fase != 0 {
		h.estilo = fmt.Sprint(e)
	}
	if propios := it.doc.Dic(s.Dict["Resources"]); reflect.ValueOf(propios).Pointer() != reflect.ValueOf(recursos).Pointer() || propios == nil {
		h.recursos = reflect.ValueOf(recursos).Pointer()
	}
	return h
}

// huellaEspacio distingue un espacio de color de otro por los colores que da: el mismo, escrito dentro de los recursos, se lee
// de nuevo cada vez.
func huellaEspacio(e EspacioColor) string {
	switch e.(type) {
	case esGray:
		return "g"
	case esRGB:
		return "r"
	case esCMYK:
		return "k"
	}
	if p, ok := e.(esPatron); ok {
		if p.base == nil {
			return "p"
		}
		return "p" + huellaEspacio(p.base)
	}
	if e == nil || e.N() <= 0 {
		return fmt.Sprintf("%T", e)
	}
	v := make([]float64, e.N())
	b := fmt.Appendf(nil, "%T%d", e, e.N())
	for k := range 6 {
		for i := range v {
			_, v[i] = math.Modf(0.21 + 0.37*float64(k) + 0.29*float64(i))
			if k >= 4 {
				v[i] *= 100 // los índices, y la L de Lab
			}
		}
		r, g, a := e.RGB(v)
		for _, x := range [3]float32{r, g, a} {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
		}
	}
	return string(b)
}

// grupoRemuestreado dibuja un grupo aislado pequeño a partir de una copia hecha una sola vez a una escala
// canónica (sin giro), remuestreada con la transformación real. Así un grupo que se repite con mil giros y
// posiciones distintas (fractales) se dibuja una vez por escala.
func (it *Interprete) grupoRemuestreado(s *pdf.Stream, ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64) bool {
	d := it.doc
	grupo := d.Dic(s.Dict["Group"])
	aislado, _ := d.Resolver(grupo["I"]).(bool)
	if !aislado || len(caja) < 4 || sinCacheGrupos || it.heredaPatron() {
		return false
	}
	r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	dev := r.Transformar(ctm)
	if dev.X1-dev.X0 > maxRemuestreado || dev.Y1-dev.Y0 > maxRemuestreado {
		return false
	}
	inv, ok := ctm.Inversa()
	if !ok {
		return true // degenerado: no pinta nada
	}
	sm := ctm.EscalaMax()
	if sm <= 0 || r.X1 <= r.X0 || r.Y1 <= r.Y0 {
		return true
	}
	// it.sobre: cuántas veces más fino que el dispositivo real es el espacio actual. La copia canónica se
	// dibuja a unas 3 veces la escala real (no la del nivel anterior), para que no se acumule el desenfoque
	// ni crezca el tamaño de un nivel a otro.
	f := it.sobre
	if f <= 0 {
		f = 1
	}
	real := sm / f
	e := int(math.Ceil(2 * math.Log2(factorCanonico*real)))
	// Pero nunca una copia diminuta: en un grupo hecho de copias de sí mismo (fractales), el color medio de
	// cada nivel sale del de los niveles de debajo, y el error de dibujar a 1 o 2 píxeles un nivel que no
	// cabe en ellos se arrastra hasta arriba. Con minCanonico píxeles de lado, y la reducción promediando
	// toda el área (ver muestrasRemuestreo), cada nivel da su color medio correcto.
	if lado := max(r.X1-r.X0, r.Y1-r.Y0); lado > 0 {
		e = max(e, int(math.Ceil(2*math.Log2(minCanonico/lado))))
	}
	sb := math.Pow(2, float64(e)/2)
	W := int(math.Ceil((r.X1 - r.X0) * sb))
	H := int(math.Ceil((r.Y1 - r.Y0) * sb))
	if W > maxCanonica/H {
		return false
	}
	W, H = max(W, 1), max(H, 1)
	k := grupoRemClave{s, e, it.huellaHeredada(s, recursos), it.claveExacta(Matriz{real})}
	can := Matriz{sb, 0, 0, -sb, -sb * r.X0, sb * r.Y1}
	g := copiaBandas(it, it.c.gruposRem, k, func() *Lienzo {
		g := NuevoLienzo(IRect{0, 0, W, H})
		g.recursos = recursos
		gs := it.estadoGrupo(can, nil)
		h := it.subinterprete(g, gs, recursos)
		h.baseFija = &can
		h.sobre = sb / real
		h.gs.Estilo.fino = h.sobre
		h.enCopia, h.fundido = true, fundidoCopia()
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		return g
	}, func(g *Lienzo) { g.pag = it.c.pag })
	// Dispositivo -> copia canónica.
	m := inv.Mul(can)
	zona := lim.Interseca(it.dest.R)
	if zona.Vacio() {
		return true
	}
	tmp := NuevoLienzo(zona)
	ratio := sb / sm
	for ; ratio > maxReduccion && g.R.W()*g.R.H() > 1; ratio /= 2 {
		g = g.reducido()
		m = m.Mul(Matriz{0.5, 0, 0, 0.5, 0, 0})
	}
	remuestrear(tmp, g, m, muestrasRemuestreo(ratio))
	it.componerCopia(tmp, zona)
	tmp.Liberar()
	return true
}

// minCanonico: lado mínimo en píxeles de la copia canónica de un grupo remuestreado.
const minCanonico = 256

// maxReduccion: una copia que haya que reducir más que esto se reduce antes a la mitad, las veces que haga falta. Así
// cuenta toda su área, con pocas muestras: tomándolas de la copia grande, lo que quedase entre ellas se perdería.
const maxReduccion = 4

// reducido da l, que ya no cambia y empieza en (0, 0), a la mitad de tamaño: cada píxel es la media de cuatro (fuera
// de l no hay nada). Se hace una vez.
func (l *Lienzo) reducido() *Lienzo {
	l.unaMitad.Do(func() {
		w, h := l.R.W(), l.R.H()
		r := &Lienzo{R: IRect{0, 0, (w + 1) / 2, (h + 1) / 2}}
		r.P = make([]float32, 4*r.R.X1*r.R.Y1)
		for y := range h {
			fila := r.P[4*(y/2)*r.R.X1:]
			for x := range w {
				p, q := l.P[4*(y*w+x):][:4], fila[4*(x/2):][:4]
				q[0] += p[0] / 4
				q[1] += p[1] / 4
				q[2] += p[2] / 4
				q[3] += p[3] / 4
			}
		}
		l.mitad = r
	})
	return l.mitad
}

// muestrasRemuestreo: muestras por eje al reducir una copia ratio veces más fina que el destino. Hasta 3,
// 2x2; más, tantas como haga falta para cubrir el área.
func muestrasRemuestreo(ratio float64) int {
	switch {
	case ratio <= 1.4:
		return 1
	case ratio <= 3:
		return 2
	}
	return min(16, int(math.Ceil(ratio)))
}

// remuestrear llena dst con src visto a través de m (de píxeles de dst a píxeles de src), bilineal, con n x n
// muestras por píxel.
func remuestrear(dst, src *Lienzo, m Matriz, n int) {
	w := dst.R.W()
	offs := make([][2]float64, 0, n*n)
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			offs = append(offs, [2]float64{(float64(i) + 0.5) / float64(n), (float64(j) + 0.5) / float64(n)})
		}
	}
	peso := 1 / float32(len(offs))
	sw, sh := src.R.W(), src.R.H()
	// Coordenadas en píxeles de src, ya con el desplazamiento de medio píxel de muestraBilineal: la
	// transformación es afín, así que u y v avanzan de forma constante a lo largo de la fila.
	ox := 0.5 + float64(src.R.X0)
	oy := 0.5 + float64(src.R.Y0)
	du, dv := m[0], m[1]
	paralelo(dst.R.Y0, dst.R.Y1, w*dst.R.H()*len(offs), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := dst.P[4*(y-dst.R.Y0)*w : 4*(y-dst.R.Y0+1)*w]
			clear(fila)
			for _, of := range offs {
				u0, v0 := m.Aplicar(float64(dst.R.X0)+of[0], float64(y)+of[1])
				u0 -= ox
				v0 -= oy
				// Con los cuatro vecinos dentro, de una vez.
				xa, xb := tramoDentro(u0, du, 0, float64(sw-1), 0, w)
				xa, xb = tramoDentro(v0, dv, 0, float64(sh-1), xa, xb)
				if xa < xb {
					bilineal(fila[4*xa:4*xb], src.P, sw, u0, v0, du, dv, xa, peso)
				}
				// Y a los lados, los que tienen alguno.
				ba, bb := tramoDentro(u0, du, -1, float64(sw), 0, w)
				ba, bb = tramoDentro(v0, dv, -1, float64(sh), ba, bb)
				for x := ba; x < bb; x++ {
					if x == xa && xa < xb {
						x = xb - 1
						continue
					}
					u := u0 + float64(x)*du
					v := v0 + float64(x)*dv
					if u <= -1 || v <= -1 || u >= float64(sw) || v >= float64(sh) {
						continue
					}
					o := fila[4*x : 4*x+4 : 4*x+4]
					var acc [4]float32
					muestraBilineal(src, u+ox, v+oy, peso, &acc)
					o[0] += acc[0]
					o[1] += acc[1]
					o[2] += acc[2]
					o[3] += acc[3]
				}
			}
		}
	})
}

// muestraBilineal suma a acc la muestra de src (premultiplicada) en (u, v), en píxeles de src, por peso.
func muestraBilineal(src *Lienzo, u, v float64, peso float32, acc *[4]float32) {
	sw, sh := src.R.W(), src.R.H()
	u -= 0.5 + float64(src.R.X0)
	v -= 0.5 + float64(src.R.Y0)
	if u <= -1 || v <= -1 || u >= float64(sw) || v >= float64(sh) {
		return
	}
	x0, y0 := int(math.Floor(u)), int(math.Floor(v))
	fx, fy := float32(u-float64(x0)), float32(v-float64(y0))
	for j := 0; j < 2; j++ {
		yy := y0 + j
		if yy < 0 || yy >= sh {
			continue
		}
		wy := fy
		if j == 0 {
			wy = 1 - fy
		}
		for i := 0; i < 2; i++ {
			xx := x0 + i
			if xx < 0 || xx >= sw {
				continue
			}
			wx := fx
			if i == 0 {
				wx = 1 - fx
			}
			p := src.P[4*(yy*sw+xx):]
			wt := wx * wy * peso
			acc[0] += p[0] * wt
			acc[1] += p[1] * wt
			acc[2] += p[2] * wt
			acc[3] += p[3] * wt
		}
	}
}

func cuantizar(v float64) int64 { return int64(math.Round(v * 1e6)) }

// grupoCacheado dibuja una vez un grupo aislado pequeño por cada transformación lineal y desplazamiento
// fraccionario (a cuartos de píxel); el recorte y la máscara se aplican al componer.
func (it *Interprete) grupoCacheado(s *pdf.Stream, ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64) *Lienzo {
	d := it.doc
	grupo := d.Dic(s.Dict["Group"])
	aislado, _ := d.Resolver(grupo["I"]).(bool)
	if !aislado || len(caja) < 4 || sinCacheGrupos || it.heredaPatron() {
		return nil
	}
	r := Rect{min(caja[0], caja[2]), min(caja[1], caja[3]), max(caja[0], caja[2]), max(caja[1], caja[3])}
	dev := r.Transformar(ctm)
	if dev.X1-dev.X0 > 400 || dev.Y1-dev.Y0 > 400 {
		return nil
	}
	// Desplazamiento fraccionario cuantizado a cuartos de píxel.
	ox, oy := math.Floor(ctm[4]), math.Floor(ctm[5])
	fx, fy := int8(math.Floor((ctm[4]-ox)*4)), int8(math.Floor((ctm[5]-oy)*4))
	k := grupoClave{s, cuantizar(ctm[0]), cuantizar(ctm[1]), cuantizar(ctm[2]), cuantizar(ctm[3]), fx, fy, it.huellaHeredada(s, recursos), it.claveExacta(Matriz{ctm[0], ctm[1], ctm[2], ctm[3], ctm[4] - ox, ctm[5] - oy})}
	g := copiaBandas(it, it.c.grupos, k, func() *Lienzo {
		// Se dibuja en un origen canónico: la traslación entera se quita.
		base := ctm
		base[4] = ctm[4] - ox
		base[5] = ctm[5] - oy
		bdev := r.Transformar(base).Pixeles()
		g := NuevoLienzo(bdev)
		g.recursos = recursos
		gs := it.estadoGrupo(base, nil)
		h := it.subinterprete(g, gs, recursos)
		h.baseFija = &base
		h.enCopia, h.fundido = true, fundidoCopia()
		h.recortarCaja(caja)
		h.Ejecutar(contenido)
		return g
	}, func(g *Lienzo) { g.pag = it.c.pag })
	// Vista desplazada (comparte los píxeles).
	dx, dy := int(ox), int(oy)
	return &Lienzo{R: IRect{g.R.X0 + dx, g.R.Y0 + dy, g.R.X1 + dx, g.R.Y1 + dy}, P: g.P}
}

// componerCopia compone un grupo dibujado sin recortar. En uno de exclusión el recorte es forma, y no se puede juntar con la
// máscara: fuera de él no se borra lo de debajo.
func (it *Interprete) componerCopia(g *Lienzo, lim IRect) {
	if !it.dest.ko || it.gs.Rec.esRect() {
		it.dest.ComponerLienzo(g, it.gs.AlfaR, it.gs.Modo, it.mascaraConRecorte(), lim)
		return
	}
	cov := it.gs.Rec.cobertura()
	if lim = lim.Interseca(g.R).Interseca(cov.R); lim.Vacio() {
		return
	}
	g.vaciarCola()
	if it.dest.grab != nil {
		g.retenido = true
	}
	it.dest.Componer(cov, lim, Pintura{Fuente: &fuenteLienzo{g}, Alfa: it.gs.AlfaR, Modo: it.gs.Modo, Mascara: it.gs.Mascara, Forma: alfaEsForma})
}

// mascaraConRecorte junta el recorte actual (si no es un rectángulo) con la máscara suave, para
// componer de una vez algo dibujado sin recortar.
func (it *Interprete) mascaraConRecorte() *Cobertura {
	rc := it.gs.Rec
	if rc.esRect() {
		return it.gs.Mascara
	}
	if it.memoMasc.rc == rc && it.memoMasc.m == it.gs.Mascara {
		return it.memoMasc.res
	}
	cov := rc.cobertura()
	res := &Cobertura{R: cov.R, A: append([]float32(nil), cov.A...)}
	defer func() { res.rec = cov }()
	if it.gs.Mascara != nil {
		res = multiplicar(res, it.gs.Mascara)
		if res == nil {
			res = &Cobertura{}
		}
	}
	it.memoMasc.rc, it.memoMasc.m, it.memoMasc.res = rc, it.gs.Mascara, res
	return res
}

var sinCacheGrupos = os.Getenv("GOPDF_SINCACHE") != ""
