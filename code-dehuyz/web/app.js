'use strict';
// code.dehuyz — terminal + project/session sidebar. Titles come from session files:
// always render them with textContent, never innerHTML.

const $ = (id) => document.getElementById(id);
const enc = new TextEncoder();
const state = { data: null, tmux: null, ws: null, retry: 0, collapsed: new Set(JSON.parse(localStorage.getItem('collapsed') || '[]')), showAll: new Set(), addOpen: new Set(), armed: null, armedAt: 0, filesPath: null, filesParent: null, pick: null, pickParent: null };

// ---------- terminal ----------
const term = new Terminal({
  cursorBlink: true, fontSize: 14, scrollback: 10000, allowProposedApi: false,
  fontFamily: '"Cascadia Mono", "JetBrains Mono", Menlo, Consolas, monospace',
  theme: { background: '#0a0a0a', foreground: '#ededed', cursor: '#ededed', selectionBackground: '#ffffff38' },
});
const fit = new FitAddon.FitAddon();
term.loadAddon(fit);
term.open($('term'));
// xterm measures cells once; re-measure after the bundled font arrives (Windows 10, phones)
document.fonts.load('14px "Cascadia Mono"').then(() => {
  const f = term.options.fontFamily;
  term.options.fontFamily = 'monospace';
  term.options.fontFamily = f;
  if (state.tmux) { fit.fit(); sendResize(); }
});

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
// Agents and tmux own the mouse, so a drag never becomes an xterm selection: they send the copied
// text as OSC 52 instead. Write only; a "?" query must never leak the clipboard to the terminal.
term.parser.registerOscHandler(52, (data) => {
  const b64 = data.slice(data.indexOf(';') + 1);
  if (!b64 || b64 === '?') return true;
  let text;
  try { text = new TextDecoder().decode(Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))); } catch { return true; }
  (navigator.clipboard?.writeText(text) ?? Promise.reject())
    .then(() => toast('Disalin'), () => toast('Browser menolak menyalin. Coba Shift + drag, lalu Ctrl+C.'));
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
  try {
    const d = await api('/api/projects');
    if (state.data && d.version !== state.data.version) { location.reload(); return; } // the app updated itself
    state.data = d; render(); renderUpdate(d);
  } catch (e) { if (e.message !== 'login') setStatus('off'); }
}

async function openSession(project, agent, id, label, flags = []) {
  try {
    const r = await api('/api/sessions', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ project, agent, id, flags }) });
    attach(r.tmux, label);
    refresh();
  } catch (e) { toast('Gagal membuka sesi: ' + e.message); }
}

async function killSession(name) {
  try {
    await refresh(); // the list may be up to 5s old; a first message sent just now binds the transcript
    const hasChat = !!findSession((x) => x.tmux === name)?.s.id;
    await api('/api/sessions?tmux=' + encodeURIComponent(name), { method: 'DELETE' });
    if (!hasChat) toast('Sesi ditutup. Belum ada chat, jadi tidak ada yang disimpan di daftar.');
    refresh();
  } catch (e) { toast('Gagal menutup: ' + e.message); }
}

