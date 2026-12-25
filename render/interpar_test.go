package render

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"gopdf/pdf"
)

// contenidoInterPar: decenas de MB con todo lo que es estado y puede cruzar el límite entre dos trozos:
// pilas de q/Q, matrices, colores con nombre, recortes (también de texto), trazados abiertos durante
// varios trozos (rellenados o como recorte), bloques de texto a medias, operandos partidos en varias
// líneas, transparencia y formularios.
func contenidoInterPar(conImagen bool) []byte {
	r := rand.New(rand.NewSource(11))
	var b bytes.Buffer
	num := func(max float64) string { return fmt.Sprintf("%.2f", r.Float64()*max) }
	// alin: par (a 500 px por 1000 pt, píxeles enteros y exactos), para que los recortes rectangulares
	// queden alineados con los píxeles: los demás son de intervalos (ver final, abajo).
	alin := func(max int) string { return fmt.Sprint(2 * r.Intn(max/2)) }
	col := func() string { return fmt.Sprintf("%.3f %.3f %.3f", r.Float64(), r.Float64(), r.Float64()) }
	b.WriteString("0.95 0.95 0.9 rg 0 0 1000 1000 re f 1 j\n")
	prof := 0
	cebolla, denso, colas := false, false, false
	for i := 0; b.Len() < 6<<20; i++ {
		// Al final, recortes que no son rectángulos: con ellos se sigue en secuencia (ver cortar), así que
		// antes solo los hay rectangulares.
		final := b.Len() > 5<<20
		if !denso && b.Len() > 2<<20 {
			// Muchos recortes seguidos con W y n en líneas distintas: algún límite entre trozos cae entre
			// los dos (el recorte queda pendiente de un trozo al siguiente).
			denso = true
			for k := 0; k < 3000; k++ {
				x0, y0 := 2*r.Intn(450), 2*r.Intn(450)
				x1, y1 := x0+2+2*r.Intn(100), y0+2+2*r.Intn(100)
				fmt.Fprintf(&b, "q %d %d m %d %d l %d %d l %d %d l W\nn %s rg 0 0 1000 1000 re f Q\n", x0, y0, x1, y0, x1, y1, x0, y1, col())
			}
		}
		if !colas && b.Len() > 3<<20 {
			// Trazados con una orden por línea en un orden que depende de la cola (punto actual, comienzo del
			// subtrazado, última orden): v usa el punto actual, h el comienzo, m tras m y h tras h.
			colas = true
			for k := 0; k < 400; k++ {
				fmt.Fprintf(&b, "%s rg\n%s %s m\n", col(), num(1000), num(1000))
				for e := 0; e < 40; e++ {
					switch r.Intn(7) {
					case 0:
						fmt.Fprintf(&b, "%s %s m\n", num(1000), num(1000))
					case 1, 2:
						fmt.Fprintf(&b, "%s %s l\n", num(1000), num(1000))
					case 3:
						fmt.Fprintf(&b, "%s %s %s %s v\n", num(1000), num(1000), num(1000), num(1000))
					case 4:
						b.WriteString("h\n")
					case 5:
						fmt.Fprintf(&b, "%s %s %s %s y\n", num(1000), num(1000), num(1000), num(1000))
					default:
						fmt.Fprintf(&b, "%s %s %s %s re\n", num(1000), num(1000), num(40), num(40))
					}
				}
				if k%2 == 0 {
					b.WriteString("f*\n")
				} else {
					b.WriteString("1 w S\n")
				}
			}
		}
		if final && !cebolla {
			// Recortes encadenados, cada uno con la página entera pintada debajo (la pintura se aplaza y
			// sigue de un trozo a otro): desde aquí, en secuencia.
			cebolla = true
			for ; prof > 0; prof-- {
				b.WriteString("Q\n") // sin recortes de antes: si no, los círculos los contienen y no recortan
			}
			b.WriteString("q /GS0 gs\n") // opaco: si no, no se aplaza
			for k := 0; k < 2000; k++ {
				// Casi concéntricos y encogiendo poco a poco: capas más finas que un píxel.
				cx, cy := 500+3*math.Cos(float64(k)*0.3), 500+3*math.Sin(float64(k)*0.3)
				rad := 480 - 0.2*float64(k)
				for j := 0; j < 16; j++ {
					a := 2 * math.Pi * float64(j) / 16
					op := "l"
					if j == 0 {
						op = "m"
					}
					fmt.Fprintf(&b, "%.3f %.3f %s\n", cx+rad*math.Cos(a), cy+rad*math.Sin(a), op)
				}
				fmt.Fprintf(&b, "W n %s rg 0 0 1000 1000 re f\n", col())
			}
			b.WriteString("Q\n")
		}
		switch r.Intn(24) {
		case 0:
			if prof < 6 {
				sesgo := func() string {
					if final {
						return num(0.1)
					}
					return "0"
				}
				fmt.Fprintf(&b, "q %s %s %s %s %s %s cm\n", "1", sesgo(), sesgo(), "1", alin(30), alin(30))
				prof++
			}
		case 1:
			if prof > 0 {
				b.WriteString("Q\n")
				prof--
			} else if r.Intn(4) == 0 {
				b.WriteString("Q\n") // de más: no hace nada
			}
		case 2:
			// Recorte: rectángulo o triángulo par-impar, con el trazado en varias líneas. Solo dentro de q:
			// fuera se acumularían hasta no dejar nada visible.
			if prof == 0 {
				continue
			}
			if !final {
				// Sin cerrar: con re o h no se reconoce como rectángulo alineado (queda un punto suelto).
				x0, y0 := 2*r.Intn(450), 2*r.Intn(450)
				x1, y1 := x0+2+2*r.Intn(200), y0+2+2*r.Intn(200)
				fmt.Fprintf(&b, "%d %d m %d %d l\n%d %d l %d %d l\nW\nn\n", x0, y0, x1, y0, x1, y1, x0, y1)
			} else if r.Intn(2) == 0 {
				fmt.Fprintf(&b, "%s %s\n%s %s re\nW\nn\n", alin(900), alin(900), alin(400), alin(400))
			} else {
				fmt.Fprintf(&b, "%s %s m\n%s %s l\n%s %s l h\nW*\nn\n", num(1000), num(1000), num(1000), num(1000), num(1000), num(1000))
			}
		case 3:
			fmt.Fprintf(&b, "%s rg %s %s %s %s re f\n", col(), num(1000), num(1000), num(80), num(80))
		case 4:
			// Operandos partidos en varias líneas.
			fmt.Fprintf(&b, "%s\n%s %s\nRG %s\nw %s %s m %s %s\nl S\n", num(1), num(1), num(1), num(4), num(1000), num(1000), num(1000), num(1000))
		case 5:
			fmt.Fprintf(&b, "/CS1 cs %s sc %s %s %s %s re f /CS1 CS %s SC\n", col(), num(1000), num(1000), num(50), num(50), col())
		case 6:
			fmt.Fprintf(&b, "%s g %s G %s %s %s %s k %s %s %s %s K\n", num(1), num(1), num(1), num(1), num(1), num(0.3), num(1), num(1), num(1), num(0.3))
		case 7:
			// Texto en un bloque de varias líneas, con el estado de texto puesto fuera.
			fmt.Fprintf(&b, "%s Tc %s Tw %s Tz %s TL %s Ts\nBT /F1 %s Tf %s %s Td\n(Hola mundo) Tj\n0 -12 TD (otra) Tj T*\n[(A) -300 (B) 120 (C)] TJ\n(prima) '\n1 2 (doble) \"\nET\n",
				num(2), num(3), num(150), num(20), num(3), num(30), num(900), num(900))
		case 8:
			if !final {
				continue
			}
			// Texto como recorte (modos 4-7), y algo pintado dentro.
			fmt.Fprintf(&b, "q BT %d Tr /F1 %s Tf %s %s Td (RECORTE) Tj ET %s rg 0 0 1000 1000 re f Q 0 Tr\n", 4+r.Intn(4), num(80), num(700), num(900), col())
		case 9:
			b.WriteString("/GS1 gs\n")
		case 10:
			b.WriteString("/GS0 gs\n")
		case 11:
			fmt.Fprintf(&b, "q 1 0 0 1 %s %s cm /Fm1 Do Q\n", num(900), num(900))
		case 12:
			fmt.Fprintf(&b, "q 1 0 0 1 %s %s cm /Fm2 Do Q\n", num(900), num(900))
		case 13:
			fmt.Fprintf(&b, "[%s %s] %s d %d J %s %s m %s %s %s %s %s %s c S [] 0 d\n", num(10), num(10), num(5), r.Intn(3), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000))
		case 14:
			// Trazado abierto durante mucho: miles de rectángulos y luego relleno, trazo o recorte.
			n := 200 + r.Intn(3000)
			if r.Intn(40) == 0 {
				n = 30000 // casi 1 MB: cruza muchos trozos
			}
			fmt.Fprintf(&b, "%s rg\n", col())
			for k := 0; k < n; k++ {
				fmt.Fprintf(&b, "%s %s %s %s re\n", num(1000), num(1000), num(3), num(3))
				if k%7 == 3 {
					fmt.Fprintf(&b, "%s %s m %s %s l %s %s v h\n", num(1000), num(1000), num(1000), num(1000), num(1000), num(1000))
				}
			}
			switch r.Intn(5) {
			case 0:
				b.WriteString("f\n")
			case 1:
				b.WriteString("f*\n")
			case 2:
				b.WriteString("0.3 w S\n")
			case 3:
				if !final {
					b.WriteString("f\n")
					break
				}
				b.WriteString("q W\nn 0.1 0.6 0.2 rg 0 0 1000 1000 re f Q\n") // W dentro de q: ojo, el trazado se recorta con q activo
			default:
				b.WriteString("B*\n")
			}
		case 21, 22:
			// Un bloque de texto largo, línea a línea: los límites entre trozos caen dentro.
			fmt.Fprintf(&b, "BT /F1 %s Tf %s %s Td %s TL\n", num(14)+"", num(600), num(900), num(14))
			for k := 0; k < 40; k++ {
				fmt.Fprintf(&b, "(linea %d) Tj T*\n%s %s Td\n", k, num(3), num(3))
			}
			b.WriteString("ET\n")
		case 15:
			b.WriteString("/P BMC 0.5 g 10 10 20 20 re f EMC\n")
		case 16:
			fmt.Fprintf(&b, "%s %s m %s %s l %s %s %s %s y %s %s %s %s v h\n%s rg b\n", num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), num(1000), col())
		case 17:
			b.WriteString("1 0 0 1 2 0 cm\n")
		case 18:
			// Texto diminuto.
			fmt.Fprintf(&b, "BT /F1 0.4 Tf %s %s Td (diminuto) Tj ET\n", num(1000), num(1000))
		case 19:
			// Un trazado que empieza aquí y se pinta varias líneas después (mezclado con estado).
			fmt.Fprintf(&b, "%s %s m %s %s l\n%s rg\n%s %s l\n%s w\n%s %s l h f\n", num(1000), num(1000), num(1000), num(1000), col(), num(1000), num(1000), num(2), num(1000), num(1000))
		case 20:
			fmt.Fprintf(&b, "%s %s %s %s re %s %s %s %s re B\n", num(1000), num(1000), num(40), num(40), num(1000), num(1000), num(40), num(40))
		default:
			fmt.Fprintf(&b, "%s %s m %s %s l %s %s l h f\n", num(1000), num(1000), num(1000), num(1000), num(1000), num(1000))
		}
	}
	for ; prof > 0; prof-- {
		b.WriteString("Q\n")
	}
	if conImagen {
		b.WriteString("q 300 0 0 300 300 300 cm BI /W 2 /H 2 /CS /G /BPC 8 ID \x00\xff\n\xff\x00 EI Q\n")
		b.WriteString("0 0 1 rg 10 10 50 50 re f\n")
	}
	return b.Bytes()
}

