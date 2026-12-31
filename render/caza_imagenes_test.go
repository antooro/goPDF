package render

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"strings"
	"testing"
)

// pixelesJPEG: los píxeles de lo que da image/jpeg, para comparar.
func pixelesJPEG(im image.Image) ([]byte, int, int, int) {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	switch v := im.(type) {
	case *image.Gray:
		out := make([]byte, w*h)
		for y := 0; y < h; y++ {
			copy(out[y*w:], v.Pix[y*v.Stride:y*v.Stride+w])
		}
		return out, 1, w, h
	case *image.CMYK:
		out := make([]byte, 4*w*h)
		for y := 0; y < h; y++ {
			copy(out[4*y*w:], v.Pix[y*v.Stride:y*v.Stride+4*w])
		}
		return out, 4, w, h
	}
	out := make([]byte, 3*w*h)
	yc, _ := im.(*image.YCbCr)
	paralelo(0, h, 8*w*h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			fila := out[3*w*y : 3*w*(y+1)]
			if yc != nil {
				lum := yc.Y[yc.YOffset(b.Min.X, b.Min.Y+y):][:w]
				for x, l := range lum {
					c := yc.COffset(b.Min.X+x, b.Min.Y+y)
					fila[3*x], fila[3*x+1], fila[3*x+2] = color.YCbCrToRGB(l, yc.Cb[c], yc.Cr[c])
				}
				continue
			}
			for x := range w {
				r, g, bb, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
				fila[3*x], fila[3*x+1], fila[3*x+2] = byte(r>>8), byte(g>>8), byte(bb>>8)
			}
		}
	})
	return out, 3, w, h
}

