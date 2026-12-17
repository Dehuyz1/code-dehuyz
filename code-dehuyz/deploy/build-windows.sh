#!/bin/sh
# Build the Windows local app: dist/code.exe (GUI subsystem: no console flash from Explorer).
# Then run `dist/code.exe install` once; afterwards `code .` in any terminal.
set -e
cd "$(dirname "$0")/.."
GOOS=windows GOARCH=amd64 GOTOOLCHAIN=local go test -count=1 ./...
GOOS=windows GOARCH=amd64 GOTOOLCHAIN=local go build -trimpath -ldflags "-H=windowsgui -s -w" -o dist/code.exe .
echo "built dist/code.exe"
