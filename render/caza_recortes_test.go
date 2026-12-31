package render

import (
	"fmt"
	"math"
	"sort"
	"testing"

	"gopdf/pdf"
)

// paginaRecortes dibuja contenido en una página de lado x lado puntos y píxeles.
func paginaRecortes(t *testing.T, lado int, contenido string) []byte {
	t.Helper()
	d, err := pdf.AbrirDatos([]byte(fmt.Sprintf("%%PDF-1.7\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[3 0 R]/Count 1>>\nendobj\n"+
		"3 0 obj\n<</Type/Page/Parent 2 0 R/MediaBox[0 0 %d %d]/Contents 4 0 R/Resources<</ExtGState<</G2<</CA 0.4>>>>>>>>\nendobj\n4 0 obj\n%s\nendobj\ntrailer<</Root 1 0 R>>\n",
		lado, lado, objFlujo("", contenido))))
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	return DibujarPagina(d, p, lado, lado, NuevasCaches())
}

func comparaRecortes(t *testing.T, nombre string, a, b []byte, lado, tol int) {
	t.Helper()
	for i := range a {
		if d := int(a[i]) - int(b[i]); d > tol || d < -tol {
			t.Errorf("%s: píxel %d, %d: %v, debería ser %v", nombre, i/3%lado, i/3/lado, a[i/3*3:i/3*3+3], b[i/3*3:i/3*3+3])
			return
		}
	}
}

const todo60 = " rg -180 -180 540 540 re f\n"

// El mismo dibujo por todos los caminos.
func TestRecortesCaminos(t *testing.T) {
	casos := map[string]string{
		// Un recorte que se estrecha tras preguntar por dónde se puede pintar.
		"estrecha al pintar": "28.42 16 25.891 8.63 re\n13.5 44.274 13.329 23.627 re\nW* n\n/G2 gs\n30 39.831 -13 40.31 re\nW f\n1.38 7.03 48.02 35.52 re\nW* B",
		"estrecha al trazar": "10.91 17.68 43.72 53.59 re\nW n\n0 1 -1 0 60 0 cm\n9.4 49.623 24 23.626 re\nW n\n49.7 7.5 m\n41.793 51.609 11 65.07 v\nW* B",
		// La pintura aplazada, de un trozo a otro que la recorta.
		"aplazada entre trozos": "9.37 10.91 51.7 57.83 re\nW f\n0.15 0.38 0.79" + todo60 + "41.45 26.465 m\n30.357 29.948 l\nW n",
		// Lo que se salta una banda no cambia cuándo se pinta lo aplazado.
		"aplazada entre bandas": "11.69 13.78 42.33 47.52 re\nW* n\n4 44.549 m\n5.339 7.5 l\n38 42 l\n0.92 0.09 0.55" + todo60 + "0.14 0.09 0.66" + todo60 + "0.73 0.58 0.41 rg\n67.447 12.055 6.236 8.7 re\nf\n" +
			"10.833 43.287 0.32 3.259 re\nW n\n0.08 0.05 0.53" + todo60,
		// Figuras de tres píxeles sin alinear.
		"diminutas": "0.3 0.6 1 rg 10.3 10.4 m 13.2 10.6 l 13.1 13.3 l 10.4 13.2 l f 20.6 20.7 m 23.4 20.6 l 23.5 23.4 l 20.7 23.5 l f 30.1 30.9 m 32.9 31.1 l 31.5 33.8 l f",
	}
	vu, vm, vM, vb, vc, vy := umbralLexPar, trozoMin, trozoMax, minPixBandas, minPixCopias, bytesBanda
	for nombre, c := range casos {
		sinCola, sinClipAplazado, sinInterPar, sinLexPar, sinFondoAplazado, sinBandas = true, true, true, true, true, true
		ref := paginaRecortes(t, 60, c)
		sinCola, sinClipAplazado, sinInterPar, sinLexPar, sinFondoAplazado, sinBandas = false, false, false, false, false, false
		comparaRecortes(t, nombre, paginaRecortes(t, 60, c), ref, 60, 3)
		sinCola = true
		comparaRecortes(t, nombre+", sin cola", paginaRecortes(t, 60, c), ref, 60, 3)
		sinCola = false
		umbralLexPar, trozoMin, trozoMax = 1, 100, 100
		tol := 3
		if nombre == "aplazada entre bandas" {
			tol = 60 // cada trozo guarda lo que hay bajo los bordes por su cuenta: aquí, solo que no reviente
		}
		comparaRecortes(t, nombre+", por trozos", paginaRecortes(t, 60, c), ref, 60, tol)
		umbralLexPar, trozoMin, trozoMax = vu, vm, vM
		minPixBandas, minPixCopias, bytesBanda = 1, 1, 16*60*16
		comparaRecortes(t, nombre+", por bandas", paginaRecortes(t, 60, c), ref, 60, 3)
		minPixBandas, minPixCopias, bytesBanda = vb, vc, vy
	}
}

