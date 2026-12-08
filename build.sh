#!/bin/sh
# Compile the job runner for the browser and refresh the matching loader.
set -eu
cd "$(dirname "$0")"
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o main.wasm .
ROOT="$(go env GOROOT)"
if [ -f "$ROOT/lib/wasm/wasm_exec.js" ]; then
  cp "$ROOT/lib/wasm/wasm_exec.js" wasm_exec.js
else
  cp "$ROOT/misc/wasm/wasm_exec.js" wasm_exec.js
fi
