#!/usr/bin/env python3
"""verpng.py SALIDA.png A.ppm [B.ppm ...]: pone las imágenes lado a lado (reducidas a la mitad) en un PNG."""
import sys, zlib, struct
import numpy as np

def leer_ppm(ruta):
    d = open(ruta, 'rb').read()
    partes = d.split(maxsplit=4)
    w, h = int(partes[1]), int(partes[2])
    return np.frombuffer(partes[4][-w * h * 3:], np.uint8).reshape(h, w, 3)

def png(ruta, a):
    h, w, _ = a.shape
    raw = b''.join(b'\x00' + a[y].tobytes() for y in range(h))
    def chunk(t, d):
        return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d) & 0xffffffff)
    with open(ruta, 'wb') as f:
        f.write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0))
                + chunk(b'IDAT', zlib.compress(raw, 6)) + chunk(b'IEND', b''))

ims = [leer_ppm(p) for p in sys.argv[2:]]
red = int(__import__('os').environ.get('RED', '2'))
ims = [i[::red, ::red] for i in ims]
h = max(i.shape[0] for i in ims)
out = np.full((h, sum(i.shape[1] for i in ims) + 10 * (len(ims) - 1), 3), 128, np.uint8)
x = 0
for i in ims:
    out[:i.shape[0], x:x + i.shape[1]] = i
    x += i.shape[1] + 10
png(sys.argv[1], out)
