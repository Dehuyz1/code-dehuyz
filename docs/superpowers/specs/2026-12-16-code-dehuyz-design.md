# code.dehuyz.com — Web terminal untuk agent coding (desain)

Tanggal: 2026-12-16 · Status: draft, menunggu persetujuan

## Kenapa

Claude Code dan omp dijalankan di VPS dehuyz lewat SSH, dari PC Windows
dan dari HP (Haven SSH). Masalah utama: **paste gambar (screenshot → Ctrl+V) tidak bisa
lewat SSH**, karena agent membaca clipboard VPS, bukan clipboard perangkat. Sekarang harus
upload file dulu lalu suruh agent baca path-nya. Itu lambat, apalagi di HP.

Tujuan: satu halaman web di `https://code.dehuyz.com` yang menampilkan terminal agent
seperti sekarang, dengan sidebar project + sesi (terinspirasi Climonkey), di mana
screenshot bisa langsung di-paste, di PC maupun HP.

## Tujuan

1. Sidebar: daftar project, dan di bawahnya sesi-sesi agent (Claude, omp) yang tersimpan.
2. Klik sesi → terminal terbuka dan agent melanjutkan sesi itu (`--resume <id>`).
3. Tombol `+` di project → sesi baru, pilih agent.
4. Paste/drag/📎 gambar → di-upload ke VPS → path-nya diketik ke terminal.
5. Di HP: kotak ketik di bawah + baris tombol (Esc, Tab, ↑, ↓, Ctrl+C, /).
6. Sesi tetap hidup kalau browser/HP ditutup atau service di-restart (tmux).
7. Tambah agent baru (mis. Antigravity CLI nanti) cukup lewat config, tanpa ubah kode.

## Bukan tujuan

- Tampilan chat / bubble percakapan (sudah diputuskan: terminal saja).
- Editor kode, tab Git, code review, multi-server SSH, aplikasi HP native.
- Multi-user. Hanya satu pemilik.
- PowerShell / Windows (sudah diputuskan: tidak perlu).

## Anti-tujuan (gagal walau "jalan")

- Shell root bisa diakses tanpa login, termasuk lewat IP VPS langsung.
- Sesi agent mati/hilang karena browser ditutup atau service restart.
- Upload gambar bisa dipakai untuk menulis file di luar folder paste.

## Batasan (hasil cek VPS)

- VPS dehuyz 141.11.78.45, Ubuntu 24.04, 4 core, RAM 7.8 GB (±4.7 GB bebas), disk sisa 17 GB.
- Go 1.25.7 (`/usr/local/bin/go`), tmux 3.4, Node 24 sudah ada. Rust tidak ada.
- Claude Code 2.1.337 di `/root/.local/bin/claude` (tidak ada di PATH non-interaktif → pakai path absolut/`bash -lc`).
  Sesi: `/root/.claude/projects/<path dengan "/" jadi "-">/<uuid>.jsonl`. Baris `"type":"user"`
  pertama dengan `origin.kind=="human"` → judul sesi (`message.content`).
- omp 18.11.2 di `/root/.local/bin/omp`. Sesi: `/root/.omp/agent/sessions/-<path dengan "/" jadi "-">-/<ISO-ts>_<uuid>.jsonl`.
  Resume: `omp --resume <uuid>`.
- Agent jalan sebagai root (seperti sekarang).
- Caddy sudah dipakai: Cloudflare Origin cert di `/etc/caddy/certs/<nama>.pem/.key`, SSL mode Full (strict),
  record DNS di-proxy. Port 127.0.0.1:8160 bebas (pola 8110…8150).
- Project ada di `/home/project/*`.

## Pendekatan yang dipertimbangkan

| | Pendekatan | Untung | Rugi |
|---|---|---|---|
| A | Fork CloudCLI (siteboon/claudecodeui) | Sudah jadi, ada sidebar | Berpusat ke chat; terminal tab sampingan; paste gambar ke terminal & omp harus ditambal di codebase besar orang lain |
| B | Buat sendiri, backend Rust | Ringan, satu binary | Rust harus di-install; iterasi lebih lambat |
| C | Buat sendiri, backend Node | Paling cepat ditulis | `node-pty` modul native, sering rusak saat upgrade Node |
| **D** | **Buat sendiri, backend Go** ✅ | Go sudah terpasang; satu binary statis; PTY murni Go (`creack/pty`, tanpa cgo); stabil | — |

