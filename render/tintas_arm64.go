package render

const hayTintasN = true

//go:noescape
func fundirTintasN(rgb *byte, cmyk *byte, n int, t *tablasTintas, luz *[pasosLuz + 1]byte)
