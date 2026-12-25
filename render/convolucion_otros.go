//go:build !arm64

package render

func convolucionar(o, src []float32, base int, tomas []toma) {
	convolucionarGo(o, src, base, tomas)
}
