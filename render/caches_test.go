package render

import (
	"testing"

	"gopdf/pdf"
)

// Las cachés no crecen sin tope al pasar páginas, y conservan lo de la página anterior.
func TestCachesConTope(t *testing.T) {
	antes := maxBytesCaches
	defer func() { maxBytesCaches = antes }()
	maxBytesCaches = 1 << 20
	c := NuevasCaches()
	var ultima, fija imgClave
	fija = imgClave{s: &pdf.Stream{}}
	c.nuevaPagina()
	c.imagenes[fija] = &imagenDec{usada: usada{c.pag}, px: make([]float32, 1<<10)}
	c.imagenes[imgClave{s: &pdf.Stream{}}] = nil // una que no se pudo leer
	for range 100 {
		c.nuevaPagina()
		if c.imagenes[fija] == nil {
			t.Fatal("se soltó una imagen que se usa en todas las páginas")
		}
		c.imagenes[fija].pag = c.pag
		ultima = imgClave{s: &pdf.Stream{}}
		c.imagenes[ultima] = &imagenDec{usada: usada{c.pag}, px: make([]float32, 1<<17)} // 512 KB
	}
	c.nuevaPagina()
	if c.imagenes[ultima] == nil {
		t.Error("se soltó una imagen de la página anterior")
	}
	n := 0
	for _, v := range c.imagenes {
		if v != nil {
			n += 4 * cap(v.px)
		}
	}
	if n > maxBytesCaches+1<<19 {
		t.Errorf("quedan %d bytes con un tope de %d", n, maxBytesCaches)
	}
}
