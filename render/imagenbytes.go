package render

import "sort"

// reducirBytes reduce una imagen de n canales de 8 bits que está entera en memoria a los cortes de img, en paralelo por
// filas de salida. Las sumas son enteras: sale lo mismo que fila a fila.
func reducirBytes(img *imagenDec, px []byte, w, h, n int) {
	cx, cy := img.cx, img.cy
	ow, oh, paso := cx.n(), cy.n(), n*w
	paralelo(0, oh, 2*w*h, func(oa, ob int) {
		fila, acc, sig := make([]uint64, n*ow), make([]uint64, n*ow), make([]uint64, n*ow)
		sumar := func(y int, p, ps int32) {
			if p == 0 && ps == 0 {
				return
			}
			clear(fila)
			cx.sumarFila(px[y*paso:(y+1)*paso], 0, n, fila)
			for i, v := range fila {
				acc[i] += v * uint64(p)
			}
			if ps > 0 {
				for i, v := range fila {
					sig[i] += v * uint64(ps)
				}
			}
		}
		oy, filas := oa, int64(0)
		volcar := func() {
			volcarSumas(img.px[4*oy*ow:4*(oy+1)*ow], acc, cx, filas, n)
			clear(acc)
			acc, sig = sig, acc
			oy, filas = oy+1, 0
		}
		y := sort.Search(h, func(y int) bool { return int(cy.de[y]) >= oa })
		if y > 0 && int(cy.de[y-1]) == oa-1 {
			// La última de la salida anterior también da a la primera de este trozo.
			p := cy.siguiente(y - 1)
			sumar(y-1, p, 0)
			filas = int64(p)
		}
		for ; y < h && int(cy.de[y]) < ob; y++ {
			for int(cy.de[y]) > oy {
				volcar()
				if y > 0 && int(cy.de[y-1]) == oy-1 {
					filas = int64(cy.siguiente(y - 1))
				}
			}
			sumar(y, cy.p[y], cy.siguiente(y))
			filas += int64(cy.p[y])
		}
		for oy < ob {
			volcar()
			if y > 0 && int(cy.de[y-1]) == oy-1 {
				filas = int64(cy.siguiente(y - 1))
			}
		}
	})
}
