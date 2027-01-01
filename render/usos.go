package render

import (
	"bytes"
	"reflect"

	"gopdf/pdf"
)

// Lo que se pregunta de unos recursos antes de dibujar un grupo mira también los de todos sus formularios, y con miles de
// grupos anidados, o de formularios que comparten recursos, se preguntaría lo mismo miles de veces: se apunta.

type claveUso struct {
	recursos uintptr
	que      uint8
}

type valorUso struct {
	recursos pdf.Dict // para que su dirección no la use otro
	n        int
}

const (
	usoFusion = iota
	usoOpacidad
	usoFundidos
	usoNiveles
	usoMascaras
	usoPeso
	usoPatrones
	usoTransferencias
)

func (c *Caches) uso(recursos pdf.Dict, que uint8, mirar func() int) int {
	if recursos == nil {
		return mirar()
	}
	k := claveUso{reflect.ValueOf(recursos).Pointer(), que}
	c.mu.Lock()
	v, ok := c.usos[k]
	c.mu.Unlock()
	if ok {
		return v.n
	}
	n := mirar()
	c.mu.Lock()
	if c.usos == nil {
		c.usos = map[claveUso]valorUso{}
	}
	c.usos[k] = valorUso{recursos, n}
	c.mu.Unlock()
	return n
}

// pesoDentro: octetos de los formularios y patrones que se pueden ejecutar desde esos recursos, más o menos. Un patrón pesa
// más: hay que hacer su tesela, o sus celdas.
func (it *Interprete) pesoDentro(recursos pdf.Dict) int {
	return it.c.uso(recursos, usoPeso, func() int { return pesoDentro(it.doc, recursos, map[*pdf.Stream]bool{}) })
}

// patronesFundidos dice si desde esos recursos se puede llegar a un patrón de mosaico con modos de fusión.
func (it *Interprete) patronesFundidos(recursos pdf.Dict) bool {
	return it.c.uso(recursos, usoPatrones, func() int { return siEs(it.hayPatronesFundidos(recursos, map[*pdf.Stream]bool{}, recursosVistos{})) }) != 0
}

func (it *Interprete) hayPatronesFundidos(recursos pdf.Dict, vistos map[*pdf.Stream]bool, dics recursosVistos) bool {
	d := it.doc
	for _, k := range []pdf.Name{"XObject", "Pattern"} {
		for _, v := range dics.nuevos(d.Dic(recursos[k])) {
			s := d.Str(v)
			if s == nil || vistos[s] || d.Nombre(s.Dict["Subtype"]) == "Image" {
				continue
			}
			if len(vistos) >= maxVistos {
				return true // no se sabe
			}
			vistos[s] = true
			r := d.Dic(s.Dict["Resources"])
			if k == "Pattern" && it.usaFusion(r) || it.hayPatronesFundidos(r, vistos, dics) {
				return true
			}
		}
	}
	return false
}

func pesoDentro(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool) (n int) {
	for _, k := range []pdf.Name{"XObject", "Pattern"} {
		for _, v := range d.Dic(recursos[k]) {
			s := d.Str(v)
			if s == nil || vistos[s] || len(vistos) >= 1000 || d.Nombre(s.Dict["Subtype"]) == "Image" {
				continue
			}
			vistos[s] = true
			n += 4*len(s.Raw) + pesoDentro(d, d.Dic(s.Dict["Resources"]), vistos)
			if k == "Pattern" {
				n += 1 << 14
			}
		}
	}
	return n
}

