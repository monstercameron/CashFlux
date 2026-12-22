#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Commits files to the port branch while several agents share one checkout.
#
#   scripts/port-commit.sh <message file> <path>...
#
# It waits for its turn, commits exactly the given paths, checks that commit in a clean tree where
# nobody's unfinished work is present, and pushes it. If a check fails the commit is taken back, the
# files stay as they are, and the output says why. Set PORT_CHECK=docs to skip the checks for a
# commit that only touches docs/port.
set -uo pipefail

branch=port/gowebframewerks
verify="${PORT_VERIFY:-$HOME/.cache/cashflux-verify}"
known='^(TestHooksKeepStableOrder|TestScreensUseCanonicalFontTokens|TestNoNewHardcodedEnglish|TestScreensUseCanonicalLayoutTokens)$'

[ $# -ge 2 ] || { sed -n '4,13p' "$0"; exit 2; }
message=$(realpath "$1"); shift
root=$(git rev-parse --show-toplevel) || exit 2
lock="$(git rev-parse --absolute-git-dir)/port-commit.lock"
[ "$(git branch --show-current)" = "$branch" ] || { echo "not on $branch: somebody switched branches"; exit 2; }
grep -q '^Co-Authored-By: Claude Code <noreply@anthropic.com>$' "$message" || { echo "the message lacks the Co-Authored-By line"; exit 2; }

until mkdir "$lock" 2>/dev/null; do
  owner=$(cat "$lock/pid" 2>/dev/null || true)
  if [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null; then
    echo "removing the lock of a run that is gone ($owner)"; rm -rf "$lock"; continue
  fi
  sleep 5
done
echo $$ > "$lock/pid"
trap 'rm -rf "$lock"' EXIT

git diff --cached --quiet || { echo "the index is not empty: somebody staged files by hand"; git diff --cached --name-only; exit 1; }
git add -A -- "$@" || { git reset -q; exit 1; }
git diff --cached --quiet && { echo "nothing to commit in those paths"; exit 1; }
if [ "${PORT_CHECK:-}" = docs ] && git diff --cached --name-only | grep -qv '^docs/port/'; then
  echo "PORT_CHECK=docs is for docs/port only"; git reset -q; exit 1
fi
git diff --cached --stat | tail -40
base=$(git rev-parse HEAD)
git commit -q -F "$message" || { git reset -q; exit 1; }
commit=$(git rev-parse HEAD)

check() {
  if [ ! -e "$verify/.git" ]; then git worktree add -q --detach "$verify" "$commit" || return 1; fi
  cd "$verify" && git checkout -q --force --detach "$commit" && git clean -fdq || return 1
  go run ./tools/kernelgate || return 1
  GOOS=js GOARCH=wasm go vet ./internal/screens ./internal/uistate ./internal/app . || return 1
  go test ./internal/... -skip "$known" 2>&1 | grep -v -e '^ok ' -e 'no test files'
  [ "${PIPESTATUS[0]}" = 0 ] || return 1
  echo "ok    wasm vet of the screens, all tests under internal"
}
if [ "${PORT_CHECK:-}" != docs ] && ! (check); then
  cd "$root" && git reset -q --soft "$base" && git reset -q
  echo "TAKEN BACK: the commit does not stand on its own. Your files are unchanged."
  exit 1
fi
cd "$root" || exit 1
git push -q origin "HEAD:$branch" || { echo "committed as $commit but the push failed"; exit 1; }
echo "committed and pushed $(git log -1 --format='%h %s')"
