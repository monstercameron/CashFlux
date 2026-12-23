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
# TLA+ and Lean do not run in single checks, trains or port pushes; they run nightly on port/proofs
# and on demand in .github/workflows/proofs.yml. The Go tests that walk the models and check the
# proof numbers stay in every check.
set -euo pipefail
branch=$1 commit=$2
app=false
while read -r file; do
  case "$file" in
    formal/* | tools/kernelgate/* | .github/* | scripts/port-changed.sh) app=true ;;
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
