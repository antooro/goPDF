package fichero

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestProyectar(t *testing.T) {
	quiero := bytes.Repeat([]byte("goPDF\r\n\x1a\x00"), 9000)
	ruta := filepath.Join(t.TempDir(), "a")
	if err := os.WriteFile(ruta, quiero, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, compartido := range []bool{true, false} {
		f, err := os.Open(ruta)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Proyectar(f, int64(len(quiero)), compartido)
		f.Close() // se tiene que poder leer con el fichero cerrado
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, quiero) {
			t.Error("no es lo que hay en el fichero")
		}
		Avisar(b[100:])
		Soltar(b)
	}
	// Todo suelto: Windows no deja borrar un fichero proyectado.
	if err := os.Remove(ruta); err != nil {
		t.Error(err)
	}
}

func TestCopiar(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "a")
	os.WriteFile(ruta, []byte("hola"), 0o600)
	f, _ := os.Open(ruta)
	defer f.Close()
	if b, err := copiar(f, 4); err != nil || string(b) != "hola" {
		t.Errorf("%q %v", b, err)
	}
	if _, err := copiar(f, 5); err == nil {
		t.Error("faltan octetos y no se ha quejado")
	}
	if _, err := copiar(f, 0); err == nil {
		t.Error("vacío y no se ha quejado")
	}
}