// Una misma foto de 40 x 32 en variantes que image/jpeg no lee; todas menos las dos últimas guardan los mismos coeficientes.
var fotosRaras = map[string]string{
	"base":     "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk//2wBDAQ4ODhMREyYVFSZPNS01T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT0//wAARCAAgACgDASIAAhEBAxEB/8QAHwAAAQUBAQEBAQEAAAAAAAAAAAECAwQFBgcICQoL/8QAtRAAAgEDAwIEAwUFBAQAAAF9AQIDAAQRBRIhMUEGE1FhByJxFDKBkaEII0KxwRVS0fAkM2JyggkKFhcYGRolJicoKSo0NTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXGx8jJytLT1NXW19jZ2uHi4+Tl5ufo6erx8vP09fb3+Pn6/8QAHwEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoL/8QAtREAAgECBAQDBAcFBAQAAQJ3AAECAxEEBSExBhJBUQdhcRMiMoEIFEKRobHBCSMzUvAVYnLRChYkNOEl8RcYGRomJygpKjU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6goOEhYaHiImKkpOUlZaXmJmaoqOkpaanqKmqsrO0tba3uLm6wsPExcbHyMnK0tPU1dbX2Nna4uPk5ebn6Onq8vP09fb3+Pn6/9oADAMBAAIRAxEAPwDkI7b2q1Hb+1XktvarlrZhiSRwtfaVsVynLhK7k0kZ0dv7VM0BER2qSfQCr8lvjoMVJaxlgQRyteZisT7SnKDejTX3nu4XGKFRIxvImPSKT/vk0V0yQe1FfLvCUU/iZ9HHH3V7FVLb2qzDCUbIFcB/aN//AM/tz/39b/GvVEt/avXq43nTZ+WSpzwjjd7lA2+/tipYbUIuAPrWglv7VMlv7V4eJx1tLnqYaum+Z7lJIPaitRIPaivDqZj7257tOv7p/9k=",
	"arit":     "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk//2wBDAQ4ODhMREyYVFSZPNS01T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT0//yQARCAAgACgDASIAAhEBAxEB/8wACgAQEAUBEBEF/9oADAMBAAIRAxEAPwD/AHFK4PhSe8FTPLd18H9RQKqPIJr2Qx19HpxhubkVxIpr/wAxjLKOKUmpo9tu2d66MjCrBSsyMklQVItgBQ4z39uyngCnqkfuW36ZKWumEIL4jfpSaCEXTE7Fe2Y7MSx4SL6QID0pZNGvDiYWyELn+nR9oPrYaEycgQIpGCGrmRLU4Zmbr3B15bWELSOk0XjJ6ntRb7nA1js0fifajMNpNOHcxtDPFoTh65QPo1aSKI2R8xW+7G6YVJ9A/9k=",
	"aritProg": "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk//2wBDAQ4ODhMREyYVFSZPNS01T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT0//ygARCAAgACgDASIAAhEBAxEB/8wABgAQARD/3QAEAAL/2gAMAwEAAhADEAAAAf7hOmWLrrzW0HM1xNT/0P6ID86SIEfN8rCLpPZuQP/Rz9ta4/WjXe06nv/MAAQQBf/aAAgBAQABBQITMtD/0BM5oP/RkqH/0h6eaP/THn7/1KT/1aP/AID/1pXLmoD/16Pk/9CjwP/MAAQRBf/aAAgBAwEBPwEULG/O5Qj/0A9yTgOn/9EahxS2bP/MAAQRBf/aAAgBAgEBPwE90xZRonoQ/9CbbkeD3Vz/0UN8Rc1Q/8wABBAF/9oACAEBAAY/AsD/0MD/0V2I/9LA/9PA/9TA/9XA/9b2oYI3/9fA/9DA/8wABBAF/9oACAEBAAE/IYD/0JlAwP/RCDBWcP/Sq4Y2/9Orhjj/1OlxgP/VXG3g/9b/AHjUkP/X4P/Q4f/aAAwDAQACAAMAAAAQ9XD/0FiQ/9GrYP/MAAQRBf/aAAgBAwEBPxDrLqRK/9AsMPKklYD/0fvSKpz/zAAEEQX/2gAIAQIBAT8QW6OKlhT7/9DGSX3c/9GunYRI/8wABBAF/9oACAEBAAE/EB9eYP/QTG7q70HX+P/RNnonhqz/0pbfsXdLbP/Tg1ZCHDr/1NNLk8L/1aupLJo3ZP/W00C7ZmHY/9emMv/QpjjA/9k=",
	"tramos":   "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk//2wBDAQ4ODhMREyYVFSZPNS01T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT0//wAARCAAgACgDASIAAhEBAxEB/8QAHwAAAQUBAQEBAQEAAAAAAAAAAAECAwQFBgcICQoL/8QAtRAAAgEDAwIEAwUFBAQAAAF9AQIDAAQRBRIhMUEGE1FhByJxFDKBkaEII0KxwRVS0fAkM2JyggkKFhcYGRolJicoKSo0NTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXGx8jJytLT1NXW19jZ2uHi4+Tl5ufo6erx8vP09fb3+Pn6/8QAHwEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoL/8QAtREAAgECBAQDBAcFBAQAAQJ3AAECAxEEBSExBhJBUQdhcRMiMoEIFEKRobHBCSMzUvAVYnLRChYkNOEl8RcYGRomJygpKjU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6goOEhYaHiImKkpOUlZaXmJmaoqOkpaanqKmqsrO0tba3uLm6wsPExcbHyMnK0tPU1dbX2Nna4uPk5ebn6Onq8vP09fb3+Pn6/90ABAAD/9oADAMBAAIRAxEAPwDkI7b2q1Hb+1XktvarlrZhiSRwtfaVsVynLhK7k0kZ0dv7VM0BER2qSfQCr8lvjoMVJaxlgQRyteZisT7SnKDejTX3nu4XGKFRIxvImPSKT/vk0V0yQe1FfLvCUU/iZ9HHH3V7H//QEtvarMMJRsgVwH9o3/8Az+3P/f1v8a9US39q9CrjedNnhSpzwjjd7lA2+/tipYbUIuAPrWglv7VMlv7V4eJx1tLnqYaum+Z7lJIPaitRIPaivDqZj7257tOv7p//2Q==",
	"tercios":  "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk//2wBDAQ4ODhMREyYVFSZPNS01T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT0//wAARCAAgACgDATEAAhEBAxEB/8QAHwAAAQUBAQEBAQEAAAAAAAAAAAECAwQFBgcICQoL/8QAtRAAAgEDAwIEAwUFBAQAAAF9AQIDAAQRBRIhMUEGE1FhByJxFDKBkaEII0KxwRVS0fAkM2JyggkKFhcYGRolJicoKSo0NTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXGx8jJytLT1NXW19jZ2uHi4+Tl5ufo6erx8vP09fb3+Pn6/8QAHwEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoL/8QAtREAAgECBAQDBAcFBAQAAQJ3AAECAxEEBSExBhJBUQdhcRMiMoEIFEKRobHBCSMzUvAVYnLRChYkNOEl8RcYGRomJygpKjU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6goOEhYaHiImKkpOUlZaXmJmaoqOkpaanqKmqsrO0tba3uLm6wsPExcbHyMnK0tPU1dbX2Nna4uPk5ebn6Onq8vP09fb3+Pn6/9oADAMBAAIRAxEAPwDkI7b2q1Hb+1WY7f2r7qtVsXgqmxM0BER2qSfQCofImPSKT/vk0V8FmtOpUxc5xi2nbp5I+5wdWPsY3ZKlt7VctbMMSSOFqSS3x0GK+qxNazPzrAz9xsktYywII5WrqQe1FeHiMRaR9Rgqt6aZVS29qswwlGyBUxt9/bFdWMq2PhsDV0t3JYbUIuAPrVlIPaivl8TifePrcJO0LHln9o3/APz+3P8A39b/ABr1RLf2qZLf2r0cRVfJqz5Sty08RyxVlYmS39qnSD2or5HF4i0j38JU90//2Q==",
	"doce":     "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk//2wBDAQ4ODhMREyYVFSZPNS01T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT0//wQARDAAgACgDASIAAhEBAxEB/8QAGgAAAgMBAQAAAAAAAAAAAAAAAAgHCQoGC//EADAQAAEBBgUDAgQHAAAAAAAAAAECAAMEBRESBgcIEzEkQZIhQgkUFbEWIzNDUXFy/8QAFwEBAQEBAAAAAAAAAAAAAAAACQoIC//EACsRAAECBAQFAwUAAAAAAAAAAAECAwQFCBEABgchEhMxQVEJYaEUFmJxov/aAAwDAQACEQMRAD8AyLYD06lO30Y8WZPAWnsp2+jHb2s8eCdOhTt9APFnN0y6RYXEsZMprM5e7ewUndO1bB/cfPCqyopRSAELJFR628ioa0vVup5uRsOvuPWCff3sPnGWqTda4vMk0hJXBOjmOeTsAlJUon2CQSf1iuPAWQBTtdIO3taYMS5GzSEyumj6SSWLj49KXO1DwcOp89XV8gG1CQSaCpNBwCz8Y7yAMtr9PgRC7VdvYTZZzxThu90y5dReJYOYyqZwinsbJnrtO+XY/McvAqyprVSwULBNB6W8mpYwKmakYfP2m8+ytGxhbh5lCxEI4pJBUhES0thSgDsSAu4B2vbth16ZKuobJWosrgHVcx5p1DqATZDhZIdKD3Fwk7+Ae9him5xkjm9E0+Wyqxy+rxt4ei1fZ2w2l7BGRdC76Mdvaw0xU4pN0fl0UWPuKINvwZxRzlqvhycQCYpcvaST2C1YWPB+nS2zoD4syWT+UUbhGcpmEDL0rS9dFxEOlo9HrokEpryk1SCCO4HIqDgNc/EV12uP0Na2o93/AIzTng+0U3qfYU0822dEfFlr1QrUazfL4qJLKmEJtstQN+K/jxb5xyyJ5kTN1Js2kQms3bfdjC8W1NBaOEscnivx9eLnDbpYEHY4QyZZAfjK2yCMHuVvqm+3+uK9v4aWcn9LsDhGTIl8DCPFqevS/iHqwavXpABVThIokAAdgOTUmwDCun+2zoz4tM2FchbQjoz4sIdSVb65Uw7DoibIF9r4TSnHXGGj5s1OYhQVEkW477gG17DoL23IF+3TbCV4OyLtLvoz4sNZ1hXIq0o6Q+LDBvqJ6i3InbiPq/6w7enOut5G2eb84//Z",
}

