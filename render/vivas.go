package render

import (
	"bytes"
	"slices"

	"gopdf/pdf"
)

// Operadores vivos de un trozo.
//
// La pasada de estado (ver interpar.go) va en un solo hilo y es lo que limita a todos los demás, pero de lo que
// recorre casi nada llega al final del trozo: un trazado ya pintado no deja nada, un BT borra la posición que
// hubiera, y de cien colores de relleno solo queda el último. Quien lee el trozo (en paralelo) lo recorre hacia
// atrás y apunta los operadores que influyen en el estado con el que acaba; la pasada de estado solo ejecuta esos.
//
// Ante la duda un operador está vivo: ejecutar de más no cambia el resultado. Y si hay algo cuyo efecto no se puede
// seguir así (recortes, contenido marcado, modos de texto), se recorre todo como siempre.

// codDe: los códigos de operador por su nombre (para las tablas de abajo).
func codDe(n string) uint8 { return codigoOp([]byte(n)) }

type claseOp uint8

const (
	clVivo      claseOp = iota // siempre se ejecuta
	clNada                     // no cambia el estado
	clTodo                     // el trozo se recorre entero
	clTraza                    // construye el trazado
	clAcaba                    // acaba el trazado
	clGuarda                   // q, Q, gs: el estado gráfico de antes hace falta
	clRelleno                  // fija el color de relleno con sus números
	clTrazo                    // y el de trazo
	clEspRell                  // cs
	clEspTrazo                 // CS
	clCompRell                 // sc, scn: dependen del espacio
	clCompTrazo                // SC, SCN
	clAncho                    // w
	clBT
	clET
	clTf
	clTm
	clTd
	clTD
	clTsalto  // T*
	clMuestra // Tj, TJ
	clComilla // '
	clComillas
)

// Clase de cada código, y cuántos números lleva si es de los que fijan algo entero.
var claseDe [256]claseOp
var numsDe [256]uint8
var codCierra, codMueve, codRect = codigoTrazado("h"), codigoTrazado("m"), codigoTrazado("re")

// codigoTrazado: como codDe, para antes de que estén hechas las tablas.
func codigoTrazado(n string) uint8 { return uint8(slices.Index(nombresOp, n)) }

func init() {
	for c, l := range map[claseOp][]string{
		clNada:      {"Do", "sh", "i", "ri", "MP", "DP", "BX", "EX"},
		clTodo:      {"W", "W*", "BMC", "BDC", "EMC", "Tr", "d0", "d1"},
		clTraza:     {"m", "l", "c", "v", "y", "h", "re"},
		clAcaba:     {"b", "B", "b*", "B*", "f", "F", "f*", "n", "s", "S"},
		clGuarda:    {"q", "Q", "gs"},
		clRelleno:   {"g", "rg", "k"},
		clTrazo:     {"G", "RG", "K"},
		clEspRell:   {"cs"},
		clEspTrazo:  {"CS"},
		clCompRell:  {"sc", "scn"},
		clCompTrazo: {"SC", "SCN"},
		clAncho:     {"w"},
		clBT:        {"BT"},
		clET:        {"ET"},
		clTf:        {"Tf"},
		clTm:        {"Tm"},
		clTd:        {"Td"},
		clTD:        {"TD"},
		clTsalto:    {"T*"},
		clMuestra:   {"Tj", "TJ"},
		clComilla:   {"'"},
		clComillas:  {"\""},
	} {
		for _, n := range l {
			claseDe[codDe(n)] = c
		}
	}
	for n, k := range map[string]uint8{"g": 1, "G": 1, "rg": 3, "RG": 3, "k": 4, "K": 4, "w": 1, "m": 2, "l": 2, "c": 6, "v": 4, "y": 4, "re": 4, "Tm": 6, "Td": 2, "TD": 2} {
		numsDe[codDe(n)] = k
	}
}

