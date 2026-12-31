package render

import "encoding/binary"

// Lector de CFF2 (OpenType 1.9, tabla "CFF2"): los contornos de las fuentes OpenType variables. La norma del PDF solo habla de
// "CFF ", pero hay programas que las meten tal cual. Se ve la fuente sin variar, que es la que da el fichero. Es una CFF sin
// nombres ni codificación (eso va en cmap), sin anchos (en hmtx) y con los INDEX más grandes.

// leerCFF2 lee la tabla CFF2 de una OpenType.
func leerCFF2(t tablasTT) (*programaFuente, error) {
	b := t["CFF2"]
	be := binary.BigEndian
	if len(b) < 5 || b[0] != 2 {
		return nil, errCFF
	}
	ini, largo := int(b[2]), int(be.Uint16(b[3:]))
	if ini+largo > len(b) {
		return nil, errCFF
	}
	top := dicCFF(b[ini : ini+largo])
	gsubrs, _, err := indice2(b, ini+largo)
	if err != nil {
		return nil, err
	}
	upem := 1000.0
	if h := t["head"]; len(h) >= 20 {
		upem = float64(max(be.Uint16(h[18:]), 1))
	}
	p := &programaFuente{cff2: true, gsubrs: gsubrs, nombres: map[string]int{}, matriz: Matriz{1 / upem, 0, 0, 1 / upem, 0, 0}}
	if v := top[1207]; len(v) == 6 {
		p.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
	}
	if p.cs, _, err = indice2(b, entero(top, 17, 0, -1)); err != nil || len(p.cs) == 0 {
		return nil, errCFF
	}
	p.variaciones = regionesCFF2(b, entero(top, 24, 0, -1))
	fds, _, err := indice2(b, entero(top, 1236, 0, -1))
	if err != nil || len(fds) == 0 {
		return nil, errCFF
	}
	for _, f := range fds[:min(len(fds), 256)] {
		var subrs [][]byte
		juego := 0
		if v := dicCFF(f)[18]; len(v) >= 2 {
			if tam, off := int(v[0]), int(v[1]); tam >= 0 && off >= 0 && off+tam <= len(b) {
				priv := dicCFF(b[off : off+tam])
				juego = entero(priv, 22, 0, 0)
				if s := priv[19]; len(s) > 0 {
					subrs, _, _ = indice2(b, off+int(s[0]))
				}
			}
		}
		n := 0
		if juego >= 0 && juego < len(p.variaciones) {
			n = p.variaciones[juego]
		}
		p.fdMat, p.fdSubrs, p.regiones = append(p.fdMat, p.matriz), append(p.fdSubrs, subrs), append(p.regiones, n)
	}
	p.fdSel = selectorFD(b, entero(top, 1237, 0, -1), len(p.cs))
	if h, m := t["hhea"], t["hmtx"]; len(h) >= 36 {
		n := min(int(be.Uint16(h[34:])), len(m)/4)
		for g := range p.cs {
			if n > 0 {
				p.anchos2 = append(p.anchos2, float64(be.Uint16(m[4*min(g, n-1):])))
			}
		}
	}
	return p, nil
}

// regionesCFF2 lee del almacén de variaciones en off cuántas regiones tiene cada juego.
func regionesCFF2(b []byte, off int) (r []int) {
	be := binary.BigEndian
	if off < 0 || off+2+8 > len(b) {
		return nil
	}
	a := b[off+2:] // delante va lo que mide
	for k := range int(be.Uint16(a[6:])) {
		if 8+4*k+4 > len(a) {
			break
		}
		n := 0
		if o := uint64(be.Uint32(a[8+4*k:])); o+6 <= uint64(len(a)) {
			n = int(be.Uint16(a[o+4:]))
		}
		r = append(r, n)
	}
	return r
}
