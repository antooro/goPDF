package render

// toma es un sumando de una convolución: el píxel a dist bytes del propio, por peso.
type toma struct {
	dist int
	peso float32
}

// convolucionarGo escribe en o, de cuatro canales por píxel, la suma de las tomas alrededor de cada píxel, o cero
// si sale negativa. El que
// corresponde a o[0] está en src[base].
func convolucionarGo(o, src []float32, base int, tomas []toma) {
	for x := 0; x+4 <= len(o); x += 4 {
		var s [4]float32
		for _, t := range tomas {
			p := src[base+x+t.dist/4:][:4]
			s[0] += p[0] * t.peso
			s[1] += p[1] * t.peso
			s[2] += p[2] * t.peso
			s[3] += p[3] * t.peso
		}
		for c := range s {
			o[x+c] = max(0, s[c])
		}
	}
}
