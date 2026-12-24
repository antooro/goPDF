package pdf

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Object streams cuyo diccionario usa objetos que están dentro de un object stream: el suyo propio, o dos que se
// necesitan el uno al otro. No se queda esperando, y lo que se puede leer se lee.
func TestObjStmCiclos(t *testing.T) {
	const (
		cat = "<< /Type /Catalog /Pages 2 0 R >>"
		arb = "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"
		pag = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 70 50] >>"
	)
	// stm: el object stream num con los objetos objs (número y contenido) y %d en dic por el /First.
	stm := func(num int, dic, length string, nums []int, objs ...string) string {
		cab, cuerpo := "", ""
		for i, o := range objs {
			cab += fmt.Sprintf("%d %d ", nums[i], len(cuerpo))
			cuerpo += o + " "
		}
		if length == "" {
			length = fmt.Sprint(len(cab) + len(cuerpo))
		}
		return fmt.Sprintf("%d 0 obj\n<< /Type /ObjStm /First %d %s /Length %s >>\nstream\n%s%s\nendstream\nendobj\n", num, len(cab), dic, length, cab, cuerpo)
	}
	// Tabla clásica no: la xref va en un stream; cada objeto comprimido apunta a su object stream.
	doc := func(comprimidos map[int][2]int, partes map[int]string) string {
		s := "%PDF-1.5\n"
		off := map[int]int{}
		for _, n := range []int{4, 5} {
			if p, ok := partes[n]; ok {
				off[n] = len(s)
				s += p
			}
		}
		ini := len(s)
		var x []byte
		for n := 0; n < 10; n++ {
			if o, ok := off[n]; ok {
				x = append(x, 1, byte(o>>8), byte(o), 0)
			} else if c, ok := comprimidos[n]; ok {
				x = append(x, 2, 0, byte(c[0]), byte(c[1]))
			} else {
				x = append(x, 0, 0, 0, 0)
			}
		}
		s += fmt.Sprintf("9 0 obj\n<< /Type /XRef /Size 10 /W [1 2 1] /Root 1 0 R /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(x), x)
		return s + fmt.Sprintf("startxref\n%d\n%%%%EOF", ini)
	}
	uno := map[int][2]int{1: {4, 0}, 2: {4, 1}, 3: {4, 2}, 6: {4, 3}}
	dos := map[int][2]int{1: {4, 0}, 2: {4, 1}, 6: {4, 2}, 3: {5, 0}, 7: {5, 1}}
	n4, n5 := []int{1, 2, 3, 6}, []int{3, 7}
	for nombre, c := range map[string]string{
		"N en el propio":      doc(uno, map[int]string{4: stm(4, "/N 6 0 R", "", n4, cat, arb, pag, "4")}),
		"Length en el propio": doc(uno, map[int]string{4: stm(4, "/N 4", "6 0 R", n4, cat, arb, pag, "999")}),
		"N cruzados": doc(dos, map[int]string{
			4: stm(4, "/N 7 0 R", "", []int{1, 2, 6}, cat, arb, "2"),
			5: stm(5, "/N 6 0 R", "", n5, pag, "3")}),
		"N en otro": doc(dos, map[int]string{
			4: stm(4, "/N 7 0 R", "", []int{1, 2, 6}, cat, arb, "2"),
			5: stm(5, "/N 2", "", n5, pag, "3")}),
	} {
		f := filepath.Join(t.TempDir(), "a.pdf")
		if err := os.WriteFile(f, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
		fin := make(chan string, 1)
		go func() {
			d, err := Abrir(f)
			if err != nil {
				fin <- err.Error()
				return
			}
			defer d.Cerrar()
			// Desde varios hilos a la vez, empezando por streams distintos.
			var wg sync.WaitGroup
			for n := 1; n < 10; n++ {
				wg.Add(1)
				go func() { defer wg.Done(); d.Obj(n) }()
			}
			wg.Wait()
			if _, err := d.Pagina(1); err != nil {
				fin <- err.Error()
				return
			}
			if a := d.Nums(d.Dic(Ref{N: 3})["MediaBox"]); len(a) != 4 || a[2] != 70 {
				fin <- fmt.Sprint("MediaBox ", a)
				return
			}
			fin <- ""
		}()
		select {
		case e := <-fin:
			if e != "" {
				t.Errorf("%s: %s", nombre, e)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: se queda esperando", nombre)
		}
	}
}
