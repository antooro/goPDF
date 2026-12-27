#!/bin/sh
# web.sh CARPETA: deja en CARPETA la página que lee PDF en el navegador. Son ficheros sueltos: vale cualquier servidor web.
set -e
sal=${1:?uso: web.sh CARPETA}
mkdir -p "$sal"
sal=$(cd "$sal" && pwd)
cd "$(dirname "$0")/.."
CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o "$sal/gopdf.wasm" ./cmd/web
cp cmd/web/pagina/* "$sal/"
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$sal/"
ls -l "$sal"
