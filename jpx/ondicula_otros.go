//go:build !arm64

package jpx

func bajas53(d, p, q []int32)               { bajas53Go(d, p, q) }
func altas53(d, p, q []int32)               { altas53Go(d, p, q) }
func elevar97(d, p, q []float32, c float32) { elevar97Go(d, p, q, c) }
func escalar97(d []float32, c float32)      { escalar97Go(d, c) }
