package render

import "gopdf/pdf"

// Anotaciones (ISO 32000-1, 12.5): apuntes a mano, sellos, subrayados, campos de formulario... Se dibujan con
// su apariencia normal (/AP /N), encima del contenido y en el orden de /Annots. A las de marcado que no traen
// apariencia se les hace una (ver aparienciaPropia); las demás no se dibujan.

// Bits de /F que las quitan de la pantalla (tabla 165).
const (
	anotInvisible = 1 << 0 // Invisible: si no es de un tipo conocido
	anotOculta    = 1 << 1 // Hidden
	anotSinGiro   = 1 << 4 // NoRotate
	anotSinVista  = 1 << 5 // NoView: solo se imprime
)

// anotConocida: los tipos de la norma (tabla 169).
var anotConocida = map[pdf.Name]bool{"Text": true, "Link": true, "FreeText": true, "Line": true, "Square": true, "Circle": true, "Polygon": true,
	"PolyLine": true, "Highlight": true, "Underline": true, "Squiggly": true, "StrikeOut": true, "Stamp": true, "Caret": true, "Ink": true,
	"Popup": true, "FileAttachment": true, "Sound": true, "Movie": true, "Widget": true, "Screen": true, "PrinterMark": true, "TrapNet": true,
	"Watermark": true, "3D": true, "Redact": true, "RichMedia": true, "Projection": true}

// anotaciones dibuja las de la página. it, recién creado sobre el lienzo de la página, con su CTM.
func (it *Interprete) anotaciones(p *pdf.Pagina) {
	for _, o := range it.doc.Arr(p.Dict["Annots"]) {
		if a := it.doc.Dic(o); a != nil {
			it.anotacion(a, p.Rotate)
		}
	}
}

func (it *Interprete) anotacion(a pdf.Dict, giro int) {
	d := it.doc
	f, _ := pdf.Int(d.Resolver(a["F"]))
	if f&(anotOculta|anotSinVista) != 0 || f&anotInvisible != 0 && !anotConocida[d.Nombre(a["Subtype"])] {
		return
	}
	if d.Nombre(a["Subtype"]) == "Popup" { // la ventana de una nota: solo existe abierta, en un lector interactivo
		return
	}
	if oc := a["OC"]; oc != nil && !it.visibleOC(oc) {
		return
	}
	s := apariencia(d, a)
	if s == nil {
		// Con /AP que no dice nada para su estado, no hay nada que dibujar.
		if a["AP"] == nil {
			switch d.Nombre(a["Subtype"]) {
			case "Widget":
				s = it.aparienciaCampo(a)
			case "FreeText":
				s = it.aparienciaTexto(a)
			default:
				s = aparienciaPropia(d, a)
			}
			if s != nil {
				it.formulario(s, nil)
			}
		}
		return
	}
	if rehacerCampo(d, a, s) {
		if s = it.aparienciaCampo(a); s != nil {
			it.formulario(s, nil)
		}
		return
	}
	if oc := s.Dict["OC"]; oc != nil && !it.visibleOC(oc) {
		return
	}
	m, ok := matrizApariencia(d.Nums(a["Rect"]), d.Nums(s.Dict["BBox"]), d.Nums(s.Dict["Matrix"]))
	if !ok {
		return
	}
	previo := it.gs.CTM
	if f&anotSinGiro != 0 && giro != 0 {
		// No gira con la página: queda derecha, con su esquina de arriba a la izquierda donde estaba.
		r := norm([4]float64(d.Nums(a["Rect"])[:4]))
		var g Matriz
		switch giro {
		case 90:
			g = Matriz{0, 1, -1, 0, 0, 0}
		case 180:
			g = Matriz{-1, 0, 0, -1, 0, 0}
		default:
			g = Matriz{0, -1, 1, 0, 0, 0}
		}
		m = m.Mul(Matriz{1, 0, 0, 1, -r[0], -r[3]}).Mul(g).Mul(Matriz{1, 0, 0, 1, r[0], r[3]})
	}
	it.gs.CTM = m.Mul(previo)
	it.formulario(s, nil)
	it.gs.CTM = previo
}

// apariencia da el formulario de /AP /N; si tiene varios estados (una casilla marcada o no), el de /AS.
func apariencia(d *pdf.Doc, a pdf.Dict) *pdf.Stream {
	n := d.Resolver(d.Dic(a["AP"])["N"])
	if s, ok := n.(*pdf.Stream); ok {
		return s
	}
	estados, ok := n.(pdf.Dict)
	if !ok {
		return nil
	}
	estado := d.Nombre(a["AS"])
	if estado == "" {
		estado = "Off"
	}
	return d.Str(estados[estado])
}

// matrizApariencia es la matriz A del algoritmo 8.1: lleva la caja de la apariencia, ya transformada por su
// /Matrix, al /Rect de la anotación.
func matrizApariencia(rect, caja, matriz []float64) (Matriz, bool) {
	if len(rect) < 4 || len(caja) < 4 {
		return Matriz{}, false
	}
	m := Identidad
	if len(matriz) == 6 {
		m = Matriz(matriz)
	}
	r := norm([4]float64(rect[:4]))
	b := norm([4]float64(caja[:4]))
	t := Rect{b[0], b[1], b[2], b[3]}.Transformar(m)
	if t.Vacio() {
		return Matriz{}, false
	}
	kx, ky := (r[2]-r[0])/(t.X1-t.X0), (r[3]-r[1])/(t.Y1-t.Y0)
	a := Matriz{kx, 0, 0, ky, r[0] - t.X0*kx, r[1] - t.Y0*ky}
	return a, a.Finita()
}