// Sin punto actual, l, c, v e y no dibujan nada (8.5.2.1). Sin trazado, W no recorta.
func TestRecortesSinPuntoActual(t *testing.T) {
	blanco := paginaRecortes(t, 60, " ")
	for _, c := range []string{"10 10 l 50 10 l 30 50 l f", "10 10 30 50 50 10 c f", "30 50 50 10 v f", "10 50 50 10 y f",
		"5 5 m 10 5 l n 10 10 l 50 10 l 30 50 l f"} {
		comparaRecortes(t, c, paginaRecortes(t, 60, c), blanco, 60, 0)
	}
	lleno := paginaRecortes(t, 60, "0 0 60 60 re f")
	for _, c := range []string{"W n", "W* n", "W f", "10 10 l 50 10 l W n"} {
		comparaRecortes(t, c, paginaRecortes(t, 60, c+" 0 0 60 60 re f"), lleno, 60, 0)
	}
	comparaRecortes(t, "recorte vacío", paginaRecortes(t, 60, "10 10 0 0 re W n 0 0 60 60 re f"), blanco, 60, 0)
}

// En el borde de un recorte queda k del último color y 1-k de lo que había antes de él, también si se pintó aplazado y
// después se estrechó el recorte.
func TestRecortesFondoAplazado(t *testing.T) {
	const w = 20
	for nombre, c := range map[string]struct {
		dibujo   string
		dentro   [3]float64 // en el borde del de dentro, el color y lo que tiene debajo
		debajo   [3]float64
		x        int
		cobertor float64
	}{
		// Rojo en el de fuera; verde y azul en el de dentro, que empieza en 5,5.
		"estrechado": {"2.5 2 15 16 re W n 1 0 0 rg 0 0 20 20 re f 5.5 2 9 16 re W n 0 1 0 rg 0 0 20 20 re f 0 0 1 rg 0 0 8 20 re f",
			[3]float64{0, 0, 1}, [3]float64{1, 0, 0}, 5, 0.5},
		// El borde es el mismo: debajo está el papel.
		"mismo borde": {"5.5 2 9 16 re W n 0 g 0 0 8 20 re f 1 0 0 rg 0 0 20 20 re f 2 2 14 16 re W n 0 1 0 rg 0 0 20 20 re f 0 0 1 rg 0 0 8 20 re f",
			[3]float64{0, 0, 1}, [3]float64{1, 1, 1}, 5, 0.5},
	} {
		l := lienzoCon(w, w, c.dibujo, nil)
		p := l.P[4*(10*w+c.x):]
		for i := range 3 {
			if q := c.cobertor*c.dentro[i] + (1-c.cobertor)*c.debajo[i]; math.Abs(float64(p[i])-q) > 0.01 {
				t.Errorf("%s: %v, componente %d: debería ser %v", nombre, p[:3], i, q)
				break
			}
		}
	}
}