// pdfInterPar escribe un PDF de una página con el contenido c y recursos para él.
func pdfInterPar(t *testing.T, c []byte) string {
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, 6)
	w.Write(c)
	w.Close()
	var b bytes.Buffer
	var offs []int
	obj := func(s string) {
		offs = append(offs, b.Len())
		b.WriteString(s)
	}
	stream := func(n int, dic, datos string) {
		obj(fmt.Sprintf("%d 0 obj << %s /Length %d >> stream\n%s\nendstream endobj\n", n, dic, len(datos), datos))
	}
	b.WriteString("%PDF-1.7\n")
	obj("1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n")
	obj("2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n")
	obj("3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 1000 1000] /Contents 4 0 R /Resources << " +
		"/Font << /F1 5 0 R >> /ExtGState << /GS1 << /ca 0.5 /CA 0.7 >> /GS0 << /ca 1 /CA 1 >> >> " +
		"/ColorSpace << /CS1 /DeviceRGB >> /XObject << /Fm1 6 0 R /Fm2 7 0 R >> >> >> endobj\n")
	offs = append(offs, b.Len())
	fmt.Fprintf(&b, "4 0 obj << /Length %d /Filter /FlateDecode >> stream\n", z.Len())
	b.Write(z.Bytes())
	b.WriteString("\nendstream endobj\n")
	obj("5 0 obj << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> endobj\n")
	stream(6, "/Type /XObject /Subtype /Form /BBox [0 0 100 100]", "0 0 1 rg 0 0 60 60 re f 1 0 0 RG 5 w 10 10 m 90 90 l S")
	stream(7, "/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Group << /S /Transparency >>", "0 1 0 rg 0 0 80 80 re f q 0.5 g 20 20 60 60 re f Q")
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	ruta := filepath.Join(t.TempDir(), "interpar.pdf")
	if err := os.WriteFile(ruta, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return ruta
}

