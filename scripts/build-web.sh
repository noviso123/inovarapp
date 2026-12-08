#!/bin/sh
# O-17: equivalente POSIX de scripts/build-web.ps1 (dev local em macOS/Linux).
# Compila a interface WebAssembly e sincroniza os assets empacotados.
# Uso: sh scripts/build-web.sh (a partir da raiz do repositório).
set -eu
workspace=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$workspace"

output="$workspace/web/app.wasm"
packaged="$workspace/core/ui/webapp/static/web"
mkdir -p "$workspace/web" "$workspace/dist/desktop"

# Copia os assets empacotados (exceto o WASM, que será gerado abaixo).
for file in "$packaged"/*; do
  [ -f "$file" ] || continue
  case "$(basename "$file")" in
    app.wasm) ;;
    *) cp -f "$file" "$workspace/web/" ;;
  esac
done
# Fonte única do ícone (L-08): core/ui/webapp/static/web/icon-512.png.
cp -f "$packaged/icon-512.png" "$workspace/dist/desktop/appicon.png"

GOOS=js GOARCH=wasm go build -o "$output" ./cmd/web || {
  echo "Falha ao compilar a interface WebAssembly." >&2
  exit 1
}
cp -f "$output" "$packaged/app.wasm"