async function trashSession(project, s) {
  try {
    await api('/api/sessions/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ project, agent: s.agent, id: s.id }) });
    toast('Sesi dipindah ke Sampah. Bisa dipulihkan selama 24 jam.');
    refresh();
  } catch (e) { toast('Gagal menghapus: ' + e.message); }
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
  toast('Gambar masuk: ' + base(r.path));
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
// A finger drag sends no wheel events, so tmux (mouse on) never scrolled on phones; turn drags into wheels.
let touchY = null;
$('term').addEventListener('touchstart', (e) => { touchY = e.touches.length === 1 ? e.touches[0].clientY : null; }, { passive: true });
$('term').addEventListener('touchmove', (e) => {
  if (touchY === null) return;
  const t = e.touches[0];
  term.element.querySelector('.xterm-screen').dispatchEvent(new WheelEvent('wheel', {
    deltaY: touchY - t.clientY, deltaMode: WheelEvent.DOM_DELTA_PIXEL, clientX: t.clientX, clientY: t.clientY, bubbles: true, cancelable: true,
  }));
  touchY = t.clientY;
}, { passive: true });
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

// The compose box is a contenteditable so Android keyboards can paste clipboard images into it.
const inputText = () => input.innerText.replace(/\u00a0/g, ' ').replace(/\n$/, '');
function insertText(text) {
  input.focus();
  if (!document.execCommand('insertText', false, text)) input.append(text); // execCommand keeps undo + caret
}
async function attachImages(files) {
  for (const f of files) {
    try {
      const path = await upload(f);
      const t = inputText();
      insertText((t && !/\s$/.test(t) ? ' ' : '') + path + ' ');
    } catch (err) { toast('Upload gagal: ' + err.message); }
  }
}

$('input').addEventListener('submit', (e) => {
  e.preventDefault();
  const text = inputText();
  // bracketed paste keeps multi-line text as one prompt; then Enter submits it
  send(text ? '\x1b[200~' + text + '\x1b[201~\r' : '\r');
  input.replaceChildren();
  if (!narrow.matches) term.focus();
});
input.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    if (e.isComposing || e.keyCode === 229) return;
    $('input').requestSubmit();
  }
});
input.addEventListener('paste', (e) => {
  e.preventDefault(); // never let HTML/images land in the box as markup
  const files = images(e.clipboardData?.files);
  if (files.length) attachImages(files);
  else insertText(e.clipboardData?.getData('text/plain') || '');
});
// Some keyboards insert an image element instead of firing paste: upload it and drop the element.
new MutationObserver(async () => {
  for (const img of input.querySelectorAll('img')) {
    const src = img.src;
    img.remove();
    try {
      const blob = await (await fetch(src)).blob();
      if (blob.type.startsWith('image/')) attachImages([new File([blob], 'paste.' + (blob.type.split('/')[1] || 'png'), { type: blob.type })]);
    } catch (err) { toast('Gambar tidak bisa dibaca: ' + err.message); }
  }
  // keep the box plain text: unwrap anything else rich (bold, links) a keyboard may add
  for (const n of input.querySelectorAll(':not(br):not(div)')) n.replaceWith(n.textContent);
}).observe(input, { childList: true, subtree: true });
$('attach').addEventListener('change', async (e) => {
  await attachImages(images(e.target.files));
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
const SVG = 'http://www.w3.org/2000/svg';
function icon(id) {
  const s = document.createElementNS(SVG, 'svg');
  s.setAttribute('aria-hidden', 'true');
  const u = document.createElementNS(SVG, 'use');
  u.setAttribute('href', '#i-' + id);
  s.append(u);
  return s;
}
function iconBtn(id, label, onclick, cls = '') {
  const b = el('button', { className: ('Icon ' + cls).trim(), type: 'button', title: label, onclick });
  b.setAttribute('aria-label', label);
  b.append(icon(id));
  return b;
}
function ago(iso) {
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 60) return 'baru saja';
  if (s < 3600) return Math.floor(s / 60) + ' mnt lalu';
  if (s < 86400) return Math.floor(s / 3600) + ' jam lalu';
  return Math.floor(s / 86400) + ' hari lalu';
}
function size(n) {
  if (n < 1024) return n + ' B';
  const u = ['KB', 'MB', 'GB', 'TB'];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return (n < 10 ? n.toFixed(1) : Math.round(n)) + ' ' + u[i];
}
// paths are the server's: "/home/x" on the VPS, "D:\\x" on Windows
const winPath = (p) => /^[A-Za-z]:\\|^\\\\/.test(p);
const sepOf = (p) => (winPath(p) ? '\\' : '/');
const base = (p) => p.split(/[\\/]/).filter(Boolean).pop() || p;
const join = (dir, name) => (dir.endsWith(sepOf(dir)) ? dir : dir + sepOf(dir)) + name;
// crumbs("D:\\a\\b") -> D:\\, D:\\a, D:\\a\\b; crumbs("/a/b") -> /, /a, /a/b
function crumbs(p) {
  const sep = sepOf(p);
  const parts = p.split(sep).filter(Boolean);
  const out = sep === '/' ? [{ name: '/', to: '/' }] : [];
  let to = sep === '/' ? '/' : '';
  parts.forEach((name, i) => {
    to = sep === '/' ? join(to, name) : i === 0 ? name + sep : join(to, name);
    out.push({ name, to });
  });
  return out;
}

// two-step confirm without browser dialogs; survives the 5 s re-render via state.armed
function confirmable(btn, key, armedText, action) {
  if (state.armed === key) {
    btn.dataset.armed = '';
    btn.replaceChildren(armedText);
  }
  btn.onclick = () => {
    if (state.armed === key) {
      if (Date.now() - state.armedAt < 500) return; // a double tap must not confirm by itself
      state.armed = null;
      return action();
    }
    state.armed = key;
    state.armedAt = Date.now();
    render();
    setTimeout(() => { if (state.armed === key) { state.armed = null; render(); } }, 3000);
  };
}

function render() {
  const d = state.data;
  if (!d) return;
  $('projects-empty').hidden = d.projects.length > 0;
  renderStart(d);
  const q = $('filter').value.trim().toLowerCase();
  const ul = $('projects');
  const scroll = ul.scrollTop;
  ul.replaceChildren();
  for (const p of d.projects) {
    if (q && !p.name.toLowerCase().includes(q) && !p.path.toLowerCase().includes(q)) continue;
    const li = el('li', { className: 'Proj' });
    const collapsed = state.collapsed.has(p.path);
    if (collapsed) li.dataset.collapsed = '';
    const toggle = el('button', { className: 'Proj-toggle', type: 'button', title: p.path },
      icon('chevron'), el('span', { className: 'Proj-name', textContent: p.name }));
    toggle.setAttribute('aria-expanded', String(!collapsed));
    toggle.onclick = () => {
      collapsed ? state.collapsed.delete(p.path) : state.collapsed.add(p.path);
      localStorage.setItem('collapsed', JSON.stringify([...state.collapsed]));
      render();
    };
    const badge = el('span', { className: 'Badge', textContent: `${p.active}/${p.total}`, title: 'aktif / total sesi' });
    if (!p.active) badge.dataset.zero = '';
    const add = iconBtn('plus', 'Sesi baru di ' + p.name, () => {
      state.addOpen.has(p.path) ? state.addOpen.delete(p.path) : state.addOpen.add(p.path);
      state.collapsed.delete(p.path);
      render();
    }, 'Proj-add');
    const files = iconBtn('folder', 'File di ' + p.name, () => showFiles(p.path));
    const remove = iconBtn('x', 'Hapus ' + p.name + ' dari daftar');
    confirmable(remove, 'proj:' + p.path, 'hapus?', () => removeProject(p.path));
    li.append(el('div', { className: 'Proj-head' }, toggle, badge, add, files, remove));

    const agents = el('div', { className: 'Agents', hidden: !state.addOpen.has(p.path) });
    for (const a of d.agents) {
      agents.append(el('button', { type: 'button', textContent: '+ ' + a, title: missing(a) ? a + ' belum terpasang: dipasang dulu, lalu terbuka' : 'Sesi baru ' + a, onclick: () => { state.addOpen.delete(p.path); openSession(p.path, a, '', `${p.name} · ${a} · baru`); } }));
    }
    agents.append(el('button', { type: 'button', className: 'Agents-opts', textContent: 'opsi…', title: 'Sesi baru dengan flag tambahan, mis. --chrome', onclick: () => openOpts(p) }));
    li.append(agents);

    const list = el('ul', { className: 'Sessions' });
    const limit = state.showAll.has(p.path) ? Infinity : 10;
    p.sessions.slice(0, limit).forEach((s) => list.append(sessionRow(p, s)));
    if (p.sessions.length > limit) {
      list.append(el('li', {}, el('button', { className: 'More', type: 'button', textContent: `Lihat semua (${p.sessions.length})`, onclick: () => { state.showAll.add(p.path); render(); } })));
    }
    li.append(list);
    ul.append(li);
  }
  ul.scrollTop = scroll;
}

const missing = (a) => !!state.data?.agentsMissing?.includes(a);
// The main area walks a new user through it: pick a folder, then pick an agent.
const AGENT_TEXT = { claude: 'Claude Code dari Anthropic', omp: 'Bisa memakai banyak penyedia AI', agy: 'Antigravity dari Google' };
const FLAG_TEXT = { '--chrome': 'Boleh memakai browser Chrome', '--dangerously-skip-permissions': 'Kerjakan tanpa minta izin (berisiko)' };
function renderStart(d) {
  if ($('empty').hidden) return;
  const p = d.projects.find((x) => x.path === state.newProject) || (d.projects.length === 1 ? d.projects[0] : null);
  // the 5 s refresh must not replace a button under the user's finger or keyboard focus
  const key = JSON.stringify([d.projects.length > 0, p?.path, d.agents, d.agentsMissing]);
  if (state.startKey === key) return;
  state.startKey = key;
  const text = $('empty-text'), box = $('start'), note = $('start-note');
  note.hidden = true;
  if (!d.projects.length) {
    text.replaceChildren(el('b', { textContent: 'Mulai dari folder project.' }), ' Pilih folder tempat Claude, omp, atau agy akan bekerja.');
    box.replaceChildren(el('button', { className: 'Btn Btn-primary', type: 'button', textContent: 'Pilih folder', onclick: () => $('add-project').click() }));
  } else if (p) {
    text.replaceChildren('Mulai sesi baru di ', el('b', { textContent: p.name }), ' dengan:');
    box.replaceChildren(...d.agents.map((a) => el('button', { className: 'Btn Start-agent', type: 'button', onclick: () => openSession(p.path, a, '', `${p.name} · ${a} · baru`) },
      el('b', { textContent: a }), el('span', { className: 'Muted', textContent: [AGENT_TEXT[a], missing(a) && 'belum terpasang'].filter(Boolean).join(' · ') }))));
    note.hidden = !d.agents.some(missing);
    note.textContent = 'Yang belum terpasang akan dipasang dulu dari situs resminya, lalu langsung terbuka.';
  } else {
    text.replaceChildren(el('b', { textContent: 'Pilih sesi' }), ' di sidebar, atau tekan ', el('b', { textContent: '+' }), ' pada project untuk sesi baru.');
    box.replaceChildren();
  }
}

function sessionRow(p, s) {
  const label = `${p.name} · ${s.agent} · ${s.title || s.id.slice(0, 8)}`;
  const b = el('button', { className: 'Sess', type: 'button', title: s.title },
    el('span', { className: 'Sess-dot' }),
    el('span', { className: 'Sess-title', textContent: s.id ? s.title || '(tanpa judul)' : 'Sesi baru · belum ada chat' }),
    el('span', { className: 'Tag', textContent: s.agent }),
    el('span', { className: 'Sess-meta', textContent: (s.tmux ? 'aktif · ' : '') + ago(s.mtime) }));
  if (s.tmux) b.dataset.live = '';
  if (s.tmux && s.tmux === state.tmux) b.setAttribute('aria-current', 'true');
  b.onclick = () => (s.tmux ? attach(s.tmux, label) : openSession(p.path, s.agent, s.id, label));
  const row = el('li', { className: 'Sess-row' }, b);
  if (s.tmux) {
    // Claude/omp only save a transcript after the first message, so an empty session can't be resumed.
    const k = iconBtn('x', s.id ? 'Tutup sesi ' + (s.title || '') : 'Tutup sesi baru (belum ada chat, tidak tersimpan)');
    if (!s.id) k.title = 'Belum ada chat: sesi ini hilang kalau ditutup';
    confirmable(k, 'sess:' + s.tmux, 'tutup?', () => killSession(s.tmux));
    row.append(k);
  } else if (s.id) {
    const d = iconBtn('trash', 'Hapus sesi ' + (s.title || ''));
    d.title = 'Pindah ke Sampah (bisa dipulihkan 24 jam)';
    d.onclick = () => askDelete(p, s);
    row.append(d);
  }
  return row;
}
$('filter').addEventListener('input', render);

async function removeProject(path) {
  try {
    await api('/api/projects?path=' + encodeURIComponent(path), { method: 'DELETE' });
    toast('Project dihapus dari daftar. File-nya tidak disentuh.');
    refresh();
  } catch (e) { toast(e.message); }
}

// ---------- tabs ----------
const tabs = { projects: $('tab-projects'), files: $('tab-files') };
function selectTab(which) {
  for (const [k, t] of Object.entries(tabs)) {
    const on = k === which;
    t.setAttribute('aria-selected', String(on));
    t.tabIndex = on ? 0 : -1;
    $('panel-' + k).hidden = !on;
  }
  if (which === 'files' && !state.filesPath) {
    const cur = findSession((s) => s.tmux && s.tmux === state.tmux);
    showFiles(cur?.p.path || state.data?.projects[0]?.path || state.data?.home);
  }
}
tabs.projects.onclick = () => selectTab('projects');
tabs.files.onclick = () => selectTab('files');
$('drawer').querySelector('.Tabs').addEventListener('keydown', (e) => {
  if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
  const next = tabs.projects.getAttribute('aria-selected') === 'true' ? 'files' : 'projects';
  selectTab(next);
  tabs[next].focus();
});

// ---------- file explorer ----------
async function showFiles(path) {
  state.filesPath = path;
  if ($('panel-files').hidden) selectTab('files');
  let r;
  try { r = await api('/api/fs/list?path=' + encodeURIComponent(path)); } catch (e) {
    $('files').replaceChildren();
    $('files-empty').hidden = false;
    $('files-empty-text').textContent = 'Tidak bisa membuka folder: ' + e.message;
    return;
  }
  state.filesPath = r.path;
  state.filesParent = r.parent;
  const bar = $('crumbs');
  bar.replaceChildren();
  crumbs(r.path).forEach(({ name, to }, i) => {
    if (i && name !== '/' && !(i === 1 && sepOf(r.path) === '/')) bar.append(el('span', { textContent: sepOf(r.path) }));
    bar.append(el('button', { type: 'button', textContent: name, title: to, onclick: () => showFiles(to) }));
  });
  bar.scrollLeft = bar.scrollWidth;
  $('files-up').disabled = r.parent === r.path;

  const ul = $('files');
  ul.replaceChildren();
  for (const f of r.entries) {
    const full = join(r.path, f.name);
    let row;
    if (f.dir) {
      row = el('button', { className: 'File', type: 'button', title: full, onclick: () => showFiles(full) },
        icon('folder'), el('span', { className: 'File-name', textContent: f.name }), el('span'));
      row.dataset.dir = '';
    } else {
      row = el('a', { className: 'File', href: '/api/fs/download?path=' + encodeURIComponent(full), download: f.name, title: 'Download ' + f.name },
        icon('file'), el('span', { className: 'File-name', textContent: f.name }),
        el('span', { className: 'File-meta', textContent: size(f.size) }));
      const dl = icon('download');
      dl.classList.add('dl');
      row.append(dl);
    }
    if (f.name.startsWith('.')) row.dataset.hidden = '';
    ul.append(el('li', {}, row));
  }
  $('files-empty').hidden = r.entries.length > 0;
  $('files-empty-text').textContent = 'Folder ini kosong.';
  ul.scrollTop = 0;
}
$('files-up').onclick = () => state.filesParent && showFiles(state.filesParent);
$('files-refresh').onclick = () => showFiles(state.filesPath || state.data?.home);

// Upload into the folder being browsed; the server never overwrites (it adds " (1)").
function uploadTo(dir, file) {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open('POST', '/api/fs/upload?' + new URLSearchParams({ dir, name: file.name }));
    x.upload.onprogress = (e) => e.lengthComputable && toast(`Mengupload ${file.name}… ${Math.floor(e.loaded / e.total * 100)}%`);
    x.onload = () => {
      if (x.status === 401) { location.href = '/login'; return; }
      if (x.status === 413) return reject(new Error('file terlalu besar (maks 100 MB)'));
      x.status === 200 ? resolve(JSON.parse(x.responseText).path) : reject(new Error(x.responseText.trim() || x.statusText));
    };
    x.onerror = () => reject(new Error('koneksi terputus'));
    x.send(file);
  });
}
async function uploadFiles(files) {
  const dir = state.filesPath;
  if (!dir || !files.length) return;
  let ok = 0;
  for (const f of files) {
    try { await uploadTo(dir, f); ok++; } catch (e) { toast(`Upload ${f.name} gagal: ${e.message}`); }
  }
  if (ok) toast(ok === 1 ? `Terupload: ${files[0].name}` : `${ok} file terupload`);
  if (state.filesPath === dir) showFiles(dir);
}
$('files-upload').onclick = () => $('files-pick').click();
$('files-pick').onchange = (e) => { uploadFiles([...e.target.files]); e.target.value = ''; };
const filesPanel = $('panel-files');
filesPanel.addEventListener('dragover', (e) => { if (e.dataTransfer.types.includes('Files')) { e.preventDefault(); filesPanel.dataset.drop = ''; } });
filesPanel.addEventListener('dragleave', (e) => { if (!filesPanel.contains(e.relatedTarget)) delete filesPanel.dataset.drop; });
filesPanel.addEventListener('drop', (e) => { e.preventDefault(); delete filesPanel.dataset.drop; uploadFiles([...e.dataTransfer.files]); });