// Interpretando por trozos en paralelo da lo mismo que en secuencia, píxel a píxel.
func TestInterpretacionPorTrozos(t *testing.T) {
	if testing.Short() {
		t.Skip("contenido grande")
	}
	viejoU, viejoMin, viejoMax := umbralLexPar, trozoMin, trozoMax
	umbralLexPar, trozoMin, trozoMax = 1<<20, 3000, 3000 // miles de límites entre trozos
	defer func() { umbralLexPar, trozoMin, trozoMax = viejoU, viejoMin, viejoMax }()
	for _, conImagen := range []bool{false, true} {
		c := contenidoInterPar(conImagen)
		d, err := pdf.Abrir(pdfInterPar(t, c))
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Pagina(1)
		if err != nil {
			t.Fatal(err)
		}
		viejo := sinInterPar
		sinInterPar = true
		sec := DibujarPagina(d, p, 500, 500, NuevasCaches())
		sinInterPar = false
		par := DibujarPagina(d, p, 500, 500, NuevasCaches())
		sinInterPar = viejo
		fondo := 0
		for i := 0; i+2 < len(sec); i += 3 {
			if sec[i] == sec[3] && sec[i+1] == sec[4] && sec[i+2] == sec[5] {
				fondo++
			}
		}
		if fondo*4 > len(sec) {
			t.Fatalf("imagen en línea %v: casi todo es fondo (%d de %d píxeles): no se prueba nada", conImagen, fondo, len(sec)/3)
		}
		if !bytes.Equal(sec, par) {
			n := 0
			for i := range sec {
				if sec[i] != par[i] {
					n++
				}
			}
			t.Errorf("imagen en línea %v: por trozos difiere en %d de %d bytes", conImagen, n, len(sec))
		}
		d.Cerrar()
	}
}

