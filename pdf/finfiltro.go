package pdf

import (
	"bufio"
	"bytes"
	"compress/lzw"
	"io"
)

// FinFiltro dice dónde acaban los datos del filtro f que empiezan en datos[0], con su marca de fin, o -1 si no la tienen, si no se
// sabe o si dan más de tope octetos.
func FinFiltro(f Name, p Dict, datos []byte, tope int) int {
	if f == "FlateDecode" {
		return FinFlate(datos, tope)
	}
	if f == "ASCIIHexDecode" {
		// Lo que no son cifras no cuenta, así que acaba en el primer >.
		n := bytes.IndexByte(datos, '>') + 1
		if n == 0 {
			n = len(datos)
		}
		if n/2 <= tope {
			return n
		}
	}
	fuente := bytes.NewReader(datos)
	br := bufio.NewReaderSize(fuente, 512)
	var r io.Reader
	switch f {
	case "LZWDecode":
		if early, ok := Int(p["EarlyChange"]); ok && early == 0 {
			r = lzw.NewReader(br, lzw.MSB, 8)
		} else {
			l := &lzwReader{r: br}
			l.reiniciar()
			r = l
		}
	case "RunLengthDecode":
		r = &rlReader{r: br}
	case "ASCII85Decode":
		r = &a85Reader{r: br}
	case "ASCIIHexDecode":
		r = &hexReader{r: br}
	default:
		return -1
	}
	if n, err := io.Copy(io.Discard, io.LimitReader(r, int64(tope)+1)); err != nil || n > int64(tope) {
		return -1
	}
	k := len(datos) - fuente.Len() - br.Buffered()
	if f == "ASCII85Decode" && k < len(datos) && datos[k] == '>' {
		k++
	}
	return k
}
