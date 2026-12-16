'use strict';
// code.dehuyz — terminal + project/session sidebar. Titles come from session files:
// always render them with textContent, never innerHTML.

const $ = (id) => document.getElementById(id);
const enc = new TextEncoder();
const state = { data: null, tmux: null, ws: null, retry: 0, collapsed: new Set(JSON.parse(localStorage.getItem('collapsed') || '[]')), showAll: new Set(), addOpen: new Set(), armed: null };

// ---------- terminal ----------
const term = new Terminal({
  cursorBlink: true, fontSize: 14, scrollback: 10000, allowProposedApi: false,
  fontFamily: '"Cascadia Mono", "JetBrains Mono", Menlo, Consolas, monospace',
  theme: { background: '#0d0b09', foreground: '#ece4d8', cursor: '#f5a524', selectionBackground: '#f5a52455' },
});
const fit = new FitAddon.FitAddon();
term.loadAddon(fit);
term.open($('term'));

term.attachCustomKeyEventHandler((e) => {
  if (e.type !== 'keydown') return true;
  const k = e.key.toLowerCase();
  // let the browser fire a real paste event (images are handled in onPaste)
  if ((e.ctrlKey || e.metaKey) && k === 'v') return false;
  // copy the selection instead of sending ^C when something is selected
  if ((e.ctrlKey || e.metaKey) && k === 'c' && term.hasSelection()) {
    navigator.clipboard.writeText(term.getSelection());
    term.clearSelection();
    return false;
  }
  return true;
});
term.onData((d) => send(d));
term.onBinary((d) => send(Uint8Array.from(d, (c) => c.charCodeAt(0))));

function send(data) {
  if (state.ws?.readyState === WebSocket.OPEN) state.ws.send(typeof data === 'string' ? enc.encode(data) : data);
}
function sendResize() {
  if (state.ws?.readyState === WebSocket.OPEN) state.ws.send(JSON.stringify({ t: 'resize', cols: term.cols, rows: term.rows }));
}
new ResizeObserver(() => { if (state.tmux) { fit.fit(); sendResize(); } }).observe($('term'));

function setStatus(s) { $('status-dot').dataset.s = s; }

