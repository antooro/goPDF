package render

const hayCajasN = true

//go:noescape
func sumarFilaN(suma, px *float32, n int, peso float32)

//go:noescape
func sumarCajasN(o *float32, n int, suma *float32, c *ladoCajas)

//go:noescape
func rgbAColorN(o *float32, b *byte, n int)

//go:noescape
func grisAColorN(o *float32, b *byte, n int)
