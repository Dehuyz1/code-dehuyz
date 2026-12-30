#!/bin/sh
# Publish a new Windows version. Installed apps pick it up by themselves within 6 hours.
# Needs gh (logged in) and the signing key (see deploy/sign). Commit and push first.
set -e
cd "$(dirname "$0")/.."
[ -z "$(git status --porcelain)" ] || { echo "commit your changes first"; exit 1; }
[ -z "$(git log '@{u}..')" ] || { echo "git push first"; exit 1; }
LAST=$(gh release list --limit 1 --json tagName -q '.[0].tagName // "v0"')
VERSION=$(( ${LAST#v} + 1 )); export VERSION
sh deploy/build-windows.sh
[ "$(./dist/dehuyz.exe version | tr -d '\r')" = "$VERSION" ] || { echo "the build does not run"; exit 1; }
GOTOOLCHAIN=local go run ./deploy/sign "$VERSION" dist/dehuyz.exe dist/latest.json
gh release create "v$VERSION" dist/dehuyz.exe dist/latest.json --target "$(git rev-parse HEAD)" \
  --title "dehuyz versi $VERSION" --notes "${1:-Perbaikan dan pembaruan.}"
