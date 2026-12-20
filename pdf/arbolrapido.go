package pdf

import "bytes"

// Recorrido rápido del árbol de páginas: para llegar a la página n de un árbol muy profundo (un millón de
// nodos encadenados) no hace falta construir cada objeto. De cada nodo solo se leen, sobre los bytes crudos,
// /Type, /Count y /Kids, y se anota qué nodos traen atributos heredables, que luego sí se leen enteros.

// bytesObj devuelve el buffer y la posición donde empieza el valor del objeto n, sin analizarlo.
func (d *Doc) bytesObj(n int) ([]byte, int, bool) {
	if n <= 0 || n >= len(d.xref) {
		return nil, 0, false
	}
	e := d.xref[n]
	switch e.tipo {
	case 1:
		b := d.Datos
		i := int(e.off)
		if i < 0 || i >= len(b) {
			return nil, 0, false
		}
		_, j, ok := LeerNumero(b, SaltarBlancos(b, i))
		if !ok {
			return nil, 0, false
		}
		_, j, ok = LeerNumero(b, SaltarBlancos(b, j))
		if !ok {
			return nil, 0, false
		}
		j = SaltarBlancos(b, j)
		if j+3 > len(b) || string(b[j:j+3]) != "obj" {
			return nil, 0, false
		}
		return b, j + 3, true
	case 4:
		return d.stmDir[e.off].datos, int(e.idx), true
	case 2:
		st := d.objStream(int(e.off))
		if st == nil || st.err != nil {
			return nil, 0, false
		}
		k := int(e.idx)
		if k < 0 || k >= len(st.offs) || int(st.nums[k]) != n {
			return nil, 0, false
		}
		return st.datos, int(st.offs[k]), true
	}
	return nil, 0, false
}

// saltarValor devuelve la posición tras el valor que empieza en b[i] (tras los blancos), o -1.
func saltarValor(b []byte, i int) int {
	i = SaltarBlancos(b, i)
	if i >= len(b) {
		return -1
	}
	switch c := b[i]; {
	case c == '<' && i+1 < len(b) && b[i+1] == '<':
		i += 2
		for {
			i = SaltarBlancos(b, i)
			if i+1 < len(b) && b[i] == '>' && b[i+1] == '>' {
				return i + 2
			}
			if i >= len(b) || b[i] != '/' {
				return -1
			}
			i = saltarNombre(b, i)
			if i = saltarValor(b, i); i < 0 {
				return -1
			}
		}
	case c == '<':
		for i < len(b) && b[i] != '>' {
			i++
		}
		if i >= len(b) {
			return -1
		}
		return i + 1
	case c == '[':
		i++
		for {
			i = SaltarBlancos(b, i)
			if i < len(b) && b[i] == ']' {
				return i + 1
			}
			if i = saltarValor(b, i); i < 0 {
				return -1
			}
		}
	case c == '(':
		prof := 0
		for i < len(b) {
			switch b[i] {
			case '\\':
				i++
			case '(':
				prof++
			case ')':
				prof--
				if prof == 0 {
					return i + 1
				}
			}
			i++
		}
		return -1
	case c == '/':
		return saltarNombre(b, i)
	case c == ')' || c == '>' || c == ']' || c == '{' || c == '}':
		return -1
	default:
		// Número (quizá referencia "n g R") o palabra clave.
		j := i
		for j < len(b) && EsRegular(b[j]) {
			j++
		}
		if j == i {
			return -1
		}
		if esEntero(b[i:j]) {
			// ¿n g R?
			k := SaltarBlancos(b, j)
			k2 := k
			for k2 < len(b) && EsRegular(b[k2]) {
				k2++
			}
			if k2 > k && esEntero(b[k:k2]) {
				k3 := SaltarBlancos(b, k2)
				if k3 < len(b) && b[k3] == 'R' && (k3+1 >= len(b) || !EsRegular(b[k3+1])) {
					return k3 + 1
				}
			}
		}
		return j
	}
}

func saltarNombre(b []byte, i int) int {
	i++
	for i < len(b) && EsRegular(b[i]) {
		i++
	}
	return i
}

func esEntero(t []byte) bool {
	if len(t) == 0 {
		return false
	}
	for k, c := range t {
		if (c < '0' || c > '9') && !(k == 0 && (c == '+' || c == '-')) {
			return false
		}
	}
	return true
}

