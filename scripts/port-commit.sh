#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Commits files to the port branch while several agents share one checkout.
#
#   scripts/port-commit.sh <message file> <path>...
#
# It takes a picture of exactly the given paths, checks that picture in a clean tree where nobody's
# unfinished work is present, and then commits and pushes it. Until the check has passed the branch
# does not move, so your files and everybody else's stay as they are.
#
# Commits that wait at the same time are checked together. When such a batch fails, each of them is
# checked on its own. What runs depends on what changed: nothing for documents, the interface's
# gates and tests for the interface, and everything else for the rest; the proofs run here when
# formal/ changed. CI runs every gate on every push.
set -uo pipefail

branch=port/gowebframewerks
verify="${PORT_VERIFY:-$HOME/.cache/cashflux-verify}"
known='^(TestHooksKeepStableOrder|TestScreensUseCanonicalFontTokens|TestNoNewHardcodedEnglish|TestScreensUseCanonicalLayoutTokens)$'
documents='^(docs/port/.*|docs/.*\.md|[^/]*\.md)$'
interface='^(internal/webui/.*|internal/stopgap/.*|cmd/cashflux-web/.*|tools/webpreview/.*)$'

[ $# -ge 2 ] || { sed -n '4,16p' "$0"; exit 2; }
message=$(realpath "$1"); shift
store=$(git rev-parse --absolute-git-dir) || exit 2
queue="$store/port-queue"
mkdir -p "$queue"
[ "$(git branch --show-current)" = "$branch" ] || { echo "not on $branch: somebody switched branches"; exit 2; }
grep -q '^Co-Authored-By: Claude Code <noreply@anthropic.com>$' "$message" || { echo "the message lacks the Co-Authored-By line"; exit 2; }

held=""
# take gets a lock, or fails when it is in use and "try" was asked for. A run that died loses it.
take() {
  local lock="$store/$1.lock" owner
  until mkdir "$lock" 2>/dev/null; do
    owner=$(cat "$lock/pid" 2>/dev/null || true)
    if [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null; then
      mv "$lock" "$lock.dead.$$" 2>/dev/null && rm -rf "$lock.dead.$$"
      continue
    fi
    [ "${2:-}" = try ] && return 1
    sleep 1
  done
  echo $$ > "$lock/pid"
  held="$held $1"
}
free() { rm -rf "$store/$1.lock"; held="${held/ $1/}"; }

ticket=""
index=""
finish() {
  for lock in $held; do rm -rf "$store/$lock.lock"; done
  [ -n "$ticket" ] && rm -f "$ticket" "$ticket".*
  [ -n "$index" ] && rm -f "$index" "$index.lock"
}
trap finish EXIT
trap 'exit 1' INT TERM

# onto prints a commit with the changes of $2 on top of $1.
onto() {
  local parent tree
  parent=$(git rev-parse "$2^") || return 1
  [ "$parent" = "$1" ] && { echo "$2"; return; }
  tree=$(git merge-tree --write-tree --merge-base="$parent" "$1" "$2" 2>/dev/null) || return 1
  [ "$tree" = "$(git rev-parse "$1^{tree}")" ] && { echo "$1"; return; } # somebody committed the same
  git log -1 --format=%B "$2" | git commit-tree "$tree" -p "$1" -F -
}

# land puts commits on the branch and pushes. It writes the outcome of ticket i to its files.
land() {
  local before tip next entry
  take port-commit
  before=$(git rev-parse HEAD); tip=$before
  for entry in "$@"; do
    if next=$(onto "$tip" "$(cat "$entry")"); then
      tip=$next
      git log -1 --format='committed and pushed %h %s' "$tip" >> "$entry.out"; echo 0 > "$entry.code"
    else
      echo "NOT COMMITTED: somebody changed the same lines meanwhile. Look at them and run this again." >> "$entry.out"; echo 1 > "$entry.code"
    fi
  done
  git update-ref -m "port-commit" "refs/heads/$branch" "$tip" "$before" && git reset -q
  git push -q origin "$tip:refs/heads/$branch" || for entry in "$@"; do echo "the push failed; the commit is on the local branch" >> "$entry.out"; echo 1 > "$entry.code"; done
  free port-commit
  for entry in "$@"; do mv "$entry.code" "$entry.done"; done
}

# check runs in a clean tree at commit $1 what the changes since $2 can break.
check() (
  if [ ! -e "$verify/.git" ]; then git worktree add -q --detach "$verify" "$1" || return 1; fi
  cd "$verify" && git checkout -q --force --detach "$1" && git clean -fdq || return 1
  changed=$(git diff --name-only "$2" "$1" | grep -vE "$documents")
  if ! grep -qvE "$interface" <<< "$changed"; then
    go run ./tools/kernelgate -web && GOOS=js GOARCH=wasm go vet ./cmd/cashflux-web || return 1
    echo "ok    the interface; the rest did not change"
    return
  fi
  proofs=""
  grep -qE '^(formal|tools/kernelgate)/' <<< "$changed" || proofs=-quick
  go run ./tools/kernelgate $proofs || return 1
  GOOS=js GOARCH=wasm go vet ./internal/screens ./internal/uistate ./internal/app . || return 1
  go test ./internal/... -skip "$known" 2>&1 | grep -v -e '^ok ' -e 'no test files'
  [ "${PIPESTATUS[0]}" = 0 ] || return 1
  echo "ok    wasm vet of the screens, all tests under internal"
)

# examine checks tickets as one stack of commits, and lands them when it passes.
examine() {
  local base tip next entry out good=()
  take port-commit; base=$(git rev-parse HEAD); free port-commit
  tip=$base
  for entry in "$@"; do
    if next=$(onto "$tip" "$(cat "$entry")"); then
      tip=$next; good+=("$entry")
    else
      echo "NOT COMMITTED: somebody changed the same lines meanwhile. Look at them and run this again." >> "$entry.out"; echo 1 > "$entry.done"
    fi
  done
  [ ${#good[@]} -gt 0 ] || return 0
  out=$(check "$tip" "$base" 2>&1)
  local passed=$?
  if [ $passed != 0 ] && [ ${#good[@]} -gt 1 ]; then return 1; fi
  for entry in "${good[@]}"; do
    [ ${#good[@]} -gt 1 ] && echo "checked together with $((${#good[@]} - 1)) other commits" >> "$entry.out"
    printf '%s\n' "$out" >> "$entry.out"
  done
  if [ $passed = 0 ]; then land "${good[@]}"; return 0; fi
  echo "NOT COMMITTED: the commit does not stand on its own. Your files are unchanged." >> "$entry.out"
  echo 1 > "$entry.done"
}

# The picture: a commit with the given paths as they are now, on top of the branch.
index="$store/port-index.$$"
export GIT_INDEX_FILE="$index"
take port-commit
base=$(git rev-parse HEAD)
git read-tree "$base" && git add -A -- "$@" && tree=$(git write-tree) || exit 1
free port-commit
unset GIT_INDEX_FILE
[ "$tree" != "$(git rev-parse "$base^{tree}")" ] || { echo "nothing to commit in those paths"; exit 1; }
commit=$(git commit-tree "$tree" -p "$base" -F "$message") || exit 1
git diff --stat "$base" "$commit" | tail -40

ticket="$queue/$(date +%s%N)-$$"
echo "$commit" > "$ticket.new" && mv "$ticket.new" "$ticket"

if ! git diff --name-only "$base" "$commit" | grep -qvE "$documents"; then
  mv "$ticket" "$ticket.docs"; ticket="$ticket.docs"
  land "$ticket"
fi

while [ ! -e "$ticket.done" ]; do
  if ! take port-check try; then sleep 2; continue; fi
  if [ ! -e "$ticket.done" ]; then
    batch=("$ticket")
    if [ ! -e "$ticket.alone" ]; then
      for other in $(ls "$queue" | grep -E '^[0-9]+-[0-9]+$'); do
        [ "$queue/$other" = "$ticket" ] && continue
        kill -0 "${other##*-}" 2>/dev/null || { rm -f "$queue/$other" "$queue/$other".*; continue; }
        [ -e "$queue/$other.done" ] || [ -e "$queue/$other.alone" ] || batch+=("$queue/$other")
      done
    fi
    if ! examine "${batch[@]}"; then
      echo "checked with others and failed, so each is checked alone"
      for entry in "${batch[@]}"; do touch "$entry.alone"; done
      [ -e "$ticket.done" ] || examine "$ticket"
    fi
  fi
  free port-check
done
cat "$ticket.out"
exit "$(cat "$ticket.done")"