// ---------- add-project picker ----------
const picker = $('picker');
const pickErr = (m) => { $('picker-err').textContent = m || ''; };
async function pickerGo(path) {
  try {
    const r = await api('/api/fs/list?path=' + encodeURIComponent(path));
    state.pick = r.path;
    state.pickParent = r.parent;
    $('picker-path').value = r.path;
    $('picker-up').disabled = r.parent === r.path;
    pickErr();
    const ul = $('picker-dirs');
    ul.replaceChildren();
    const dirs = r.entries.filter((f) => f.dir && !f.name.startsWith('.'));
    for (const f of dirs) {
      const full = join(r.path, f.name);
      const b = el('button', { className: 'File', type: 'button', title: full, onclick: () => pickerGo(full) },
        icon('folder'), el('span', { className: 'File-name', textContent: f.name }), el('span'));
      b.dataset.dir = '';
      ul.append(el('li', {}, b));
    }
    if (!dirs.length) ul.append(el('li', { className: 'Dirs-empty', textContent: 'Tidak ada subfolder.' }));
  } catch (e) { pickErr(e.message); }
}
$('add-project').onclick = () => {
  pickErr();
  $('picker-new').value = '';
  picker.showModal();
  pickerGo(state.pick || state.data?.home);
};
const onEnter = (input, fn) => input.addEventListener('keydown', (e) => {
  if (e.key !== 'Enter') return;
  e.preventDefault(); // the form's first button would close the dialog
  if (e.isComposing || e.keyCode === 229) return;
  fn();
});
onEnter($('picker-path'), () => pickerGo($('picker-path').value.trim()));
$('picker-up').onclick = () => state.pickParent && pickerGo(state.pickParent);
async function mkdir() {
  const name = $('picker-new').value.trim();
  if (!name) { pickErr('Isi nama folder baru dulu.'); return; }
  try {
    const r = await api('/api/fs/mkdir', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path: state.pick, name }) });
    $('picker-new').value = '';
    pickerGo(r.path);
  } catch (e) { pickErr(e.message); }
}
$('picker-mkdir').onclick = mkdir;
onEnter($('picker-new'), mkdir);
$('picker-add').onclick = async () => {
  const path = $('picker-path').value.trim();
  try {
    const r = await api('/api/projects', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path }) });
    picker.close();
    state.collapsed.delete(r.path);
    state.newProject = r.path;
    toast('Project ditambahkan: ' + base(r.path));
    await refresh();
  } catch (e) { pickErr(e.message); }
};

