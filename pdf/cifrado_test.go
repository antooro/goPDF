package pdf

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"testing"
)

// Un documento con contraseña de usuario y la del propietario vacía se abre (con RC4 y con AES-256).
func TestPropietarioVacio(t *testing.T) {
	usuario := append([]byte("secreta"), rellenoClave...)[:32]
	s := md5.Sum(rellenoClave)
	for range 50 {
		s = md5.Sum(s[:])
	}
	O := usuario
	for i := range 20 {
		k := make([]byte, 16)
		for j := range k {
			k[j] = s[j] ^ byte(i)
		}
		O = rc4De(k, O)
	}
	if got := usuarioDeO(O, 16, 3); !bytes.Equal(got, usuario) {
		t.Fatalf("de /O sale %q", got)
	}
	// /U como lo escribe quien cifra (algoritmo 5).
	id := []byte("0123456789abcdef")
	h := md5.Sum(append(append(append([]byte{}, usuario...), O...), append([]byte{0xFC, 0xFF, 0xFF, 0xFF}, id...)...))
	for range 50 {
		h = md5.Sum(h[:])
	}
	r := md5.Sum(append(append([]byte{}, rellenoClave...), id...))
	U := r[:]
	for i := range 20 {
		k := make([]byte, 16)
		for j := range k {
			k[j] = h[j] ^ byte(i)
		}
		U = rc4De(k, U)
	}
	U = append(U, make([]byte, 16)...)
	doc := func(e Dict) *Doc { return &Doc{Trailer: Dict{"Encrypt": e, "ID": Array{String(id), String(id)}}} }
	e := Dict{"Filter": Name("Standard"), "V": 2, "R": 3, "Length": 128, "P": -4, "O": String(O), "U": String(U)}
	c, err := doc(e).leerCifrado()
	if err != nil || !bytes.Equal(c.clave, h[:]) {
		t.Fatalf("RC4: %v", err)
	}
	e["O"] = String(bytes.Repeat([]byte{7}, 32))
	if _, err := doc(e).leerCifrado(); err != errContrasena {
		t.Fatalf("con otra contraseña de propietario: %v", err)
	}

	clave := bytes.Repeat([]byte{0x5A}, 32)
	u := append(resumen256([]byte("secreta"), []byte("salUsuar"), nil, 6), "salUsuarsalClave"...)
	o := append(resumen256(nil, []byte("salDuenn"), u, 6), "salDuennsalClav2"...)
	b, _ := aes.NewCipher(resumen256(nil, []byte("salClav2"), u, 6))
	oe := make([]byte, 32)
	cipher.NewCBCEncrypter(b, make([]byte, 16)).CryptBlocks(oe, clave)
	c, err = doc(Dict{"Filter": Name("Standard"), "V": 5, "R": 6, "O": String(o), "U": String(u), "OE": String(oe), "UE": String(make([]byte, 32))}).leerCifrado()
	if err != nil || !bytes.Equal(c.clave, clave) {
		t.Fatalf("AES-256: %v", err)
	}
}
