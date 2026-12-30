package render

import (
	"encoding/binary"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"gopdf/pdf"
)

// cmapDeCodigos: una cmap con una sola subtabla, de formato 6, que da los glifos de los 256 códigos.
func cmapDeCodigos(plataforma, codif, primero uint16, glifo func(code int) int) []byte {
	be := binary.BigEndian
	b := be.AppendUint16(nil, 0)
	for _, v := range []uint16{1, plataforma, codif, 0, 12, 6, 10 + 512, 0, primero, 256} {
		b = be.AppendUint16(b, v)
	}
	for c := range 256 {
		b = be.AppendUint16(b, uint16(glifo(c)))
	}
	return b
}

func tipoTT(cmap []byte, marcas int, codif any) *Tipo { return tipoTTPost(cmap, marcas, codif, true) }

func tipoTTPost(cmap []byte, marcas int, codif any, nombres bool) *Tipo {
	t := leerTablasTT(goregular.TTF)
	if !nombres {
		t["post"] = append([]byte{0, 3, 0, 0}, make([]byte, 28)...)
	}
	t["cmap"] = cmap
	s := &pdf.Stream{Raw: montarTT(t, 0), Dict: pdf.Dict{}}
	fd := pdf.Dict{"Type": pdf.Name("Font"), "Subtype": pdf.Name("TrueType"), "BaseFont": pdf.Name("ABCDEF+Prueba"),
		"FontDescriptor": pdf.Dict{"Flags": marcas, "FontFile2": s}}
	if codif != nil {
		fd["Encoding"] = codif
	}
	return leerFuente(&pdf.Doc{}, fd)
}

func TestLetrasDeCadaCodigo(t *testing.T) {
	uni := leerCmapsTT(leerTablasTT(goregular.TTF)["cmap"])
	mac := func(c int) int { return uni.runa(rune(macRoman[c])) }
	win := func(c int) int { return uni.runa(rune(winAnsi[c])) }
	dif := pdf.Dict{"Differences": pdf.Array{65, pdf.Name("germandbls")}}
	for _, x := range []struct {
		que    string
		cmap   []byte
		marcas int
		codif  any
		code   int
		quiero rune
	}{
		// Los sitios 0xF6 y 0xDF de Mac Roman son ˆ y ﬂ; los de Unicode, ö y ß.
		{"solo Mac Roman, ö", cmapDeCodigos(1, 0, 0, mac), 32, pdf.Name("MacRomanEncoding"), 0x9A, 'ö'},
		{"solo Mac Roman, ß", cmapDeCodigos(1, 0, 0, mac), 32, pdf.Name("MacRomanEncoding"), 0xA7, 'ß'},
		{"solo Mac Roman, por WinAnsi", cmapDeCodigos(1, 0, 0, mac), 32, pdf.Name("WinAnsiEncoding"), 0xF6, 'ö'},
		{"Mac Roman con nombres, no simbólica", cmapDeCodigos(1, 0, 0, mac), 32, dif, 65, 'ß'},
		{"Mac Roman con nombres, simbólica", cmapDeCodigos(1, 0, 0, mac), 4, dif, 65, 'A'},
		{"símbolos con MacRomanEncoding, simbólica", cmapDeCodigos(3, 0, 0xF000, win), 4, pdf.Name("MacRomanEncoding"), 0xF6, 'ö'},
		{"símbolos sin /Encoding", cmapDeCodigos(3, 0, 0xF000, win), 32, nil, 0xB1, '±'},
		{"cmap sin subtablas: por el nombre", []byte{0, 0, 0, 0}, 32, pdf.Name("WinAnsiEncoding"), 'A', 'A'},
	} {
		f := tipoTT(x.cmap, x.marcas, x.codif)
		if hay, quiero := int(f.gid[x.code]), uni.runa(x.quiero); quiero == 0 || hay != quiero {
			t.Errorf("%s: el glifo %d, y el de %c es el %d", x.que, hay, x.quiero, quiero)
		}
	}
}

// Lo que se mira cuando faltan nombres, o cuando una fuente trae dos subtablas.
func TestLetrasSinMezclar(t *testing.T) {
	uni := leerCmapsTT(leerTablasTT(goregular.TTF)["cmap"])
	mac := func(c int) int { return uni.runa(rune(macRoman[c])) }
	win := func(c int) int {
		if winAnsi[c] == 0 {
			return 0
		}
		return uni.runa(rune(winAnsi[c]))
	}
	// Simbólica, solo Mac Roman y sin nombres: los códigos van directos aunque /Encoding diga WinAnsi.
	f := tipoTTPost(cmapDeCodigos(1, 0, 0, mac), 4, pdf.Name("WinAnsiEncoding"), false)
	for _, c := range []int{0x80, 0x9A, 0xE8} {
		if int(f.gid[c]) != mac(c) {
			t.Errorf("sin nombres, %#x: glifo %d, no %d", c, f.gid[c], mac(c))
		}
	}
	// Sin cmap ni /Encoding, con nombres: WinAnsi.
	f = tipoTT([]byte{0, 0, 0, 0}, 32, nil)
	for _, c := range []int{0x80, 0xE9, 0xF1} {
		if int(f.gid[c]) != win(c) {
			t.Errorf("solo nombres, %#x: glifo %d, no %d", c, f.gid[c], win(c))
		}
	}
	// Con cmap Unicode y sin /Encoding, también.
	f = tipoTT(leerTablasTT(goregular.TTF)["cmap"], 32, nil)
	for _, c := range []int{0x80, 0xE9, 0xF1} {
		if int(f.gid[c]) != win(c) {
			t.Errorf("sin /Encoding, %#x: glifo %d, no %d", c, f.gid[c], win(c))
		}
	}
	// El guion de 0xAD, en una fuente que solo trae Mac Roman.
	f = tipoTT(cmapDeCodigos(1, 0, 0, mac), 32, pdf.Name("WinAnsiEncoding"))
	if int(f.gid[0xAD]) != uni.runa('-') {
		t.Errorf("0xAD: glifo %d, no el del guion", f.gid[0xAD])
	}
	// Con la (1, 0) y la (3, 0), un código que no está en la (3, 0) no se busca en la otra.
	b := cmapDeCodigos(1, 0, 0, mac)
	s := leerCmapsTT(cmapDeCodigos(3, 0, 0xF000, win))
	s.mac = leerCmapsTT(b).mac // mandaSim ya está puesto
	if g := s.simbolo(0x81); g != 0 || mac(0x81) == 0 {
		t.Errorf("0x81 no está en la (3, 0), y sale el glifo %d", g)
	}
	if s.simbolo(0xE9) != win(0xE9) {
		t.Error("0xE9 no sale de la (3, 0)")
	}
}
