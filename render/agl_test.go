package render

import (
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestNombresAGL(t *testing.T) {
	ls := strings.Split(strings.TrimSuffix(nombresAGL, "\n"), "\n")
	if !sort.StringsAreSorted(func() (r []string) {
		for _, l := range ls {
			r = append(r, strings.Fields(l)[0])
		}
		return
	}()) {
		t.Fatal("la lista no está ordenada")
	}
	for _, l := range ls {
		c := strings.Fields(l)
		if v, _ := strconv.ParseInt(c[1], 16, 32); runaAGL(c[0]) != rune(v) || v == 0 {
			t.Errorf("%s: %#x, no %s", c[0], runaAGL(c[0]), c[1])
		}
	}
	for n, quiero := range map[string]rune{"afii10017": 'А', "afii10071": 'ё', "afii57664": 'א', "nahiragana": 'な', "": 0, "zzzz": 0, "g12": 0, "afii": 0, "!": 0} {
		if hay := runaAGL(n); hay != quiero {
			t.Errorf("%q: %#x, no %#x", n, hay, quiero)
		}
	}
}