// infoNodo: lo que hace falta de un nodo del árbol para recorrerlo.
type infoNodo struct {
	tipo     byte // 'P' página, 'N' nodo (Pages), 0 sin /Type
	tieneKid bool
	kids     []int // números de objeto
	count    int
	hayCount bool
	heredado bool // trae MediaBox, CropBox, Rotate o Resources
}

// nodoIdx: un nodo ya analizado durante la precarga, en forma compacta. Solo se guardan los nodos con hasta
// dos hijos; los demás se vuelven a leer de los bytes.
type nodoIdx struct {
	count  int32
	k0, k1 int32
	nk     uint8 // número de hijos (0, 1 o 2)
	fl     uint8
}

// tieneKids dice si aparece "/Kids" en b. Busca la K, que es rara en un diccionario, y no la barra.
func tieneKids(b []byte) bool {
	for {
		k := bytes.IndexByte(b, 'K')
		if k < 0 {
			return false
		}
		if k > 0 && b[k-1] == '/' && k+4 <= len(b) && string(b[k+1:k+4]) == "ids" {
			return true
		}
		b = b[k+1:]
	}
}

const (
	nidListo    = 1 << iota // analizado y guardado aquí
	nidKids                 // tiene /Kids
	nidCount                // tiene /Count
	nidHeredado             // trae atributos heredables
)

// indexarStm analiza todos los objetos de un object stream y guarda los nodos en nodos[número de objeto].
// Cada número de objeto pertenece a un solo stream, así que varios streams se pueden indexar a la vez.
func indexarStm(st *objStm, nodos []nodoIdx) {
	if st == nil || st.err != nil {
		return
	}
	var info infoNodo
	for k, num := range st.nums {
		if num <= 0 || int(num) >= len(nodos) {
			continue
		}
		// Solo interesan los nodos con hijos: un objeto sin "/Kids" en sus bytes no es uno (y si lo fuera
		// escrito de otra forma, el recorrido lo leería por el camino normal).
		ini, fin := int(st.offs[k]), len(st.datos)
		if k+1 < len(st.offs) && int(st.offs[k+1]) >= ini {
			fin = int(st.offs[k+1])
		}
		if ini < 0 || ini >= fin || !tieneKids(st.datos[ini:fin]) {
			continue
		}
		if !leerInfoEn(st.datos, ini, &info) || len(info.kids) > 2 ||
			info.count != int(int32(info.count)) {
			continue
		}
		e := nodoIdx{count: int32(info.count), nk: uint8(len(info.kids)), fl: nidListo}
		switch info.tipo {
		case 'P':
			e.fl |= 1 << 4
		case 'N':
			e.fl |= 1 << 5
		}
		if info.tieneKid {
			e.fl |= nidKids
		}
		if info.hayCount {
			e.fl |= nidCount
		}
		if info.heredado {
			e.fl |= nidHeredado
		}
		ok := true
		for j, kn := range info.kids {
			if kn != int(int32(kn)) {
				ok = false
			}
			if j == 0 {
				e.k0 = int32(kn)
			} else {
				e.k1 = int32(kn)
			}
		}
		if ok {
			nodos[num] = e
		}
	}
}

// infoNodo da lo mismo que leerInfoNodo, del índice si el nodo está en él.
func (d *Doc) infoNodo(n int, info *infoNodo) bool {
	if n > 0 && n < len(d.nodos) {
		if e := &d.nodos[n]; e.fl&nidListo != 0 { // precargar ya quitó los que no son de tipo 4
			kids := info.kids[:0]
			if e.nk > 0 {
				kids = append(kids, int(e.k0))
			}
			if e.nk > 1 {
				kids = append(kids, int(e.k1))
			}
			*info = infoNodo{kids: kids, count: int(e.count), tieneKid: e.fl&nidKids != 0,
				hayCount: e.fl&nidCount != 0, heredado: e.fl&nidHeredado != 0}
			if e.fl&(1<<4) != 0 {
				info.tipo = 'P'
			} else if e.fl&(1<<5) != 0 {
				info.tipo = 'N'
			}
			return true
		}
	}
	return d.leerInfoNodo(n, info)
}

// leerInfoNodo analiza por encima el diccionario del objeto n. ok=false si algo no es lo esperado (y
// entonces hay que usar el camino normal).
func (d *Doc) leerInfoNodo(n int, info *infoNodo) bool {
	b, i, ok := d.bytesObj(n)
	if !ok {
		return false
	}
	return leerInfoEn(b, i, info)
}

