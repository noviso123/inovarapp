#!/bin/sh
# O-17: equivalente POSIX de scripts/run-go.ps1 (dev local em macOS/Linux).
# Uso: sh scripts/run-go.sh (a partir da raiz do repositório).
set -eu
workspace=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$workspace"

sh "$workspace/scripts/build-web.sh"
port="${PORT:-8080}"
echo "Iniciando app Go em http://localhost:$port"
PORT="$port" exec go run ./cmd/web
