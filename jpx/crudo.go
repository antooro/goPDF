package jpx

// crudo lee bits tal cual; detrás de un 0xFF solo van siete.
type crudo struct {
	d  []byte
	p  int
	b  uint32
	ct uint32
}

func (r *crudo) iniciar(d []byte) { *r = crudo{d: d} }

func (r *crudo) bit() uint32 {
	if r.ct == 0 {
		r.ct = 8
		if r.b == 0xFF {
			r.ct = 7
		}
		r.b = 0xFF
		if r.p < len(r.d) {
			r.b = uint32(r.d[r.p])
			r.p++
		}
	}
	r.ct--
	return r.b >> r.ct & 1
}