func fotoRara(t *testing.T, nombre string) []byte {
	b, err := base64.StdEncoding.DecodeString(fotosRaras[nombre])
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func leerFotoT(t *testing.T, nombre string, b []byte, alto int, transf any) *imagenJPEG {
	m, err := leerFoto(b, alto, transf)
	if err != nil {
		t.Fatalf("%s: %v", nombre, err)
	}
	m.fundir = m.nc >= 3 // como los raros
	return m
}

// distancia: lo más que se apartan dos tiras de octetos.
func distancia(a, b []byte) int {
	if len(a) != len(b) {
		return 256
	}
	d := 0
	for i := range a {
		d = max(d, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
	}
	return d
}

func TestImagenesJPEGAritmetico(t *testing.T) {
	bien := leerFotoT(t, "base", fotoRara(t, "base"), 32, nil).pixeles()
	for _, n := range []string{"arit", "aritProg", "tramos"} {
		// Quien es raro lleva los croma a tamaño completo; el resultado es el mismo.
		if d := distancia(bien, leerFotoT(t, n, fotoRara(t, n), 32, nil).pixeles()); d > 0 {
			t.Errorf("%s: se aparta %d", n, d)
		}
	}
	for _, n := range []string{"tercios", "doce"} {
		m := leerFotoT(t, n, fotoRara(t, n), 32, nil)
		s := 0
		for i, v := range m.pixeles() {
			s += max(int(v)-int(bien[i]), int(bien[i])-int(v))
		}
		if s /= len(bien); s > 12 {
			t.Errorf("%s: se aparta %d de media", n, s)
		}
	}
}

// A un JPEG cortado le falta lo que le falta, y un tramo perdido no arrastra a los demás.
func TestImagenesJPEGEstropeado(t *testing.T) {
	b := fotoRara(t, "tramos")
	bien := leerFotoT(t, "tramos", b, 32, nil).pixeles()
	i := bytes.LastIndex(b, []byte{0xFF, 0xD0}) // la segunda fila de bloques, que es la última
	if i < 0 {
		t.Fatal("no hay marcas")
	}
	x := leerFotoT(t, "cortado", b[:i], 32, nil).pixeles()
	if d := distancia(bien[:15*40*3], x[:15*40*3]); d > 0 {
		t.Errorf("cortado: lo que hay se aparta %d", d)
	}
	r := bytes.Clone(b)
	j := bytes.Index(r, []byte{0xFF, 0xDA}) + 14
	for k := j; k < i; k++ { // la primera, hecha polvo
		r[k] = byte(k * 37)
		if r[k] == 0xFF {
			r[k] = 0
		}
	}
	x = leerFotoT(t, "roto", r, 32, nil).pixeles()
	if d := distancia(bien[17*40*3:], x[17*40*3:]); d > 0 {
		t.Errorf("roto: la fila buena se aparta %d", d)
	}
}

func TestImagenesJPEGAltoMentido(t *testing.T) {
	b := fotoRara(t, "base")
	bien := leerFotoT(t, "base", b, 32, nil).pixeles()
	i := bytes.Index(b, []byte{0xFF, 0xC0}) + 5
	b[i], b[i+1] = 0xFF, 0xD0
	if m := leerFotoT(t, "enorme", b, 32, nil); m.h != 32 || distancia(bien, m.pixeles()) > 0 {
		t.Errorf("enorme: %d x %d", m.w, m.h)
	}
	b[i], b[i+1] = 0, 0 // lo dice una DNL
	b = append(b[:len(b)-2:len(b)-2], 0xFF, 0xDC, 0, 4, 0, 32, 0xFF, 0xD9)
	if m := leerFotoT(t, "DNL", b, 32, nil); m.h != 32 || distancia(bien, m.pixeles()) > 0 {
		t.Errorf("DNL: %d x %d", m.w, m.h)
	}
}

// La marca de Adobe manda sobre todo lo demás y, sin ella, /ColorTransform (7.4.8).
func TestImagenesJPEGTransformacion(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := range im.Pix {
		im.Pix[i] = 255
		if i%4 == 1 {
			im.Pix[i] = 60
		}
	}
	var w bytes.Buffer
	jpeg.Encode(&w, im, nil)
	b := w.Bytes()
	con := func(marcas ...string) []byte {
		o := bytes.Clone(b[:2])
		for _, m := range marcas {
			o = append(o, 0xFF, m[0], 0, byte(len(m)+1))
			o = append(o, m[1:]...)
		}
		return append(o, b[2:]...)
	}
	ids := func(b []byte) []byte {
		b = bytes.Clone(b)
		i, j := bytes.Index(b, []byte{0xFF, 0xC0})+10, bytes.Index(b, []byte{0xFF, 0xDA})+5
		for k, v := range []byte("RGB") {
			b[i+3*k], b[j+2*k] = v, v
		}
		return b
	}
	const jfif = "\xE0JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"
	adobe := func(t byte) string { return "\xEEAdobe\x00\x64\x00\x00\x00\x00" + string([]byte{t}) }
	for _, c := range []struct {
		nombre string
		b      []byte
		transf any
		ycc    bool
	}{
		{"nada", con(), nil, true}, {"nada, 0", con(), 0, false}, {"JFIF y Adobe 0", con(jfif, "\xEEAdobe\x00\x64\x00\x00\x00\x00\x00"), nil, false},
		{"Adobe 1 y RGB", ids(con(adobe(1))), nil, true}, {"RGB", ids(con()), nil, false}, {"RGB, 1", ids(con()), 1, true},
		{"Adobe 0, 1", con(adobe(0)), 1, false}, {"Adobe 1, 0", con(adobe(1)), 0, true},
	} {
		if m := leerFotoT(t, c.nombre, c.b, 16, c.transf); m.ycc != c.ycc {
			t.Errorf("%s: %v", c.nombre, m.ycc)
		}
	}
}

// pintaImagenes dibuja a 100 x 100 un contenido que puede usar /I7, /I8... (los objetos dados) y da el color de cada píxel.
func pintaImagenes(t *testing.T, contenido string, objetos ...string) func(x, y int) [3]int {
	t.Helper()
	rec := ""
	for i := range objetos {
		rec += fmt.Sprintf("/I%d %d 0 R ", i+7, i+7)
	}
	f := form("/BBox [0 0 100 100] /Resources << /XObject << "+rec+">> >>", contenido)
	d := pdfAnotaciones(t, "5 0 R", append([]string{"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /AP << /N 6 0 R >> >>", f}, objetos...)...)
	p, err := d.Pagina(1)
	if err != nil {
		t.Fatal(err)
	}
	px := DibujarPagina(d, p, 100, 100, NuevasCaches())
	return func(x, y int) [3]int { i := 3 * (y*100 + x); return [3]int{int(px[i]), int(px[i+1]), int(px[i+2])} }
}

func objImagen(dic string, datos []byte) string {
	return fmt.Sprintf("<< /Type /XObject /Subtype /Image %s /Length %d >>\nstream\n%s\nendstream", dic, len(datos), datos)
}

func casiIgual(a, b [3]int, tol int) bool {
	for i := range a {
		if a[i]-b[i] > tol || b[i]-a[i] > tol {
			return false
		}
	}
	return true
}

func TestImagenesMascaras(t *testing.T) {
	const cien = "/Width 300 /Height 300 /BitsPerComponent 8 "
	const dibuja = "100 0 0 100 0 0 cm /I7 Do"
	liso := func(n int, c ...byte) []byte { return bytes.Repeat(c, n) }
	// Un /Decode que no llega a cero deja ver algo donde la muestra es cero, y con su color (la mitad de rojo sobre blanco).
	p := pintaImagenes(t, dibuja, objImagen(cien+"/ColorSpace /DeviceRGB /SMask 8 0 R", liso(90000, 255, 0, 0)),
		objImagen(cien+"/ColorSpace /DeviceGray /Decode [0.5 1]", liso(90000, 0)))
	if c := p(50, 50); !casiIgual(c, [3]int{255, 127, 127}, 2) {
		t.Errorf("/Decode a medias: %v", c)
	}
	// El mate se quita también si la imagen va en cuatro tintas: negro mezclado a medias con papel blanco es negro.
	p = pintaImagenes(t, dibuja, objImagen(cien+"/ColorSpace /DeviceCMYK /SMask 8 0 R", liso(90000, 0, 0, 0, 128)),
		objImagen(cien+"/ColorSpace /DeviceGray /Matte [0 0 0 0]", liso(90000, 128)))
	q := pintaImagenes(t, dibuja, objImagen(cien+"/ColorSpace /DeviceCMYK", liso(90000, 0, 0, 0, 128)))
	if c, b := p(50, 50), q(50, 50); !casiIgual(c, b, 12) {
		t.Errorf("mate en CMYK: %v y debe ser %v", c, b)
	}
	// Una /Mask que no es /ImageMask hace de máscara suave.
	p = pintaImagenes(t, dibuja, objImagen(cien+"/ColorSpace /DeviceRGB /Mask 8 0 R", liso(90000, 255, 0, 0)),
		objImagen(cien+"/ColorSpace /DeviceGray", append(liso(45000, 0), liso(45000, 255)...)))
	if a, b := p(50, 25), p(50, 75); !casiIgual(a, [3]int{255, 255, 255}, 1) || !casiIgual(b, [3]int{255, 0, 0}, 1) {
		t.Errorf("/Mask de grises: %v %v", a, b)
	}
	// Dos columnas de color y tres de máscara: cada una cambia en su sitio.
	p = pintaImagenes(t, dibuja, objImagen("/Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 8 0 R", []byte{255, 0, 0, 0, 0, 255}),
		objImagen("/Width 3 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", []byte{255, 255, 0}))
	if a, b, c := p(46, 50), p(54, 50), p(72, 50); !casiIgual(a, [3]int{255, 0, 0}, 1) || !casiIgual(b, [3]int{0, 0, 255}, 1) || !casiIgual(c, [3]int{255, 255, 255}, 1) {
		t.Errorf("tamaños sin nada en común: %v %v %v", a, b, c)
	}
}

// Los datos de una imagen en línea pueden llevar dentro un «EI» entre blancos: dónde acaban lo dicen ellos, o /L (8.9.7).
func TestImagenesEnLineaConEIDentro(t *testing.T) {
	const trampa = "\n EI 1 g 0 0 1 1 re f \n"
	fila := trampa + strings.Repeat("\x00", 100-len(trampa))
	rl := string([]byte{byte(len(fila) - 1)}) + fila
	datos := strings.Repeat(rl, 100) + "\x80"
	for _, c := range [][2]string{{"RL", "/F /RL"}, {"RL y /L", fmt.Sprintf("/F /RL /L %d", len(datos))}, {"/L falsa", "/F /RL /L 40"}} {
		p := pintaImagenes(t, "q 100 0 0 100 0 0 cm BI /W 100 /H 100 /BPC 8 /CS /G "+c[1]+" ID "+datos+"\nEI Q 1 0 0 rg 0 0 10 10 re f")
		if a, b := p(60, 90), p(5, 95); !casiIgual(a, [3]int{}, 1) || !casiIgual(b, [3]int{255, 0, 0}, 1) {
			t.Errorf("%s: %v %v", c[0], a, b)
		}
	}
}

// En un grupo de exclusión, la máscara explícita de una imagen es su forma: fuera de ella no borra lo de debajo (11.4.6).
func TestImagenesFormaEnExclusion(t *testing.T) {
	mascara := objImagen("/Width 2 /Height 1 /BitsPerComponent 1 /ImageMask true", []byte{0x40}) // se pinta la mitad izquierda
	foto := objImagen("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB /Mask 7 0 R", []byte{255, 0, 0})
	clave := objImagen("/Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /Mask [9 9]", []byte{255, 9})
	suave := objImagen("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 11 0 R", []byte{255, 0, 0})
	gris := objImagen("/Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", []byte{255, 0})
	objs := []string{mascara, foto, clave, suave, gris}
	verde, blanco := [3]int{0, 255, 0}, [3]int{255, 255, 255}
	for i, quiero := range [][3]int{verde, verde, verde, blanco} {
		g := form("/BBox [0 0 100 100] /Group << /S /Transparency /K true >> /Resources << /XObject << /I7 7 0 R /I8 8 0 R /I9 9 0 R /I10 10 0 R >> >>",
			fmt.Sprintf("0 1 0 rg 0 0 100 100 re f q 100 0 0 100 0 0 cm /I%d Do Q", 7+i))
		if c := pintaImagenes(t, "/I12 Do", append(objs, g)...)(75, 50); !casiIgual(c, quiero, 1) {
			t.Errorf("imagen %d: %v y debe ser %v", 7+i, c, quiero)
		}
	}
}

// /Interpolate vale también si la imagen tiene una máscara más fina que ella.
func TestImagenesInterpolarConMascara(t *testing.T) {
	p := pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do", objImagen("/Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /Interpolate true /SMask 8 0 R", []byte{0, 200}),
		objImagen("/Width 25 /Height 25 /BitsPerComponent 8 /ColorSpace /DeviceGray", bytes.Repeat([]byte{255}, 625)))
	if a, b, c := p(10, 50), p(50, 50), p(90, 50); !casiIgual(a, [3]int{}, 3) || !casiIgual(b, [3]int{100, 100, 100}, 8) || !casiIgual(c, [3]int{200, 200, 200}, 3) {
		t.Errorf("%v %v %v", a, b, c)
	}
}

// Unas medidas que no caben en los datos no hacen reservar memoria.
func TestImagenesJPEGMedidasImposibles(t *testing.T) {
	b := []byte{0xFF, 0xD8, 0xFF, 0xDB, 0, 67, 0}
	b = append(b, bytes.Repeat([]byte{1}, 64)...)
	b = append(b, 0xFF, 0xC4, 0, 20, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	b = append(b, 0xFF, 0xC2, 0, 11, 8, 0x60, 0, 0x60, 0, 1, 1, 0x11, 0) // progresivo, de 24.576 x 24.576
	b = append(b, 0xFF, 0xDA, 0, 8, 1, 1, 0, 0, 0, 0, 0, 0, 0xFF, 0xD9)
	var antes, despues runtime.MemStats
	runtime.ReadMemStats(&antes)
	if _, err := leerJPEGPropio(b); err == nil {
		t.Error("se cree las medidas")
	}
	runtime.ReadMemStats(&despues)
	if n := despues.TotalAlloc - antes.TotalAlloc; n > 1<<24 {
		t.Errorf("reserva %d MB para %d octetos", n>>20, len(b))
	}
}

// Una imagen que se reduce en un solo eje, con una máscara más fina que ella en el otro: el contorno no se pierde ni salen
// manchas negras donde una muestra pisa dos de la máscara.
func TestImagenesMascaraYReduccionEnUnEje(t *testing.T) {
	const w, h = 1200, 4
	mascara := make([]byte, 0, 100*100)
	for y := range 100 {
		for x := range 100 {
			v := byte(0)
			if x+y < 100 {
				v = 255
			}
			mascara = append(mascara, v)
		}
	}
	p := pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do",
		objImagen(fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 8 0 R", w, h), bytes.Repeat([]byte{255, 0, 0}, w*h)),
		objImagen("/Width 100 /Height 100 /BitsPerComponent 8 /ColorSpace /DeviceGray", mascara))
	for y := 2; y < 98; y++ {
		if a, b := p(97-y, y), p(min(102-y, 99), y); !casiIgual(a, [3]int{255, 0, 0}, 2) || y > 3 && !casiIgual(b, [3]int{255, 255, 255}, 2) {
			t.Fatalf("contorno, fila %d: %v %v", y, a, b)
		}
	}
	// Todo lo que se ve es rojo, más o menos opaco: sobre blanco, el rojo no baja.
	mascara = bytes.Repeat([]byte{255, 0, 0, 255, 0, 255, 0, 255, 255, 0, 255, 0, 0, 255, 0, 255, 255}, 7)
	p = pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do",
		objImagen("/Width 347 /Height 37 /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 8 0 R", bytes.Repeat([]byte{255, 0, 0}, 347*37)),
		objImagen("/Width 17 /Height 7 /BitsPerComponent 8 /ColorSpace /DeviceGray", mascara))
	for i := range 100 * 100 {
		if c := p(i%100, i/100); c[0] < 253 {
			t.Fatalf("mancha en %d,%d: %v", i%100, i/100, c)
		}
	}
}

// Un perfil cuyos datos son Lab no es RGB, y la separación /None no deja nada.
func TestImagenesPerfilLabYNinguna(t *testing.T) {
	perfil := make([]byte, 140)
	copy(perfil[16:], "Lab XYZ ")
	copy(perfil[36:], "acsp")
	datos := func(c ...byte) []byte { return bytes.Repeat(c, 100) }
	const diez = "/Width 10 /Height 10 /BitsPerComponent 8 /ColorSpace "
	const dibuja = "0 0 1 rg 0 0 100 100 re f 100 0 0 100 0 0 cm /I7 Do"
	p := pintaImagenes(t, dibuja, objImagen(diez+"[/ICCBased 8 0 R]", datos(255, 128, 128)), fmt.Sprintf("<< /N 3 /Length %d >>\nstream\n%s\nendstream", len(perfil), perfil))
	if c := p(50, 50); !casiIgual(c, [3]int{255, 255, 255}, 3) {
		t.Errorf("L* de 100 y sin color: %v", c)
	}
	for _, cs := range []string{"[/Separation /None /DeviceGray 8 0 R]", "[/Indexed [/Separation /None /DeviceGray 8 0 R] 1 <00FF>]"} {
		p = pintaImagenes(t, dibuja, objImagen(diez+cs, datos(1)), "<< /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1 >>")
		if c := p(50, 50); c != [3]int{0, 0, 255} {
			t.Errorf("%s deja %v", cs, c)
		}
	}
}

// Una máscara de dos muestras con /Interpolate es un degradado, también si la imagen se reduce o si tiene tan pocas como ella, y donde vale poco asoma el color de
// la imagen y no negro.
func TestImagenesMascaraFundida(t *testing.T) {
	for _, g := range [][2]int{{700, 700}, {700, 10}, {150, 150}, {2, 1}, {1, 1}, {3, 5}} {
		p := pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do",
			objImagen(fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 8 0 R", g[0], g[1]), bytes.Repeat([]byte{255, 0, 0}, g[0]*g[1])),
			objImagen("/Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /Interpolate true", []byte{0, 255}))
		for _, c := range []struct{ x, v int }{{10, 255}, {38, 191}, {50, 127}, {63, 64}, {90, 0}} {
			if q := p(c.x, 50); !casiIgual(q, [3]int{255, c.v, c.v}, 8) {
				t.Errorf("%v, columna %d: %v", g, c.x, q)
			}
		}
	}
}

// Sin un espacio de color bien dicho no se sabe qué son las muestras, y con una máscara que no se entiende, qué parte se ve: no se
// pinta nada.
func TestImagenesQueNoSeEntienden(t *testing.T) {
	const dibuja = "0 0 1 rg 0 0 100 100 re f 100 0 0 100 0 0 cm /I7 Do"
	datos := bytes.Repeat([]byte{255, 0, 0}, 100)
	mascara := func(dic string) string { return objImagen(dic, bytes.Repeat([]byte{255}, 100)) }
	const gris = "/Width 10 /Height 10 /BitsPerComponent 8 /ColorSpace /DeviceGray"
	for _, c := range []struct {
		dic, mascara string
		se           bool
	}{
		{"/ColorSpace /DeviceRGB", mascara(gris), true},
		{"/ColorSpace [/DeviceRGB]", mascara(gris), true},
		{"/ColorSpace /DeviceRGB /SMask 8 0 R", mascara(gris), true},
		{"/ColorSpace /DeviceRGB /SMask null", mascara(gris), true},
		{"/ColorSpace /DeviceRGB /Mask 8 0 R", mascara("/Width 10 /Height 10 /ImageMask true /Filter /JPXDecode"), true},
		{"", mascara(gris), false},
		{"/ColorSpace /Nada", mascara(gris), false},
		{"/ColorSpace []", mascara(gris), false},
		{"/ColorSpace [/ICCBased 8 0 R]", mascara(gris), false},
		{"/ColorSpace [/Separation /X]", mascara(gris), false},
		{"/ColorSpace /DeviceRGB /SMask 8 0 R", mascara("/Width 0 /Height 10 /BitsPerComponent 8 /ColorSpace /DeviceGray"), false},
		{"/ColorSpace /DeviceRGB /Mask 8 0 R", mascara("/Width 10 /Height 10 /ImageMask true /Filter /JBIG2Decode"), false},
	} {
		p := pintaImagenes(t, dibuja, objImagen("/Width 10 /Height 10 /BitsPerComponent 8 "+c.dic, datos), c.mascara)
		if q := p(50, 50); (q == [3]int{255, 0, 0}) != c.se || !c.se && q != [3]int{0, 0, 255} {
			t.Errorf("%s: %v", c.dic, q)
		}
	}
}

// Al revés: si solo pide /Interpolate la imagen, el contorno de la máscara sigue siendo el suyo.
func TestImagenesMascaraSinFundir(t *testing.T) {
	p := pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do",
		objImagen("/Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB /Interpolate true /Mask 8 0 R", []byte{255, 0, 0, 255, 0, 0}),
		objImagen("/Width 2 /Height 1 /BitsPerComponent 1 /ImageMask true", []byte{0x40}))
	if a, b := p(46, 50), p(54, 50); !casiIgual(a, [3]int{255, 0, 0}, 3) || !casiIgual(b, [3]int{255, 255, 255}, 3) {
		t.Errorf("contorno: %v %v", a, b)
	}
}