func siEs(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (it *Interprete) usaFusion(recursos pdf.Dict) bool {
	return it.c.uso(recursos, usoFusion, func() int {
		vistos := map[*pdf.Stream]bool{}
		if usaFusion(it.doc, recursos, vistos) {
			return 1
		}
		// Se ha mirado todo lo de dentro: tampoco lo usa nada de ello, y luego se va a preguntar.
		for s := range vistos {
			it.c.uso(it.doc.Dic(s.Dict["Resources"]), usoFusion, func() int { return 0 })
		}
		return 0
	}) != 0
}

func (it *Interprete) usaOpacidad(recursos pdf.Dict) bool {
	return it.c.uso(recursos, usoOpacidad, func() int { return siEs(usaOpacidad(it.doc, recursos)) }) != 0
}

// usaMascaras dice si alguna imagen de esos recursos, o de los de sus formularios, puede tener transparencia propia.
func (it *Interprete) usaMascaras(recursos pdf.Dict) bool {
	return it.c.uso(recursos, usoMascaras, func() int {
		return siEs(imagenesConMascara(it.doc, recursos, map[*pdf.Stream]bool{}, recursosVistos{}))
	}) != 0
}

func imagenesConMascara(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool, dics recursosVistos) bool {
	for _, k := range []pdf.Name{"XObject", "Pattern"} {
		for _, v := range dics.nuevos(d.Dic(recursos[k])) {
			s := d.Str(v)
			if s == nil || vistos[s] {
				continue
			}
			if len(vistos) >= maxVistos {
				return true // no se sabe
			}
			vistos[s] = true
			if s.Dict["SMask"] != nil || s.Dict["SMaskInData"] != nil {
				return true
			}
			if r := d.Dic(s.Dict["Resources"]); r != nil && imagenesConMascara(d, r, vistos, dics) {
				return true
			}
		}
	}
	for _, r := range recursosType3(d, recursos, vistos) {
		if imagenesConMascara(d, r, vistos, dics) {
			return true
		}
	}
	return false
}

// nivelesGrupos cuenta cuántos grupos de transparencia puede haber unos dentro de otros con esos recursos.
func (it *Interprete) nivelesGrupos(recursos pdf.Dict, prof int) int {
	d := it.doc
	xs := d.Dic(recursos["XObject"]) // miles de formularios pueden compartirlo
	return it.c.uso(xs, usoNiveles, func() int {
		if prof >= profMax {
			return 0
		}
		it.c.uso(xs, usoNiveles, func() int { return 0 }) // mientras se mira: puede contenerse a sí mismo
		n := 0
		for _, v := range xs {
			s := d.Str(v)
			if s == nil || d.Nombre(s.Dict["Subtype"]) != "Form" {
				continue
			}
			g := siEs(d.Nombre(d.Dic(s.Dict["Group"])["S"]) == "Transparency")
			if r := d.Dic(s.Dict["Resources"]); r != nil {
				g += it.nivelesGrupos(r, prof+1)
			}
			n = max(n, g)
		}
		return n
	})
}

// hojaMinima: un contenido corto que solo rellena o traza, sin dibujar nada de los recursos.
func hojaMinima(b []byte) bool {
	if len(b) > 256 {
		return false
	}
	for _, op := range []string{"Do", "sh", "scn", "SCN", "BT", "BI"} {
		if bytes.Contains(b, []byte(op)) {
			return false
		}
	}
	return true
}

// unSoloObjeto: un contenido corto que solo rellena o traza una vez, sin usar nada de los recursos.
func unSoloObjeto(b []byte) bool {
	if len(b) > 256 {
		return false
	}
	n := 0
	for i := 0; i < len(b); {
		if pdf.EsBlanco(b[i]) {
			i++
			continue
		}
		j := i
		for j < len(b) && pdf.EsRegular(b[j]) {
			j++
		}
		if j == i && b[i] != '[' && b[i] != ']' {
			return false // un nombre, una cadena...
		}
		switch string(b[i:j]) {
		case "f", "F", "f*", "S", "s":
			n++
		case "B", "B*", "b", "b*", "BI", "BT", "sh", "Do", "gs":
			return false
		}
		i = max(j, i+1)
	}
	return n == 1
}

// conPelo dice si un contenido pone la línea de ancho 0, que mide un píxel del dispositivo a cualquier escala.
func conPelo(b []byte) bool {
	for i := 1; i < len(b); i++ {
		k := bytes.IndexByte(b[i:], 'w')
		if k < 0 {
			return false
		}
		if i += k; i+1 < len(b) && pdf.EsRegular(b[i+1]) || !pdf.EsBlanco(b[i-1]) {
			continue
		}
		j := i - 1
		for j >= 0 && pdf.EsBlanco(b[j]) {
			j--
		}
		cero := false
		for ; j >= 0 && (b[j] == '0' || b[j] == '.' || b[j] == '-' || b[j] == '+'); j-- {
			cero = cero || b[j] == '0'
		}
		if cero && (j < 0 || !pdf.EsRegular(b[j])) {
			return true
		}
	}
	return false
}
