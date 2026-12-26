#!/bin/sh
# prueba32.sh LADO PAGINA FICHERO.pdf...: dibuja esa página en un ARM de 32 bits emulado con Docker (sin red, 512 MB y dos
# núcleos) y la compara con la de un ARM de 64 en el mismo Linux, sin fuentes. No descarga nada: la imagen es solo el
# programa. Un redondeo de 1 de 255 no cuenta como distinto.
set -e
lado=$1 pag=$2; shift 2
cd "$(dirname "$0")/.."
t=$(mktemp -d)
mkdir "$t/raiz" "$t/raiz64" "$t/sal"
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -o "$t/raiz/gopdf" ./cmd/gopdf
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o "$t/raiz64/gopdf" ./cmd/gopdf
tar -C "$t/raiz" -c gopdf | docker import --platform linux/arm/v7 - gopdf32 >/dev/null
tar -C "$t/raiz64" -c gopdf | docker import --platform linux/arm64 - gopdf64 >/dev/null
mal=0
for f in "$@"; do
	d=$(cd "$(dirname "$f")" && pwd) b=$(basename "$f")
	docker run --rm --platform linux/arm/v7 --network none --memory 512m --cpus 2 -v "$d:/pdf:ro" -v "$t/sal:/sal" gopdf32 /gopdf "/pdf/$b" "$lado" /sal/a "$pag" >"$t/log" 2>&1 || true
	docker run --rm --platform linux/arm64 --network none --cpus 2 -v "$d:/pdf:ro" -v "$t/sal:/sal" gopdf64 /gopdf "/pdf/$b" "$lado" /sal/b "$pag" >/dev/null 2>&1 || true
	x="$t/sal/a_p$pag.ppm" y="$t/sal/b_p$pag.ppm"
	if [ ! -s "$x" ] || [ ! -s "$y" ]; then
		echo "FALTA    $b: $(tail -1 "$t/log")"; mal=$((mal + 1)); continue
	fi
	n=$(cmp -l "$x" "$y" | awk 'function o(s){return 64*int(s/100)+8*(int(s/10)%10)+s%10} {d=o($2)-o($3); if(d<0)d=-d; if(d>1)n++} END{print n+0}')
	if [ "$n" = 0 ]; then echo "igual    $b"; else echo "DISTINTO $b: $n muestras"; mal=$((mal + 1)); fi
	rm -f "$x" "$y"
done
echo "$mal distintos de $#"
