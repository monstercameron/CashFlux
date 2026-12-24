#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Runs tests under the race detector, which Go does not have on Windows for ARM, in the Linux that
# comes with Windows. CI runs it on every push; this finds a race before that.
#
#   scripts/port-race.sh ./internal/webui/pages/events [-run TestName] [-count 30]
#
# It tests the files of the folder it is started in, so unfinished work of others counts too.
set -euo pipefail
distro=Ubuntu-24.04
[ $# -ge 1 ] || { sed -n '4,10p' "$0"; exit 2; }
if [ -z "${WSL_DISTRO_NAME:-}" ]; then
  export MSYS_NO_PATHCONV=1
  linux() { wsl -d "$distro" -- wslpath -a "$(cygpath -m "$1")" | tr -d '\r\0'; }
  exec wsl -d "$distro" --cd "$(linux "$PWD")" -- env MODCACHE="$(linux "$(go env GOMODCACHE)")" VERSION="$(go env GOVERSION)" bash "$(linux "$(realpath "$0")")" "$@"
fi
tools="$HOME/cashflux-race"
mkdir -p "$tools"
if [ "$("$tools/go/bin/go" env GOVERSION 2>/dev/null || true)" != "$VERSION" ]; then
  rm -rf "$tools/go"
  curl -fsSL "https://go.dev/dl/$VERSION.linux-$(uname -m | sed 's/aarch64/arm64/; s/x86_64/amd64/').tar.gz" | tar xz -C "$tools"
fi
export PATH="$tools/go/bin:$PATH" GOMODCACHE="$MODCACHE" GOFLAGS=-buildvcs=false CGO_ENABLED=1
exec go test -race "$@"
