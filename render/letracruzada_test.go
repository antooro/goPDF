package render

import (
	"encoding/binary"
	"math"
	"math/rand"
	"testing"

	"gopdf/pdf"
)

// unaEstrella: cinco puntas de un trazo, que se cruza cinco veces y da dos vueltas en el centro; con rev, al revés.
func unaEstrella(cx, cy, r float64, rev bool) *Trazado {
	t := &Trazado{}
	for i := range 5 {
		a := float64(i) * 4 * math.Pi / 5
		if rev {
			a = -a
		}
		if x, y := cx+r*math.Sin(a), cy+r*math.Cos(a); i == 0 {
			t.Mover(x, y)
		} else {
			t.Linea(x, y)
		}
	}
	t.Cerrar()
	return t
}

// Lo que cubre una letra que se cruza consigo misma es lo mismo que cubre ese dibujo hecho como relleno, pequeña (por la
// cola) y grande.
func TestLetraCruzada(t *testing.T) {
	lazo := &Trazado{} // dos triángulos de sentido contrario que se tocan en el cruce
	lazo.Mover(0.1, 0.1)
	lazo.Curva(0.3, 0.9, 0.7, 0.1, 0.9, 0.9)
	lazo.Linea(0.9, 0.1)
	lazo.Linea(0.1, 0.9)
	lazo.Cerrar()
	for nombre, tr := range map[string]*Trazado{"estrella": unaEstrella(0.5, 0.5, 0.45, false), "del revés": unaEstrella(0.5, 0.5, 0.45, true), "lazo": lazo} {
		if !tr.seCruza() {
			t.Errorf("%s: no se ve que se cruza", nombre)
		}
		for _, tam := range []float64{9, 30.5, 140} {
			m := Matriz{tam, 0.13 * tam, -0.1 * tam, tam, 21.3, 5.7}
			pinta := func(f func(it *Interprete)) []float32 {
				l := NuevoLienzo(IRect{0, 0, 180, 180})
				it := nuevoInterprete(&pdf.Doc{}, l, Identidad, nil, nil, NuevasCaches(), l.R)
				it.gs.AlfaR = 1
				f(it)
				l.vaciarCola()
				return l.P
			}
			a := pinta(func(it *Interprete) { it.pintarLetra(tr, m, 0, tr.Caja(m).Pixeles(), it.limite()) })
			b := pinta(func(it *Interprete) {
				l := NuevasLineas()
				LineasRelleno(transformarTrazado(tr, m).Aplanar(Identidad, tolGlifo(m)), l)
				cov := Rasterizar(l, it.limite(), false)
				corregirRegla(l.S, cov, false)
				it.pintar(cov, &it.gs.Relleno, 1)
			})
			for i := range a {
				if d := math.Abs(float64(a[i] - b[i])); d > 0.02 {
					t.Fatalf("%s a %g: píxel (%d, %d): %g y es %g", nombre, tam, i/4%180, i/4/180, a[i], b[i])
				}
			}
		}
	}
}

// Una letra corriente, con su agujero del revés, no se cruza.
func TestLetraSinCruces(t *testing.T) {
	o := &Trazado{}
	for k, r := range []float64{0.4, 0.3} {
		c, s := r*0.5523, 1.
		if k == 1 {
			s = -1
		}
		o.Mover(0.5+r, 0.5)
		o.Curva(0.5+r, 0.5+s*c, 0.5+c, 0.5+s*r, 0.5, 0.5+s*r)
		o.Curva(0.5-c, 0.5+s*r, 0.5-r, 0.5+s*c, 0.5-r, 0.5)
		o.Curva(0.5-r, 0.5-s*c, 0.5-c, 0.5-s*r, 0.5, 0.5-s*r)
		o.Curva(0.5+c, 0.5-s*r, 0.5+r, 0.5-s*c, 0.5+r, 0.5)
		o.Cerrar()
	}
	if o.seCruza() {
		t.Error("una O no se cruza")
	}
}

func TestAreaDoble(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for range 50 {
		tr := &Trazado{}
		p := func() (float64, float64) { return r.Float64() * 100, r.Float64() * 100 }
		for range 3 {
			tr.Mover(p())
			for range 4 {
				if r.Intn(2) == 0 {
					tr.Linea(p())
				} else {
					a, b := p()
					c, d := p()
					e, f := p()
					tr.Curva(a, b, c, d, e, f)
				}
			}
			if r.Intn(2) == 0 {
				tr.Cerrar()
			}
		}
		quiero := 0.
		for _, q := range tr.Aplanar(Identidad, 1e-4) {
			for k, n := 0, len(q.P)/2; k < n; k++ {
				j := (k + 1) % n
				quiero += q.P[2*k]*q.P[2*j+1] - q.P[2*j]*q.P[2*k+1]
			}
		}
		if a := tr.areaDoble(); math.Abs(a-quiero) > 1 {
			t.Fatalf("%g y es %g", a, quiero)
		}
	}
}

// Una pieza con la marca de desplazamiento escalado se coloca con él a escala; sin la marca, tal cual.
func TestDesplazamientoEscalado(t *testing.T) {
	be := binary.BigEndian
	for marca, quiero := range map[uint16]float64{0: 400, 0x800: 200} {
		var g []byte
		p16 := func(v ...int) {
			for _, x := range v {
				g = be.AppendUint16(g, uint16(x))
			}
		}
		p16(1, 0, 0, 100, 100, 2, 0) // un triángulo: (0, 0), (100, 0), (100, 100)
		g = append(g, 1, 1, 1)
		p16(0, 100, 0, 0, 0, 100)
		g = append(g, 0)
		uno := len(g)
		p16(-1, 0, 0, 0, 0, 1|2|8|int(marca), 0, 400, 0, 1<<13) // la mitad, a 400
		head := make([]byte, 54)
		be.PutUint16(head[18:], 2048)
		be.PutUint16(head[50:], 1)
		loca := be.AppendUint32(be.AppendUint32(be.AppendUint32(nil, 0), uint32(uno)), uint32(len(g)))
		tt := tablasTT{"head": head, "glyf": g, "loca": loca}
		if !tt.conMatriz(1, 0) {
			t.Fatal("no se ve que va a escala")
		}
		segs, err := tt.segmentos(1)
		if err != nil || len(segs) == 0 {
			t.Fatal(err)
		}
		if x := medirSegmentos(segs).caja[0]; x != quiero {
			t.Errorf("marca %#x: empieza en %g y es en %g", marca, x, quiero)
		}
	}
}