// buscarVivas deja en t.vivas, en orden, los operadores que hay que ejecutar para tener el estado del final del
// trozo; t.podado es falso si hay que recorrerlo entero.
func (t *fichas) buscarVivas(b []byte) {
	t.vivas, t.espacios, t.podado = t.vivas[:0], t.espacios[:0], false
	// Lo que ya fija entero algo de más adelante (sin que nada lo lea entre medias).
	// punto: del trazado abierto solo cuenta su cola (punto actual, comienzo del subtrazado y última orden), que es lo
	// que hay desde el último m o re (2: falta por encontrarlo). De uno ya acabado, solo dónde estaba el punto actual
	// (lo usa un v sin m delante): 1, falta la orden que lo fija; 2, se cerró y falta el comienzo del subtrazado.
	punto := 2
	var acabado, relleno, trazo, ancho, fuente, bt, tm, tlm bool
	// muertas: las clases que ahora mismo ni están vivas ni cambian nada de lo de arriba. Son casi todos los operadores,
	// y así se pasan con un solo salto.
	const siempre = 1 << clNada
	muertas := uint32(siempre)
	for j := len(t.ops) - 1; j >= 0; j-- {
		o := t.ops[j]
		cod := uint8(o.cod)
		if muertas>>claseDe[cod]&1 != 0 && j > 0 {
			continue
		}
		nx, nn := uint8(o.cod>>8), int(o.cod>>16)
		// entero: solo números, y los que necesita (con otra cosa puede no hacer nada).
		entero := nx == 0 && nn >= int(numsDe[cod]) && nn <= 32
		vivo := true
		switch claseDe[cod] {
		case clTodo:
			return
		case clNada:
			vivo = false
		case clTraza:
			vivo = punto > 0
			if vivo && cod == codCierra {
				punto = 2
			} else if vivo && entero && (punto == 1 || cod == codMueve || cod == codRect) {
				punto = 0
			}
		case clAcaba:
			vivo = !acabado || punto > 0
			if punto > 0 {
				if cod == codDe("s") || cod == codDe("b") || cod == codDe("b*") {
					punto = 2 // antes cierran
				} else if !acabado {
					punto = 1
				}
			}
			acabado = true
		case clGuarda:
			relleno, trazo, ancho, fuente = false, false, false, false
		case clRelleno:
			vivo = !relleno
			relleno = relleno || entero
		case clTrazo:
			vivo = !trazo
			trazo = trazo || entero
		case clEspRell:
			vivo = !relleno
			if vivo && nx > 0 {
				t.anotarEspacio(b, int(o.x)-1)
				relleno = true
			}
		case clEspTrazo:
			vivo = !trazo
			if vivo && nx > 0 {
				t.anotarEspacio(b, int(o.x)-1)
				trazo = true
			}
		case clCompRell:
			vivo = !relleno
		case clCompTrazo:
			vivo = !trazo
		case clAncho:
			vivo = !ancho
			ancho = ancho || entero
		case clBT:
			vivo = !bt
			bt, tm, tlm = true, true, true
		case clET:
			vivo = !bt
		case clTf:
			vivo = !fuente
			// Un nombre tal cual y un número, en ese orden.
			if x := int(o.x) - 1; nx == 1 && nn == 1 && t.otros[x].t == tNombre && t.otros[x].n == o.n-1 {
				fuente = true
			}
		case clTm:
			vivo = !tlm || !tm
			if entero {
				tm, tlm = true, true
			}
		case clTd:
			vivo = !tlm || !tm
			tm = tm || entero
		case clTD: // también fija TL
			tm = tm || entero
		case clTsalto:
			vivo = !tlm || !tm
			tm = true
		case clMuestra:
			vivo = !tm
			if vivo {
				fuente = false // el avance depende de ella
			}
		case clComilla:
			vivo = !tlm || !tm
			if vivo {
				fuente = false
			}
			tm = true
		case clComillas: // también fija Tw y Tc
			if !tm {
				fuente = false
			}
			tm = true
		}
		// El primero se ejecuta siempre: puede llevar operandos del trozo anterior.
		if vivo || j == 0 {
			t.vivas = append(t.vivas, int32(j))
		}
		muertas = siempre
		if punto == 0 {
			muertas |= 1 << clTraza
			if acabado {
				muertas |= 1 << clAcaba
			}
		}
		if relleno {
			muertas |= 1<<clRelleno | 1<<clEspRell | 1<<clCompRell
		}
		if trazo {
			muertas |= 1<<clTrazo | 1<<clEspTrazo | 1<<clCompTrazo
		}
		if ancho {
			muertas |= 1 << clAncho
		}
		if fuente {
			muertas |= 1 << clTf
		}
		if bt {
			muertas |= 1<<clBT | 1<<clET
		}
		if tm {
			muertas |= 1 << clMuestra
			if tlm {
				muertas |= 1<<clTm | 1<<clTd | 1<<clTsalto | 1<<clComilla
			}
		}
	}
	for a, z := 0, len(t.vivas)-1; a < z; a, z = a+1, z-1 {
		t.vivas[a], t.vivas[z] = t.vivas[z], t.vivas[a]
	}
	t.podado = true
}

