//go:build !arm64

package render

const hayTintasN = false

func fundirTintasN(rgb *byte, cmyk *byte, n int, t *tablasTintas, luz *[pasosLuz + 1]byte) {}
