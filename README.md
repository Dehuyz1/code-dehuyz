# dehuyz

Satu jendela untuk Claude Code, omp, dan Antigravity CLI (agy). Project dan sesi ada di sidebar,
dan sesi lama bisa dilanjutkan dengan satu klik.

- Terminal asli di dalam jendela aplikasi, bisa juga dibuka dari HP
- Paste screenshot langsung dengan Ctrl+V, upload dan download file project
- Sesi yang dihapus masuk Sampah dan bisa dipulihkan selama 24 jam
- Agent di sesi berbeda bisa saling berkirim pesan

Ada dua versi dari kode yang sama:

| | Windows | VPS (Linux) |
|---|---|---|
| Hasil build | `dehuyz.exe` | `code-dehuyz` |
| Dipakai untuk | PC sendiri | Server, dibuka lewat browser |
| Sesi berjalan di | ConPTY | tmux, tetap hidup saat aplikasi di-restart |

## Pasang di Windows

Butuh Windows 10 versi 1809 atau lebih baru, serta Chrome atau Edge.

1. Unduh [dehuyz.exe](https://github.com/Dehuyz1/code-dehuyz/releases/latest/download/dehuyz.exe), lalu klik dua kali.
   Kalau muncul "Windows protected your PC", pilih **More info**, lalu **Run anyway**.
   Peringatan ini muncul karena file belum ditandatangani.
2. Pilih **Yes** saat ditanya "Pasang dehuyz di PC ini?". Shortcut muncul di Desktop dan Start Menu.
3. Kalau PowerShell 7 belum ada, aplikasi menawarkan memasangnya. Boleh dilewati.
4. Klik **Pilih folder**, tentukan folder project, lalu pilih `claude`, `omp`, atau `agy`.
   CLI yang belum ada dipasang dulu dari situs resminya, lalu langsung terbuka.
5. Login ke akun CLI itu dengan akunmu sendiri. Cukup sekali.

Bingung memakainya? Tekan **Bantuan** di pojok kiri bawah aplikasi.

### Update otomatis

Aplikasi mengecek versi baru saat dibuka dan setiap 6 jam, lalu mengunduhnya sendiri. Versi baru dipasang saat
tidak ada sesi aktif. Kalau ada, tombol **Versi baru siap, pasang** muncul di sidebar dan di menu ikon tray.
Kalau versi baru gagal menyala, aplikasi kembali ke versi sebelumnya.

Setiap update diperiksa tanda tangannya, jadi file yang bukan dari pembuatnya ditolak. Untuk mematikan fitur ini,
tambahkan `"no_update": true` ke `config.json`.

### Ikon di system tray

Selama aplikasi berjalan, ada ikon hijau `>_` di dekat jam. Kalau tidak kelihatan, klik panah **^** di sana.

- **Klik kiri** membuka jendela aplikasi.
- **Klik kanan** menampilkan jumlah sesi aktif, **Buka dehuyz**, dan **Keluar**.
- **Nyalakan bersama Windows** membuat aplikasi langsung siap setelah PC dinyalakan. Bawaannya mati.
- **Salin info masalah** menyalin versi dan catatan error untuk dikirim lewat chat. Isinya tidak termasuk password
  atau percakapan.

Menutup jendela tidak menghentikan sesi. Untuk benar-benar berhenti, pilih **Keluar**; kalau masih ada sesi aktif,
aplikasi bertanya dulu.

### Izin agent

Bawaannya, Claude dan agy meminta izin sesuai aturan masing-masing. Untuk melewatinya, klik **+** pada
project, pilih **opsi…**, lalu centang **Kerjakan tanpa minta izin** (`--dangerously-skip-permissions`). Dengan opsi itu agent bisa mengubah
dan menghapus file atau menjalankan perintah tanpa bertanya, jadi pakai hanya di folder yang aman.

### Perintah terminal

| Perintah | Fungsi |
|---|---|
| `dehuyz .` | Buka folder ini sebagai project |
| `dehuyz stop` | Matikan server lokal; semua sesi ikut berhenti |
| `dehuyz sessions` | Daftar sesi aktif |
| `dehuyz send <sesi> "<pesan>"` | Kirim pesan ke sesi lain |
| `dehuyz password` | Buat password untuk masuk dari HP |
| `dehuyz install` / `uninstall` | Pasang atau lepas shortcut, PATH, dan menu klik kanan |

### Buka dari HP

PC harus menyala dan aplikasinya sudah dibuka. Buat password dulu dengan `dehuyz password`, lalu jalankan
`dehuyz` lagi di PC karena semua browser akan logout.

**Tailscale (disarankan, bisa dari luar rumah).** Pasang Tailscale di PC dan HP, lalu:

```powershell
tailscale serve --bg --https=443 http://127.0.0.1:8170
```

Tambahkan alamat yang ditampilkan ke `config.json`, lalu jalankan `dehuyz stop` dan `dehuyz`:

```json
"origins": ["https://nama-pc.nama-tailnet.ts.net"]
```

**WiFi yang sama.** Tambahkan `"lan": "0.0.0.0:8443"` ke `config.json`, lalu izinkan port-nya di PowerShell
yang dibuka sebagai admin:

```powershell
New-NetFirewallRule -DisplayName "dehuyz LAN" -Direction Inbound -Action Allow -Protocol TCP -LocalPort 8443 -Profile Private -RemoteAddress LocalSubnet -Program "$env:LOCALAPPDATA\Programs\code-dehuyz\dehuyz.exe"
```

Jalankan `dehuyz stop` dan `dehuyz`, lalu buka `https://IP-PC:8443` di HP. Peringatan sertifikat di sana wajar
karena sertifikatnya dibuat sendiri. Jangan membuka port ini ke internet: aplikasi ini memberi akses terminal penuh.

### Lokasi file

| Isi | Lokasi |
|---|---|
| Program | `%LOCALAPPDATA%\Programs\code-dehuyz\` |
| Pengaturan, daftar project, log | `%LOCALAPPDATA%\code-dehuyz\` |
| Catatan chat antar sesi untuk Claude | `~\.claude\rules\code-dehuyz.md` |
| Catatan yang sama untuk omp | `~\.omp\agent\rules\code-dehuyz.md` |
| Catatan yang sama untuk agy | `~\.gemini\config\rules\code-dehuyz.md` |

Catatan itu ditulis otomatis. `CLAUDE.md`, `AGENTS.md`, dan `GEMINI.md` milikmu tidak diubah.
`config.json` berisi kunci rahasia, jadi jangan dibagikan.

### Melepas

Buka Settings Windows > Apps, cari **dehuyz**, lalu pilih Uninstall. Bisa juga dengan `dehuyz uninstall`. Setelah itu hapus folder dan file di tabel atas kalau tidak
diperlukan lagi. CLI yang sudah terpasang dan riwayat chat tidak ikut terhapus.

### Kalau ada masalah

| Gejala | Yang dicoba |
|---|---|
| Pemasangan CLI gagal | Cek internet, lalu buka sesi baru untuk mencoba lagi |
| Versi lama masih terbuka setelah update | `dehuyz stop`, lalu buka lagi |
| HP tidak bisa masuk setelah PC restart | Buka aplikasinya sekali di PC |
| Copy tidak jalan | Tahan Shift sambil drag, lalu Ctrl+C |
| Sesi langsung tertutup setelah "Trust this folder?" | Buka sesi lagi, tekan ↓ ke **Yes**, lalu Enter |
| Lainnya | Klik kanan ikon tray, **Salin info masalah**, lalu kirim ke pembuatnya |

## Pasang di VPS

Langkah lengkap ada di [code-dehuyz/deploy/INSTALL-VPS.md](code-dehuyz/deploy/INSTALL-VPS.md). Setelah VPS siap,
deploy dan update dijalankan dari PC:

```sh
sh code-dehuyz/deploy/deploy.sh
```

Sesi tmux yang aktif tetap hidup saat deploy.

## Build dari source

Butuh Go 1.25.7 dan shell `sh`, misalnya dari Git for Windows.

```sh
sh code-dehuyz/deploy/build-windows.sh
```

Skrip ini menjalankan semua tes, lalu membuat `code-dehuyz/dist/dehuyz.exe`. `code.exe` di folder yang sama
adalah file yang sama dengan nama lama. Ikon dibuat oleh `code-dehuyz/deploy/make-icon.py`.

### Merilis versi baru

Commit dan push dulu, lalu:

```sh
sh code-dehuyz/deploy/release.sh "Catatan singkat untuk versi ini"
```

Skrip ini menjalankan tes, membuat exe dengan nomor versi berikutnya, menandatanganinya, dan menerbitkannya di
GitHub Releases. Kunci tanda tangan ada di `~/.dehuyz/update.key` dan tidak boleh masuk repo. Kalau kunci itu hilang,
aplikasi yang sudah terpasang tidak bisa menerima update lagi, jadi simpan cadangannya di tempat aman.