function connect() {
  const name = state.tmux;
  if (!name) return;
  state.ws?.close();
  setStatus('wait');
  const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/term?tmux=${encodeURIComponent(name)}`);
  ws.binaryType = 'arraybuffer';
  state.ws = ws;
  ws.onopen = () => { state.retry = 0; setStatus('on'); fit.fit(); sendResize(); term.focus(); };
  ws.onmessage = (e) => term.write(new Uint8Array(e.data));
  ws.onclose = async (e) => {
    if (state.ws !== ws) return; // replaced by another connection
    setStatus('off');
    await refresh();
    const live = findSession((s) => s.tmux === name);
    if (e.code === 1000 || !live) {
      toast('Sesi selesai. Klik sesinya untuk melanjutkan.');
      return;
    }
    if (document.visibilityState === 'visible') {
      const wait = Math.min(10, 2 ** state.retry++) * 1000;
      setTimeout(() => { if (state.tmux === name && state.ws === ws) connect(); }, wait);
    }
  };
}
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && state.tmux && state.ws?.readyState === WebSocket.CLOSED) connect();
});

function attach(name, label) {
  state.tmux = name;
  history.replaceState(null, '', '#tmux=' + encodeURIComponent(name));
  $('empty').hidden = true;
  $('top-title').textContent = label || name;
  term.reset();
  connect();
  render();
  closeDrawer();
}

// ---------- api ----------
async function api(path, opts) {
  const r = await fetch(path, opts);
  if (r.status === 401) { location.href = '/login'; throw new Error('login'); }
  if (!r.ok) throw new Error((await r.text()) || r.statusText);
  return r.status === 204 ? null : r.json();
}

async function refresh() {
  try { state.data = await api('/api/projects'); render(); } catch (e) { if (e.message !== 'login') setStatus('off'); }
}

async function openSession(project, agent, id, label) {
  try {
    const r = await api('/api/sessions', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ project, agent, id }) });
    attach(r.tmux, label);
    refresh();
  } catch (e) { toast('Gagal membuka sesi: ' + e.message); }
}

async function killSession(name) {
  try {
    await api('/api/sessions?tmux=' + encodeURIComponent(name), { method: 'DELETE' });
    refresh();
  } catch (e) { toast('Gagal menutup: ' + e.message); }
}

function findSession(pred) {
  for (const p of state.data?.projects || []) for (const s of p.sessions) if (pred(s)) return { p, s };
  return null;
}

// ---------- images ----------
async function upload(file) {
  const fd = new FormData();
  fd.append('file', file, file.name || 'paste.png');
  toast('Mengunggah gambar…');
  const r = await api('/api/upload', { method: 'POST', body: fd });
  toast('Gambar masuk: ' + r.path.split('/').pop());
  return r.path;
}
const images = (list) => [...(list || [])].filter((f) => f.type.startsWith('image/'));

async function pasteImagesToTerm(files) {
  if (!state.tmux) { toast('Buka sesi dulu.'); return; }
  for (const f of files) {
    try { send(await upload(f) + ' '); } catch (e) { toast('Upload gagal: ' + e.message); }
  }
  term.focus();
}

$('term').addEventListener('paste', (e) => {
  const files = images(e.clipboardData?.files);
  if (!files.length) return; // text: let xterm handle it
  e.preventDefault();
  e.stopPropagation();
  pasteImagesToTerm(files);
}, true);
$('term').addEventListener('dragover', (e) => { e.preventDefault(); $('term').classList.add('drop'); });
$('term').addEventListener('dragleave', () => $('term').classList.remove('drop'));
$('term').addEventListener('drop', (e) => {
  e.preventDefault();
  $('term').classList.remove('drop');
  const files = images(e.dataTransfer?.files);
  if (files.length) pasteImagesToTerm(files);
});

// ---------- input bar ----------
const input = $('input-text');
const narrow = matchMedia('(max-width: 768px)');
function setInputVisible(v) {
  $('input').hidden = !v;
  $('toggle-input').setAttribute('aria-pressed', String(v));
  localStorage.setItem('input', v ? '1' : '0');
}
setInputVisible(localStorage.getItem('input') ? localStorage.getItem('input') === '1' : narrow.matches);
$('toggle-input').addEventListener('click', () => setInputVisible($('input').hidden));

$('input').addEventListener('submit', (e) => {
  e.preventDefault();
  const text = input.value;
  // bracketed paste keeps multi-line text as one prompt; then Enter submits it
  send(text ? '\x1b[200~' + text + '\x1b[201~\r' : '\r');
  input.value = '';
  if (!narrow.matches) term.focus();
});
input.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    if (e.isComposing || e.keyCode === 229) return;
    $('input').requestSubmit();
  }
});
input.addEventListener('paste', async (e) => {
  const files = images(e.clipboardData?.files);
  if (!files.length) return;
  e.preventDefault();
  for (const f of files) {
    try { input.value += (input.value && !input.value.endsWith(' ') ? ' ' : '') + await upload(f) + ' '; } catch (err) { toast('Upload gagal: ' + err.message); }
  }
});
$('attach').addEventListener('change', async (e) => {
  for (const f of images(e.target.files)) {
    try { input.value += (input.value && !input.value.endsWith(' ') ? ' ' : '') + await upload(f) + ' '; } catch (err) { toast('Upload gagal: ' + err.message); }
  }
  e.target.value = '';
});
document.querySelectorAll('.Key').forEach((b) => {
  // keep focus (and the phone keyboard) where it is
  b.addEventListener('pointerdown', (e) => e.preventDefault());
  b.addEventListener('click', () => send(JSON.parse('"' + b.dataset.key + '"')));
});

// ---------- sidebar ----------
const el = (tag, props = {}, ...kids) => {
  const n = Object.assign(document.createElement(tag), props);
  for (const k of kids) if (k != null) n.append(k);
  return n;
};
function ago(iso) {
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 60) return 'baru saja';
  if (s < 3600) return Math.floor(s / 60) + ' mnt lalu';
  if (s < 86400) return Math.floor(s / 3600) + ' jam lalu';
  return Math.floor(s / 86400) + ' hari lalu';
}

function render() {
  const d = state.data;
  if (!d) return;
  const q = $('filter').value.trim().toLowerCase();
  const ul = $('projects');
  const scroll = ul.scrollTop;
  ul.replaceChildren();
  for (const p of d.projects) {
    if (q && !p.name.toLowerCase().includes(q)) continue;
    const li = el('li', { className: 'Proj' });
    if (state.collapsed.has(p.path)) li.dataset.collapsed = '';
    const toggle = el('button', { className: 'Proj-toggle', type: 'button' },
      el('span', { className: 'chev', textContent: '▾', ariaHidden: 'true' }),
      el('span', { className: 'Proj-name', textContent: p.name }));
    toggle.setAttribute('aria-expanded', String(!state.collapsed.has(p.path)));
    toggle.onclick = () => {
      state.collapsed.has(p.path) ? state.collapsed.delete(p.path) : state.collapsed.add(p.path);
      localStorage.setItem('collapsed', JSON.stringify([...state.collapsed]));
      render();
    };
    const badge = el('span', { className: 'Badge', textContent: `${p.active}/${p.total}`, title: 'aktif / total sesi' });
    if (!p.active) badge.dataset.zero = '';
    const agents = el('div', { className: 'Agents', hidden: !state.addOpen.has(p.path) });
    for (const a of d.agents) {
      agents.append(el('button', { type: 'button', textContent: '+ ' + a, onclick: () => { state.addOpen.delete(p.path); openSession(p.path, a, '', `${p.name} · ${a} · baru`); } }));
    }
    const add = el('button', { className: 'Btn Proj-add', type: 'button', textContent: '+', ariaLabel: 'Sesi baru di ' + p.name });
    add.onclick = () => {
      state.addOpen.has(p.path) ? state.addOpen.delete(p.path) : state.addOpen.add(p.path);
      state.collapsed.delete(p.path);
      render();
    };
    li.append(el('div', { className: 'Proj-head' }, toggle, badge, add), agents);

    const list = el('ul', { className: 'Sessions' });
    const limit = state.showAll.has(p.path) ? Infinity : 10;
    p.sessions.slice(0, limit).forEach((s) => list.append(sessionRow(p, s)));
    if (p.sessions.length > limit) {
      list.append(el('li', {}, el('button', { className: 'More', type: 'button', textContent: `lihat semua (${p.sessions.length})`, onclick: () => { state.showAll.add(p.path); render(); } })));
    }
    li.append(list);
    ul.append(li);
  }
  ul.scrollTop = scroll;
}

function sessionRow(p, s) {
  const label = `${p.name} · ${s.agent} · ${s.title || s.id.slice(0, 8)}`;
  const b = el('button', { className: 'Sess', type: 'button', title: s.title },
    el('span', { className: 'Sess-dot' }),
    el('span', { className: 'Sess-title', textContent: s.title || '(tanpa judul)' }),
    el('span', { className: 'Tag', textContent: s.agent }),
    el('span', { className: 'Sess-meta', textContent: (s.tmux ? 'aktif · ' : '') + ago(s.mtime) }));
  if (s.tmux) b.dataset.live = '';
  if (s.tmux && s.tmux === state.tmux) b.setAttribute('aria-current', 'true');
  b.onclick = () => (s.tmux ? attach(s.tmux, label) : openSession(p.path, s.agent, s.id, label));
  const row = el('li', { className: 'Sess-row' }, b);
  if (s.tmux) {
    const k = el('button', { className: 'Btn Kill', type: 'button', textContent: '✕', ariaLabel: 'Tutup sesi ' + (s.title || '') });
    if (state.armed === s.tmux) { k.dataset.armed = ''; k.textContent = 'yakin?'; }
    k.onclick = () => {
      if (state.armed === s.tmux) { state.armed = null; return killSession(s.tmux); }
      state.armed = s.tmux;
      render();
      setTimeout(() => { if (state.armed === s.tmux) { state.armed = null; render(); } }, 3000);
    };
    row.append(k);
  }
  return row;
}
$('filter').addEventListener('input', render);

// ---------- drawer (narrow screens): popover + scroll snap, sheet on the right ----------
const drawer = $('drawer');
const scroller = drawer.querySelector('.Drawer-scroller');
const sheet = drawer.querySelector('.Drawer-sheet');
const openBtn = $('drawer-open');

function applyLayout() {
  if (narrow.matches) {
    drawer.setAttribute('popover', 'manual');
    drawer.setAttribute('role', 'dialog');
  } else {
    if (drawer.matches(':popover-open')) drawer.hidePopover();
    drawer.removeAttribute('popover');
    drawer.removeAttribute('role');
    drawer.removeAttribute('aria-modal');
    $('main').inert = false;
  }
  fit.fit();
}
narrow.addEventListener('change', applyLayout);
applyLayout();

async function openDrawer() {
  if (!narrow.matches) return;
  drawer.showPopover();
  $('main').inert = true;
  drawer.setAttribute('aria-modal', 'true');
  if (!CSS.supports('scroll-initial-target', 'nearest')) {
    scroller.scrollTo({ left: 0, behavior: 'instant' });
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  }
  scroller.scrollTo({ left: scroller.scrollWidth, behavior: 'auto' });
}
function closeDrawer() {
  if (!narrow.matches || !drawer.matches(':popover-open')) return;
  scroller.scrollTo({ left: 0, behavior: 'auto' });
}
function onDrawerClosed() {
  if (!drawer.hasAttribute('aria-modal')) return;
  drawer.hidePopover();
  $('main').inert = false;
  drawer.removeAttribute('aria-modal');
  openBtn.setAttribute('aria-expanded', 'false');
  if (state.tmux) term.focus(); else openBtn.focus();
}
const visible = 1 / window.innerWidth;
new IntersectionObserver((entries) => {
  const e = entries.at(-1);
  if (e.intersectionRatio < visible) onDrawerClosed();
  if (e.intersectionRatio === 1) openBtn.setAttribute('aria-expanded', 'true');
}, { root: drawer, threshold: [visible, 1] }).observe(sheet);
if (!CSS.supports('animation-timeline: scroll()')) {
  scroller.addEventListener('scroll', () => drawer.style.setProperty('--drawer-backdrop', scroller.scrollLeft / sheet.offsetWidth));
}
openBtn.addEventListener('click', openDrawer);
$('drawer-close').addEventListener('click', closeDrawer);
drawer.addEventListener('click', (e) => { if (narrow.matches && !sheet.contains(e.target)) closeDrawer(); });
document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && drawer.hasAttribute('aria-modal')) closeDrawer(); });

// ---------- misc ----------
let toastTimer;
function toast(msg) {
  const t = $('toast');
  t.textContent = msg;
  t.dataset.show = '';
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => delete t.dataset.show, 3000);
}

(async () => {
  await refresh();
  const m = location.hash.match(/tmux=([^&]+)/);
  const name = m && decodeURIComponent(m[1]);
  const found = name && findSession((s) => s.tmux === name);
  if (found) attach(name, `${found.p.name} · ${found.s.agent} · ${found.s.title || ''}`);
  setInterval(() => { if (document.visibilityState === 'visible') refresh(); }, 5000);
})();
