package render

import (
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
)

// Lector de CFF (Compact Font Format, Adobe TN 5176): el programa de fuente de FontFile3 /Type1C y
// /CIDFontType0C.

var errCFF = errors.New("cff: programa no válido")

// indiceCFF lee un INDEX en b[off:]; devuelve sus elementos y dónde acaba.
func indiceCFF(b []byte, off int) ([][]byte, int, error) {
	if off < 0 || off+2 > len(b) {
		return nil, 0, errCFF
	}
	return indiceDe(b, off+2, int(b[off])<<8|int(b[off+1]))
}

// indice2 lee uno de CFF2: el número de elementos va en cuatro octetos.
func indice2(b []byte, off int) ([][]byte, int, error) {
	if off < 0 || off+4 > len(b) {
		return nil, 0, errCFF
	}
	return indiceDe(b, off+4, int(binary.BigEndian.Uint32(b[off:])))
}

// indiceDe lee lo que sigue al número de elementos n de un INDEX.
func indiceDe(b []byte, off, n int) ([][]byte, int, error) {
	if n == 0 {
		return nil, off, nil
	}
	if off+1 > len(b) || n >= len(b) {
		return nil, 0, errCFF
	}
	tam := int(b[off])
	if tam < 1 || tam > 4 {
		return nil, 0, errCFF
	}
	tabla := off + 1
	datos := tabla + (n+1)*tam - 1 // los desplazamientos empiezan en 1
	if datos >= len(b)+1 || tabla+(n+1)*tam > len(b) {
		return nil, 0, errCFF
	}
	leer := func(k int) int {
		v := 0
		for j := 0; j < tam; j++ {
			v = v<<8 | int(b[tabla+k*tam+j])
		}
		return v
	}
	out := make([][]byte, n)
	ant := leer(0)
	for k := 0; k < n; k++ {
		sig := leer(k + 1)
		if ant < 1 || sig < ant || datos+sig > len(b) {
			return nil, 0, errCFF
		}
		out[k] = b[datos+ant : datos+sig]
		ant = sig
	}
	return out, datos + ant, nil
}

// dicCFF lee un DICT: operador (12 x se guarda como 1200+x) -> operandos.
func dicCFF(b []byte) map[int][]float64 {
	d := map[int][]float64{}
	var ops []float64
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == 28:
			if i+2 >= len(b) {
				return d
			}
			ops = append(ops, float64(int16(uint16(b[i+1])<<8|uint16(b[i+2]))))
			i += 3
		case c == 29:
			if i+4 >= len(b) {
				return d
			}
			ops = append(ops, float64(int32(uint32(b[i+1])<<24|uint32(b[i+2])<<16|uint32(b[i+3])<<8|uint32(b[i+4]))))
			i += 5
		case c == 30:
			var sb strings.Builder
			i++
		real:
			for ; i < len(b); i++ {
				for _, nib := range [2]byte{b[i] >> 4, b[i] & 15} {
					switch {
					case nib <= 9:
						sb.WriteByte('0' + nib)
					case nib == 0xa:
						sb.WriteByte('.')
					case nib == 0xb:
						sb.WriteByte('E')
					case nib == 0xc:
						sb.WriteString("E-")
					case nib == 0xe:
						sb.WriteByte('-')
					case nib == 0xf:
						i++
						break real
					}
				}
			}
			v, _ := strconv.ParseFloat(sb.String(), 64)
			ops = append(ops, v)
		case c >= 32 && c <= 246:
			ops = append(ops, float64(int(c)-139))
			i++
		case c >= 247 && c <= 250:
			if i+1 >= len(b) {
				return d
			}
			ops = append(ops, float64((int(c)-247)*256+int(b[i+1])+108))
			i += 2
		case c >= 251 && c <= 254:
			if i+1 >= len(b) {
				return d
			}
			ops = append(ops, float64(-(int(c)-251)*256-int(b[i+1])-108))
			i += 2
		case c <= 21 || c == 22 || c == 24: // las dos últimas, solo en CFF2
			op := int(c)
			i++
			if c == 12 {
				if i >= len(b) {
					return d
				}
				op = 1200 + int(b[i])
				i++
			}
			d[op] = ops
			ops = nil
		default:
			i++
		}
	}
	return d
}