// Un trazado hecho por partes (como lo hacen los trozos, con la pasada de estado llevando solo su cola) y
// juntado después da las mismas órdenes que hecho de una vez.
func TestTrazadoPorPartes(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for caso := 0; caso < 20000; caso++ {
		n := 1 + r.Intn(12)
		type orden struct {
			op uint8
			v  [6]float64
		}
		ords := make([]orden, n)
		for i := range ords {
			ords[i].op = uint8(r.Intn(5))
			for k := range ords[i].v {
				ords[i].v[k] = float64(r.Intn(9))
			}
		}
		hacer := func(tr *Trazado, o orden) {
			v := o.v
			switch o.op {
			case 0:
				tr.Mover(v[0], v[1])
			case 1:
				tr.Linea(v[0], v[1])
			case 2:
				tr.Curva(v[0], v[1], v[2], v[3], v[4], v[5])
			case 3:
				tr.Cerrar()
			default:
				tr.Rect(v[0], v[1], v[2], v[3])
			}
		}
		var ref Trazado
		for _, o := range ords {
			hacer(&ref, o)
		}
		// Cortes al azar (también varios seguidos en el mismo sitio: trozos sin órdenes de trazado).
		var cortes []int
		for i := 0; i <= n; i++ {
			for r.Intn(3) == 0 {
				cortes = append(cortes, i)
			}
		}
		cortes = append(cortes, n)
		estado := Trazado{ligero: true}
		var partes []parteTrazado
		desde := 0
		for _, c := range cortes {
			abierto := !estado.Vacio()
			ult := estado.ultima()
			w := Trazado{hay: estado.hay, cx: estado.cx, cy: estado.cy, sx: estado.sx, sy: estado.sy}
			nuevo := Trazado{ligero: true, hay: estado.hay, cx: estado.cx, cy: estado.cy, sx: estado.sx, sy: estado.sy}
			if abierto {
				w.pre = ult + 1
				nuevo.nl, nuevo.ultL = 1, ult
			}
			estado = nuevo
			for _, o := range ords[desde:c] {
				hacer(&w, o)
				hacer(&estado, o)
			}
			desde = c
			partes = append(partes, parteTrazado{ops: w.Ops, p: w.P, quitarPre: w.quitarPre})
		}
		hecho := make(chan struct{})
		close(hecho)
		var it Interprete
		for i := range partes[:len(partes)-1] {
			partes[i].listo = hecho
			it.prefijo = append(it.prefijo, &partes[i])
		}
		u := partes[len(partes)-1]
		it.tr = Trazado{Ops: u.ops, P: u.p, quitarPre: u.quitarPre}
		it.materializar()
		junto := &it.tr
		if !bytes.Equal(junto.Ops, ref.Ops) || fmt.Sprint(junto.P) != fmt.Sprint(ref.P) {
			t.Fatalf("órdenes %v, cortes %v:\n juntas %v %v\n de una vez %v %v", ords, cortes, junto.Ops, junto.P, ref.Ops, ref.P)
		}
		if estado.Vacio() != ref.Vacio() || estado.ultima() != ref.ultima() || estado.hay != ref.hay ||
			estado.cx != ref.cx || estado.cy != ref.cy || estado.sx != ref.sx || estado.sy != ref.sy {
			t.Fatalf("órdenes %v, cortes %v: la cola llevada sin geometría no coincide", ords, cortes)
		}
	}
}