// Los colores con la mitad de muestras se interpolan si la imagen no se reduce: no se ven cuadros de dos en dos.
func TestImagenesJPEGColorFundido(t *testing.T) {
	c := compJPEG{h: 1, v: 1, bw: 1, bh: 1, plano: make([]byte, 64)}
	for i := range c.plano {
		c.plano[i] = byte(16 * (i % 8)) // una rampa a lo ancho
	}
	m := &imagenJPEG{w: 15, h: 16, nc: 3, maxH: 2, maxV: 2, comp: []compJPEG{{h: 2, v: 2, bw: 2, bh: 2, plano: make([]byte, 256)}, c, c}, fundir: true}
	o := make([]byte, 3*15)
	for _, y := range []int{0, 7, 15} {
		m.lector().fila(y, o)
		for x := range 15 {
			if v, q := min(max(8*x-4, 0), 112), int(o[3*x+1]); q != v {
				t.Fatalf("fila %d, columna %d: %d y debe ser %d", y, x, q, v)
			}
		}
	}
	foto := objImagen("/Width 40 /Height 32 /BitsPerComponent 8 /ColorSpace /DeviceRGB /Filter /DCTDecode", fotoRara(t, "base"))
	p, b := pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do", foto), leerFotoT(t, "base", fotoRara(t, "base"), 32, nil).pixeles()
	i := 3 * (16*40 + 21)
	if c, q := p(53, 51), [3]int{int(b[i]), int(b[i+1]), int(b[i+2])}; !casiIgual(c, q, 1) {
		t.Errorf("ampliada: %v y debe ser %v", c, q)
	}
}

