#!/usr/bin/env python3
"""Ejecuta goPDF sobre las pruebas de pdf-arena y compara con las referencias que haya."""
import json, os, subprocess, sys, time
import numpy as np

ARENA = os.path.expanduser('~/Documents/pdf-arena/out')
BIN = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), 'bin', 'gopdf')
SAL = sys.argv[1] if len(sys.argv) > 1 else '/tmp/gopdf_run'
SOLO = sys.argv[2:]
LIMITE = float(os.environ.get('LIMITE', '300'))
PRUEBAS = [(n, [1]) for n in ['fractal', 'gigapixel', 'abismo', 'malla', 'infinito', 'babel', 'oraculo',
                               'firmamento', 'enigma', 'guiones', 'ovillo', 'cebolla']]
PRUEBAS[4] = ('infinito', [1, 982335, 999999])
PRUEBAS[5] = ('babel', [1, 2])

def leer_ppm(ruta):
    with open(ruta, 'rb') as f:
        d = f.read()
    partes = d.split(maxsplit=4)
    w, h = int(partes[1]), int(partes[2])
    return np.frombuffer(partes[4][-w * h * 3:], np.uint8).reshape(h, w, 3)

os.makedirs(SAL, exist_ok=True)
for nombre, pags in PRUEBAS:
    if SOLO and nombre not in SOLO:
        continue
    for p in pags:
        pdf = os.path.join(ARENA, f'singularidad_{nombre}.pdf')
        pref = os.path.join(SAL, nombre)
        t = time.time()
        try:
            r = subprocess.run([BIN, pdf, '1000', pref, str(p)], capture_output=True, text=True, timeout=LIMITE)
            out = r.stdout
            err = r.stderr[-300:]
        except subprocess.TimeoutExpired:
            print(f'{nombre:11s} p{p:<7d} LIMITE {time.time() - t:.1f}s')
            continue
        paso = [json.loads(l) for l in out.splitlines() if l.startswith('{')]
        pg = [x for x in paso if x.get('paso') == 'pagina']
        if not pg or 'error' in pg[-1]:
            print(f'{nombre:11s} p{p:<7d} ERROR {pg[-1] if pg else ""} {err}')
            continue
        s = pg[-1]['s']
        img = leer_ppm(f'{pref}_p{p}.ppm')
        extra = ''
        ref = os.path.join(ARENA, 'medidas', f'referencia_{nombre}_p{p}.ppm')
        if os.path.exists(ref):
            rf = leer_ppm(ref)
            if rf.shape == img.shape:
                dif = np.abs(rf.astype(int) - img.astype(int))
                extra = f'dif media {dif.mean():.2f} p99 {np.percentile(dif, 99):.0f}'
            else:
                extra = f'tamaño distinto {rf.shape} vs {img.shape}'
        uni = ' UNIFORME' if img.min() == img.max() else ''
        print(f'{nombre:11s} p{p:<7d} {s:8.3f}s  {img.shape[1]}x{img.shape[0]}{uni}  {extra}', flush=True)
