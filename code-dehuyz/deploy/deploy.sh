#!/bin/sh
# From the PC: copy this source to the VPS (ssh alias "dehuyz"), test, build and restart the service.
set -eu
cd "$(dirname "$0")/.."
tar cf - --exclude=.git --exclude=dist . | ssh dehuyz 'mkdir -p /opt/code-dehuyz/src && cd /opt/code-dehuyz/src && tar xf - && sh deploy/install.sh'
