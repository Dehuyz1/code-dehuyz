#!/bin/sh
# Build the Windows local app: dist/dehuyz.exe (GUI subsystem: no console flash from Explorer).
# Double-click it to install. dist/code.exe is the same file under the old name (this PC uses that path).
# VERSION is set by release.sh; a build without it never updates itself.
set -e
cd "$(dirname "$0")/.."
GOOS=windows GOARCH=amd64 GOTOOLCHAIN=local go test -count=1 ./...
GOOS=windows GOARCH=amd64 GOTOOLCHAIN=local go build -trimpath -ldflags "-H=windowsgui -s -w -X main.version=${VERSION:-0}" -o dist/dehuyz.exe .
cp dist/dehuyz.exe dist/code.exe
echo "built dist/dehuyz.exe"