// anotarEspacio apunta el nombre, el operando x, de un cs que da por muertos los colores de antes: si ese espacio no vale, no lo
// están (ver espaciosValen).
func (t *fichas) anotarEspacio(b []byte, x int) {
	if t.otros[x].t != tNombre {
		return
	}
	n := t.operandoOtro(b, x).s
	for _, v := range t.espacios {
		if bytes.Equal(v, n) {
			return
		}
	}
	t.espacios = append(t.espacios, n)
}

func (it *Interprete) espaciosValen(l [][]byte) bool {
	for _, n := range l {
		o := pdf.Name(n)
		if !espacioValido(it.doc, o, it.recursos, it.c.espacio(it.doc, o, it.recursos)) {
			return false
		}
	}
	return true
}

// sinVivas: recorrer siempre todos los operadores (para comparar).
var sinVivas = false

// valenVivas: la pasada de estado puede saltarse los operadores muertos de t. Lo que depende de lo anterior al trozo
// (contenido oculto, un recorte pendiente, texto como recorte) se mira aquí.
func (it *Interprete) valenVivas(t *fichas) bool {
	if !t.podado || sinVivas || !it.soloEstado || !it.tr.ligero || it.oculto > 0 || it.recPend != 0 ||
		it.pend != nil || it.fondo != nil || it.txt.recorte != nil || it.gs.Texto.Tr >= 4 || espiaOperador != nil || tiempos {
		return false
	}
	for i := range it.pila {
		if it.pila[i].Texto.Tr >= 4 {
			return false // un Q puede volver a él
		}
	}
	return it.espaciosValen(t.espacios)
}

// ejecutarVivas deja el estado como ejecutarFichas ejecutando solo los operadores vivos de t.
func (it *Interprete) ejecutarVivas(t *fichas, b []byte, ops *[64]operando, m int) int {
	ni, xi := 0, 0
	for _, j := range t.vivas {
		o := t.ops[j]
		if j > 0 {
			ni, xi, m = int(t.ops[j-1].n), int(t.ops[j-1].x), 0
		}
		op := opDe(b, t.ini, o)
		var hecho bool
		if m, ni, xi, hecho = it.fichasOperandos(t, b, int(o.n), int(o.x), ni, xi, ops, m, op); !hecho {
			it.operador(op, ops[:m])
		}
		m = 0
	}
	if n := len(t.ops); n > 0 {
		ni, xi, m = int(t.ops[n-1].n), int(t.ops[n-1].x), 0
	}
	// Operandos al final del trozo, sin operador todavía.
	m, _, _, _ = it.fichasOperandos(t, b, len(t.nums), len(t.otros), ni, xi, ops, m, nil)
	return m
}
