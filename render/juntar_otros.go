//go:build !arm64

package render

const hayJuntarN = false

func juntarTintasN(a, b *float32, n int, t *tablaJuntar, srgb *float32) {}

func componerOpacoN(d, s, mk *float32, n int, alfa float32) {}
