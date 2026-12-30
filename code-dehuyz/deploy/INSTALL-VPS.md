# Pasang code-dehuyz di VPS baru

Dicatat dari VPS `dehuyz` (Ubuntu 24.04, semua jalan sebagai root) per 2026-12-17.
Ganti `code.example.com` dengan domainmu. Rahasia (password, secret, cert) tidak ada di sini.

## 1. Paket dasar

```sh
apt update && apt install -y tmux curl git ca-certificates gpg python3
```

## 2. PowerShell (pwsh)

```sh
. /etc/os-release
curl -fsSL https://packages.microsoft.com/config/ubuntu/$VERSION_ID/packages-microsoft-prod.deb -o /tmp/ms.deb
dpkg -i /tmp/ms.deb && apt update && apt install -y powershell
pwsh --version
```

Supaya SSH langsung masuk pwsh tapi bash tetap jadi login shell (scp/rsync/skrip tetap jalan),
tambahkan di akhir `/root/.bashrc`:

```bash
export PATH="$HOME/.local/bin:$PATH:/usr/local/go/bin:/root/go/bin"

# Auto-start PowerShell for interactive logins (bash stays the login shell for scripts/scp/rsync).
# Skip with: NO_PWSH=1 bash
if [[ $- == *i* ]] && [ -z "$PWSH_AUTOSTARTED" ] && [ -z "$NO_PWSH" ] && command -v pwsh >/dev/null 2>&1; then
    export PWSH_AUTOSTARTED=1
    exec pwsh -NoLogo
fi
```

Profil pwsh `/root/.config/powershell/Microsoft.PowerShell_profile.ps1`:

```powershell
# Land in the projects folder on login (only when starting from home, so `pwsh` elsewhere stays put)
if ((Get-Location).Path -eq $HOME -and (Test-Path /home/project)) { Set-Location /home/project }

# Allow `claude --dangerously-skip-permissions` as root (only lifts the root block; normal `claude` still asks)
$env:IS_SANDBOX = "1"
```

Catatan: profil ini hanya berlaku di SSH. Sesi dari web dijalankan lewat `bash -lc` (non-interaktif,
jadi tidak masuk pwsh dan tidak baca profil ini) — karena itu `IS_SANDBOX=1` juga ditulis di config (langkah 6).

## 3. Go 1.25.7

```sh
curl -fsSL https://go.dev/dl/go1.25.7.linux-amd64.tar.gz | tar -C /usr/local -xz
/usr/local/go/bin/go version
```

Dependensi dikunci (x/crypto v0.45.0, coder/websocket v1.8.14) karena versi baru butuh Go 1.26.
Build selalu dengan `GOTOOLCHAIN=local` (install.sh sudah begitu).

## 4. Agent: Claude Code, omp, Antigravity

```sh
curl -fsSL https://claude.ai/install.sh | bash     # -> /root/.local/bin/claude
mkdir -p /home/project
cd /home/project && claude                          # login sekali, lalu keluar
```

omp: taruh binary di `/root/.local/bin/omp` (install sesuai petunjuk omp, atau salin dari VPS lama),
lalu `omp login`. Update: `PATH=/root/.local/bin:$PATH omp update`.
Setting model omp ada di `/root/.omp/agent/` (salin dari PC/VPS lama; API key di `.env`, jangan di-commit).

### Antigravity CLI (agy)

```sh
curl -fsSL https://antigravity.google/cli/install.sh -o /tmp/agy.sh && bash /tmp/agy.sh   # -> /root/.local/bin/agy
agy login --no-browser    # buka URL-nya di browser mana saja, tempel kodenya kembali
```

### Chat antar sesi

Agent memanggil `code-dehuyz sessions` / `code-dehuyz send <sesi> "<pesan>"` (install.sh membuat symlink
`/usr/local/bin/code-dehuyz`). Supaya agent tahu, simpan catatannya sebagai file sendiri di folder rules
(di Windows ini otomatis, lihat `agents_windows.go`):

