//go:build !arm64

package render

func sumarRGB(p []byte, acc *[3]uint32) int          { return 0 }
func sumarGris(p []byte) (suma uint32, gastados int) { return 0, 0 }
