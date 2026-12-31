package render

import (
	"reflect"

	"gopdf/pdf"
)

// Las funciones de transferencia (/TR y /TR2 del estado gráfico, 10.5) cambian los colores ya en el dispositivo: el valor
// aditivo de cada componente por el que diga su función. Solo valen en lo que se pinta del todo opaco, y en modo normal, él y
// los grupos en los que está (11.7.5.2).

// transferencia: lo que da cada componente (rojo, verde, azul y la cuarta, que en CMYK es la del negro) en 256 pasos.
type transferencia struct{ t [4][256]float32 }

// leerTransferencia lee las de un ExtGState. dicho: el diccionario dice algo de ellas; si no, se quedan las que había.
func (it *Interprete) leerTransferencia(ext pdf.Dict) (t *transferencia, dicho bool) {
	d := it.doc
	v := d.Resolver(ext["TR2"]) // manda sobre /TR
	if v == nil {
		v = d.Resolver(ext["TR"])
	}
	if v == nil {
		return nil, false
	}
	var fs [4]Funcion // nil: la identidad
	leer := func(o any) (Funcion, bool) {
		if _, ok := d.Resolver(o).(pdf.Name); ok { // Identity o Default
			return nil, true
		}
		f := it.c.funcion(d, o)
		return f, f != nil && f.NumSalidas() == 1
	}
	if a, ok := v.(pdf.Array); ok {
		if len(a) != 4 {
			return nil, false
		}
		for i := range fs {
			if fs[i], ok = leer(a[i]); !ok {
				return nil, false
			}
		}
	} else {
		o := ext["TR2"]
		if d.Resolver(o) == nil {
			o = ext["TR"]
		}
		f, ok := leer(o)
		if !ok {
			return nil, false
		}
		fs = [4]Funcion{f, f, f, f}
	}
	if fs == ([4]Funcion{}) {
		return nil, true
	}
	return it.c.transferenciaDe(fs), true
}

func (c *Caches) transferenciaDe(fs [4]Funcion) *transferencia {
	guardar := true
	for _, f := range fs {
		guardar = guardar && (f == nil || reflect.TypeOf(f).Comparable())
	}
	if guardar {
		c.mu.Lock()
		t := c.transferencias[fs]
		c.mu.Unlock()
		if t != nil {
			return t
		}
	}
	t := &transferencia{}
	for k, f := range fs {
		for i := range t.t[k] {
			o := [1]float64{float64(i) / 255}
			if f != nil {
				f.Eval([]float64{o[0]}, o[:])
			}
			if t.t[k][i] = float32(recortar(o[0], 0, 1)); o[0] != o[0] {
				t.t[k][i] = 0
			}
		}
	}
	if guardar {
		c.mu.Lock()
		if c.transferencias == nil || len(c.transferencias) >= maxDegradados {
			c.transferencias = map[[4]Funcion]*transferencia{}
		}
		c.transferencias[fs] = t
		c.mu.Unlock()
	}
	return t
}

// opaco dice si lo que se pinta con esa opacidad tapa del todo lo de debajo.
func (gs *Estado) opaco(alfa float32) bool {
	return alfa == 1 && gs.Modo == FNormal && gs.Mascara == nil
}

// solida es el color con el que se pinta col.
func (it *Interprete) solida(col *Color) Solida {
	if it.gs.Trans != nil {
		return it.solidaTransferida(col)
	}
	return Solida{col.r, col.g, col.b}
}

func (it *Interprete) solidaTransferida(col *Color) Solida {
	alfa := it.gs.AlfaR
	if col == &it.gs.Trazo {
		alfa = it.gs.AlfaT
	}
	s := Solida{col.r, col.g, col.b}
	if t := it.transfiere(alfa); t != nil {
		s.R, s.G, s.B = t.de(s.R, s.G, s.B, it.parte)
	}
	return s
}

// transfiere da la que vale para algo que se pinta con esa opacidad, o nil.
func (it *Interprete) transfiere(alfa float32) *transferencia {
	if it.gs.Trans == nil || it.sinTrans || !it.gs.opaco(alfa) {
		return nil
	}
	return it.gs.Trans
}

func (t *transferencia) de(r, g, b float32, p *parteTinta) (float32, float32, float32) {
	i := func(v float32) int { return int(max(0, min(1, v))*255 + 0.5) }
	if p != nil && p.k == 1 {
		return t.t[3][i(r)], t.t[3][i(g)], t.t[3][i(b)]
	}
	return t.t[0][i(r)], t.t[1][i(g)], t.t[2][i(b)]
}

// fuenteTransferida da los colores de una fuente después de t.
type fuenteTransferida struct {
	Fuente
	t *transferencia
	p *parteTinta
}

func (f fuenteTransferida) Fila(y, x0, x1 int, out []float32) {
	f.Fuente.Fila(y, x0, x1, out)
	f.t.pasar(out, f.p)
}

// pasar cambia unos píxeles premultiplicados.
func (t *transferencia) pasar(px []float32, p *parteTinta) {
	for i := 0; i+3 < len(px); i += 4 {
		if a := px[i+3]; a > 0 {
			r, g, b := t.de(px[i]/a, px[i+1]/a, px[i+2]/a, p)
			px[i], px[i+1], px[i+2] = r*a, g*a, b*a
		}
	}
}

// usaTransferencias dice si con esos recursos, o con los de dentro, se puede poner alguna.
func (it *Interprete) usaTransferencias(recursos pdf.Dict) bool {
	return it.c.uso(recursos, usoTransferencias, func() int { return siEs(hayTransferencias(it.doc, recursos, map[*pdf.Stream]bool{}, recursosVistos{})) }) != 0
}

func hayTransferencias(d *pdf.Doc, recursos pdf.Dict, vistos map[*pdf.Stream]bool, dics recursosVistos) bool {
	for _, v := range d.Dic(recursos["ExtGState"]) {
		if e := d.Dic(v); e["TR"] != nil || e["TR2"] != nil {
			return true
		}
	}
	for _, v := range dics.nuevos(d.Dic(recursos["XObject"])) {
		s := d.Str(v)
		if s == nil || vistos[s] || d.Nombre(s.Dict["Subtype"]) == "Image" {
			continue
		}
		if len(vistos) >= maxVistos {
			return true // no se sabe
		}
		if vistos[s] = true; hayTransferencias(d, d.Dic(s.Dict["Resources"]), vistos, dics) {
			return true
		}
	}
	return false
}
