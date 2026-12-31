package render

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"

	"gopdf/pdf"
)

// Un formulario o un patrón tienen que traer en /Resources todo lo que nombran (7.8.3), pero hay programas que se dejan algo, y
// los demás lectores lo buscan en los recursos de quien los usa. Se mira una vez por contenido, y casi nunca falta nada.

// nombreUsado: un nombre que un operador busca en una de las clases de recursos.
type nombreUsado struct{ clase, nombre pdf.Name }

type claveCompletar struct {
	s      *pdf.Stream
	halla  string  // lo que se ha encontrado fuera
	propio uintptr // sus recursos
}

type recursosCompletos struct {
	todos   pdf.Dict
	propios pdf.Dict // para que su dirección no la use otro
}

// completar da los recursos con los que se ejecuta s, que usa it: los suyos, con lo que les falte y tenga quien lo usa.
func (it *Interprete) completar(s *pdf.Stream, contenido []byte, recursos pdf.Dict) pdf.Dict {
	var faltan []nombreUsado
	if v, ok := it.c.faltan.Load(s); ok {
		faltan = v.([]nombreUsado)
	} else {
		faltan = nombresQueFaltan(it.doc, contenido, recursos)
		it.c.faltan.Store(s, faltan)
	}
	if len(faltan) == 0 {
		return recursos
	}
	if r := it.completos[s]; r != nil {
		return r
	}
	var hay []any
	var cuales []nombreUsado
	var halla strings.Builder
	for _, u := range faltan {
		for h := it; h != nil; h = h.padre {
			o := it.doc.Dic(h.recursos[u.clase])[u.nombre]
			if o == nil {
				continue
			}
			hay, cuales = append(hay, o), append(cuales, u)
			if r, ok := o.(pdf.Ref); ok {
				fmt.Fprintf(&halla, "%s/%s %v ", u.clase, u.nombre, r)
			} else {
				fmt.Fprintf(&halla, "%s/%s %p ", u.clase, u.nombre, h.recursos)
			}
			break
		}
	}
	if it.completos == nil {
		it.completos = map[*pdf.Stream]pdf.Dict{}
	}
	if len(hay) == 0 {
		it.completos[s] = recursos
		return recursos
	}
	// Los mismos cada vez: por ellos se guardan los grupos ya dibujados y lo que se pregunta de los recursos.
	k := claveCompletar{s, halla.String(), reflect.ValueOf(recursos).Pointer()}
	it.c.mu.Lock()
	defer it.c.mu.Unlock()
	if r, ok := it.c.completos[k]; ok {
		it.completos[s] = r.todos
		return r.todos
	}
	todos := pdf.Dict{}
	for c, v := range recursos {
		todos[c] = v
	}
	nuevas := map[pdf.Name]pdf.Dict{}
	for i, u := range cuales {
		c := nuevas[u.clase]
		if c == nil {
			c = pdf.Dict{}
			for n, v := range it.doc.Dic(recursos[u.clase]) {
				c[n] = v
			}
			nuevas[u.clase], todos[u.clase] = c, c
		}
		c[u.nombre] = hay[i]
	}
	if it.c.completos == nil {
		it.c.completos = map[claveCompletar]recursosCompletos{}
	}
	it.c.completos[k] = recursosCompletos{todos, recursos}
	it.completos[s] = todos
	return todos
}

// nadaFalta dice si ya se sabe que s lo trae todo.
func (it *Interprete) nadaFalta(s *pdf.Stream) bool {
	v, ok := it.c.faltan.Load(s)
	return ok && len(v.([]nombreUsado)) == 0
}

// nombresQueFaltan da los que b usa y no están en recursos.
func nombresQueFaltan(d *pdf.Doc, b []byte, recursos pdf.Dict) (l []nombreUsado) {
	vistos := map[nombreUsado]bool{}
	clases := map[pdf.Name]pdf.Dict{}
	for i := 0; i < len(b); {
		k := bytes.IndexByte(b[i:], '/')
		if k < 0 {
			break
		}
		a, z, copia, j := nombreCrudo(b, i+k)
		i = j
		for j < len(b) && pdf.EsBlanco(b[j]) {
			j++
		}
		op := j
		for j < len(b) && pdf.EsRegular(b[j]) {
			j++
		}
		var clase pdf.Name
		switch string(b[op:j]) {
		case "Do":
			clase = "XObject"
		case "gs":
			clase = "ExtGState"
		case "sh":
			clase = "Shading"
		case "scn", "SCN":
			clase = "Pattern"
		case "cs", "CS":
			clase = "ColorSpace"
		default:
			continue // las fuentes se buscan al llegar a Tf
		}
		if copia == nil {
			copia = b[a:z]
		}
		if clase == "ColorSpace" {
			switch string(copia) {
			case "DeviceGray", "DeviceRGB", "DeviceCMYK", "Pattern", "G", "RGB", "CMYK":
				continue
			}
		}
		dic, ok := clases[clase]
		if !ok {
			dic = d.Dic(recursos[clase])
			clases[clase] = dic
		}
		if dic[pdf.Name(copia)] != nil {
			continue
		}
		if u := (nombreUsado{clase, pdf.Name(copia)}); !vistos[u] {
			vistos[u] = true
			l = append(l, u)
		}
	}
	return l
}
