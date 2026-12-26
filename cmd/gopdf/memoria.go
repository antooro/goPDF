package main

import (
	"os"
	"runtime/debug"
	"strconv"

	"gopdf/render"
)

// memoriaDeSobra: con esto o más, se gasta lo que haga falta para ir deprisa.
const memoriaDeSobra = 8 << 30

// ajustarMemoria reparte la que hay. En un aparato pequeño se recoge la basura antes y se guarda menos para reutilizar.
func ajustarMemoria() (sobras int64) {
	hay := memoriaTotal()
	if v, err := strconv.Atoi(os.Getenv("GOPDF_RAM_MB")); err == nil && v > 0 {
		hay = int64(v) << 20
	}
	if hay <= 0 || hay >= memoriaDeSobra {
		debug.SetMemoryLimit(int64(16) << 30)
		return sobrasMinimas
	}
	debug.SetMemoryLimit(hay / 2) // lo demás es del sistema, del propio fichero y de otros programas
	render.AjustarMemoria(hay)
	return max(8<<20, min(sobrasMinimas, hay/32))
}
