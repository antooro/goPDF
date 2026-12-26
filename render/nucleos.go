package render

import "runtime"

// nucleos: los que se pueden usar, que pueden ser menos que los del aparato (GOMAXPROCS, contenedores).
var nucleos = runtime.GOMAXPROCS(0)
