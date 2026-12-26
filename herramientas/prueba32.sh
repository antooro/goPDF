#!/bin/sh
# prueba32.sh LADO PAGINA FICHERO.pdf...: dibuja esa página en un ARM de 32 bits emulado con Docker (sin red, 512 MB y dos
# núcleos) y la compara con la de este ordenador. No descarga nada: la imagen es solo el programa.
set -e
lado=$1 pag=$2; shift 2
cd "$(dirname "$0")/.."
t=$(mktemp -d)
mkdir "$t/raiz" "$t/sal"
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -o "$t/raiz/gopdf" ./cmd/gopdf
CGO_ENABLED=0 go build -trimpath -o "$t/gopdf" ./cmd/gopdf
tar -C "$t/raiz" -c gopdf | docker import --platform linux/arm/v7 - gopdf32 >/dev/null
mal=0
for f in "$@"; do
	d=$(cd "$(dirname "$f")" && pwd) b=$(basename "$f")
	docker run --rm --platform linux/arm/v7 --network none --memory 512m --cpus 2 -v "$d:/pdf:ro" -v "$t/sal:/sal" gopdf32 /gopdf "/pdf/$b" "$lado" /sal/a "$pag" >"$t/log" 2>&1 || true
	"$t/gopdf" "$f" "$lado" "$t/sal/b" "$pag" >/dev/null 2>&1 || true
	if cmp -s "$t/sal/a_p$pag.ppm" "$t/sal/b_p$pag.ppm"; then echo "igual    $b"; else echo "DISTINTO $b: $(tail -1 "$t/log")"; mal=$((mal + 1)); fi
done
echo "$mal distintos de $#"