func entero(d map[int][]float64, op, k int, def int) int {
	if v := d[op]; k < len(v) {
		return int(v[k])
	}
	return def
}

// privadoCFF lee un Private DICT (tamaño y desplazamiento en el Top DICT o en un FD): anchos y subrutinas.
func privadoCFF(b []byte, d map[int][]float64) (defW, nomW float64, subrs [][]byte) {
	v := d[18]
	if len(v) < 2 {
		return
	}
	tam, off := int(v[0]), int(v[1])
	if tam < 0 || off < 0 || off+tam > len(b) {
		return
	}
	p := dicCFF(b[off : off+tam])
	if w := p[20]; len(w) > 0 {
		defW = w[0]
	}
	if w := p[21]; len(w) > 0 {
		nomW = w[0]
	}
	if s := p[19]; len(s) > 0 {
		subrs, _, _ = indiceCFF(b, off+int(s[0]))
	}
	return
}

func leerCFF(b []byte) (*programaFuente, error) { return leerCFFde(b, 0) }

// leerCFFde lee una CFF que va dentro de una OpenType de upem unidades por em: es la escala si la CFF no trae FontMatrix.
func leerCFFde(b []byte, upem int) (*programaFuente, error) {
	if len(b) < 4 || b[0] != 1 {
		return nil, errCFF
	}
	_, off, err := indiceCFF(b, int(b[2])) // nombres
	if err != nil {
		return nil, err
	}
	tops, off, err := indiceCFF(b, off)
	if err != nil || len(tops) == 0 {
		return nil, errCFF
	}
	cadenas, off, err := indiceCFF(b, off)
	if err != nil {
		return nil, err
	}
	gsubrs, _, err := indiceCFF(b, off)
	if err != nil {
		return nil, err
	}
	top := dicCFF(tops[0])
	p := &programaFuente{gsubrs: gsubrs, nombres: map[string]int{}, matriz: Matriz{0.001, 0, 0, 0.001, 0, 0}}
	if upem > 0 {
		p.matriz[0], p.matriz[3] = 1/float64(upem), 1/float64(upem)
	}
	if v := top[1207]; len(v) == 6 {
		p.matriz = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
	}
	if entero(top, 1206, 0, 2) == 1 {
		p.tipo1 = true
		p.lenIV = -1
	}
	cs, _, err := indiceCFF(b, entero(top, 17, 0, -1))
	if err != nil || len(cs) == 0 {
		return nil, errCFF
	}
	p.cs = cs
	ng := len(cs)
	nombre := func(sid int) string {
		std := cadenasCFF()
		switch {
		case sid < len(std):
			return std[sid]
		case sid-len(std) < len(cadenas):
			return string(cadenas[sid-len(std)])
		}
		return ""
	}
	// charset: el SID (o el CID) de cada glifo.
	sids := make([]int, ng)
	switch cso := entero(top, 15, 0, 0); {
	case cso == 0: // ISOAdobe
		for g := range sids {
			if g <= 228 {
				sids[g] = g
			}
		}
	case cso == 1: // Expert
		for g := 1; g < ng && g <= len(charsetExperto); g++ {
			sids[g] = int(charsetExperto[g-1])
		}
	case cso == 2: // ExpertSubset
		for g := 1; g < ng && g <= len(charsetExpertoParte); g++ {
			sids[g] = int(charsetExpertoParte[g-1])
		}
	case cso > 2 && cso < len(b):
		formato := b[cso]
		i := cso + 1
		g := 1
		switch formato {
		case 0:
			for ; g < ng && i+1 < len(b); g++ {
				sids[g] = int(b[i])<<8 | int(b[i+1])
				i += 2
			}
		case 1, 2:
			for g < ng && i+2 < len(b) {
				primero := int(b[i])<<8 | int(b[i+1])
				quedan := int(b[i+2])
				i += 3
				if formato == 2 {
					if i >= len(b) {
						break
					}
					quedan = quedan<<8 | int(b[i])
					i++
				}
				for k := 0; k <= quedan && g < ng; k++ {
					sids[g] = primero + k
					g++
				}
			}
		}
	}
	if top[1230] != nil { // ROS: CFF con CID
		p.esCID = true
		p.cidGid = make(map[int]int, ng)
		for g := ng - 1; g >= 0; g-- {
			p.cidGid[sids[g]] = g
		}
		fds, _, err := indiceCFF(b, entero(top, 1236, 0, -1))
		if err != nil || len(fds) == 0 {
			return nil, errCFF
		}
		if len(fds) > 256 {
			fds = fds[:256]
		}
		for _, f := range fds {
			df := dicCFF(f)
			dw, nw, subrs := privadoCFF(b, df)
			// La matriz puede ir en cada FD, en el Top o repartida entre los dos.
			m := Identidad
			if v := df[1207]; len(v) == 6 {
				m = Matriz{v[0], v[1], v[2], v[3], v[4], v[5]}
				if len(top[1207]) == 6 {
					m = m.Mul(p.matriz)
				}
			} else {
				m = p.matriz
			}
			p.fdMat = append(p.fdMat, m)
			p.defW = append(p.defW, dw)
			p.nomW = append(p.nomW, nw)
			p.fdSubrs = append(p.fdSubrs, subrs)
		}
		p.fdSel = selectorFD(b, entero(top, 1237, 0, -1), ng)
		return p, nil
	}
	dw, nw, subrs := privadoCFF(b, top)
	p.defW, p.nomW, p.subrs = []float64{dw}, []float64{nw}, subrs
	for g := ng - 1; g >= 0; g-- {
		if n := nombre(sids[g]); n != "" {
			p.nombres[n] = g
		}
	}
	// Codificación propia.
	switch eo := entero(top, 16, 0, 0); {
	case eo == 0:
		for c := 0; c < 256; c++ {
			p.codif[c] = nombreEstandar(c)
		}
	case eo == 1:
		for c, sid := range codificacionExperta() {
			p.codif[c] = nombre(sid)
		}
	case eo > 1 && eo < len(b):
		formato := b[eo]
		i := eo + 1
		switch formato & 0x7f {
		case 0:
			if i < len(b) {
				n := int(b[i])
				i++
				for g := 1; g <= n && i < len(b); g++ {
					if g < ng {
						p.codif[b[i]] = nombre(sids[g])
					}
					i++
				}
			}
		case 1:
			if i < len(b) {
				nr := int(b[i])
				i++
				g := 1
				for r := 0; r < nr && i+1 < len(b); r++ {
					c, quedan := int(b[i]), int(b[i+1])
					i += 2
					for k := 0; k <= quedan && c+k < 256; k++ {
						if g < ng {
							p.codif[c+k] = nombre(sids[g])
						}
						g++
					}
				}
			}
		}
		if formato&0x80 != 0 && i < len(b) {
			n := int(b[i])
			i++
			for k := 0; k < n && i+2 < len(b); k++ {
				p.codif[b[i]] = nombre(int(b[i+1])<<8 | int(b[i+2]))
				i += 3
			}
		}
	}
	return p, nil
}

// selectorFD lee el FDSelect en so: el FD de cada uno de los ng glifos.
func selectorFD(b []byte, so, ng int) []uint8 {
	sel := make([]uint8, ng)
	if so < 0 || so >= len(b) {
		return sel
	}
	be := binary.BigEndian
	poner := func(ini, fin, fd int) {
		for g := max(ini, 0); g < fin && g < ng; g++ {
			sel[g] = uint8(fd)
		}
	}
	switch b[so] {
	case 0:
		copy(sel, b[so+1:])
	case 3:
		if so+3 <= len(b) {
			nr := int(be.Uint16(b[so+1:]))
			for i := so + 3; nr > 0 && i+5 <= len(b); nr, i = nr-1, i+3 {
				poner(int(be.Uint16(b[i:])), int(be.Uint16(b[i+3:])), int(b[i+2]))
			}
		}
	case 4: // CFF2
		if so+5 <= len(b) {
			nr := int(be.Uint32(b[so+1:]))
			for i := so + 5; nr > 0 && i+10 <= len(b); nr, i = nr-1, i+6 {
				poner(int(be.Uint32(b[i:])), int(be.Uint32(b[i+6:])), int(be.Uint16(b[i+4:])))
			}
		}
	}
	return sel
}
