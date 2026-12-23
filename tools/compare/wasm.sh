#!/usr/bin/env bash
# The component tests as tools/wasm-test.sh runs them, with their results as JSON.
goroot="$(go env GOROOT)"
exec env -i PATH="$(dirname "$(command -v node)"):$goroot/bin:/usr/bin:/bin" HOME="$HOME" GOCACHE="$(go env GOCACHE)" \
  GOMODCACHE="$(go env GOMODCACHE)" GOPATH="$(go env GOPATH)" GOFLAGS=-mod=mod GOOS=js GOARCH=wasm \
  "$goroot/bin/go" test -json -timeout 20m -exec="$goroot/lib/wasm/go_js_wasm_exec" "$@"
