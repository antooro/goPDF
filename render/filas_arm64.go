package render

const hayFilasN = true

//go:noescape
func componerFilaN(d, src, cv *float32, n int, alfa float32)

//go:noescape
func haciaN(d, s *float32, n int, a float32)

//go:noescape
func componerPremulN(d, s *float32, n int)

//go:noescape
func sumarIgualN(d *float32, v *[4]float32, n int)
