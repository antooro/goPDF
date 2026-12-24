package render

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func vueltas(ps []Polilinea, x, y float64) (v int) {
	for _, p := range ps {
		n := len(p.P) / 2
		for i := range n {
			j := (i + 1) % n
			ax, ay, bx, by := p.P[2*i], p.P[2*i+1], p.P[2*j], p.P[2*j+1]
			if (ay <= y) != (by <= y) && ax+(bx-ax)*(y-ay)/(by-ay) > x {
				if by > ay {
					v++
				} else {
					v--
				}
			}
		}
	}
	return v
}

// agujasYAnillos: agujas finísimas y, entre ellas, cuadrados con un agujero que gira al revés. Cada contorno va suelto o
// enganchado por un puente de ida y vuelta detrás de una aguja. Devuelve también las esquinas de los cuadrados.
func agujasYAnillos(az *rand.Rand, signo float64) (ps []Polilinea, sitios [][2]float64) {
	cuadro := func(x, y, l, s float64) []float64 {
		q := []float64{x, y, x + l, y, x + l, y + l, x, y + l}
		if s < 0 {
			q[2], q[3], q[6], q[7] = q[6], q[7], q[2], q[3]
		}
		return q
	}
	var sueltos [][]float64
	for k := range 6 {
		x, y := 20+60*float64(k%3), 20+90*float64(k/3)
		sitios = append(sitios, [2]float64{x, y})
		sueltos = append(sueltos, cuadro(x, y, 40, signo), cuadro(x+10, y+10, 20, -signo))
	}
	for len(ps) < 300 {
		var p []float64
		var vuelta [][2]float64
		for range 10 {
			x, y, dx, dy := az.Float64()*200, az.Float64()*8, az.Float64()*4-2, 185.0
			p = append(p, x, y, x+0.004*signo, y, x+dx, y+dy, x, y)
			vuelta = append(vuelta, [2]float64{x, y})
			if len(sueltos) > 0 && az.Intn(40) == 0 {
				c := sueltos[0]
				sueltos = sueltos[1:]
				p = append(append(p, c...), c[0], c[1])
				vuelta = append(vuelta, [2]float64{c[0], c[1]})
			}
		}
		for i := len(vuelta) - 2; i > 0; i-- {
			p = append(p, vuelta[i][0], vuelta[i][1])
		}
		ps = append(ps, Polilinea{P: p, Cerrada: true})
	}
	for _, c := range sueltos {
		ps = append(ps, Polilinea{P: c, Cerrada: true})
	}
	return ps, sitios
}

func TestSepararGruesas(t *testing.T) {
	az := rand.New(rand.NewSource(3))
	for vuelta := range 20 {
		ps, _ := agujasYAnillos(az, float64(1-2*(vuelta&1)))
		copia := make([]Polilinea, len(ps)) // que separar puede darles la vuelta
		for i, p := range ps {
			copia[i] = Polilinea{P: slices.Clone(p.P), Cerrada: true}
		}
		finas, gruesas := separarGruesas(copia)
		if vuelta&1 != 0 {
			for i := range gruesas {
				orientarPiezas(gruesas[i:i+1], []float64{-1})
			}
		}
		if len(gruesas) != 12 {
			t.Fatalf("%d piezas gruesas, y son 12", len(gruesas))
		}
		juntas := append(append([]Polilinea{}, finas...), gruesas...)
		for range 300 {
			x, y := az.Float64()*200, az.Float64()*200
			if a, b := vueltas(ps, x, y), vueltas(juntas, x, y); a != b {
				t.Fatalf("en %g,%g: %d vueltas, y eran %d", x, y, b, a)
			}
		}
		for _, p := range finas {
			if m := medirPieza(p.P); m.gruesa() && math.Abs(m.area) > 1 {
				t.Fatal("queda una pieza gruesa entre las finas")
			}
		}
	}
}

// En el dibujo entero: los cuadrados, llenos, y sus agujeros, solo con lo que dejen las agujas.
func TestAnillosEntreAgujas(t *testing.T) {
	for semilla := range int64(6) {
		ps, sitios := agujasYAnillos(rand.New(rand.NewSource(semilla)), float64(1-2*(semilla&1)))
		var c strings.Builder
		c.WriteString("0 g\n")
		for _, p := range ps {
			for i := 0; i+1 < len(p.P); i += 2 {
				fmt.Fprintf(&c, "%.4f %.4f %c\n", p.P[i], p.P[i+1], "lm"[max(0, 1-i)])
			}
			c.WriteString("h\n")
		}
		c.WriteString("f\n")
		d := pdfAnotaciones(t, "5 0 R", "<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>",
			form("/BBox [0 0 200 200]", c.String()))
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		const lado = 800
		b := DibujarPagina(d, p, lado, lado, NuevasCaches())
		n := len(b) / (lado * lado)
		tinta := func(x0, y0, x1, y1 float64) float64 { // en puntos del rectángulo de 200 x 200
			s, k := 0.0, 0
			for y := int(lado - y1*lado/200); y < int(lado-y0*lado/200); y++ {
				for x := int(x0 * lado / 200); x < int(x1*lado/200); x++ {
					s += 1 - float64(b[n*(y*lado+x)])/255
					k++
				}
			}
			return s / float64(k)
		}
		for _, s := range sitios {
			if v := tinta(s[0]+1, s[1]+1, s[0]+39, s[1]+9); v < 0.98 {
				t.Errorf("semilla %d: el cuadrado de %v sale con %.2f de tinta", semilla, s, v)
			}
			if v := tinta(s[0]+11, s[1]+11, s[0]+29, s[1]+29); v > 0.3 {
				t.Errorf("semilla %d: el agujero de %v sale con %.2f de tinta", semilla, s, v)
			}
		}
	}
}
