package render

import (
	"math"
	"unsafe"
)

// argsMapa: lo que entra y sale de leerMapaNEON (leermapa_arm64.s, que cuenta con este orden).
type argsMapa struct {
	b          unsafe.Pointer
	i, limite  int
	grupos     unsafe.Pointer // los grupos del mapa que siguen al actual
	m          uint64         // los separadores que quedan del actual
	grupo, fin int            // dónde empieza el actual y dónde acaba el mapa
	nums, ops  unsafe.Pointer // dónde va lo siguiente
	numsAnt    uintptr        // nums tras el operador anterior
	n          int            // los números que hay son nums/8 + n
	otrosOp    int
	ini        int
	clases     *[256]uint8
	codigos    *[1 << 15]uint8
	tablas     *tablasMapa
	nOtros     int
	mayor      uint64 // la mayor cifra que ha salido: con más de 9, algo no era una cifra
	sale       int    // por qué ha parado: 0, límite; 1, final del mapa; 2, algo que no es de aquí
}

//go:noescape
func leerMapaNEON(a *argsMapa)

// tablasMapa: las de los números, por p (cifras antes del punto, 0 a 8) y f (0 sin punto; si no, una más que las de
// después), y las de los operadores.
type tablasMapa struct {
	coloca [9 * 32][16]uint8 // 0: qué octeto va a cada sitio (fuera de 0 a 15, un cero)
	vale   [9 * 32]uint8     // 4608: es un número de los que se leen aquí
	mult   [32][2]float64    // 4896: por f, lo que multiplica a cada parte
	div    [64]float64       // 5408: por f y signo, lo que divide a la suma
	pesos  struct {          // 5920
		a [4]uint32
		b [8]uint16
		c [16]uint8
	}
}

var tablasNumeros, codigosMapa = func() (*tablasMapa, *[1 << 15]uint8) {
	t := &tablasMapa{}
	for p := 0; p <= 8; p++ {
		for f1 := 0; f1 < 32; f1++ {
			x, f := p*32+f1, max(f1-1, 0)
			// Hasta 7 + 8 cifras, que caben exactas en un float64.
			if p >= 1 && (f1 == 0 || p <= 7 && f1 >= 2 && f <= 8) {
				t.vale[x] = 1
			}
			for j := range 8 {
				t.coloca[x][j], t.coloca[x][8+j] = 255, 255
				if k := j - (8 - p); k >= 0 {
					t.coloca[x][j] = uint8(k)
				}
				if k := j - (8 - f); k >= 0 && f <= 8 {
					t.coloca[x][8+j] = uint8(p + 1 + k)
				}
			}
		}
	}
	for f1 := range 32 {
		d := math.Pow10(max(f1-1, 0))
		t.mult[f1] = [2]float64{d, 1}
		t.div[f1], t.div[32+f1] = d, -d
	}
	t.pesos.a = [4]uint32{10000, 1, 10000, 1}
	t.pesos.b = [8]uint16{100, 1, 100, 1, 100, 1, 100, 1}
	for j := range t.pesos.c {
		t.pesos.c[j] = [2]uint8{10, 1}[j&1]
	}
	c := &[1 << 15]uint8{}
	for k, n := range nombresOp {
		switch {
		case len(n) == 1 && n != "W":
			c[int(n[0])<<8] = uint8(k)
		case len(n) == 2 && n[0] != 'W':
			c[int(n[0])<<8|int(n[1])] = uint8(k)
		}
	}
	return t, c
}()

// leerMapaRapido hace lo que leerMapa con NEON. hecho es falso si hay algo que solo se ve leyendo con cuidado (un número
// con algo que no es una cifra), y entonces no ha cambiado nada.
func (s *mapaSep) leerMapaRapido(b []byte, i, para int, t *fichas, finN, finX int) (_, _, _ int, sigue, hecho bool) {
	limite := min(para, s.base+letrasMapa)
	_ = b[limite+31]
	n, o, nOtros := len(t.nums), len(t.ops), len(t.otros)
	if cap(t.nums)-n <= letrasMapa/2 || cap(t.ops)-o <= letrasMapa/2 {
		return i, finN, finX, false, false
	}
	nums, ops := unsafe.Pointer(unsafe.SliceData(t.nums)), unsafe.Pointer(unsafe.SliceData(t.ops))
	g := (i - s.base) >> 6
	a := argsMapa{b: unsafe.Pointer(unsafe.SliceData(b)), i: i, limite: limite,
		m:     s.m[g] &^ (1<<(uint(i-s.base)&63) - 1),
		grupo: s.base + g<<6, fin: s.base + letrasMapa,
		nums: unsafe.Add(nums, 8*n), ops: unsafe.Add(ops, 16*o),
		n: -int(uintptr(nums) >> 3), otrosOp: min(nOtros-finX, 255) << 8, ini: t.ini,
		clases: &claseLetra, codigos: codigosMapa, tablas: tablasNumeros, nOtros: nOtros}
	a.grupos = unsafe.Add(unsafe.Pointer(&s.m), 8*(g+1)) // en el último, es s.base: no se lee
	a.numsAnt = uintptr(a.nums) - 8*uintptr(n-finN)
	ops0 := a.ops
	leerMapaNEON(&a)
	if a.mayor > 9 {
		return i, finN, finX, false, false
	}
	t.nums = t.nums[:(uintptr(a.nums)-uintptr(nums))>>3]
	t.ops = t.ops[:(uintptr(a.ops)-uintptr(ops))>>4]
	if a.ops != ops0 {
		finX = nOtros
		finN = int(a.numsAnt-uintptr(nums)) >> 3
	}
	sigue = a.sale != 2
	if a.sale == 1 {
		if a.i == s.base {
			sigue = false // más de un mapa sin separadores
		} else {
			s.base = -letrasMapa - 1
		}
	}
	return a.i, finN, finX, sigue, true
}

var _ = [1]struct{}{}[unsafe.Offsetof(tablasMapa{}.pesos)-5920]
var _ = [1]struct{}{}[unsafe.Offsetof(argsMapa{}.sale)-144]
