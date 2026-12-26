//go:build !darwin

package render

func memoriaPartida(int) []byte { return nil }
func soltarPartida([]byte)      {}
