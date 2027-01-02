<p align="center">
  <img src="docs/logo.svg" alt="goPDF" width="760">
</p>

<p align="center">
  <b>Un lector de PDF escrito desde cero en Go puro.</b><br>
  Sin cgo, sin MuPDF, sin PDFium. Analizador, Deflate, intérprete y rasterizador propios, y todos los núcleos trabajando.
</p>

---

goPDF nace para [pdf-arena](https://github.com/devruso-php-caca/pdf-arena), el banco de pruebas de lectores de
PDF más cruel que existe: una página de 381 km, una imagen de 2.000 millones de píxeles, un árbol de páginas
de un millón de niveles, patrones anidados 42 veces, funciones PostScript de 410.000 operadores evaluadas en
cada píxel… La idea era comprobar hasta dónde llega Go cuando se le pide lo que normalmente se le pide a C o a
Rust.

## Lo que lo hace distinto

- **Go puro, un solo binario.** `CGO_ENABLED=0` y listo. La única dependencia es `golang.org/x/image`, de
  los autores de Go, para leer fuentes TrueType y OpenType. Las fuentes que un PDF no trae
  incrustadas se toman del sistema si están (Times, Helvetica y Courier en macOS; Arial, Times New Roman, Courier
  New o las Liberation en los demás); si no, las de Go.
- **Deflate en paralelo.** Un flujo comprimido de cientos de MB no se lee en serie: cada núcleo arranca en un
  trozo distinto y las referencias a la ventana anterior, que aún no se conoce, se guardan como marcas y se
  resuelven al juntar los trozos.
- **Se dibuja mientras se descomprime.** El contenido de una página grande se empieza a interpretar en cuanto
  llegan los primeros megas.
- **Interpretación en paralelo, imagen idéntica.** El contenido grande se trocea, se lee y se interpreta en
  paralelo, y lo que se pinta se reparte por franjas entre los núcleos respetando el orden de pintado de cada
  píxel. El resultado es bit a bit el mismo que en serie, y hay pruebas que lo comprueban.
- **Páginas ampliadas, por bandas.** Una página grande de contenido corto se dibuja en bandas horizontales, una por
  núcleo, que caben en la caché. Entre dibujarla así o entera pueden cambiar unos pocos píxeles en el borde de fotos pegadas.
- **Un compilador PostScript a código máquina.** Las funciones tipo 4 se compilan a una forma intermedia y, en
  ARM64, a código NEON. Un análisis de rangos decide si cada valor cabe en enteros de 32 bits, en float32 o
  necesita float64, siempre con el mismo resultado que el intérprete.
- **Fusión punto a punto**: en las páginas hechas de cientos de grupos fundidos unos dentro de otros, los modos de fusión se
  aplican en cada punto y el color de cada píxel se promedia solo al final. Es más lento, y es lo que pide la norma.
- **Antialias por área cubierta**, con regla no nula y par-impar, también para trazos de millones de segmentos.

## Qué entiende

Xref clásica y en streams, object streams, árboles de páginas con herencia, todos los filtros habituales
(Flate, LZW, ASCII85, ASCIIHex, RunLength, DCT, CCITT, JBIG2, JPX), espacios de color (Device, ICC, Indexed, Separation,
DeviceN, Lab, CalRGB/CalGray), sombreados de todos los tipos (también de malla), patrones de mosaico, grupos de
transparencia, máscaras suaves, modos de fusión, imágenes en línea, texto con fuentes TrueType, OpenType, CFF
(también CID), Type 1 y Type 3, y contenido opcional (capas OCG y OCMD).

A 2 de enero de 2027, en mi Mac, la versión 0.1.14 pasa las 177 páginas de texto de la arena, sus 489 pruebas de
conformidad y las 408 páginas corrientes. La 0.1.13 pasaba los 785 PDFs reales que juzgo aquí, y la 0.1.14 los dibuja
igual según la medida de la arena.
También aguanta los PDFs hostiles y 150 mutaciones de fuzzing sin caerse, sin colgarse y sin quedarse sin memoria.

## Números

Las pruebas de pdf-arena en un Mac con Apple M5 (10 núcleos), con la versión 0.1.10 y la página a 1008 px (la 0.1.14 va
parecido). Mediana de varias veces:

| Prueba | Qué tiene | Tiempo |
|---|---|---|
| enigma | 100.000 rondas de Feistel por píxel | 1,99 s |
| gigapixel | imagen de 46.341 × 46.341 px | 2,18 s |
| helipuerto | 22,5 millones de puntos sueltos | 0,73 s |
| cebolla | 100.000 recortes encadenados | 0,44 s |
| abismo | plano urbano de 381 km, 550 MB de contenido | 0,22 s |
| ovillo | un path de 1.000.002 aristas | 0,40 s |
| malla | 36 millones de triángulos | 0,21 s |
| infinito | página 982.335 y 999.999 de un millón | 0,64 / 0,33 s |
| babel | 42 niveles de patrones, y el zoom 10^20 | 0,02 / 0,11 s |
| fractal | 11 niveles de formularios anidados | 1,79 s |
| firmamento | Mandelbrot de 10.000 iteraciones con estrellas | 0,06 s |
| oráculo | Mandelbrot calculado por el propio PDF | 0,06 s |
| guiones | 10^13 guiones | 0,010 s |
| pergamino | primera página de un documento largo | 0,002 s |

Las mediciones oficiales las hace el mantenedor de la arena en su máquina; estas son solo orientativas.

## Compilar y usar

Hace falta Go 1.27 o posterior.

```sh
go build -o bin/gopdf ./cmd/gopdf
```

El binario sigue el protocolo de los adaptadores de la arena:

```sh
bin/gopdf FICHERO.pdf LADO_PX PREFIJO PAGINA [PAGINA...]
```

Abre el PDF una vez y dibuja cada página pedida con el lado mayor a `LADO_PX`, en `PREFIJO_pN.ppm`. Por la
salida estándar va una línea JSON por paso (`motor`, `abrir`, `pagina`). Un error en una página se informa en
su línea y no tumba el proceso.

## Cómo está organizado

- **`jpx/`**: JPEG 2000 propio (ISO 15444-1 entero: las cinco progresiones, 5/3 y 9/7, todos los estilos de bloque), que
  lee solo los niveles de resolución que hacen falta.
- **`jbig2/`**: JBIG2 propio (ITU-T T.88): regiones genéricas, de texto, de medios tonos y refinadas, con código
  aritmético, Huffman y MMR.
- **`mq/`**: el decodificador aritmético que comparten los dos.
- **`pdf/`**: el documento. Xref, object streams, árbol de páginas, filtros, el Deflate paralelo y el flujo que
  deja leer un contenido mientras se descomprime.
- **`render/`**: el dibujo. Intérprete de contenido (y su versión por trozos en paralelo), rasterizador,
  recortes, transparencia, sombreados, patrones, imágenes, fuentes, el compilador PostScript y su JIT para ARM64, y un lector de JPEG propio
  repartido entre hilos.
- **`cmd/gopdf/`**: el binario. `default.pgo` es un perfil de ejecución que `go build` usa solo (PGO).
- **`herramientas/`**: scripts en Python para medir las pruebas de la arena y comparar imágenes.

## Juego limpio

Nada en goPDF reconoce los PDFs de la arena, su semilla ni la forma en que los escribe `generar.py`: todo es
general y funciona igual con cualquier semilla. Con dos semillas distintas, los dibujos salen igual de cerca de
la respuesta correcta.

Estas son las decisiones que conviene conocer:

- **Rellenos de piezas mucho más finas que un píxel.** Cuando un relleno está hecho de piezas de grosor medio
  muy por debajo de un píxel y que además se solapan entre sí, la cobertura de cada píxel es una estimación, no la
  exacta: se mide por zonas cuánto se pisan las piezas y se elige un punto entre sumar sus áreas y el solape al azar
  (`1 − e^(−área)`). Las piezas grandes que vayan mezcladas se dibujan aparte, exactas. En el ovillo se queda a 0,8 niveles de 255 de la respuesta exacta de la arena.
- **Guiones más finos que un píxel.** Si el patrón de guiones es mucho más fino que un píxel, la línea se pinta
  continua con la tinta proporcional a la parte visible del patrón, que es lo que daría el antialias exacto.
- **Bucles que se repiten.** Al evaluar una función PostScript, un píxel deja de iterar antes de tiempo solo si
  su estado se repite exactamente, bit a bit; los contadores se adelantan sumando, también de forma exacta.
- **El perfil PGO** (`cmd/gopdf/default.pgo`) sale de ejecutar las pruebas de la arena. Solo ayuda al compilador
  a decidir qué optimizar: no cambia ni un píxel.

## Pruebas

```sh
go test ./...
```

Hay pruebas que comparan la interpretación en paralelo con la secuencial bit a bit, el lector de números rápido
con el lento en millones de casos, el JIT con el intérprete PostScript, y los lectores de fuentes CFF con
`x/image/sfnt` en miles de glifos.

## Cómo se hizo

goPDF se ha escrito con la ayuda de Claude, el asistente de IA de Anthropic: diseño, código, pruebas y
mediciones, en sesiones guiadas por su autor.

## Licencia

MIT (ver [`LICENSE`](LICENSE)). `golang.org/x/image` y `golang.org/x/text` son BSD-3-Clause, y también las tablas de Adobe de `render/agl.go`, `render/cns1.go`, `render/verticales.go` y `render/cmaps.bin` (ver [`LICENSE-cmaps`](LICENSE-cmaps)).

El gopher del logo es un dibujo basado en el gopher de Go, diseñado por [Renee French](https://reneefrench.blogspot.com/)
y publicado bajo la licencia [Creative Commons Atribución 4.0](https://creativecommons.org/licenses/by/4.0/).
goPDF no es un proyecto oficial de Go.
