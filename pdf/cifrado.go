package pdf

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"slices"
)

// Cifrado estándar de PDF (ISO 32000-2, 7.6) con la contraseña de usuario vacía: el documento se abre sin
// pedir nada. RC4 de 40 a 128 bits, AES-128 y AES-256.

type metodoCifrado uint8

const (
	cifNinguno metodoCifrado = iota
	cifRC4
	cifAES
	cifAES256
)

type cifrado struct {
	clave       []byte
	stm, str    metodoCifrado
	num         int // objeto del diccionario /Encrypt, que no va cifrado (0 si es directo)
	metaEnClaro bool
	filtroCF    map[Name]metodoCifrado
}

var rellenoClave = []byte("\x28\xBF\x4E\x5E\x4E\x75\x8A\x41\x64\x00\x4E\x56\xFF\xFA\x01\x08" +
	"\x2E\x2E\x00\xB6\xD0\x68\x3E\x80\x2F\x0C\xA9\xFE\x64\x53\x69\x7A")

var errContrasena = errors.New("documento cifrado: hace falta una contraseña")

// prepararCifrado lee /Encrypt del trailer, si lo hay, y calcula la clave del fichero.
func (d *Doc) prepararCifrado() error {
	c, err := d.leerCifrado()
	if err == errContrasena && c != nil && c.stm == 0 && c.str == 0 {
		return nil // solo van cifrados los ficheros adjuntos: lo demás se lee sin contraseña
	}
	if err == nil {
		d.cif = c
	}
	return err
}

func (d *Doc) leerCifrado() (*cifrado, error) {
	o := d.Trailer["Encrypt"]
	if o == nil {
		return nil, nil
	}
	e := d.Dic(o)
	if e == nil {
		return nil, nil
	}
	if f := d.Nombre(e["Filter"]); f != "" && f != "Standard" {
		return nil, errors.New("documento cifrado con un método no soportado: " + string(f))
	}
	c := &cifrado{filtroCF: map[Name]metodoCifrado{}}
	if r, ok := o.(Ref); ok {
		c.num = r.N
	}
	V, _ := Int(d.Resolver(e["V"]))
	R, _ := Int(d.Resolver(e["R"]))
	if V < 1 || V > 5 || R == 5 || R == 6 { // falta o no cuadra: la que toca a su revisión
		V = map[int]int{2: 1, 3: 2, 4: 4, 5: 5, 6: 5}[R]
	}
	if R == 0 { // y al revés
		R = map[int]int{1: 2, 2: 3, 3: 3, 4: 4, 5: 6}[V]
	}
	bits, _ := Int(d.Resolver(e["Length"]))
	if bits < 40 {
		if bits *= 8; bits < 40 || bits > 128 { // hay quien la da en octetos
			bits = 40
		}
	}
	meta := true
	if b, ok := d.Resolver(e["EncryptMetadata"]).(bool); ok {
		meta = b
	}
	c.metaEnClaro = !meta
	switch V {
	case 1:
		bits = 40
		c.stm, c.str = cifRC4, cifRC4
	case 2, 3:
		c.stm, c.str = cifRC4, cifRC4
	case 4, 5:
		if V == 4 {
			bits = 128
		}
		for n, v := range d.Dic(e["CF"]) {
			switch d.Nombre(d.Dic(v)["CFM"]) {
			case "V2":
				c.filtroCF[n] = cifRC4
			case "AESV2", "AESV3": // cuál de los dos es lo dice el largo de la clave, que depende de V
				c.filtroCF[n] = cifAES
				if V == 5 {
					c.filtroCF[n] = cifAES256
				}
			}
		}
		// Sin el filtro, o con /Identity, no se cifra.
		c.stm, c.str = c.filtroCF[d.Nombre(e["StmF"])], c.filtroCF[d.Nombre(e["StrF"])]
	default:
		return nil, errors.New("documento cifrado con una versión no soportada")
	}
	texto := func(k Name) []byte { s, _ := d.Resolver(e[k]).(String); return []byte(s) }
	O, U := texto("O"), texto("U")
	if V == 5 {
		if len(U) < 48 {
			return nil, errors.New("diccionario /Encrypt inválido")
		}
		// La contraseña vacía puede ser la del usuario o la del propietario, que se resume junto con /U.
		cl, sal, de := texto("UE"), U, []byte(nil)
		if !bytes.Equal(resumen256(nil, U[32:40], nil, R), U[:32]) {
			cl, sal, de = texto("OE"), O, U[:48]
			if len(O) < 48 || !bytes.Equal(resumen256(nil, O[32:40], de, R), O[:32]) {
				return c, errContrasena
			}
		}
		if len(cl) < 32 {
			return nil, errors.New("diccionario /Encrypt inválido")
		}
		b, err := aes.NewCipher(resumen256(nil, sal[40:48], de, R))
		if err != nil {
			return nil, err
		}
		c.clave = make([]byte, 32)
		cipher.NewCBCDecrypter(b, make([]byte, 16)).CryptBlocks(c.clave, cl[:32])
		return c, nil
	}
	if len(O) < 32 {
		return nil, errors.New("diccionario /Encrypt inválido")
	}
	largos := []int{min(bits/8, 16), 16, 5}
	if R < 3 {
		largos = []int{5}
	}
	P, _ := d.Num(e["P"])
	var id []byte
	if a := d.Arr(d.Trailer["ID"]); len(a) > 0 {
		s, _ := d.Resolver(a[0]).(String)
		id = []byte(s)
	}
	for i, n := range largos { // si el /Length miente, el /U dirá cuál es el bueno
		if i > 0 && n == largos[0] {
			continue
		}
		// La contraseña vacía puede ser la del usuario o la del propietario, con la que se saca de /O la del usuario.
		for _, usuario := range [][]byte{rellenoClave, usuarioDeO(O[:32], n, R)} {
			h := md5.New()
			h.Write(usuario)
			h.Write(O[:32])
			var p4 [4]byte
			binary.LittleEndian.PutUint32(p4[:], uint32(int64(P)))
			h.Write(p4[:])
			h.Write(id)
			if R >= 4 && !meta {
				h.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF})
			}
			k := h.Sum(nil)
			if R >= 3 {
				for range 50 {
					s := md5.Sum(k[:n])
					copy(k, s[:])
				}
			}
			c.clave = k[:n]
			if c.claveBuena(U, id, R) {
				return c, nil
			}
		}
	}
	return c, errContrasena
}

