package pdf

// FinFlate dice dónde acaba el flujo zlib que empieza en datos[0] (después de su suma de comprobación), o -1 si está mal o si
// da más de tope octetos.
func FinFlate(datos []byte, tope int) int {
	if len(datos) < 2 || datos[0]&0x0F != 8 || (uint16(datos[0])<<8|uint16(datos[1]))%31 != 0 {
		return -1
	}
	e := poolInf.Get().(*estadoInf)
	defer func() { e.f.l.b = nil; poolInf.Put(e) }()
	f := &e.f
	const entrega = 1 << 20
	f.empezar(datos, 16)
	f.tope = entrega
	if e.fin == nil {
		e.fin = make([]byte, 0, 64<<10)
	}
	out := e.fin[:0]
	defer func() { e.fin = out[:0] }()
	dado := 0
	for {
		tipo, ultimo, err := f.cabecera()
		if err != nil {
			return -1
		}
		out, err = bloque(f, tipo, out, 0, true)
		for {
			if len(out) >= entrega {
				n := len(out) - ventana
				copy(out, out[n:])
				out, dado = out[:ventana], dado+n
			}
			if dado+len(out) > tope || err != nil && err != errMucho {
				return -1
			}
			if err == nil {
				break
			}
			out, err = cuerpo(f, out, true)
		}
		if ultimo {
			return min(int((f.l.bitActual()+7)/8)+4, len(datos))
		}
	}
}
