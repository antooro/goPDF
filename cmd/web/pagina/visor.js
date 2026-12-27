'use strict';
const $ = id => document.getElementById(id);
const hojas = $('hojas');
const MARGEN = 12, MAX_HOJAS = 20000, MAX_PUNTOS = 64 * 2 ** 20;
let obrero = null, esperan = new Map(), siguiente = 0;
let doc = null; // {paginas, tam, cajas, dibujadas}
let zoom = 1, ocupado = false;

function avisar(t) {
  $('aviso').textContent = t || '';
  $('aviso').hidden = !t;
}

// Un worker nuevo por documento: así se devuelve toda la memoria del anterior y se corta lo que estuviera dibujando.
function nuevoObrero() {
  if (obrero) obrero.terminate();
  esperan.forEach(f => f({ error: 'cancelado' }));
  esperan = new Map();
  const o = obrero = new Worker('trabajador.js?v=' + (document.currentScript?.dataset.v || ''));
  const morir = t => {
    if (o !== obrero) return;
    esperan.forEach(f => f({ error: t }));
    esperan = new Map();
    obrero = null;
    avisar('goPDF se ha parado: ' + t + '. Vuelve a abrir el PDF.');
  };
  o.onmessage = ({ data }) => {
    if (data.muerto) return morir(data.muerto);
    const f = esperan.get(data.id);
    esperan.delete(data.id);
    if (f) f(data.r);
  };
  o.onerror = e => morir(e.message || 'error al cargar');
}

function pedir(m, llevar) {
  return new Promise(si => {
    if (!obrero) return si({ error: 'no está en marcha' });
    m.id = siguiente++;
    esperan.set(m.id, si);
    obrero.postMessage(m, llevar || []);
  });
}

async function abrir(f) {
  if (!f) return;
  avisar('');
  nuevoObrero();
  doc = null;
  const mio = obrero;
  $('nombre').textContent = f.name;
  $('cual').textContent = 'Abriendo…';
  let datos;
  try { datos = await f.arrayBuffer(); } catch (e) { $('cual').textContent = ''; return avisar('No se puede leer: ' + e.message); }
  if (mio !== obrero) return; // han abierto otro mientras
  const r = await pedir({ orden: 'abrir', datos }, [datos]);
  if (mio !== obrero) return;
  if (r.error) { $('cual').textContent = ''; return avisar('No se puede abrir: ' + r.error); }
  const n = Math.min(r.paginas, MAX_HOJAS);
  const t = await pedir({ orden: 'tamano', n: 1 });
  if (mio !== obrero) return;
  const primero = t.error ? { ancho: 595, alto: 842 } : t;
  doc = { paginas: r.paginas, tam: new Array(n).fill(primero), medidas: new Set(t.error ? [] : [0]), cajas: [], hechas: new Map() };
  const trozo = document.createDocumentFragment();
  for (let i = 0; i < n; i++) {
    const d = document.createElement('div');
    d.className = 'hoja';
    d.setAttribute('role', 'img');
    d.setAttribute('aria-label', 'Página ' + (i + 1));
    doc.cajas.push(d);
    trozo.append(d);
  }
  hojas.replaceChildren(trozo);
  hojas.scrollTop = 0;
  zoom = 1;
  for (const b of ['menos', 'mas', 'ajustar']) $(b).disabled = false;
  if (r.paginas > n) avisar('Se enseñan las primeras ' + n + ' páginas de ' + r.paginas + '.');
  colocar(0);
}

const anchoHoja = () => Math.max(80, Math.min(hojas.clientWidth - 2 * MARGEN, 900) * zoom);

function medirCaja(i) {
  const t = doc.tam[i], w = anchoHoja(), s = doc.cajas[i].style;
  s.width = w + 'px';
  s.height = Math.max(1, w * t.alto / t.ancho) + 'px';
}

