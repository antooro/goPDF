package render

//go:noescape
func cubicaN(px *float32, paso int, cu, cv, s *[4]float32)

const hayCubicaN = true

//go:noescape
func mezclarFilasN(o, a, b, c, d *float32, cv *[4]float32, n int)

//go:noescape
func filaCubicaN(o, fila *float32, desde *int32, pesos *[4]float32, n int, minimo float32)
