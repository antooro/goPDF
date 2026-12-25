//go:build !arm64

package render

func (s *mapaSep) leerMapaRapido(b []byte, i, para int, t *fichas, finN, finX int) (_, _, _ int, sigue, hecho bool) {
	return i, finN, finX, false, false
}