// ---------- drawer (narrow screens): popover + scroll snap, sheet on the left ----------
const drawer = $('drawer');
const scroller = drawer.querySelector('.Drawer-scroller');
const sheet = drawer.querySelector('.Drawer-sheet');
const openBtn = $('drawer-open');
const closedLeft = () => scroller.scrollWidth;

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
    scroller.scrollTo({ left: closedLeft(), behavior: 'instant' });
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  }
  scroller.scrollTo({ left: 0, behavior: 'auto' });
}
function closeDrawer() {
  if (!narrow.matches || !drawer.matches(':popover-open')) return;
  scroller.scrollTo({ left: closedLeft(), behavior: 'auto' });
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
  scroller.addEventListener('scroll', () => drawer.style.setProperty('--drawer-backdrop', 1 - scroller.scrollLeft / sheet.offsetWidth));
}
openBtn.addEventListener('click', openDrawer);
$('drawer-close').addEventListener('click', closeDrawer);
// composedPath, not sheet.contains(target): sidebar buttons re-render and detach their target before this runs
drawer.addEventListener('click', (e) => { if (narrow.matches && !e.composedPath().includes(sheet)) closeDrawer(); });
document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && drawer.hasAttribute('aria-modal')) closeDrawer(); });

// ---------- new session with extra flags (e.g. claude --chrome) ----------
const opts = $('opts');
const validFlag = /^[A-Za-z0-9_./:=+-]{1,100}$/; // same rule as the server
const optsAgent = () => opts.querySelector('input[name="opts-agent"]:checked')?.value;
function optsPresets() {
  const flags = state.data?.agentFlags?.[optsAgent()] || [];
  $('opts-presets').replaceChildren(...flags.map((f) => el('label', {}, el('input', { type: 'checkbox', value: f }), FLAG_TEXT[f] ? el('span', { textContent: FLAG_TEXT[f], title: f }) : el('code', { textContent: f }))));
  $('opts-preset-set').hidden = !flags.length;
}
function openOpts(p) {
  state.optsProject = p;
  $('opts-proj').textContent = p.path;
  $('opts-err').textContent = '';
  const radios = state.data.agents.map((a, i) => {
    const r = el('input', { type: 'radio', name: 'opts-agent', value: a, checked: i === 0 });
    r.onchange = optsPresets;
    return el('label', {}, r, document.createTextNode(a));
  });
  $('opts-agents').replaceChildren(...radios);
  optsPresets();
  opts.showModal();
}
function optsGo() {
  const extra = $('opts-extra').value.trim().split(/\s+/).filter(Boolean);
  const bad = extra.find((f) => !validFlag.test(f));
  if (bad) { $('opts-err').textContent = `"${bad}" tidak diizinkan: hanya huruf, angka dan _ . / : = + -`; return; }
  const flags = [...$('opts-presets').querySelectorAll('input:checked')].map((c) => c.value).concat(extra);
  const p = state.optsProject, a = optsAgent();
  opts.close();
  state.addOpen.delete(p.path);
  openSession(p.path, a, '', `${p.name} · ${a} · baru`, flags);
}
$('opts-go').onclick = optsGo;
$('opts-extra').oninput = () => { $('opts-err').textContent = ''; };
onEnter($('opts-extra'), optsGo);

