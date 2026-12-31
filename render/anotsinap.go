package render

import (
	"bytes"
	"fmt"

	"gopdf/pdf"
)

// Anotaciones de marcado sin apariencia (/AP): la norma deja que el lector las dibuje con lo que dicen sus claves
// (12.5.6). Aquí se escribe el formulario que les falta, en las coordenadas de la página.

// aparienciaPropia escribe la apariencia de a, o nil si es de un tipo que no se dibuja sin ella.
func aparienciaPropia(d *pdf.Doc, a pdf.Dict) *pdf.Stream {
	rect := d.Nums(a["Rect"])
	if len(rect) < 4 {
		return nil
	}
	r := norm([4]float64(rect[:4]))
	tipo := d.Nombre(a["Subtype"])
	var b bytes.Buffer
	color := func(k pdf.Name, ops [5]string) bool {
		c := d.Nums(a[k])
		if n := len(c); n != 1 && n != 3 && n != 4 {
			return false
		}
		for _, v := range c {
			fmt.Fprintf(&b, "%.5f ", recortar(v, 0, 1))
		}
		b.WriteString(ops[len(c)] + "\n")
		return true
	}
	relleno := [5]string{1: "g", 3: "rg", 4: "k"}
	trazo := [5]string{1: "G", 3: "RG", 4: "K"}
	ancho, guiones := bordeAnotacion(d, a)
	fusion := ""
	b.WriteString("/G gs\n")
	switch tipo {
	case "Square", "Circle":
		hayR := color("IC", relleno)
		hayT := color("C", trazo) && ancho > 0
		if !hayR && !hayT {
			return nil
		}
		x0, y0, x1, y1 := r[0], r[1], r[2], r[3]
		if rd := d.Nums(a["RD"]); len(rd) == 4 {
			x0, y0, x1, y1 = x0+rd[0], y0+rd[1], x1-rd[2], y1-rd[3]
		}
		if hayT { // el trazo, por dentro del rectángulo
			x0, y0, x1, y1 = x0+ancho/2, y0+ancho/2, x1-ancho/2, y1-ancho/2
		}
		if x1 <= x0 || y1 <= y0 {
			return nil
		}
		fmt.Fprintf(&b, "%g w %s\n", ancho, guiones)
		if tipo == "Square" {
			fmt.Fprintf(&b, "%g %g %g %g re ", x0, y0, x1-x0, y1-y0)
		} else {
			cx, cy, rx, ry := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2, (y1-y0)/2
			const k = 0.5522847498
			fmt.Fprintf(&b, "%g %g m ", cx+rx, cy)
			for _, q := range [4][6]float64{{1, k, k, 1, 0, 1}, {-k, 1, -1, k, -1, 0}, {-1, -k, -k, -1, 0, -1}, {k, -1, 1, -k, 1, 0}} {
				for i := 0; i < 6; i += 2 {
					fmt.Fprintf(&b, "%g %g ", cx+rx*q[i], cy+ry*q[i+1])
				}
				b.WriteString("c ")
			}
			b.WriteString("h ")
		}
		b.WriteString(map[[2]bool]string{{true, true}: "B", {true, false}: "f", {false, true}: "S"}[[2]bool{hayR, hayT}])
	case "Link": // el recuadro, solo si el PDF lo pide: casi ninguno quiere el negro que da la norma por defecto
		if a["BS"] == nil && a["Border"] == nil || ancho <= 0 || r[2] <= r[0] || r[3] <= r[1] {
			return nil
		}
		if c := d.Arr(a["C"]); a["C"] != nil && len(c) == 0 { // sin color: transparente
			return nil
		}
		color("C", trazo)
		if bs := d.Dic(a["BS"]); bs != nil && d.Nombre(bs["S"]) == "U" {
			fmt.Fprintf(&b, "%g w %g %g m %g %g l S", ancho, r[0], r[1]+ancho/2, r[2], r[1]+ancho/2)
			break
		}
		// El trazo, centrado en el borde de /Rect, como hacen los lectores.
		fmt.Fprintf(&b, "%g w %s\n%g %g %g %g re S", ancho, guiones, r[0], r[1], r[2]-r[0], r[3]-r[1])
		r[0], r[1], r[2], r[3] = r[0]-ancho/2, r[1]-ancho/2, r[2]+ancho/2, r[3]+ancho/2
	case "Highlight", "Underline", "StrikeOut", "Squiggly":
		q := d.Nums(a["QuadPoints"])
		if len(q) < 8 {
			return nil // no se sabe qué marca; es obligatorio (12.5.6.10) y sin él nadie dibuja nada
		}
		if tipo == "Highlight" {
			if !color("C", relleno) {
				return nil
			}
			fusion = " /BM /Multiply"
		} else if !color("C", trazo) {
			b.WriteString("0 G\n")
		}
		vistos, tramos := map[[8]float64]bool{}, 0
		for ; len(q) >= 8; q = q[8:] {
			if v := [8]float64(q[:8]); vistos[v] {
				continue // la misma marca, encima de sí misma
			} else if len(q) >= 16 || len(vistos) > 0 {
				vistos[v] = true
			}
			// En la práctica: arriba izquierda, arriba derecha, abajo izquierda, abajo derecha.
			if tipo == "Highlight" {
				fmt.Fprintf(&b, "%g %g m %g %g l %g %g l %g %g l h f\n", q[0], q[1], q[2], q[3], q[6], q[7], q[4], q[5])
				continue
			}
			alto := (q[1] + q[3] - q[5] - q[7]) / 2
			sube := 0.07 // parte de la altura a la que va la línea
			if tipo == "StrikeOut" {
				sube = 0.4
			}
			x0, y0 := q[4]+(q[0]-q[4])*sube, q[5]+(q[1]-q[5])*sube
			x1, y1 := q[6]+(q[2]-q[6])*sube, q[7]+(q[3]-q[7])*sube
			if tipo != "Squiggly" {
				fmt.Fprintf(&b, "%g w %g %g m %g %g l S\n", max(alto*0.06, 0.5), x0, y0, x1, y1)
				continue
			}
			paso := max(alto*0.1, 1)
			n := int(min(max((x1-x0)/paso, 1), 10000))
			if tramos += n; tramos > maxNumsTinta {
				n = 1 // son demasiadas para verle la onda a ninguna
			}
			fmt.Fprintf(&b, "%g w %g %g m", max(alto*0.04, 0.4), x0, y0)
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				fmt.Fprintf(&b, " %g %g l", x0+(x1-x0)*t, y0+(y1-y0)*t+paso*float64(i&1))
			}
			b.WriteString(" S\n")
		}
	case "Ink", "Line", "Polygon", "PolyLine":
		hayR := tipo == "Polygon" && color("IC", relleno)
		hayT := color("C", trazo) && ancho > 0
		if !hayR && !hayT {
			return nil
		}
		fmt.Fprintf(&b, "%g w %s\n", ancho, guiones)
		var listas [][]float64
		switch tipo {
		case "Ink":
			b.WriteString("1 J 1 j ")
			nums := 0
			for _, l := range d.Arr(a["InkList"]) {
				listas = append(listas, d.Nums(l))
				if nums += len(listas[len(listas)-1]); nums > maxNumsTinta {
					break // la misma lista se puede citar miles de veces
				}
			}
		case "Line":
			listas = append(listas, d.Nums(a["L"]))
		default:
			listas = append(listas, d.Nums(a["Vertices"]))
		}
		hay := false
		for _, l := range listas {
			if len(l) < 4 {
				continue
			}
			hay = true
			for i := 0; i+1 < len(l); i += 2 {
				fmt.Fprintf(&b, "%g %g %c ", l[i], l[i+1], "ml"[min(i, 1)])
				r[0], r[1], r[2], r[3] = min(r[0], l[i]-ancho), min(r[1], l[i+1]-ancho), max(r[2], l[i]+ancho), max(r[3], l[i+1]+ancho)
			}
		}
		if !hay {
			return nil
		}
		switch {
		case hayR && hayT:
			b.WriteString("b")
		case hayR:
			b.WriteString("f")
		case tipo == "Polygon":
			b.WriteString("s")
		default:
			b.WriteString("S")
		}
	default:
		return nil
	}
	alfa := 1.0
	if v, ok := d.Num(a["CA"]); ok {
		alfa = recortar(v, 0, 1)
	}
	gs := pdf.Dict{"ca": alfa, "CA": alfa}
	if fusion != "" {
		gs["BM"] = pdf.Name("Multiply")
	}
	// Los trozos marcados pueden salirse un poco de /Rect: la caja es la de la página.
	if tipo != "Square" && tipo != "Circle" {
		if q := d.Nums(a["QuadPoints"]); len(q) >= 8 {
			for i := 0; i+1 < len(q); i += 2 {
				r[0], r[1], r[2], r[3] = min(r[0], q[i]), min(r[1], q[i+1]), max(r[2], q[i]), max(r[3], q[i+1])
			}
		}
	}
	return &pdf.Stream{Raw: b.Bytes(), Dict: pdf.Dict{"Subtype": pdf.Name("Form"),
		"BBox":      pdf.Array{r[0], r[1], r[2], r[3]},
		"Resources": pdf.Dict{"ExtGState": pdf.Dict{"G": gs}}}}
}

// maxNumsTinta: coordenadas que se dibujan de una anotación de tinta, como mucho.
const maxNumsTinta = 4 << 20

// bordeAnotacion: el ancho de línea y el operador de guiones que dicen /BS o /Border.
func bordeAnotacion(d *pdf.Doc, a pdf.Dict) (float64, string) {
	ancho, dash := 1.0, []float64(nil)
	if bs := d.Dic(a["BS"]); bs != nil {
		if w, ok := d.Num(bs["W"]); ok {
			ancho = w
		}
		if d.Nombre(bs["S"]) == "D" {
			if dash = d.Nums(bs["D"]); len(dash) == 0 {
				dash = []float64{3}
			}
		}
	} else if b := d.Arr(a["Border"]); len(b) >= 3 {
		if w, ok := d.Num(b[2]); ok {
			ancho = w
		}
		if len(b) > 3 {
			dash = d.Nums(b[3])
		}
	}
	var o bytes.Buffer
	if len(dash) > 0 {
		o.WriteString("[")
		for _, v := range dash {
			fmt.Fprintf(&o, "%g ", max(v, 0))
		}
		o.WriteString("] 0 d")
	}
	return max(ancho, 0), o.String()
}
