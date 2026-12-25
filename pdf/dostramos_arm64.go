package pdf

import "unsafe"

const hayDosTramos = true

// dosTramosNEON avanza a la vez dos flujos, un tramo de cada uno por turno, n vueltas como mucho. Devuelve cuál se ha parado
// en algo que no encaja (1 o 2), o 0 si ninguno. Cuenta con bitsTramo = 11, bitsDist = 9 y sinCopia = 0x10080, y no mira
// los límites: por vuelta, cada flujo lee hasta 7 octetos (y mira 8) y escribe hasta 261 valores (y pisa 300).
//
//go:noescape
func dosTramosNEON(a, b *flujoTramos, n int) int

var (
	_ [bitsTramo - 11]int
	_ [11 - bitsTramo]int
	_ [bitsDist - 9]int
	_ [9 - bitsDist]int
	_ [sinCopia - 0x10080]int
	_ [0x10080 - sinCopia]int
	_ [48 - unsafe.Offsetof(flujoTramos{}.dist)]int
)
