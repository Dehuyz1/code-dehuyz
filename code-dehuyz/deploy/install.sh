#!/bin/sh
# Build and (re)install code-dehuyz on the VPS. Run from /opt/code-dehuyz/src as root.
# First install also needs: /etc/code-dehuyz/config.json, /etc/caddy/certs/code.{pem,key}, Caddy block.
set -eu
export PATH=$PATH:/usr/local/bin GOTOOLCHAIN=local
go test -count=1 ./...
go build -o /opt/code-dehuyz/code-dehuyz.new .
mv /opt/code-dehuyz/code-dehuyz.new /opt/code-dehuyz/code-dehuyz
# agents call `code-dehuyz sessions|send` to talk to other sessions
ln -sf /opt/code-dehuyz/code-dehuyz /usr/local/bin/code-dehuyz
install -m 0644 deploy/code-dehuyz.service /etc/systemd/system/code-dehuyz.service
systemctl daemon-reload
systemctl enable code-dehuyz >/dev/null 2>&1
systemctl restart code-dehuyz
sleep 1
systemctl is-active code-dehuyz
if ! command -v pwsh >/dev/null 2>&1; then
  a=
  if [ -t 0 ]; then # run by hand; deploy.sh has no terminal and only gets the hint
    printf 'PowerShell 7 belum terpasang. Pasang sekarang? [y/N] '
    read -r a || true
  fi
  case "$a" in
    [yY]*) # Microsoft's package repository, as in INSTALL-VPS.md step 2
      . /etc/os-release
      deb=$(mktemp)
      if curl -fsSL "https://packages.microsoft.com/config/$ID/$VERSION_ID/packages-microsoft-prod.deb" -o "$deb" &&
        dpkg -i "$deb" && apt-get update && apt-get install -y powershell; then pwsh --version
      else echo "PowerShell 7 gagal dipasang; code-dehuyz tetap jalan."; fi
      rm -f "$deb" ;;
    *) echo "Saran: pasang PowerShell 7, caranya di deploy/INSTALL-VPS.md bagian 2." ;;
  esac
fi
