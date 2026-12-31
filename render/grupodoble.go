package render

import (
	"maps"
	"os"
	"slices"

	"gopdf/pdf"
)

// Grupos dentro de grupos que se funden con modos no lineales (Difference, Multiply, Luminosity...). Un píxel con varios
// colores dentro se funde como si tuviera solo el medio, y no da lo mismo fundir la media que hacer la media de lo
// fundido: el error se arrastra de cada nivel al de encima. Los que tienen varios niveles se dibujan al doble y se reducen.

const (
	nivelesDoble    = 3       // niveles de grupos fundidos, contando el que se dibuja
	maxPixDoble     = 1 << 23 // píxeles del grupo al doble
	maxMirarNiveles = 256     // formularios que se miran para contarlos
)

var sinDoble = os.Getenv("GOPDF_SINDOBLE") != ""

// nivelesVistos es lo que se contó de un formulario, mirando hasta tope.
type nivelesVistos struct{ tope, niveles int }

// nivelesFundidos cuenta cuántos formularios anidados, hasta tope, usan modos de fusión que no son Normal, empezando por
// el de esos recursos.
func nivelesFundidos(d *pdf.Doc, recursos pdf.Dict, tope int, vistos map[*pdf.Stream]nivelesVistos) int {
	if tope == 0 || recursos == nil {
		return 0
	}
	funde := false
	for _, v := range d.Dic(recursos["ExtGState"]) {
		if modoFusion(d, d.Dic(v)["BM"]) != FNormal {
			funde = true
			break
		}
	}
	if !funde {
		return 0
	}
	dentro := 0
	xs := d.Dic(recursos["XObject"])
	for _, n := range slices.Sorted(maps.Keys(xs)) { // siempre en el mismo orden: hay un tope y puede haber ciclos
		if len(vistos) >= maxMirarNiveles {
			break
		}
		s := d.Str(xs[n])
		if s == nil {
			continue
		}
		if v := vistos[s]; v.tope >= tope {
			dentro = max(dentro, min(v.niveles, tope-1))
			continue
		}
		vistos[s] = nivelesVistos{tope: tope}
		if d.Nombre(d.Dic(s.Dict["Group"])["S"]) != "Transparency" {
			continue
		}
		k := nivelesFundidos(d, d.Dic(s.Dict["Resources"]), tope-1, vistos)
		vistos[s] = nivelesVistos{tope, k}
		if dentro = max(dentro, k); dentro == tope-1 {
			break
		}
	}
	return 1 + dentro
}

// alDobleCabe dice si un grupo con esos recursos se dibuja al doble.
func (it *Interprete) alDobleCabe(lim IRect, recursos pdf.Dict) bool {
	return !sinDoble && !it.alDoble && 4*lim.W()*lim.H() <= maxPixDoble &&
		it.c.uso(recursos, usoFundidos, func() int { return nivelesFundidos(it.doc, recursos, nivelesDoble, map[*pdf.Stream]nivelesVistos{}) }) >= nivelesDoble
}

// grupoDoble dibuja un grupo aislado de muchos niveles al doble de tamaño y lo compone reducido. Falso si no es de esos,
// y entonces no ha hecho nada.
func (it *Interprete) grupoDoble(ctm Matriz, lim IRect, recursos pdf.Dict, contenido []byte, caja []float64) bool {
	lim = lim.Interseca(it.dest.R)
	if lim.Vacio() || !it.alDobleCabe(lim, recursos) {
		return false
	}
	m := ctm.Mul(Matriz{2, 0, 0, 2, 0, 0})
	g := NuevoLienzo(IRect{2 * lim.X0, 2 * lim.Y0, 2 * lim.X1, 2 * lim.Y1})
	h := it.subinterprete(g, it.estadoGrupo(m, nil), recursos)
	h.borde = [2]float64{}
	h.baseFija = &m
	h.gs.patronesEn(Matriz{2, 0, 0, 2, 0, 0})
	h.alDoble = true
	// Las copias de los grupos de dentro, tan finas como sin doblar: más no mejora y cuesta el doble.
	h.sobre = 2 * max(it.sobre, 1)
	h.recortarCaja(caja)
	h.Ejecutar(contenido)
	h.vaciarPend()
	g.vaciarCola()
	r := &Lienzo{R: lim, P: tomarPix(4*lim.W()*lim.H(), false)}
	w := 4 * lim.W()
	paralelo(0, lim.H(), 4*lim.W()*lim.H(), func(ya, yb int) {
		for y := ya; y < yb; y++ {
			a, b, o := g.P[4*y*w:][:2*w], g.P[(4*y+2)*w:][:2*w], r.P[y*w:][:w]
			for i := 0; i+3 < len(o); i += 4 {
				p, q, d := a[2*i:][:8], b[2*i:][:8], o[i:][:4]
				d[0] = (p[0] + p[4] + q[0] + q[4]) / 4
				d[1] = (p[1] + p[5] + q[1] + q[5]) / 4
				d[2] = (p[2] + p[6] + q[2] + q[6]) / 4
				d[3] = (p[3] + p[7] + q[3] + q[7]) / 4
			}
		}
	})
	g.Liberar()
	it.dest.ComponerLienzo(r, it.gs.AlfaR, it.gs.Modo, it.mascaraConRecorte(), lim)
	r.Liberar()
	return true
}
