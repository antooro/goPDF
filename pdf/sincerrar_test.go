package pdf

import (
	"bytes"
	"fmt"
	"testing"
	"time"
)

// Miles de streams sin endstream, y ninguno en todo el fichero: cada uno acaba en su endobj sin mirar hasta el final.
func TestStreamsSinCerrar(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 9 9] >> endobj\n")
	for i := 4; i < 60000; i++ {
		fmt.Fprintf(&b, "%d 0 obj << /Length 9 >> stream\nabc\nendobj\n", i)
	}
	// Uno más largo que la primera ventana de búsqueda.
	largo := bytes.Repeat([]byte("x"), 70000)
	fmt.Fprintf(&b, "60000 0 obj << /Length 9 >> stream\n%s\nendobj\n", largo)
	t0 := time.Now()
	d, err := AbrirDatos(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for i := 4; i < 60000; i += 7 {
		if s, ok := d.Obj(i).(*Stream); !ok || string(s.Raw) != "abc" {
			t.Fatalf("objeto %d: %v", i, d.Obj(i))
		}
	}
	if s, ok := d.Obj(60000).(*Stream); !ok || !bytes.Equal(s.Raw, largo) {
		t.Fatal("el largo sale mal")
	}
	if x := time.Since(t0); x > 3*time.Second {
		t.Fatalf("tarda %v", x)
	}
}
