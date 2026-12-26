package render

// tope: cuánta memoria se gasta en ir más deprisa. Los valores son para un ordenador; ver AjustarMemoria.
var tope = struct {
	poolPix     int // float32 de lienzos guardados para reutilizarlos
	colasLibres int // octetos de colas de pintura ya pintadas. Con las grabaciones de los trozos hay muchas a la vez; si no se guardan, cada una vuelve a crecer desde cero
	costeCola   int // la cola se vacía al pasar de aquí
	adelanto    int // muestras de las imágenes que se leen por adelantado, todas juntas
}{64 << 20, 768 << 20, 1 << 24, 256 << 20}

// AjustarMemoria adapta los topes a un aparato con hay octetos de memoria. Se llama antes de dibujar nada. El dibujo es
// el mismo.
func AjustarMemoria(hay int64) {
	n := func(tope, minimo int, parte int64) int { return max(minimo, int(min(int64(tope), hay/parte))) }
	tope.poolPix = n(tope.poolPix, 1<<20, 4*16)
	tope.colasLibres = n(tope.colasLibres, 4<<20, 16)
	tope.costeCola = n(tope.costeCola, 1<<20, 256)
	tope.adelanto = n(tope.adelanto, 1<<20, 32)
	maxBytesCaches = n(maxBytesCaches, 2<<20, 32)
}