// colocar da a cada hoja su sitio sin perder el punto que se está leyendo. k: la hoja que queda arriba, si se sabe.
function colocar(k) {
  if (!doc) return;
  k ??= actual();
  const caja = doc.cajas[k];
  const parte = caja.offsetHeight ? (hojas.scrollTop - caja.offsetTop) / caja.offsetHeight : 0;
  for (let i = 0; i < doc.cajas.length; i++) medirCaja(i);
  hojas.scrollTop = caja.offsetTop - (parte ? 0 : MARGEN) + parte * caja.offsetHeight;
  $('ajustar').textContent = Math.round(zoom * 100) + ' %';
  trabajar();
}

// actual da la hoja que está en medio de la ventana.
function actual() {
  const y = hojas.scrollTop + hojas.clientHeight / 2;
  let a = 0, b = doc.cajas.length - 1;
  while (a < b) {
    const m = (a + b + 1) >> 1;
    if (doc.cajas[m].offsetTop <= y) a = m; else b = m - 1;
  }
  return a;
}

function puntosAncho(i) {
  const t = doc.tam[i];
  const w = Math.round(anchoHoja() * Math.min(devicePixelRatio || 1, 3));
  return Math.max(1, Math.min(w, Math.floor(Math.sqrt(MAX_PUNTOS * t.ancho / t.alto)) - 1));
}

// trabajar dibuja, de una en una, la hoja más cercana de las que hacen falta: siempre primero lo que se está viendo.
async function trabajar() {
  if (!doc) return;
  const k = actual();
  $('cual').textContent = (k + 1) + ' / ' + doc.paginas;
  if (ocupado) return;
  ocupado = true;
  try {
    for (;;) {
      const d = doc;
      if (!d) return;
      const c = actual();
      const i = [c, c + 1, c - 1, c + 2].find(i => i >= 0 && i < d.cajas.length && d.hechas.get(i) !== puntosAncho(i));
      for (const j of [...d.hechas.keys()]) if (Math.abs(j - c) > 4) { d.cajas[j].replaceChildren(); d.hechas.delete(j); }
      if (i === undefined) return;
      if (!d.medidas.has(i)) {
        d.medidas.add(i);
        const t = await pedir({ orden: 'tamano', n: i + 1 });
        if (d !== doc) continue;
        if (!t.error && t.ancho > 0 && t.alto > 0) { d.tam[i] = t; medirCaja(i); }
        continue; // al cambiar de tamaño puede ser otra la que se ve
      }
      const ancho = puntosAncho(i);
      const r = await pedir({ orden: 'dibujar', n: i + 1, ancho });
      if (d !== doc) continue;
      d.hechas.set(i, ancho);
      if (r.error) {
        const p = document.createElement('p');
        p.textContent = 'No se puede dibujar esta página: ' + r.error;
        d.cajas[i].replaceChildren(p);
        continue;
      }
      const l = document.createElement('canvas');
      l.width = r.ancho; l.height = r.alto;
      l.getContext('2d').putImageData(new ImageData(r.puntos, r.ancho, r.alto), 0, 0);
      d.cajas[i].replaceChildren(l);
      d.cajas[i].dataset.ms = Math.round(r.ms);
    }
  } finally { ocupado = false; }
}

function acercar(f) { zoom = f ? Math.min(6, Math.max(.25, zoom * f)) : 1; colocar(); }

$('mas').onclick = () => acercar(1.25);
$('menos').onclick = () => acercar(1 / 1.25);
$('ajustar').onclick = () => acercar(0);
$('fichero').onchange = e => { abrir(e.target.files[0]); e.target.value = ''; };
hojas.addEventListener('scroll', trabajar, { passive: true });
let espera;
addEventListener('resize', () => { clearTimeout(espera); espera = setTimeout(() => colocar(), 120); });
addEventListener('dragover', e => { e.preventDefault(); hojas.classList.add('encima'); });
addEventListener('dragleave', e => { if (!e.relatedTarget) hojas.classList.remove('encima'); });
addEventListener('drop', e => { e.preventDefault(); hojas.classList.remove('encima'); abrir(e.dataTransfer.files[0]); });