// ---------- help ----------
$('open-help').onclick = () => { closeDrawer(); $('help').showModal(); };
$('help-close').onclick = () => $('help').close();

// ---------- self-update (Windows app) ----------
function renderUpdate(d) {
  const b = $('update');
  b.hidden = !d.update;
  if (!b.dataset.armed && !b.disabled) b.textContent = 'Versi baru siap, pasang';
  $('app-version').hidden = !d.version;
  $('app-version').textContent = `dehuyz versi ${d.version}`;
}
$('update').onclick = async () => {
  const b = $('update');
  const n = state.data.projects.reduce((sum, p) => sum + p.active, 0);
  if (n && !b.dataset.armed) {
    b.dataset.armed = '1'; b.textContent = `Tutup ${n} sesi aktif dan pasang?`;
    setTimeout(() => { delete b.dataset.armed; renderUpdate(state.data); }, 5000);
    return;
  }
  delete b.dataset.armed; b.disabled = true; b.textContent = 'Memasang…';
  try { await api('/api/update', { method: 'POST' }); setTimeout(() => { b.disabled = false; }, 30000); }
  catch (e) { b.disabled = false; toast('Gagal memasang: ' + e.message); }
};

// ---------- delete confirmation ----------
const del = $('del');
function askDelete(p, s) {
  state.delTarget = { project: p.path, s };
  $('del-name').textContent = `${s.title || s.id.slice(0, 8)} · ${s.agent} · ${p.name}`;
  del.showModal();
}
$('del-go').onclick = () => {
  const t = state.delTarget;
  del.close();
  if (t) trashSession(t.project, t.s);
};
del.addEventListener('click', (e) => { if (e.target === del) del.close(); });

