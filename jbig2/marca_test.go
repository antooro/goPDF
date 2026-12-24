package jbig2

import "testing"

// Un flujo que acaba en su marca está entero aunque el codificador se haya ahorrado muchos octetos: se decodifica igual
// que con esos unos escritos. Sin marca, está cortado y se deja en blanco lo que falta.
func TestMarcaFinal(t *testing.T) {
	const lado = 400
	hacer := func(d []byte) *mapa {
		return nuevoArit(d).generica(lado, lado, 0, false, plantillas[0].ats, make([]uint8, 1<<16), nil)
	}
	tinta := func(m *mapa, y0 int) (n int) {
		for y := y0; y < lado; y++ {
			for x := range lado {
				n += int(m.punto(x, y))
			}
		}
		return n
	}
	// 7F FF 7F FF...: en la norma, lo mismo que no dar nada (E.3.4: tras la marca solo llegan unos).
	largo := []byte{0xFF}
	for range 20000 {
		largo = append(largo, 0x7F, 0xFF)
	}
	entero, corto := hacer(append(largo, 0xAC)), hacer([]byte{0xFF, 0xAC})
	if tinta(entero, lado/2) == 0 {
		t.Fatal("la muestra no pinta nada abajo: no prueba nada")
	}
	for i := range entero.b {
		if entero.b[i] != corto.b[i] {
			t.Fatalf("con la marca pegada al principio sale otro dibujo (palabra %d)", i)
		}
	}
	if tinta(hacer([]byte{0xFF}), lado/2) != 0 {
		t.Error("un flujo cortado sigue pintando")
	}
}
