#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Says what a train of commits can break, so that CI leaves out the rest when it checks them. On the
# port branch everything runs.
#
#   scripts/port-changed.sh <port branch> <last commit>
#
# app=true: the current app has to be vetted and tested. The new interface is not part of it, and
# neither is an area of the kernel that has only its interface so far.
# proofs=true: TLA+ and Lean have to run. They read nothing but formal/. The Go code that is tested
# against the numbers of the proofs is tested in every check.
set -euo pipefail
branch=$1 commit=$2
app=false proofs=false
while read -r file; do
  case "$file" in
    formal/* | tools/kernelgate/* | .github/* | scripts/port-changed.sh) proofs=true app=true ;;
    internal/webui/* | internal/stopgap/* | cmd/cashflux-web/* | tools/webpreview/* | docs/port/* | docs/adr/*) ;;
    internal/kernel/*/*)
      area=${file#internal/kernel/}
      service=$(git show "$commit:internal/kernel/${area%%/*}/service.go" 2>/dev/null || true)
      [[ "$service" == *"API { return nil }"* ]] || app=true
      ;;
    *) app=true ;;
  esac
done < <(git diff --name-only --no-renames "$branch" "$commit")
echo "app=$app"
echo "proofs=$proofs"
