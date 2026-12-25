//go:build !arm64

package pdf

const hayDosTramos = false

func dosTramosNEON(a, b *flujoTramos, n int) int { panic("sin dosTramosNEON") }
