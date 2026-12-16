#!/bin/sh
# Build and (re)install code-dehuyz on the VPS. Run from /opt/code-dehuyz/src as root.
# First install also needs: /etc/code-dehuyz/config.json, /etc/caddy/certs/code.{pem,key}, Caddy block.
set -eu
export PATH=$PATH:/usr/local/bin GOTOOLCHAIN=local
go test -count=1 ./...
go build -o /opt/code-dehuyz/code-dehuyz.new .
mv /opt/code-dehuyz/code-dehuyz.new /opt/code-dehuyz/code-dehuyz
install -m 0644 deploy/code-dehuyz.service /etc/systemd/system/code-dehuyz.service
systemctl daemon-reload
systemctl enable code-dehuyz >/dev/null 2>&1
systemctl restart code-dehuyz
sleep 1
systemctl is-active code-dehuyz
