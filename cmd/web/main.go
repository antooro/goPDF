//go:build js && wasm

// Orden web: goPDF dentro del navegador. Se carga en un worker (ver pagina/trabajador.js) y deja tres funciones:
//
//	gopdfAbrir(Uint8Array)      -> {paginas} o {error}
//	gopdfTamano(n)              -> {ancho, alto} en puntos, o {error}
//	gopdfDibujar(n, ancho)      -> {ancho, alto, puntos: Uint8ClampedArray RGBA} o {error}
package main

import (
	"fmt"
	"runtime/debug"
	"syscall/js"

	"gopdf/pdf"
	"gopdf/render"
)

// maxPuntos: los píxeles de un dibujo. Los navegadores no pasan de ahí en un lienzo.
const maxPuntos = 64 << 20

var (
	doc    *pdf.Doc
	caches *render.Caches
	rgba   []byte
)

type objeto = map[string]any

// orden publica f con ese nombre. Si f revienta (un PDF roto), da el error y el programa sigue.
func orden(nombre string, f func(a []js.Value) (objeto, error)) {
	js.Global().Set(nombre, js.FuncOf(func(_ js.Value, a []js.Value) (r any) {
		defer func() {
			if e := recover(); e != nil {
				r = objeto{"error": fmt.Sprint(e)}
			}
		}()
		o, err := f(a)
		if err != nil {
			return objeto{"error": err.Error()}
		}
		return o
	}))
}

func abrir(a []js.Value) (objeto, error) {
	datos := make([]byte, a[0].Length())
	js.CopyBytesToGo(datos, a[0])
	d, err := pdf.AbrirDatos(datos)
	if err != nil {
		return nil, err
	}
	n := d.NumPaginas()
	if n == 0 {
		return nil, fmt.Errorf("no tiene páginas")
	}
	doc, caches = d, render.NuevasCaches()
	caches.SeDevuelve = true
	return objeto{"paginas": n}, nil
}

func tamano(a []js.Value) (objeto, error) {
	p, err := pagina(a[0].Int())
	if err != nil {
		return nil, err
	}
	w, h := render.TamPagina(p)
	return objeto{"ancho": w, "alto": h}, nil
}

func pagina(n int) (*pdf.Pagina, error) {
	if doc == nil {
		return nil, fmt.Errorf("no hay ningún PDF abierto")
	}
	return doc.Pagina(n)
}

func dibujar(a []js.Value) (objeto, error) {
	p, err := pagina(a[0].Int())
	if err != nil {
		return nil, err
	}
	w, h := render.TamPagina(p)
	if !(w > 0 && h > 0) {
		return nil, fmt.Errorf("página sin tamaño")
	}
	ancho := max(1, a[1].Int())
	alto := max(1, int(float64(ancho)*h/w+0.5))
	if ancho > maxPuntos/alto {
		return nil, fmt.Errorf("demasiado grande para el navegador")
	}
	rgb := render.DibujarPagina(doc, p, ancho, alto, caches)
	n := ancho * alto
	if cap(rgba) < 4*n {
		rgba = make([]byte, 4*n)
	}
	s := rgba[:4*n]
	for i, j := 0, 0; i < len(s); i, j = i+4, j+3 {
		s[i], s[i+1], s[i+2], s[i+3] = rgb[j], rgb[j+1], rgb[j+2], 255
	}
	caches.DevolverSalida(rgb)
	puntos := js.Global().Get("Uint8ClampedArray").New(len(s))
	js.CopyBytesToJS(puntos, s)
	return objeto{"ancho": ancho, "alto": alto, "puntos": puntos}, nil
}

func main() {
	// Un navegador da como mucho 4 GB, y en un móvil bastante menos.
	debug.SetMemoryLimit(1 << 30)
	render.AjustarMemoria(1 << 30)
	orden("gopdfAbrir", abrir)
	orden("gopdfTamano", tamano)
	orden("gopdfDibujar", dibujar)
	js.Global().Call("gopdfListo")
	select {}
}