// Una imagen de cuatro muestras iguales y otra de una dan lo mismo con una máscara tan fina como los píxeles: juntar las muestras de
// las dos no puede obligar a reducir otra vez.
func TestImagenesMascaraFinaDeMedidaImpar(t *testing.T) {
	mascara := make([]byte, 101*13)
	for i := range mascara {
		mascara[i] = byte(i * i * 37)
	}
	m := objImagen("/Width 101 /Height 101 /BitsPerComponent 1 /ColorSpace /DeviceGray", mascara)
	var p [2]func(x, y int) [3]int
	for i := range p {
		p[i] = pintaImagenes(t, "100 0 0 100 0 0 cm /I7 Do",
			objImagen(fmt.Sprintf("/Width %d /Height %[1]d /BitsPerComponent 8 /ColorSpace /DeviceGray /SMask 8 0 R", i+1), make([]byte, 4)), m)
	}
	for i := range 100 * 100 {
		if a, b := p[0](i%100, i/100), p[1](i%100, i/100); a != b {
			t.Fatalf("%d,%d: %v y %v", i%100, i/100, a, b)
		}
	}
}

// Una imagen del doble de los píxeles, con una máscara igual y /Interpolate: el color de lo que no se ve no tiñe.
func TestImagenesFundidaAlDoble(t *testing.T) {
	color, mascara := make([]byte, 0, 3*128*128), make([]byte, 0, 128*128)
	for y := range 128 {
		for x := range 128 {
			if (x+y)%2 == 0 {
				color, mascara = append(color, 255, 0, 0), append(mascara, 255)
			} else {
				color, mascara = append(color, 0, 0, 0), append(mascara, 0)
			}
		}
	}
	p := pintaImagenes(t, "64 0 0 64 10 10 cm /I7 Do", objImagen("/Width 128 /Height 128 /BitsPerComponent 8 /ColorSpace /DeviceRGB /SMask 8 0 R", color),
		objImagen("/Width 128 /Height 128 /BitsPerComponent 8 /ColorSpace /DeviceGray /Interpolate true", mascara))
	if c := p(40, 60); c[0] < 250 {
		t.Errorf("sale teñido: %v", c)
	}
}