// leerInfoEn analiza el diccionario que empieza en b[i].
func leerInfoEn(b []byte, i int, info *infoNodo) bool {
	i = SaltarBlancos(b, i)
	if i+1 >= len(b) || b[i] != '<' || b[i+1] != '<' {
		return false
	}
	*info = infoNodo{kids: info.kids[:0]}
	i += 2
	for {
		i = SaltarBlancos(b, i)
		if i+1 < len(b) && b[i] == '>' && b[i+1] == '>' {
			return true
		}
		if i >= len(b) || b[i] != '/' {
			return false
		}
		j := saltarNombre(b, i)
		clave := b[i+1 : j]
		v := SaltarBlancos(b, j)
		fin := saltarValor(b, v)
		if fin < 0 {
			return false
		}
		switch string(clave) {
		case "Type":
			t := b[v:fin]
			switch string(t) {
			case "/Page":
				info.tipo = 'P'
			case "/Pages":
				info.tipo = 'N'
			}
		case "Count":
			cc, _, ok := leerEntero(b, v)
			if !ok {
				// Puede ser una referencia: que lo resuelva el camino normal.
				return false
			}
			info.count, info.hayCount = cc, true
		case "Kids":
			info.tieneKid = true
			if b[v] != '[' {
				return false
			}
			k := v + 1
			for {
				k = SaltarBlancos(b, k)
				if k < len(b) && b[k] == ']' {
					break
				}
				na, k2, ok := leerEntero(b, k)
				if !ok {
					return false
				}
				_, k3, ok := leerEntero(b, SaltarBlancos(b, k2))
				if !ok {
					return false
				}
				k4 := SaltarBlancos(b, k3)
				if k4 >= len(b) || b[k4] != 'R' {
					return false
				}
				info.kids = append(info.kids, na)
				k = k4 + 1
			}
		case "MediaBox", "CropBox", "Rotate", "Resources", "UserUnit":
			info.heredado = true
		}
		i = fin
	}
}

// paginaRapida busca la página n con el recorrido ligero. ok=false: no se pudo, usar el camino normal.
func (d *Doc) paginaRapida(n int) (*Pagina, bool) {
	cat := d.Catalogo()
	raiz, ok := cat["Pages"].(Ref)
	if !ok {
		return nil, false
	}
	k := n - 1
	cur := raiz.N
	var info, kid infoNodo
	var conAtributos []int // nodos del camino con atributos heredables, de la raíz hacia abajo
	if !d.infoNodo(cur, &info) {
		return nil, false
	}
	vistos := 0
	for {
		vistos++
		if vistos > 50_000_000 {
			return nil, false
		}
		if info.heredado {
			conAtributos = append(conAtributos, cur)
		}
		if !info.tieneKid || info.tipo == 'P' {
			if k != 0 {
				return nil, false
			}
			break
		}
		sig := -1
		// Atajo: con el /Count del nodo, si k cae en el último hijo se baja sin mirar los anteriores.
		if info.hayCount && len(info.kids) > 1 && k < info.count {
			kn := info.kids[len(info.kids)-1]
			if !d.infoNodo(kn, &kid) {
				return nil, false
			}
			cu := 1
			if kid.tieneKid && kid.tipo != 'P' {
				if !kid.hayCount {
					return nil, false
				}
				cu = max(kid.count, 0)
			}
			if antes := info.count - cu; k >= antes && antes >= 0 {
				k -= antes
				cur = kn
				info, kid = kid, info
				continue
			}
		}
		for _, kn := range info.kids {
			if !d.infoNodo(kn, &kid) {
				return nil, false
			}
			esHoja := !kid.tieneKid
			if kid.tipo == 'P' {
				esHoja = true
			} else if kid.tipo == 'N' {
				esHoja = false
			}
			if esHoja {
				if k == 0 {
					sig = kn
					break
				}
				k--
				continue
			}
			if !kid.hayCount {
				return nil, false
			}
			c := max(kid.count, 0)
			if k < c {
				sig = kn
				break
			}
			k -= c
		}
		if sig < 0 {
			return nil, false
		}
		cur = sig
		info, kid = kid, info
	}
	// Con el camino ya conocido, el resultado se arma como en el camino normal, leyendo enteros solo los
	// nodos con atributos heredables y la hoja.
	return d.armarPagina(conAtributos, cur), true
}
