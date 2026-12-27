// Carga goPDF en un hilo aparte para que la página no se quede parada mientras dibuja.
importScripts('wasm_exec.js');

const listo = new Promise((si, no) => {
  self.gopdfListo = si;
  const go = new Go();
  const marca = new URL(self.location).searchParams.get('v') || '';
  fetch('gopdf.wasm?v=' + marca)
    .then(r => { if (!r.ok) throw new Error('gopdf.wasm: ' + r.status); return r.arrayBuffer(); })
    .then(b => WebAssembly.instantiate(b, go.importObject))
    .then(m => go.run(m.instance))
    .then(() => postMessage({ muerto: 'el programa se ha cerrado' }))
    .catch(e => { no(e); postMessage({ muerto: String(e) }); });
});
listo.catch(() => {});

self.onmessage = async ({ data: m }) => {
  let r;
  try {
    await listo;
    const t = performance.now();
    if (m.orden === 'abrir') r = gopdfAbrir(new Uint8Array(m.datos));
    else if (m.orden === 'tamano') r = gopdfTamano(m.n);
    else r = gopdfDibujar(m.n, m.ancho);
    r.ms = performance.now() - t;
  } catch (e) {
    r = { error: String(e) };
  }
  postMessage({ id: m.id, r }, r.puntos ? [r.puntos.buffer] : []);
};