// Lo que cubre un relleno que se pisa o se cruza consigo mismo es el área de la unión (o de la regla par-impar), también
// dentro de un píxel. Se mide con 64 líneas por píxel y la x exacta.
func TestRecortesRellenoPisado(t *testing.T) {
	const w = 20
	casos := map[string][]Polilinea{
		"dos veces":         {{P: []float64{3.3, 4.7, 15.6, 4.7, 15.6, 14.4, 3.3, 14.4}}, {P: []float64{3.3, 4.7, 15.6, 4.7, 15.6, 14.4, 3.3, 14.4}}},
		"pajarita":          {{P: []float64{2, 3, 17, 16, 17, 3, 2, 16}}},
		"estrella":          {{P: []float64{10, 1, 15.3, 17.3, 1.4, 7.2, 18.6, 7.2, 4.7, 17.3}}},
		"cruzados":          {{P: []float64{2.4, 2.4, 12.6, 2.4, 12.6, 12.6, 2.4, 12.6}}, {P: []float64{7.5, 17.2, 17.5, 17.2, 17.5, 7.7, 7.5, 7.7}}},
		"mitades de un par": {{P: []float64{3, 2, 17, 2, 17, 8.5, 3, 8.5}}, {P: []float64{3, 8.5, 3, 15, 17, 15, 17, 8.5}}, {P: []float64{1, 1, 1, 18, 5, 18}}},
	}
	for nombre, ps := range casos {
		dibujo := ""
		for _, p := range ps {
			for i := 0; i < len(p.P); i += 2 {
				dibujo += fmt.Sprintf("%g %g %c ", p.P[i], w-p.P[i+1], "ml"[min(i, 1)])
			}
			dibujo += "h "
		}
		for _, op := range []string{"f", "f*"} {
			const n = 64
			var quiero [w * w]float64
			for k := range w * n {
				y := (float64(k) + 0.5) / n
				var c []cruceRecortes
				for _, p := range ps {
					for i := 0; i < len(p.P); i += 2 {
						j := (i + 2) % len(p.P)
						if a, b := p.P[i+1], p.P[j+1]; (a <= y) != (b <= y) {
							v := 1
							if a > b {
								v = -1
							}
							c = append(c, cruceRecortes{p.P[i] + (y-a)/(b-a)*(p.P[j]-p.P[i]), v})
						}
					}
				}
				sort.Slice(c, func(i, j int) bool { return c[i].x < c[j].x })
				v := 0
				for i, e := range c {
					if i > 0 && v != 0 && (op == "f" || v&1 != 0) {
						for x := int(c[i-1].x); x < w; x++ {
							quiero[k/n*w+x] += max(0, min(e.x, float64(x+1))-max(c[i-1].x, float64(x))) / n
						}
					}
					v += e.v
				}
			}
			for _, sin := range []bool{false, true} {
				sinCola = sin
				l := lienzoCon(w, w, "0 g "+dibujo+op, nil)
				sinCola = false
				for i, q := range quiero {
					if s := 1 - float64(l.P[4*i]); math.Abs(s-q) > 0.05 {
						t.Errorf("%s con %s, sin cola %v: el píxel %d, %d cubre %.3f, debería cubrir %.3f", nombre, op, sin, i%w, i/w, s, q)
						break
					}
				}
			}
		}
	}
}

type cruceRecortes struct {
	x float64
	v int
}

// Miles de curvas de millones de píxeles no se llevan toda la memoria: hay un tope de rectas por trazado.
func TestRecortesCurvasGigantes(t *testing.T) {
	var tr Trazado
	for range 20000 {
		tr.Mover(-1e7, 3)
		tr.Curva(1e7, 9e6, -9e6, -1e7, 1e7, 50)
	}
	n := 0
	for _, p := range tr.Aplanar(Identidad, tolAplanado) {
		n += len(p.P) / 2
	}
	if n > 12<<20 {
		t.Errorf("%d puntos", n)
	}
}

// Muchos trozos pintan a la vez con el mismo recorte (los fallos que busca solo se ven con go test -race), y sale lo
// mismo que seguido, menos en los bordes: cada trozo guarda lo que hay bajo ellos por su cuenta.
func TestRecortesCompartidoEntreTrozos(t *testing.T) {
	vu, vm, vM := umbralLexPar, trozoMin, trozoMax
	defer func() { umbralLexPar, trozoMin, trozoMax = vu, vm, vM }()
	for _, recorte := range []string{"30 3 m 57 30 l 30 57 l 3 30 l h W n\n", "5.5 5.5 40 40 re W n 10.5 10.5 45 45 re W n\n"} {
		c := recorte
		for i := range 60 {
			c += fmt.Sprintf("0.%d 0.5 0.3 rg %d 8 m 50 %d l 9 50 l b\n", i%10, i%50, i%40)
		}
		umbralLexPar, trozoMin, trozoMax = vu, vm, vM
		ref, borde := paginaRecortes(t, 60, c), paginaRecortes(t, 60, recorte+"0 0 60 60 re f")
		umbralLexPar, trozoMin, trozoMax = 1, 100, 100
		for range 20 {
			sale := paginaRecortes(t, 60, c)
			for i, v := range borde {
				if v != 0 && v != 255 {
					sale[i] = ref[i]
				}
			}
			comparaRecortes(t, recorte, sale, ref, 60, 3)
		}
	}
}