// usuarioDeO saca de /O la contraseña del usuario, ya rellena, con la del propietario vacía (algoritmo 7).
func usuarioDeO(O []byte, n, R int) []byte {
	s := md5.Sum(rellenoClave)
	if R < 3 {
		return rc4De(s[:n], O)
	}
	for range 50 {
		s = md5.Sum(s[:n])
	}
	for i := 19; i >= 0; i-- {
		k := make([]byte, n)
		for j := range k {
			k[j] = s[j] ^ byte(i)
		}
		O = rc4De(k, O)
	}
	return O
}

// claveBuena comprueba la clave contra /U (algoritmos 4 y 5).
func (c *cifrado) claveBuena(U, id []byte, R int) bool {
	if R < 3 {
		return len(U) >= 32 && bytes.Equal(rc4De(c.clave, rellenoClave), U[:32])
	}
	if len(U) < 16 {
		return false
	}
	s := md5.Sum(append(append([]byte{}, rellenoClave...), id...))
	x := s[:]
	for i := range 20 {
		k := make([]byte, len(c.clave))
		for j := range k {
			k[j] = c.clave[j] ^ byte(i)
		}
		x = rc4De(k, x)
	}
	return bytes.Equal(x, U[:16])
}

func rc4De(k, b []byte) []byte {
	out := make([]byte, len(b))
	if c, err := rc4.NewCipher(k); err == nil {
		c.XORKeyStream(out, b)
	}
	return out
}

// resumen256: SHA-256 de la contraseña y la sal (R 5) o el algoritmo 2.B (R 6). de es el /U con que se resume la
// contraseña del propietario; con la del usuario no hay.
func resumen256(clave, sal, de []byte, R int) []byte {
	s := sha256.Sum256(slices.Concat(clave, sal, de))
	k := s[:]
	if R < 6 {
		return k
	}
	for i := 0; ; i++ {
		k1 := bytes.Repeat(slices.Concat(clave, k, de), 64)
		b, err := aes.NewCipher(k[:16])
		if err != nil {
			return k
		}
		cipher.NewCBCEncrypter(b, append([]byte{}, k[16:32]...)).CryptBlocks(k1, k1)
		m := 0
		for _, v := range k1[:16] {
			m += int(v)
		}
		switch m % 3 {
		case 0:
			t := sha256.Sum256(k1)
			k = t[:]
		case 1:
			t := sha512.Sum384(k1)
			k = t[:]
		default:
			t := sha512.Sum512(k1)
			k = t[:]
		}
		if i >= 63 && int(k1[len(k1)-1]) <= i-31 {
			return k[:32]
		}
	}
}

// bytes descifra b, del objeto n g, con el método m.
func (c *cifrado) bytes(b []byte, n, g int, m metodoCifrado) []byte {
	if m == cifNinguno {
		return b
	}
	k := c.clave
	if m != cifAES256 {
		k = append(append(make([]byte, 0, len(k)+9), k...), byte(n), byte(n>>8), byte(n>>16), byte(g), byte(g>>8))
		if m == cifAES {
			k = append(k, "sAlT"...)
		}
		s := md5.Sum(k)
		k = s[:min(len(c.clave)+5, 16)]
	}
	if m == cifRC4 {
		return rc4De(k, b)
	}
	// AES en CBC: 16 bytes de vector inicial, y relleno PKCS#5 al final.
	if len(b) < 32 {
		return nil
	}
	ini, b := b[:16], b[16:len(b)-len(b)%16]
	bl, err := aes.NewCipher(k)
	if err != nil {
		return nil
	}
	out := make([]byte, len(b))
	cipher.NewCBCDecrypter(bl, ini).CryptBlocks(out, b)
	if r := int(out[len(out)-1]); r >= 1 && r <= 16 {
		out = out[:len(out)-r]
	}
	return out
}

// objeto descifra las cadenas y el stream del objeto o, que es el n g.
func (c *cifrado) objeto(o any, n, g int) any {
	switch v := o.(type) {
	case String:
		return String(c.bytes([]byte(v), n, g, c.str))
	case Array:
		for i := range v {
			v[i] = c.objeto(v[i], n, g)
		}
	case Dict:
		for k := range v {
			v[k] = c.objeto(v[k], n, g)
		}
	case *Stream:
		t, _ := v.Dict["Type"].(Name)
		if t == "XRef" {
			return v
		}
		c.objeto(v.Dict, n, g)
		m := c.stm
		if t == "Metadata" && c.metaEnClaro {
			m = cifNinguno
		}
		// Un filtro /Crypt propio manda sobre el del documento.
		f, prm := v.Dict["Filter"], v.Dict["DecodeParms"]
		if a, ok := f.(Array); ok && len(a) > 0 {
			f = a[0]
			if p, ok := prm.(Array); ok && len(p) > 0 {
				prm = p[0]
			}
		}
		if f == Name("Crypt") {
			p, _ := prm.(Dict)
			nm, _ := p["Name"].(Name)
			m = c.filtroCF[nm]
		}
		v.Raw = c.bytes(v.Raw, n, g, m)
	}
	return o
}
