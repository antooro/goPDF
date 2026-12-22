package jpx

// Núcleos NEON (ondicula_arm64.s). Dan lo mismo, bit a bit, que los de Go: sin sumas fundidas.

//go:noescape
func bajas53N(d, p, q *int32, n int)

//go:noescape
func altas53N(d, p, q *int32, n int)

//go:noescape
func elevar97N(d, p, q *float32, n int, c float32)

//go:noescape
func escalar97N(d *float32, n int, c float32)

func bajas53(d, p, q []int32) {
	if n := len(d); n > 0 {
		_, _ = p[n-1], q[n-1]
		bajas53N(&d[0], &p[0], &q[0], n)
	}
}

func altas53(d, p, q []int32) {
	if n := len(d); n > 0 {
		_, _ = p[n-1], q[n-1]
		altas53N(&d[0], &p[0], &q[0], n)
	}
}

func elevar97(d, p, q []float32, c float32) {
	if n := len(d); n > 0 {
		_, _ = p[n-1], q[n-1]
		elevar97N(&d[0], &p[0], &q[0], n, c)
	}
}

func escalar97(d []float32, c float32) {
	if n := len(d); n > 0 {
		escalar97N(&d[0], n, c)
	}
}
