package render

// marcarSeparadores64 pone en out un bit por octeto de los n grupos de 64 que empiezan en p: 1 si es un blanco o un
// delimitador (lo que no es pdf.EsRegular). Una consulta por el medio octeto bajo y otra por el alto; el octeto es de
// una clase si coinciden.
//
//go:noescape
func marcarSeparadores64(p *byte, n int, out *uint64)

func marcarSeparadores(b []byte, out []uint64) {
	n := len(b) / 64
	if n > 0 {
		_ = out[n-1]
		marcarSeparadores64(&b[0], n, &out[0])
	}
	marcarResto(b[64*n:], out[n:])
}
