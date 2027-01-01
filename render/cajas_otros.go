//go:build !arm64

package render

const hayCajasN = false

func sumarFilaN(suma, px *float32, n int, peso float32) {}

func sumarCajasN(o *float32, n int, suma *float32, c *ladoCajas) {}

func rgbAColorN(o *float32, b *byte, n int) {}

func grisAColorN(o *float32, b *byte, n int) {}
