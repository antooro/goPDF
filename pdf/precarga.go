package pdf

import (
	"os"

	"gopdf/internal/fichero"
)

// precargar avisa al sistema de que b (que puede ser parte de un fichero proyectado) se va a leer pronto,
// para que lo traiga del disco por adelantado. Sin efecto si no es memoria proyectada o ya está en memoria.
func precargar(b []byte) {
	if len(b) < 1<<24 || sinPrecarga {
		return
	}
	fichero.Avisar(b)
}

var sinPrecarga = os.Getenv("GOPDF_SINPRECARGA") != ""
