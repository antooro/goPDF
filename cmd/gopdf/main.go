// Adaptador de goPDF para pdf-arena: ADAPTADOR FICHERO.pdf LADO_PX PREFIJO PAGINA [PAGINA...]
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"time"

	"gopdf/pdf"
	"gopdf/render"
)

const version = "0.1.7"

// lastre no se usa ni se toca, así que no ocupa memoria. Cuenta para el recolector, que espera a que haya tanto como esto
// de sobras: una página corriente acaba antes de la primera recolección.
var lastre []byte

var salida = bufio.NewWriter(os.Stdout)

func evento(v map[string]any) {
	b, _ := json.Marshal(v)
	salida.Write(b)
	salida.WriteByte('\n')
	salida.Flush()
}

func main() {
	if len(os.Args) < 5 {
		fmt.Fprintf(os.Stderr, "uso: %s FICHERO LADO_PX PREFIJO PAGINA [PAGINA...]\n", os.Args[0])
		os.Exit(2)
	}
	gc := 100 // con más, el montón crece sin reutilizar memoria y cada página nueva cuesta fallos de página
	if v, err := strconv.Atoi(os.Getenv("GOPDF_GC")); err == nil {
		gc = v
	}
	debug.SetGCPercent(gc)
	debug.SetMemoryLimit(16 << 30)
	lastre = make([]byte, 128<<20)
	if ruta := os.Getenv("GOPDF_MEMPERFIL"); ruta != "" {
		defer func() {
			runtime.GC() // el perfil de memoria cuenta hasta la última recolección
			f, _ := os.Create(ruta)
			pprof.Lookup("allocs").WriteTo(f, 0)
			f.Close()
		}()
	}
	if ruta := os.Getenv("GOPDF_PERFIL"); ruta != "" {
		f, _ := os.Create(ruta)
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}
	if ruta := os.Getenv("GOPDF_TRAZA"); ruta != "" {
		f, _ := os.Create(ruta)
		trace.Start(f)
		defer trace.Stop()
	}
	fichero, prefijo := os.Args[1], os.Args[3]
	lado, _ := strconv.Atoi(os.Args[2])
	evento(map[string]any{"paso": "motor", "nombre": "goPDF", "version": version})

	t := time.Now()
	d, err := pdf.Abrir(fichero)
	if err != nil {
		evento(map[string]any{"paso": "abrir", "error": err.Error()})
		os.Exit(1)
	}
	n := d.NumPaginas()
	evento(map[string]any{"paso": "abrir", "s": time.Since(t).Seconds(), "paginas": n})

	c := render.NuevasCaches()
	for _, a := range os.Args[4:] {
		k, err := strconv.Atoi(a)
		if err != nil {
			continue
		}
		if os.Getenv("GOPDF_FRIO") != "" {
			c = render.NuevasCaches() // para medir: cada página como si fuera la primera
		}
		pagina(d, k, lado, prefijo, c)
	}
}

func pagina(d *pdf.Doc, k, lado int, prefijo string, c *render.Caches) {
	defer func() {
		if r := recover(); r != nil {
			if os.Getenv("GOPDF_PANICO") != "" {
				panic(r)
			}
			evento(map[string]any{"paso": "pagina", "n": k, "error": fmt.Sprint(r)})
		}
	}()
	t := time.Now()
	p, err := d.Pagina(k)
	if err != nil {
		evento(map[string]any{"paso": "pagina", "n": k, "error": err.Error()})
		return
	}
	if os.Getenv("GOPDF_TIEMPOS") != "" {
		fmt.Fprintln(os.Stderr, "buscar página:", time.Since(t))
	}
	w, h := render.TamPagina(p)
	wpx, hpx := render.Encajar(w, h, lado)
	rgb := render.DibujarPagina(d, p, wpx, hpx, c)
	s := time.Since(t).Seconds()
	f, err := os.Create(fmt.Sprintf("%s_p%d.ppm", prefijo, k))
	if err == nil {
		bw := bufio.NewWriterSize(f, 1<<20)
		fmt.Fprintf(bw, "P6\n%d %d\n255\n", wpx, hpx)
		bw.Write(rgb)
		bw.Flush()
		f.Close()
	}
	evento(map[string]any{"paso": "pagina", "n": k, "s": s, "pt": []float64{w, h}, "px": []int{wpx, hpx}})
}
