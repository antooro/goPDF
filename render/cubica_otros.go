//go:build !arm64

package render

const hayCubicaN = false

func cubicaN(px *float32, paso int, cu, cv, s *[4]float32) {}