Dipilih **D**. Pemilik minta "yang penting stabil, minim error", bahasa bebas. Go memberi
semua kelebihan B tanpa harus install toolchain, dan tanpa kerapuhan modul native C.

## Desain

### Komponen

```
Browser (PC/HP)
  └─ Cloudflare (proxy, Origin cert, Full strict)
      └─ Caddy :443 code.dehuyz.com (Origin cert)
          └─ code-dehuyz (Go) 127.0.0.1:8160  (login password + cookie)
              ├─ GET  /                 → halaman (HTML/JS/CSS + xterm.js, di-embed, tanpa CDN)
              ├─ GET  /api/projects     → project + sesi + status aktif
              ├─ POST /api/sessions     → buka/buat sesi tmux (resume atau baru)
              ├─ POST /api/upload       → simpan gambar, balas path
              └─ WS   /ws/term?s=<tmux> → PTY yang menjalankan `tmux attach`
                  └─ tmux -L codedeck (socket terpisah dari tmux pribadi)
                      └─ claude / omp / … di folder project
```

### Agent (config, bukan kode)

`/etc/code-dehuyz/config.json`:

```json
{
  "listen": "127.0.0.1:8160",
  "projects_root": "/home/project",
  "paste_dir": "/tmp/code-dehuyz-paste",
  "agents": [
    { "name": "claude", "new": "/root/.local/bin/claude", "resume": "/root/.local/bin/claude --resume {id}", "sessions": "claude" },
    { "name": "omp",    "new": "/root/.local/bin/omp",    "resume": "/root/.local/bin/omp --resume {id}",    "sessions": "omp" }
  ]
}
```

`sessions` memilih pembaca sesi bawaan (`claude`, `omp`). Agent lain (mis. Antigravity CLI) butuh pembaca sesi baru bila ingin sesinya tampil di sidebar.
Agent tanpa pembaca sesi tetap bisa dipakai untuk sesi baru.

### Sidebar

- Project = folder di `projects_root` (+ `/home/project` itu sendiri sebagai "(root)"). Kotak "Filter projects…".
- Per project: angka `aktif/total` (aktif = ada sesi tmux hidup), tombol `+` (pilih agent → sesi baru).
- Sesi: judul (pesan pertama, dipotong ±60 karakter), agent, waktu terakhir diubah, titik hijau kalau aktif.
  Urut terbaru dulu, tampilkan 10, ada "lihat semua".
- Sesi baru yang belum punya file sesi tetap muncul sebagai "sesi baru (agent)" selama tmux-nya hidup.
- Tombol `×` pada sesi aktif = matikan sesi tmux (dengan konfirmasi di halaman, bukan `alert()`).
- Di HP sidebar jadi laci (☰); di layar lebar sidebar di kanan.

### Sesi & tmux

- Nama tmux: `<agent>-<8 char id>` (sesi baru: id acak sampai file sesinya terdeteksi, lalu dipetakan lewat
  option tmux `@agent_session`).
- Klik sesi: kalau tmux hidup → attach; kalau tidak → `tmux -L codedeck new-session -d -s <nama> -c <dir> '<resume cmd>'`, lalu attach.
- Satu sesi boleh dibuka di PC dan HP sekaligus (tmux mendukung banyak client).
- Service restart → tmux tetap hidup → client reconnect otomatis.

### Paste gambar

- Di terminal (PC): tangkap event `paste`. Kalau berisi file gambar → upload. Kalau teks → biarkan xterm.js.
- Di kotak ketik (HP): paste gambar / 📎 pilih galeri / drag-drop → upload.
- Server: hanya `image/png|jpeg|webp|gif` (cek magic bytes), maks 20 MB, nama file = UUID acak + ekstensi
  di `paste_dir` (tidak pernah pakai nama dari client). File > 7 hari dihapus berkala.
