package render

const hayJuntarN = true

//go:noescape
func juntarTintasN(a, b *float32, n int, t *tablaJuntar, srgb *float32)

//go:noescape
func componerOpacoN(d, s, mk *float32, n int, alfa float32)
