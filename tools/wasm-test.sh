#!/usr/bin/env bash
# Runs wasm-target Go tests on Linux and macOS through Go's own Node runner.
# Windows uses tools/wasm-test.ps1.
#
# Usage: bash tools/wasm-test.sh [package ...]
set -euo pipefail

packages=("$@")
if [[ ${#packages[@]} -eq 0 ]]; then
  packages=(./internal/screens/ ./internal/ui/ ./internal/browserstore/)
fi

goroot="$(go env GOROOT)"
node_dir="$(dirname "$(command -v node)")"

# Go's wasm runtime copies the environment into a buffer of about 8 KB, which a CI
# runner's environment overflows, so the tests get only what they need.
exec env -i \
  PATH="$node_dir:$goroot/bin:/usr/bin:/bin" \
  HOME="$HOME" \
  GOCACHE="$(go env GOCACHE)" \
  GOMODCACHE="$(go env GOMODCACHE)" \
  GOPATH="$(go env GOPATH)" \
  GOFLAGS=-mod=mod \
  GOOS=js \
  GOARCH=wasm \
  "$goroot/bin/go" test -timeout 20m -exec="$goroot/lib/wasm/go_js_wasm_exec" "${packages[@]}"