- Setelah upload: path + spasi dikirim ke terminal, sehingga prompt berbunyi `... /tmp/code-dehuyz-paste/ab12.png`.

### Kotak ketik HP

- Textarea + tombol ➤ → kirim teks lalu Enter ke terminal. Baris tombol: Esc, Tab, ↑, ↓, Ctrl+C, `/`.
- Di layar lebar disembunyikan secara default (bisa dibuka), karena mengetik langsung di terminal lebih nyaman.

### Keamanan

Cloudflare Access belum aktif di akun (dicek 2026-12-16 lewat API: "Access is not enabled"; aktivasi hanya
lewat dashboard). Karena itu login dibuat di aplikasi:

1. **Login password.** Password acak 24 karakter dibuat saat deploy; config hanya menyimpan hash bcrypt.
   Halaman `/login`; sukses → cookie `cd_session` = `<exp>.<hmac-sha256>` (rahasia HMAC acak di config),
   `HttpOnly; Secure; SameSite=Strict`, berlaku 30 hari, tetap sah setelah service restart.
2. **Semua** route (API, WS, upload) kecuali `/login` dan aset login menolak tanpa cookie sah (401 / redirect).
   Karena login ada di aplikasi, menembak IP VPS langsung tidak melewati apa pun.
3. **Batas percobaan:** tiap gagal ditunda 1 detik; >10 gagal per IP (`CF-Connecting-IP`) dalam 15 menit → 429.
4. Listen hanya di 127.0.0.1. WebSocket mengecek `Origin` = `https://code.dehuyz.com` (dev: `http://127.0.0.1:8160`).
5. Nanti (opsional): aktifkan Cloudflare Access sebagai lapisan kedua; tidak butuh perubahan kode.

### Deploy

- Source: `/opt/code-dehuyz/src`, binary `/opt/code-dehuyz/code-dehuyz`, unit systemd `code-dehuyz.service`
  (`Restart=always`, `KillMode=process` agar tmux tidak ikut dibunuh saat restart).
- Caddy: blok `code.dehuyz.com` dengan Origin cert baru `/etc/caddy/certs/code.pem/.key`, `reverse_proxy 127.0.0.1:8160`.
  Backup Caddyfile dulu dengan pola nama yang sudah ada (`Caddyfile.bak-YYYYMMDD-HHMMSS-code`).
- DNS: A `code.dehuyz.com` → 141.11.78.45, proxied.

### Uji

- Unit: encode path → nama folder (claude & omp), parse judul dari jsonl (termasuk baris rusak/kosong),
  validasi upload (magic bytes, ukuran, path traversal), cookie (valid / tanda tangan salah / kedaluwarsa / tanpa cookie), batas percobaan login.
- Manual: paste screenshot dari Chrome PC & HP, resume sesi Claude dan omp, tutup browser lalu buka di HP, restart service.

## Diputuskan bersama pemilik

- Di VPS, bukan aplikasi desktop. Domain `code.dehuyz.com`, Cloudflare Origin cert.
- Tampilan terminal (bukan chat), dengan kotak ketik untuk HP.
- PowerShell tidak perlu. Bahasa bebas, prioritas stabil.
- Agent sekarang: Claude Code dan omp. Mungkin Antigravity CLI nanti. opencode tidak dipakai.

## Keputusan builder (bisa dikoreksi)

- Go + `creack/pty` + `coder/websocket`, frontend vanilla JS + xterm.js (di-vendor), tanpa framework/build step.
- tmux socket terpisah `-L codedeck`.
- Login password + cookie HMAC (Access belum aktif). Email login pemilik: dehuyz22@gmail.com (dipakai bila Access diaktifkan).
- Port 8160, folder `/opt/code-dehuyz`, paste dibersihkan setelah 7 hari.
- Tidak ada batas jumlah sesi (angka di sidebar = aktif/total, bukan "/5").
- Tombol `+` di atas daftar (buat project/folder baru) tidak dibuat dulu: folder yang dibuat lewat terminal otomatis muncul.

## Belum pasti

- Izin API token Cloudflare untuk membuat DNS record dan Origin cert. Token aktif; kalau izinnya kurang, cert dibuat lewat dashboard.