// ---------- trash bin ----------
const trashBin = $('trash-bin');
function leftTime(iso) {
  const m = Math.max(0, Math.round((new Date(iso) - Date.now()) / 60000));
  return m >= 60 ? Math.floor(m / 60) + ' jam' : m + ' menit';
}
async function loadTrash() {
  const ul = $('trash-list');
  try {
    const items = await api('/api/trash');
    ul.replaceChildren(...items.map((t) => el('li', { className: 'Trash-item' },
      el('span', { className: 'Trash-title', textContent: t.title || t.id.slice(0, 8), title: t.title }),
      el('span', { className: 'Trash-meta', textContent: `${t.name} · ${t.agent} · dihapus permanen dalam ${leftTime(t.expires)}` }),
      el('button', { className: 'Btn', type: 'button', textContent: 'Pulihkan', onclick: () => restoreTrash(t.key) }))));
    if (!items.length) ul.append(el('li', { className: 'Trash-empty', textContent: 'Sampah kosong.' }));
  } catch (e) { if (e.message !== 'login') ul.replaceChildren(el('li', { className: 'Trash-empty', textContent: 'Gagal membaca sampah: ' + e.message })); }
}
async function restoreTrash(key) {
  try {
    await api('/api/trash/restore', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key }) });
    toast('Sesi dipulihkan.');
    loadTrash();
    refresh();
  } catch (e) { toast('Gagal memulihkan: ' + e.message); }
}
$('open-trash').onclick = () => { closeDrawer(); trashBin.showModal(); loadTrash(); };
$('trash-close').onclick = () => trashBin.close();
trashBin.addEventListener('click', (e) => { if (e.target === trashBin) trashBin.close(); });

