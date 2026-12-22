package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// Cerrar con el contenido aún descomprimiéndose (una página que se dejó a medias) no deja a nadie leyendo el mapa.
func TestCerrarConFlujoEnMarcha(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var cont bytes.Buffer
	for cont.Len() < 40<<20 {
		fmt.Fprintf(&cont, "%d %d m %d %d l S\n", r.Intn(1<<30), r.Intn(1<<30), r.Intn(1<<30), r.Intn(1<<30))
	}
	var z bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&z, 1)
	zw.Write(cont.Bytes())
	zw.Close()
	var o bytes.Buffer
	o.WriteString("%PDF-1.7\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Count 1/Kids[3 0 R]>>endobj\n" +
		"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]/Contents 4 0 R>>endobj\n")
	fmt.Fprintf(&o, "4 0 obj<</Filter/FlateDecode/Length %d>>stream\n", z.Len())
	o.Write(z.Bytes())
	o.WriteString("\nendstream endobj\ntrailer<</Root 1 0 R>>\n")
	ruta := filepath.Join(t.TempDir(), "a.pdf")
	if err := os.WriteFile(ruta, o.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Abrir(ruta)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	f := d.ContenidoFlujo(p)
	if f == nil {
		t.Fatal("el contenido no se descomprime como flujo")
	}
	d.Cerrar()
	if !bytes.Equal(f.Todo(), cont.Bytes()) {
		t.Error("el contenido no es el esperado")
	}
}
