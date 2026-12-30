#!/usr/bin/env python3
"""Junta los CMap predefinidos de Adobe (cmap-resources) en render/cmaps.bin, que lee render/cmapsadobe.go.

  python3 herramientas/cmaps.py CARPETA   # la que tiene Adobe-CNS1, Adobe-GB1, Adobe-Japan1...

Fichero: cuántos (varint) y, de cada uno, nombre (largo y octetos), y lo que ocupan sus datos comprimidos; después, los
datos seguidos. Los datos, varints: el nombre del CMap del que parte (largo y octetos), los espacios de códigos (cuántos;
octetos, primero, último), y las dos listas de rangos, la de CID y la de notdef: cuántos y, por columnas, octetos del
código, salto desde el final del anterior, códigos de más y salto del CID (en zigzag) desde donde seguiría el anterior."""
import glob, os, re, sys, zlib

def varint(v):
    b = bytearray()
    while v > 127:
        b.append(v & 127 | 128)
        v >>= 7
    b.append(v)
    return bytes(b)

def texto(s):
    return varint(len(s)) + s.encode()

def leer(ruta):
    t = re.sub(r'%.*', '', open(ruta, encoding='latin1').read())
    usa = re.search(r'/([\w-]+)\s+usecmap', t)
    def seccion(n):
        return ' '.join(re.findall(r'begin%s\b(.*?)end%s\b' % (n, n), t, re.S))
    par = r'<([0-9a-fA-F]+)>\s*<([0-9a-fA-F]+)>'
    esp = [(len(a) // 2, int(a, 16), int(b, 16)) for a, b in re.findall(par, seccion('codespacerange'))]
    listas = []
    for q in ('cid', 'notdef'):
        l = [(len(a) // 2, int(a, 16), int(b, 16), int(c)) for a, b, c in re.findall(par + r'\s+(\d+)', seccion(q + 'range'))]
        l += [(len(a) // 2, int(a, 16), int(a, 16), int(c)) for a, c in re.findall(r'<([0-9a-fA-F]+)>\s+(\d+)', seccion(q + 'char'))]
        l.sort()
        j = []
        for n, a, b, c in l:
            if j and j[-1][0] == n:
                assert a > j[-1][2], (ruta, hex(a))
                if q == 'cid' and a == j[-1][2] + 1 and c == j[-1][3] + a - j[-1][1]:
                    j[-1][2] = b
                    continue
            j.append([n, a, b, c])
        listas.append(j)
    return usa.group(1) if usa else '', esp, listas

def datos(usa, esp, listas):
    s = texto(usa) + varint(len(esp)) + b''.join(varint(n) + varint(a) + varint(b) for n, a, b in esp)
    for l in listas:
        cols = [bytearray() for _ in range(4)]
        n0, fin, cid = 0, 0, 0
        for n, a, b, c in l:
            if n != n0:
                fin = 0
            d = c - cid
            for col, v in zip(cols, (n, a - fin, b - a, 2 * d if d >= 0 else -2 * d - 1)):
                col += varint(v)
            n0, fin, cid = n, b, c + b - a
        s += varint(len(l)) + b''.join(bytes(c) for c in cols)
    return s

todo = {}
for f in sorted(glob.glob(os.path.join(sys.argv[1], 'Adobe-*', '*'))):
    n = os.path.basename(f)
    if 'UCS2' in n and not n.startswith('Uni') or re.match(r'Adobe-\w+-(?!\d$)', n):
        continue  # las de ir y volver de Unicode no son predefinidas
    todo[n] = leer(f)
for n, (usa, _, _) in todo.items():
    assert not usa or usa in todo, (n, usa)
def comprime(s):
    c = zlib.compressobj(9, zlib.DEFLATED, -15)
    return c.compress(s) + c.flush()
z = {n: comprime(datos(*v)) for n, v in todo.items()}
sal = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), 'render', 'cmaps.bin')
with open(sal, 'wb') as f:
    f.write(varint(len(z)) + b''.join(texto(n) + varint(len(b)) for n, b in z.items()) + b''.join(z.values()))
print(len(z), 'CMap,', os.path.getsize(sal), 'octetos')
