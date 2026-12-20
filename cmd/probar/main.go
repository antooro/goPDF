package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"gopdf/pdf"
)

func main() {
	t0 := time.Now()
	d, err := pdf.Abrir(os.Args[1])
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	n := d.NumPaginas()
	fmt.Printf("abrir %.3fs paginas %d objetos %d\n", time.Since(t0).Seconds(), n, d.NumObjetos())
	for _, a := range os.Args[2:] {
		k, _ := strconv.Atoi(a)
		t1 := time.Now()
		p, err := d.Pagina(k)
		if err != nil {
			fmt.Println("pagina", k, err)
			continue
		}
		c, err := d.Contenido(p)
		fmt.Printf("pagina %d %.3fs mb=%v rot=%d uu=%g contenido=%d bytes err=%v\n", k, time.Since(t1).Seconds(), p.MediaBox, p.Rotate, p.UserUnit, len(c), err)
		if len(c) > 300 {
			c = c[:300]
		}
		fmt.Printf("  %q\n", c)
	}
}