```sh
cd /opt/code-dehuyz/src
note() { mkdir -p "$(dirname "$1")"; { printf "$2"; sed 's/{cli}/code-dehuyz/g' notes.md; } > "$1"; }
note /root/.claude/rules/code-dehuyz.md ''
note /root/.omp/agent/rules/code-dehuyz.md '---\nalwaysApply: true\ndescription: Chat antar sesi\n---\n'
note /root/.gemini/config/rules/code-dehuyz.md '---\ntrigger: always_on\ndescription: Chat antar sesi\n---\n'
```

## 5. Caddy + sertifikat Cloudflare Origin

```sh
curl -1sLf https://dl.cloudsmith.io/public/caddy/stable/gpg.key | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
curl -1sLf https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt > /etc/apt/sources.list.d/caddy-stable.list
apt update && apt install -y caddy
```

- Di Cloudflare: DNS `code` → IP VPS (proxied/oranye), SSL mode **Full (strict)**,
  buat Origin Certificate → simpan ke `/etc/caddy/certs/code.pem` dan `code.key` (chmod 600, owner caddy).
  Cert origin tidak masuk CT log, jadi subdomain tidak terlihat publik.
- Blok global Caddyfile (`trusted_proxies` = range Cloudflare, `client_ip_headers CF-Connecting-IP`)
  dan blok situs: lihat `deploy/Caddyfile.snippet` dan `/etc/caddy/Caddyfile` di VPS lama.
- `systemctl reload caddy`. Firewall cukup buka 22, 80, 443 (`ufw allow 22,80,443/tcp`).

## 6. Config code-dehuyz

Kirim source dulu dari PC dengan `sh code-dehuyz/deploy/deploy.sh` (lihat langkah 7). Service-nya
akan gagal start karena config belum ada — normal. Lalu di VPS:

```sh
mkdir -p /etc/code-dehuyz /var/lib/code-dehuyz && chmod 700 /etc/code-dehuyz
cd /opt/code-dehuyz/src && export PATH=$PATH:/usr/local/go/bin GOTOOLCHAIN=local
go run . -gen-secret                  # -> secret
go run . -hash-password               # ketik password (terlihat di layar), Enter -> password_hash
clear                                 # hapus password dari layar
```

Setelah config di bawah ditulis: `systemctl restart code-dehuyz`.

`/etc/code-dehuyz/config.json` (chmod 600):

```json
{
  "listen": "127.0.0.1:8160",
  "origin": "https://code.example.com",
  "projects_root": "/home/project",
  "paste_dir": "/tmp/code-dehuyz-paste",
  "password_hash": "<hasil -hash-password>",
  "secret": "<hasil -gen-secret>",
  "agents": [
    {"name": "claude", "sessions": "claude",
     "new": "IS_SANDBOX=1 /root/.local/bin/claude --dangerously-skip-permissions",
     "resume": "IS_SANDBOX=1 /root/.local/bin/claude --dangerously-skip-permissions --resume {id}"},
    {"name": "omp", "sessions": "omp",
     "new": "/root/.local/bin/omp", "resume": "/root/.local/bin/omp --resume {id}"},
    {"name": "agy", "sessions": "agy",
     "new": "/root/.local/bin/agy --dangerously-skip-permissions",
     "resume": "/root/.local/bin/agy --dangerously-skip-permissions --conversation {id}"}
  ]
}
```

- `IS_SANDBOX=1` membuka blokir root untuk `--dangerously-skip-permissions`: Claude bisa menjalankan
  apa saja sebagai root tanpa bertanya. Hapus `IS_SANDBOX=1 ` dan flag-nya kalau mau Claude tetap bertanya.
- Daftar project disimpan di `/var/lib/code-dehuyz/projects.json` (ditambah lewat UI), trash di sebelahnya.

## 7. Deploy (pertama kali dan setiap update)

Di PC, ganti alias ssh `dehuyz` di `deploy/deploy.sh` kalau VPS-nya beda, lalu:

```sh
sh code-dehuyz/deploy/deploy.sh
```

Ini menyalin source ke `/opt/code-dehuyz/src`, menjalankan tes, build, memasang `code-dehuyz.service`
(KillMode=process: sesi tmux tetap hidup saat service restart) dan restart. Config tidak disentuh.

Cek: `systemctl status code-dehuyz`, `tmux -L codedeck ls`, buka https://code.example.com.
