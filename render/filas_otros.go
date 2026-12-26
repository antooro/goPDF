//go:build !arm64

package render

const hayFilasN = false

func componerFilaN(d, src, cv *float32, n int, alfa float32) {}

func haciaN(d, s *float32, n int, a float32) {}

func componerPremulN(d, s *float32, n int) {}

func sumarIgualN(d *float32, v *[4]float32, n int) {}
