package render

// Sumas de octetos con NEON (sumar_arm64.s).

//go:noescape
func sumarRGBN(p *byte, n int, acc *uint32)

//go:noescape
func sumarGrisN(p *byte, n int) uint32

// sumarRGB suma en acc los píxeles de tres octetos de p que puede de golpe y devuelve cuántos octetos ha gastado.
func sumarRGB(p []byte, acc *[3]uint32) int {
	n := len(p) / 48
	if n == 0 {
		return 0
	}
	sumarRGBN(&p[0], n, &acc[0])
	return n * 48
}

func sumarGris(p []byte) (suma uint32, gastados int) {
	n := len(p) / 32
	if n == 0 {
		return 0, 0
	}
	return sumarGrisN(&p[0], n), n * 32
}