// ---------- settings ----------
const settings = $('settings');
let sysTimer;
function uptime(sec) {
  const d = Math.floor(sec / 86400), h = Math.floor(sec % 86400 / 3600), m = Math.floor(sec % 3600 / 60);
  return d ? `${d} hari ${h} jam` : h ? `${h} jam ${m} menit` : `${m} menit`;
}
function meter(id, pct, text) {
  const bar = $(id + '-bar');
  bar.style.width = Math.min(100, pct).toFixed(1) + '%';
  bar.dataset.level = pct >= 90 ? 'high' : pct >= 70 ? 'warn' : '';
  $(id).textContent = text;
}
async function loadSystem() {
  try {
    const r = await api('/api/system');
    $('sys-host').textContent = r.host;
    meter('sys-cpu', r.cpu, `${Math.round(r.cpu)}% · ${r.cores} core`);
    meter('sys-mem', r.mem_used / r.mem_total * 100, `${size(r.mem_used)} / ${size(r.mem_total)}`);
    meter('sys-disk', r.disk_used / r.disk_total * 100, `${size(r.disk_used)} / ${size(r.disk_total)}`);
    $('sys-line').textContent = `Load ${r.load.map((x) => x.toFixed(2)).join(' · ')}  ·  nyala ${uptime(r.uptime)}  ·  ${r.sessions} sesi aktif`;
  } catch (e) { if (e.message !== 'login') $('sys-line').textContent = 'Gagal membaca kondisi sistem: ' + e.message; }
}
$('open-settings').onclick = () => {
  closeDrawer();
  $('pw-err').textContent = '';
  settings.showModal();
  loadSystem();
  clearInterval(sysTimer);
  sysTimer = setInterval(() => document.visibilityState === 'visible' && loadSystem(), 3000);
};
$('settings-close').onclick = () => settings.close();
settings.addEventListener('close', () => { clearInterval(sysTimer); $('pw-form').reset(); });
settings.addEventListener('click', (e) => { if (e.target === settings) settings.close(); });