// Una máscara con /Interpolate se funde en el eje en que se ve ampliada aunque en el otro tenga tantas filas como la imagen, o más
// que píxeles.
func TestImagenesMascaraFundidaEnUnEje(t *testing.T) {
	for _, alto := range []int{8, 400} {
		mascara := make([]byte, 0, 2*alto)
		for range alto {
			mascara = append(mascara, 0, 255)
		}
		p := pintaImagenes(t, "80 0 0 60 10 10 cm /I7 Do",
			objImagen("/Width 500 /Height 8 /BitsPerComponent 8 /ColorSpace /DeviceGray /SMask 8 0 R", make([]byte, 500*8)),
			objImagen(fmt.Sprintf("/Width 2 /Height %d /BitsPerComponent 8 /ColorSpace /DeviceGray /Interpolate true", alto), mascara))
		if a, b, c := p(40, 60)[0], p(50, 60)[0], p(60, 60)[0]; a < b+30 || b < c+30 || b < 100 || b > 155 {
			t.Errorf("máscara de %d filas: salen %d, %d y %d, y debe ir poco a poco", alto, a, b, c)
		}
	}
}

// Una imagen sin /Interpolate reducida en un eje, con una máscara que sí lo pide: la máscara se funde también en el otro eje.
func TestImagenesMascaraFundidaEnElEjeLibre(t *testing.T) {
	p := pintaImagenes(t, "80 0 0 60 10 10 cm /I7 Do",
		objImagen("/Width 2 /Height 500 /BitsPerComponent 8 /ColorSpace /DeviceGray /SMask 8 0 R", make([]byte, 1000)),
		objImagen("/Width 2 /Height 2 /BitsPerComponent 8 /ColorSpace /DeviceGray /Interpolate true", []byte{0, 255, 0, 255}))
	if a, b, c := p(40, 60)[0], p(50, 60)[0], p(60, 60)[0]; a < b+30 || b < c+30 || b < 100 || b > 155 {
		t.Errorf("salen %d, %d y %d, y debe ir poco a poco", a, b, c)
	}
}
