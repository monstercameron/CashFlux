#!/usr/bin/env bash
# Runs wasm-target Go tests on Linux and macOS through Go's own Node runner.
# Windows uses tools/wasm-test.ps1.
#
# Usage:
#   bash tools/wasm-test.sh [package ...]
#   bash tools/wasm-test.sh --shard N/M <package> [go test flags ...]
set -euo pipefail

shard=""
if [[ "${1:-}" == "--shard" ]]; then
  if [[ $# -lt 2 ]]; then
    echo "missing value after --shard (expected N/M)" >&2
    exit 2
  fi
  shard="$2"
  shift 2
elif [[ "${1:-}" == --shard=* ]]; then
  shard="${1#--shard=}"
  shift
fi

goroot="$(go env GOROOT)"
node_dir="$(dirname "$(command -v node)")"
gocache="$(go env GOCACHE)"
gomodcache="$(go env GOMODCACHE)"
gopath="$(go env GOPATH)"

# Go's wasm runtime copies the environment into a buffer of about 8 KB, which a CI
# runner's environment overflows, so the tests get only what they need.
run_wasm_env() {
  env -i \
    PATH="$node_dir:$goroot/bin:/usr/bin:/bin" \
    HOME="$HOME" \
    GOCACHE="$gocache" \
    GOMODCACHE="$gomodcache" \
    GOPATH="$gopath" \
    GOFLAGS=-mod=mod \
    GOOS=js \
    GOARCH=wasm \
    "$@"
}

if [[ -z "$shard" ]]; then
  packages=("$@")
  if [[ ${#packages[@]} -eq 0 ]]; then
    packages=(./internal/screens/ ./internal/ui/ ./internal/browserstore/)
  fi
  exec env -i \
    PATH="$node_dir:$goroot/bin:/usr/bin:/bin" \
    HOME="$HOME" \
    GOCACHE="$gocache" \
    GOMODCACHE="$gomodcache" \
    GOPATH="$gopath" \
    GOFLAGS=-mod=mod \
    GOOS=js \
    GOARCH=wasm \
    "$goroot/bin/go" test -timeout 20m -exec="$goroot/lib/wasm/go_js_wasm_exec" "${packages[@]}"
fi

if [[ ! "$shard" =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]]; then
  echo "invalid --shard value '$shard' (expected N/M with 1 <= N <= M)" >&2
  exit 2
fi
shard_index="${BASH_REMATCH[1]}"
shard_total="${BASH_REMATCH[2]}"
if (( shard_index > shard_total )); then
  echo "invalid --shard value '$shard' (shard index exceeds total)" >&2
  exit 2
fi
if [[ $# -lt 1 ]]; then
  echo "missing package argument for --shard $shard" >&2
  exit 2
fi
pkg="$1"
shift

# Convert common `go test` short flags into compiled-binary `-test.*` spellings.
run_pattern=""
has_timeout=0
converted=()
while [[ $# -gt 0 ]]; do
  arg="$1"
  shift
  case "$arg" in
    -v) converted+=("-test.v") ;;
    -short) converted+=("-test.short") ;;
    -failfast) converted+=("-test.failfast") ;;
    -run)
      if [[ $# -lt 1 ]]; then echo "missing value after -run" >&2; exit 2; fi
      run_pattern="$1"; shift ;;
    -run=*) run_pattern="${arg#-run=}" ;;
    -timeout)
      if [[ $# -lt 1 ]]; then echo "missing value after -timeout" >&2; exit 2; fi
      converted+=("-test.timeout=$1"); has_timeout=1; shift ;;
    -timeout=*) converted+=("-test.timeout=${arg#-timeout=}"); has_timeout=1 ;;
    -count|-parallel|-shuffle|-skip)
      if [[ $# -lt 1 ]]; then echo "missing value after $arg" >&2; exit 2; fi
      converted+=("-test.${arg#-}=$1"); shift ;;
    -count=*|-parallel=*|-shuffle=*|-skip=*)
      name="${arg#-}"; converted+=("-test.$name") ;;
    *) converted+=("$arg") ;;
  esac
done
if (( ! has_timeout )); then
  converted+=("-test.timeout=20m")
fi

pkg_dir="$(go list -f '{{.Dir}}' "$pkg")"
if [[ -z "$pkg_dir" ]]; then
  echo "could not resolve source directory for $pkg" >&2
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
bin="$tmp/test.wasm"

echo "Compiling $pkg -> $bin"
GOOS=js GOARCH=wasm GOFLAGS=-mod=mod "$goroot/bin/go" test -c -o "$bin" "$pkg"

mapfile -t all_tests < <(
  cd "$pkg_dir"
  run_wasm_env "$goroot/lib/wasm/go_js_wasm_exec" "$bin" -test.list '.*' | tr -d '\r' | grep -E '^Test[^[:space:]]+$'
)

run_suffix=""
if [[ -n "$run_pattern" ]]; then
  if [[ "$run_pattern" == */* ]]; then
    top_pattern="${run_pattern%%/*}"
    run_suffix="${run_pattern#*/}"
  else
    top_pattern="$run_pattern"
  fi
  filtered=()
  for tname in "${all_tests[@]}"; do
    if printf '%s\n' "$tname" | grep -Eq "$top_pattern"; then
      filtered+=("$tname")
    fi
  done
  all_tests=("${filtered[@]}")
fi

shard_tests=()
for (( i = 0; i < ${#all_tests[@]}; i++ )); do
  if (( (i % shard_total) + 1 == shard_index )); then
    shard_tests+=("${all_tests[$i]}")
  fi
done

echo "$pkg: shard $shard_index/$shard_total (${#shard_tests[@]} of ${#all_tests[@]} tests)"
if [[ ${#shard_tests[@]} -eq 0 ]]; then
  exit 0
fi

regex_body=""
for tname in "${shard_tests[@]}"; do
  escaped="$(printf '%s' "$tname" | sed 's/[][\.^$*+?(){}|]/\\&/g')"
  if [[ -z "$regex_body" ]]; then
    regex_body="$escaped"
  else
    regex_body+="|$escaped"
  fi
done
regex="^($regex_body)$"
if [[ -n "$run_suffix" ]]; then
  regex="^($regex_body)/$run_suffix"
fi

cd "$pkg_dir"
run_wasm_env "$goroot/lib/wasm/go_js_wasm_exec" "$bin" -test.run="$regex" "${converted[@]}"