$('pw-form').onsubmit = async (e) => {
  e.preventDefault();
  const err = $('pw-err');
  if ($('pw-new').value !== $('pw-new2').value) { err.textContent = 'Password baru dan ulangannya tidak sama.'; return; }
  err.textContent = '';
  $('pw-save').disabled = true;
  try {
    await api('/api/account/password', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ old: $('pw-old').value, new: $('pw-new').value }) });
    $('pw-form').reset();
    toast('Password diganti. Browser lain sudah dikeluarkan.');
  } catch (e2) { err.textContent = e2.message; }
  $('pw-save').disabled = false;
};

const outBtn = $('logout-others');
outBtn.onclick = async () => {
  if (!('armed' in outBtn.dataset)) {
    outBtn.dataset.armed = '';
    outBtn.textContent = 'Yakin? Klik sekali lagi';
    setTimeout(() => { delete outBtn.dataset.armed; outBtn.textContent = 'Keluarkan browser lain'; }, 3000);
    return;
  }
  delete outBtn.dataset.armed;
  outBtn.textContent = 'Keluarkan browser lain';
  try {
    await api('/api/account/logout-others', { method: 'POST' });
    toast('Browser lain sudah dikeluarkan.');
  } catch (e) { toast('Gagal: ' + e.message); }
};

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
