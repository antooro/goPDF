package main

import (
	"fmt"
	"os"
	"runtime/pprof"
	"time"

	"gopdf/pdf"
)

func main() {
	d, _ := pdf.Abrir(os.Args[1])
	p, _ := d.Pagina(1)
	for _, v := range d.Dic(p.Recursos["XObject"]) {
		s := d.Str(v)
		raw := s.Raw
		if len(os.Args) > 2 && os.Args[2] == "copia" {
			raw = append([]byte(nil), raw...)
		}
		if len(os.Args) > 3 {
			f, _ := os.Create(os.Args[3])
			pprof.StartCPUProfile(f)
			defer pprof.StopCPUProfile()
		}
		t := time.Now()
		n, err := pdf.InflarParalelo(raw, func(off int64, b []byte) {})
		fmt.Println(n, err, time.Since(t))
	}
}
