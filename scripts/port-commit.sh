#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Commits files to the port branch while several agents share one checkout.
#
#   scripts/port-commit.sh <message file> <path>...
#
# It takes a picture of exactly the given paths and has CI check that picture, on its own and on a
# clean machine, before the branch moves. Until then your files and everybody else's stay as they
# are. Any number of commits can be checked at the same time, each takes about three minutes, and
# this computer does none of the work. Documents need no check and land at once.
set -uo pipefail

branch=port/gowebframewerks
documents='^(docs/port/.*|docs/.*\.md|[^/]*\.md)$'

[ $# -ge 2 ] || { sed -n '4,12p' "$0"; exit 2; }
message=$(realpath "$1"); shift
store=$(git rev-parse --absolute-git-dir) || exit 2
[ "$(git branch --show-current)" = "$branch" ] || { echo "not on $branch: somebody switched branches"; exit 2; }
grep -q '^Co-Authored-By: Claude Code <noreply@anthropic.com>$' "$message" || { echo "the message lacks the Co-Authored-By line"; exit 2; }

held=""
# take gets the lock on the branch, for as short as possible: about forty agents want it. A run that
# died loses it.
take() {
  local lock="$store/port-commit.lock" owner
  until mkdir "$lock" 2>/dev/null; do
    owner=$(cat "$lock/pid" 2>/dev/null || true)
    if [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null; then
      mv "$lock" "$lock.dead.$$" 2>/dev/null && rm -rf "$lock.dead.$$"
      continue
    fi
    sleep 1
  done
  echo $$ > "$lock/pid"
  held=yes
}
free() { rm -rf "$store/port-commit.lock"; held=""; }

index="$store/port-index.$$"
finish() {
  [ -n "$held" ] && free
  rm -f "$index" "$index.lock"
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

# checked waits for CI to check commit $1. All checks use one branch, so that they share the caches
# of CI; every push to it is a run of its own.
checked() {
  local run="" result="" tries=0
  until git push -q -f origin "$1:refs/heads/port/check/all" 2>/dev/null; do
    [ $((tries += 1)) -lt 6 ] || { echo "CI could not get the commit"; return 1; }
    sleep $((RANDOM % 5 + 1))
  done
  echo "CI checks it as $1"
  sleep 90
  for _ in $(seq 60); do
    result=$(gh api "repos/{owner}/{repo}/actions/runs?head_sha=$1" -q '.workflow_runs[] | select(.name == "Port check") | "\(.id) \(.status) \(.conclusion)"' 2>/dev/null | head -1)
    run=${result%% *}
    case "$result" in
      *" completed success") return 0 ;;
      *" completed "*)
        echo "https://github.com/$(gh repo view --json nameWithOwner -q .nameWithOwner)/actions/runs/$run"
        gh run view "$run" --log-failed | cut -f3- | cut -d' ' -f2- | grep -vE 'no test files|^\s*ok\s|coverage: ' | tail -90
        result=$(gh run list --branch "$branch" --workflow "Kernel gates" --limit 20 --json conclusion,url -q '[.[] | select(.conclusion == "success" or .conclusion == "failure")][0] | "\(.conclusion) \(.url)"' 2>/dev/null)
        case "$result" in failure*) echo "The branch itself fails too, so this may not be your doing: ${result#* }" ;; esac
        return 1 ;;
    esac
    sleep 30
  done
  echo "CI did not finish in half an hour"
  return 1
}

# The picture: a commit with the given paths as they are now, on top of the branch.
# It has an index of its own, so it needs no lock.
export GIT_INDEX_FILE="$index"
base=$(git rev-parse HEAD)
git read-tree "$base" && git add -A -- "$@" && tree=$(git write-tree) || exit 1
unset GIT_INDEX_FILE
[ "$tree" != "$(git rev-parse "$base^{tree}")" ] || { echo "nothing to commit in those paths"; exit 1; }
commit=$(git commit-tree "$tree" -p "$base" -F "$message") || exit 1
git diff --stat "$base" "$commit" | tail -40

if [ -n "$(git diff --name-only "$base" "$commit" | grep -vE "$documents")" ]; then
  checked "$commit" || { echo "NOT COMMITTED: the commit does not stand on its own. Your files are unchanged."; exit 1; }
fi

take
before=$(git rev-parse HEAD)
tip=$(onto "$before" "$commit") || { echo "NOT COMMITTED: somebody changed the same lines meanwhile. Look at them and run this again."; exit 1; }
git update-ref -m "port-commit" "refs/heads/$branch" "$tip" "$before" || { echo "NOT COMMITTED: the branch could not be moved. Run this again."; exit 1; }
git reset -q --no-refresh || echo "the shared index is busy; the next commit brings it up to date"
free
git log -1 --format='committed %h %s' "$tip"
# Without the lock a later commit can be pushed first. It brings this one along.
git push -q origin "$tip:refs/heads/$branch" 2>/dev/null && exit
git fetch -q origin "$branch" && git merge-base --is-ancestor "$tip" FETCH_HEAD && exit
echo "the push failed; the commit is on the local branch, and the next push takes it along"
exit 1
