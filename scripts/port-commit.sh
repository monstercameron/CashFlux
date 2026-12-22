#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Commits files to the port branch while several agents share one checkout.
#
#   scripts/port-commit.sh <message file> <path>...
#   scripts/port-commit.sh --commits <commit>...     for commits that exist already, such as handed ones
#
# It takes a picture of exactly the given paths and puts it in the queue. A train takes the waiting
# commits together, one on top of the other on the present tip, and CI checks the last one. When that
# is green, the branch moves to exactly what was checked. A commit that the errors name is taken out,
# and its author gets the errors. Until then your files and everybody else's stay as they are.
# There is no conductor: one of the waiting scripts drives the train for all. If yours is stopped,
# your commit stays in the queue and still lands. Documents need no check and land at once.
set -uo pipefail

branch=port/gowebframewerks
documents='^(docs/port/.*|docs/.*\.md|[^/]*\.md)$'
seats=${PORT_SEATS:-15} # commits on one train

[ $# -ge 2 ] || { sed -n '4,15p' "$0"; exit 2; }
message=""
[ "$1" = --commits ] || message=$(realpath "$1")
shift
store=$(git rev-parse --absolute-git-dir) || exit 2
[ "$(git branch --show-current)" = "$branch" ] || { echo "not on $branch: somebody switched branches"; exit 2; }
[ -z "$message" ] || grep -q '^Co-Authored-By: Claude Code <noreply@anthropic.com>$' "$message" || { echo "the message lacks the Co-Authored-By line"; exit 2; }

queue="$store/port-trains"
mkdir -p "$queue/done"

# try takes the lock $1 if it is free. A run that died loses it. It starts no process while somebody
# holds the lock: forty scripts may be waiting.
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
  free port-land; free port-train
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

# answer ends the wait of the commit with ticket $1: $2 is 0 if it landed, and stdin is the text.
answer() {
  { echo "$2"; cat; } > "$queue/done/$1.new" && mv -f "$queue/done/$1.new" "$queue/done/$1"
  rm -f "$queue/$1"
}

# merged merges commit $3 with the parent $1 into the tree $2, in the process that stack started. It
# leaves the new tree in "joined", and fails if they do not fit.
merged() {
  local clean name
  printf '%s -- %s %s\n' "$1" "$2" "$3" >&"${merger[1]}"
  IFS= read -r -d '' clean <&"${merger[0]}" && IFS= read -r -d '' joined <&"${merger[0]}" || return 1
  while IFS= read -r -d '' name <&"${merger[0]}" && [ -n "$name" ]; do :; done
  [ "$clean" = 1 ]
}

# stack reads lines "ticket commit" and puts at most $2 of the commits on top of $1. It leaves the
# last one in "top", the lines of those that fit in "aboard", and the tickets that do not even fit
# on $1 alone in "refused". A slow computer pays for every process, so one git does all merges.
stack() {
  local line ticket commit parent tree ground joined seat=0
  local -a lines; local -A parents=()
  top=$1; aboard=""; refused=""
  mapfile -t lines
  [ ${#lines[@]} -gt 0 ] || return 0
  while read -r commit parent; do parents[$commit]=$parent; done < <(git log --no-walk=unsorted --format='%H %P' "${lines[@]#* }")
  ground=$(git rev-parse "$1^{tree}"); tree=$ground
  coproc merger { git merge-tree --stdin --name-only --no-messages 2>/dev/null; }
  for line in "${lines[@]}"; do
    [ $seat -lt "$2" ] || break
    ticket=${line% *}; commit=${line#* }; parent=${parents[$commit]:-}
    [ -n "$parent" ] || continue
    if merged "$parent" "$tree" "$commit"; then
      if [ "$joined" != "$tree" ]; then
        if [ "$parent" = "$top" ]; then top=$commit
        else top=$(git log -1 --format=%B "$commit" | git commit-tree "$joined" -p "$top" -F -); fi
        tree=$joined
      fi
      aboard+="$line"$'\n'; seat=$((seat + 1))
    elif ! merged "$parent" "$ground" "$commit"; then
      refused+="$ticket"$'\n'
    fi # otherwise it does not fit with one on board, and takes the next train
  done
  exec {merger[1]}>&-
  wait "$merger_PID" 2>/dev/null
  return 0
}

# couple puts the waiting commits on top of the tip. The file "train" holds the base, the tip and how
# often CI looked at it, then a line "ticket commit" for each one on board, so that another script
# can take over.
couple() {
  local base top aboard refused ticket commit limit=$seats
  base=$(git rev-parse "refs/heads/$branch")
  [ -f "$queue/half" ] && read -r limit < "$queue/half"
  stack "$base" "$limit" < <(cd "$queue" && for ticket in [0-9]*-*[0-9]; do [ -f "$ticket" ] && read -r commit < "$ticket" && echo "$ticket $commit"; done)
  for ticket in $refused; do
    echo "Somebody changed the same lines meanwhile. Look at them and run this again." | answer "$ticket" 1
  done
  if [ "$top" = "$base" ]; then
    while read -r ticket commit; do [ -n "$ticket" ] && echo "already on the branch" | answer "$ticket" 0; done <<< "$aboard"
    return 1
  fi
  { echo "$base $top 1"; printf '%s' "$aboard"; } > "$queue/train.new" && mv -f "$queue/train.new" "$queue/train"
}

# depart sends the train with the tip $1 to CI. All checks use one branch, so that they share the
# caches of CI; every push to it is a run of its own.
depart() {
  local tries=0
  until git push -q -f origin "$1:refs/heads/port/check/all" 2>/dev/null; do
    [ $((tries += 1)) -lt 6 ] || return 1
    sleep $((RANDOM % 5 + 1))
  done
}

# named prints the tickets on board that changed a file the errors in $1 name with a line. If there
# are none, it prints those that changed a file in a package the errors name.
named() {
  local files dirs ticket commit found=""
  files=$(grep -oE '(internal|cmd|tools)(/[A-Za-z0-9_.-]+)+\.go(:[0-9]+| (calls|imports))' "$1" | sed -E 's/(:| ).*//' | sort -u)
  if [ -n "$files" ]; then
    while read -r ticket commit; do
      git diff --name-only "$commit^" "$commit" | grep -qxF -- "$files" && found+="$ticket"$'\n'
    done < <(tail -n +2 "$queue/train")
  fi
  [ -z "$found" ] || { printf '%s' "$found"; return; }
  dirs=$(grep -v 'build failed' "$1" | grep -oE '(internal|cmd|tools|formal|scripts|web|e2e|docs|server)(/[A-Za-z0-9_.-]+)+' | sed -E 's|/[^/]*\.[a-z]+$||' | sort -u)
  tail -n +2 "$queue/train" | while read -r ticket commit; do
    git diff --name-only "$commit^" "$commit" | sed -E 's|/[^/]*$||' | sort -u | grep -qxF -- "$dirs" && echo "$ticket"
  done
}

# drive brings the train one step on: it couples a new one, looks at CI, or ends the journey.
drive() {
  local base tip look rest run state tickets ticket commit on count top aboard refused
  if [ ! -f "$queue/train" ]; then
    couple || return
    read -r base tip look < "$queue/train"
    depart "$tip" || { rm -f "$queue/train"; return; }
    echo "train $tip leaves with $(($(wc -l < "$queue/train") - 1)) commits"
    return
  fi
  read -r base tip look < "$queue/train"
  read -r run state rest < <(gh api "repos/{owner}/{repo}/actions/runs?head_sha=$tip" -q '.workflow_runs[] | select(.name == "Port check") | "\(.id) \(.status) \(.conclusion)"' 2>/dev/null | head -1)
  if [ -z "${run:-}" ]; then # CI does not know it: the push was lost
    [ -n "$(find "$queue/train" -mmin +5)" ] && rm -f "$queue/train"
    return
  fi
  [ "$state" = completed ] || return
  tickets=$(tail -n +2 "$queue/train"); count=$(echo "$tickets" | wc -l)

  if [ "$rest" = success ]; then
    try port-land || return
    on=$(git rev-parse "refs/heads/$branch")
    if [ "$on" != "$base" ]; then
      # Only documents may have come in between. Anything else has to be checked together.
      if code "$base" "$on"; then free port-land; rm -f "$queue/train"; return; fi
      tip=$on
      stack "$on" "$count" <<< "$tickets"; tip=$top
      [ "$(wc -l <<< "${aboard%$'\n'}")" = "$count" ] || { free port-land; rm -f "$queue/train"; return; }
    fi
    move "$on" "$tip" || { free port-land; return; }
    free port-land
    while read -r ticket commit; do git log -1 --format='committed %s' "$commit" | answer "$ticket" 0; done <<< "$tickets"
    rm -f "$queue/train" "$queue/half"
    return
  fi

  if [ "$rest" = failure ]; then
    gh run view "$run" --log-failed 2>/dev/null | cut -f3- | cut -d' ' -f2- | grep -vE 'no test files|build failed|go: downloading|^\s*ok\s|coverage: ' | tail -90 > "$queue/errors"
    [ -s "$queue/errors" ] || return
    on=$(named "$queue/errors")
    [ "$count" = 1 ] && on=${tickets%% *}
    if [ -n "$on" ] && { [ "$count" = 1 ] || [ "$(echo "$on" | wc -l)" -lt "$count" ]; }; then
      for ticket in $on; do
        { echo "CI refused the train, and the errors name files of this commit."
          echo "https://github.com/$(gh repo view --json nameWithOwner -q .nameWithOwner)/actions/runs/$run"
          cat "$queue/errors"; } | answer "$ticket" 1
      done
      rm -f "$queue/train" "$queue/half"
      return
    fi
    if [ "$look" = 1 ]; then # nobody is named: a test may have failed by chance
      gh run rerun "$run" --failed > /dev/null 2>&1 && sed -i '1s/ 1$/ 2/' "$queue/train"
      return
    fi
    echo $(((count + 1) / 2)) > "$queue/half" # half of them next time, until the one is found
  fi
  rm -f "$queue/train" # red with nobody named, or cancelled
}

# board puts the commit $1 in the queue and prints its ticket.
board() {
  local ticket
  ticket=$(date +%s%N)-$$
  echo "$1" > "$queue/$ticket.new" && mv "$queue/$ticket.new" "$queue/$ticket"
  echo "$ticket"
}

# await drives the train or waits for it until the ticket $1 has an answer, and prints that.
await() {
  local code looked
  until [ -f "$queue/done/$1" ]; do
    looked=0
    [ -r "$queue/looked" ] && read -r looked < "$queue/looked"
    # One look at CI every half minute is enough for everybody.
    if [ $((EPOCHSECONDS - ${looked:-0})) -ge 30 ] && try port-train; then
      echo "$EPOCHSECONDS" > "$queue/looked"
      drive
      free port-train
    fi
    [ -f "$queue/done/$1" ] || sleep $((RANDOM % 20 + 20))
  done
  { read -r code; cat; } < "$queue/done/$1"
  return "$code"
}

if [ -z "$message" ]; then
  tickets=(); failed=0
  for commit in "$@"; do tickets+=("$(board "$(git rev-parse --verify "$commit^{commit}")")"); done
  for ticket in "${tickets[@]}"; do
    await "$ticket" || { echo "NOT COMMITTED: $(git log -1 --format='%h %s' "$1")"; failed=1; }
    shift
  done
  exit $failed
fi

# The picture: a commit with the given paths as they are now, on top of the branch.
# It has an index of its own, so it needs no lock.
export GIT_INDEX_FILE="$index"
base=$(git rev-parse HEAD)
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

ticket=$(board "$commit")
echo "$commit waits for the next train, ticket $ticket"
await "$ticket" || { echo "NOT COMMITTED: $commit. Your files are unchanged."; exit 1; }
