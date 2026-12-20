"""Decodificador PNG mínimo (8 bits, RGB/RGBA/gris) con numpy, para comparar con renders de macOS."""
import struct, zlib
import numpy as np

def leer_png(ruta):
    d = open(ruta, 'rb').read()
    i = 8
    idat = b''
    while i < len(d):
        n, = struct.unpack('>I', d[i:i + 4]); t = d[i + 4:i + 8]; c = d[i + 8:i + 8 + n]
        if t == b'IHDR':
            w, h, bd, ct = struct.unpack('>IIBB', c[:10])
        elif t == b'IDAT':
            idat += c
        i += 12 + n
    canales = {0: 1, 2: 3, 4: 2, 6: 4}[ct]
    raw = np.frombuffer(zlib.decompress(idat), np.uint8)
    st = w * canales
    out = np.zeros((h, st), np.int32)
    prev = np.zeros(st, np.int32)
    for y in range(h):
        f = raw[y * (st + 1)]
        fila = raw[y * (st + 1) + 1:(y + 1) * (st + 1)].astype(np.int32)
        if f == 0:
            r = fila
        elif f == 1:
            r = fila.copy()
            for x in range(canales, st):
                r[x] = (r[x] + r[x - canales]) & 255
        elif f == 2:
            r = (fila + prev) & 255
        elif f == 3:
            r = fila.copy()
            for x in range(st):
                a = r[x - canales] if x >= canales else 0
                r[x] = (r[x] + ((a + prev[x]) >> 1)) & 255
        else:
            r = fila.copy()
            for x in range(st):
                a = r[x - canales] if x >= canales else 0
                b = prev[x]; c = prev[x - canales] if x >= canales else 0
                p = a + b - c; pa, pb, pc = abs(p - a), abs(p - b), abs(p - c)
                pr = a if (pa <= pb and pa <= pc) else (b if pb <= pc else c)
                r[x] = (r[x] + pr) & 255
        out[y] = r
        prev = r
    img = out.reshape(h, w, canales).astype(np.uint8)
    if canales == 4:
        a = img[..., 3:4].astype(float) / 255
        img = (img[..., :3] * a + 255 * (1 - a)).round().astype(np.uint8)
    return img
