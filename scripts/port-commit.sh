#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Commits files to the port branch while several agents share one checkout.
#
#   scripts/port-commit.sh [--needs <commit>]... <message file> <path>...
#   scripts/port-commit.sh [--needs <commit>]... --commits <commit>...   for commits that exist already
#   scripts/port-commit.sh --answer <ticket>                             what became of one
#
# It takes a picture of exactly the given paths, puts it in the queue, prints the ticket and ends.
# scripts/port-train.py has CI check the commit alone and then together with others, and moves the
# branch to exactly what was checked. Until then your files and everybody else's stay as they are.
# --needs names a waiting commit that has to land first; yours is then made and checked on top of it,
# so it can change what that one adds. If that one needs others, name those too, the first one first.
# A commit with the subject of one that waits takes its place. Documents need no check and land at once.
set -uo pipefail

branch="${PORT_BRANCH:-feature/v2}"
documents='^(docs/port/.*|docs/.*\.md|[^/]*\.md)$'

usage() { sed -n '4,17p' "$0"; exit 2; }
needs=()
while [ "${1:-}" = --needs ]; do
  needs+=("$(git rev-parse --verify "${2:?}^{commit}")") || exit 2
  shift 2
done
[ $# -ge 2 ] || usage
if [ "$1" = --answer ]; then
  cat "$(git rev-parse --absolute-git-dir)/port-trains/done/$2" 2>/dev/null || { echo "$2 waits"; exit 3; }
  exit
fi
message=""
[ "$1" = --commits ] || message=$(realpath "$1")
shift
store=$(git rev-parse --absolute-git-dir) || exit 2
[ "$(git branch --show-current)" = "$branch" ] || { echo "not on $branch: somebody switched branches"; exit 2; }
[ -z "$message" ] || grep -qE '^Co-Authored-By: Claude [A-Za-z0-9. ]+ <noreply@anthropic\.com>$' "$message" || { echo "the message lacks the Co-Authored-By line"; exit 2; }

queue="$store/port-trains"
mkdir -p "$queue/done"

# try takes the lock $1 if it is free. A run that died loses it. It starts no process while somebody
# holds the lock.
try() {
  local lock="$store/$1.lock" owner=""
  if [ -d "$lock" ] || ! mkdir "$lock" 2>/dev/null; then
    [ -r "$lock/pid" ] && { read -r owner < "$lock/pid"; } 2>/dev/null
    [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null && mv "$lock" "$lock.dead.$$" 2>/dev/null && rm -rf "$lock.dead.$$"
    return 1
  fi
  echo $$ > "$lock/pid"
}
free() { [ "$(cat "$store/$1.lock/pid" 2>/dev/null)" = $$ ] && rm -rf "$store/$1.lock"; }

index="$store/port-index.$$"
finish() {
  free port-land
  rm -f "$index" "$index.lock"
}
trap finish EXIT
trap 'exit 1' INT TERM

# code tells whether anything but documents differs between two commits.
code() { [ -n "$(git diff --name-only "$1" "$2" | grep -vE "$documents")" ]; }

# onto prints a commit with the changes of $2 on top of $1, or $1 if it has them already.
onto() {
  local parent before tree
  { read -r parent; read -r before; } < <(git rev-parse "$2^" "$1^{tree}")
  [ "$parent" = "$1" ] && { echo "$2"; return; }
  tree=$(git merge-tree --write-tree --merge-base="$parent" "$1" "$2" 2>/dev/null) || return 1
  [ "$tree" = "$before" ] && { echo "$1"; return; }
  git log -1 --format=%B "$2" | git commit-tree "$tree" -p "$1" -F -
}

# move brings the branch from $1 to $2 and pushes it. It fails if the branch is not at $1.
move() {
  git update-ref -m "port-commit" "refs/heads/$branch" "$2" "$1" 2>/dev/null || return 1
  git reset -q --no-refresh || echo "the shared index is busy; the next commit brings it up to date"
  git push -q origin "$2:refs/heads/$branch" 2>/dev/null && return
  # A later commit can be pushed first. It brings this one along.
  git fetch -q origin "$branch" && git merge-base --is-ancestor "$2" FETCH_HEAD && return
  echo "the push failed; the commit is on the local branch, and the next push takes it along"
}

# board puts the commit $1 in the queue and says how to ask for it.
board() {
  local ticket
  ticket=$(date +%s%N)-$$
  [ ${#needs[@]} -eq 0 ] || echo "$1 ${needs[*]}" >> "$queue/needs"
  echo "$1" > "$queue/$ticket.new" && mv "$queue/$ticket.new" "$queue/$ticket"
  echo "$1 waits for CI. Ask for it with: scripts/port-commit.sh --answer $ticket"
}

if [ -z "$message" ]; then
  for commit in "$@"; do board "$(git rev-parse --verify "$commit^{commit}")"; done
  exit
fi

# The picture: a commit with the given paths as they are now, on top of the branch.
# It has an index of its own, so it needs no lock.
export GIT_INDEX_FILE="$index"
base=$(git rev-parse HEAD)
for need in ${needs[@]+"${needs[@]}"}; do
  base=$(onto "$base" "$need") || { echo "NOT COMMITTED: ${need:0:8} does not fit on the branch. Name first what it needs itself, or ask its owner to bring it up to date."; exit 1; }
done
git read-tree "$base" && git add -A -- "$@" && tree=$(git write-tree) || exit 1
# A file can be in the middle of being written. So its Go files have to parse, and a second picture
# has to be the same.
mapfile -t gofiles < <(git diff --cached --name-only --diff-filter=d "$base" -- '*.go')
if [ ${#gofiles[@]} -gt 0 ]; then
  (cd "$(git rev-parse --show-toplevel)" && gofmt -e "${gofiles[@]}" > /dev/null) || { echo "NOT COMMITTED: these Go files do not parse."; exit 1; }
fi
sleep 2
git add -A -- "$@" && [ "$tree" = "$(git write-tree)" ] || { echo "NOT COMMITTED: somebody is writing one of these files right now. Run this again."; exit 1; }
unset GIT_INDEX_FILE
[ "$tree" != "$(git rev-parse "$base^{tree}")" ] || { echo "nothing to commit in those paths: they are on the branch as they are"; exit 1; }
commit=$(git commit-tree "$tree" -p "$base" -F "$message") || exit 1
git diff --stat "$base" "$commit" | tail -40

if ! code "$base" "$commit"; then
  until try port-land; do sleep 1; done
  before=$(git rev-parse HEAD)
  tip=$(onto "$before" "$commit") || { echo "NOT COMMITTED: somebody changed the same lines meanwhile. Look at them and run this again."; exit 1; }
  move "$before" "$tip" || { echo "NOT COMMITTED: the branch could not be moved. Run this again."; exit 1; }
  git log -1 --format='committed %h %s' "$tip"
  exit
fi

board "$commit"
