#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Has GitHub build the new interface, take pictures of its pages and run page scripts on it, so that no
# browser and no build runs here. Start it in the background: it ends when the results are here.
#
#   scripts/port-look.sh <what> [<address>...] [--script <file.mjs>]... [--with <path>]... [--menu] [--app] [--to <folder>]
#   scripts/port-look.sh --resume <run> [--app] [--to <folder>]
#   scripts/port-look.sh --pages
#
#   scripts/port-look.sh tip /events "/events?open=new"               pictures: 360, 768, 1280, light and dark
#   scripts/port-look.sh tip+1a2b3c4d /goals --script goals.mjs       the branch with a waiting commit on top
#   scripts/port-look.sh tip --with internal/webui/pages/goals /goals the branch with your files as they lie here
#   scripts/port-look.sh train --app                                  only the built app, for a preview
#   scripts/port-look.sh tip+1a2b3c4d --menu                          every page once, as a list of what is wrong
#   scripts/port-look.sh --pages                                      that list for the last train that landed
#
# <what> is tip (the port branch), train (the newest train, or the tip if none waits) or a commit, and
# after a + commits to put on top, in their newest version. A script without a folder is one of tools/webpreview/pages. It is
# called with the address of the app and a folder for pictures, and ends with 1 when something is wrong.
#
# Results land in the scratchpad of the session, or in --to: the pictures, and output.txt with what was
# found. It ends with 0 when all is good, 1 when something is wrong, 2 when it could not ask, and 3 when
# a newer run of yours took the place of this one. At most four runs go at once, and trains go first.
# Everything you name is pushed to a public repository.
set -uo pipefail
{ # Bash reads all of this before it starts, so that a run survives a change of this file.
export MSYS_NO_PATHCONV=1

branch=port/gowebframewerks
usage() { sed -n '4,25p' "$0"; exit 2; }
say() { echo "$(date +%H:%M:%S) $*"; }
stop() { say "$*" >&2; exit 2; }

what="" to="" resume="" app=false menu=false pages=false paths=() scripts=() with=()
while [ $# -gt 0 ]; do
  case $1 in
    --script) scripts+=("${2:?a file}"); shift ;;
    --with) with+=("${2:?a path}"); shift ;;
    --to) to=${2:?a folder}; shift ;;
    --app) app=true ;;
    --resume) resume=${2:?the number of a run}; shift ;;
    --menu) menu=true ;;
    --pages) pages=true ;;
    /*) [[ $1 =~ ^/[A-Za-z0-9/?\&=%._~+:,-]*$ ]] || stop "not an address: $1"; paths+=("$1") ;;
    -*) usage ;;
    *) [ -z "$what" ] || stop "an address starts with a slash: $1"; what=$1 ;;
  esac
  shift
done
if $pages; then
  run=$(gh api "repos/{owner}/{repo}/actions/runs?branch=$branch&per_page=100" --jq '[.workflow_runs[] | select(.name == "Port look" and .conclusion == "success")][0].id // empty')
  [ -n "$run" ] || stop "no run on $branch has ended yet"
  to=$(mktemp -d)
  gh run download "$run" -n pages -D "$(cygpath -m "$to" 2>/dev/null || echo "$to")" && cat "$to/pages.md"
  exit
fi
[ -n "$what$resume" ] || usage
[ -n "$resume" ] || $app || $menu || [ $((${#paths[@]} + ${#scripts[@]})) -gt 0 ] || usage

store=$(git rev-parse --absolute-git-dir) || exit 2
agent=${CLAUDE_CODE_SESSION_ID:-somebody}
agent=${agent:0:8}
if [ -z "$to" ]; then
  for to in "$(cygpath -u "${LOCALAPPDATA:-/}")"/Temp/claude/*/"${CLAUDE_CODE_SESSION_ID:-none}"/scratchpad; do :; done
  [ -d "$to" ] || to=$(mktemp -d)
  to="$to/look/$(date +%m%d-%H%M%S)"
fi

# train prints the commit of the newest train that waits, or nothing. The file is [checks, trains].
train() {
  node -p 'JSON.parse(fs.readFileSync(process.argv[1]))[1].at(-1)?.sha ?? ""' "$store/port-trains/train.json" 2>/dev/null
}
# resolve prints the commit that a word means.
resolve() {
  local name=$1
  [ "$name" != train ] || name=$(train)
  [ "${name:-tip}" != tip ] || name=$branch
  git rev-parse --verify -q "$name^{commit}" || stop "no such commit: $1"
}

# newer prints the later version of the commit $1, by its subject: one that waits in the queue, or the
# one that landed. It prints nothing when there is none.
newer() {
  local made subject waiting
  IFS=$'\t' read -r made subject < <(git log -1 --format='%ct%x09%s' "$1")
  waiting=$(cat "$store"/port-trains/[0-9]*-[0-9]* 2>/dev/null | cut -c1-40 | sort -u)
  { [ -z "$waiting" ] || git log --no-walk --format='%ct%x09%h in the queue%x09%s' $waiting
    git log -400 --format='%ct%x09%h on the branch%x09%s' "$branch"
  } | SUBJECT=$subject awk -F'\t' -v made="$made" '$1 > made && substr($0, length($1 $2) + 3) == ENVIRON["SUBJECT"] { made = $1; found = $2 } END { print found }'
}

# await waits for a run, which the words find in the list of GitHub, and brings what it left here.
start=$SECONDS run=""
await() {
  local status="" result=""
  until [ "$status" = completed ]; do
    [ -n "$resume" ] || sleep 60
    [ $((SECONDS - start)) -lt 3600 ] || stop "no result after an hour: run ${run:-none}"
    read -r run status result < <(gh api "repos/{owner}/{repo}/actions/runs$1" --jq "$2 | \"\(.id) \(.status) \(.conclusion)\"")
    [ -z "$resume" ] || [ "$status" = completed ] || sleep 60
  done
  # GitHub calls a run cancelled that a newer one replaced, and one that reached its time limit as well. Only
  # the second leaves something.
  if [ "$result" = cancelled ]; then
    [ "$(gh api "repos/{owner}/{repo}/actions/runs/$run/artifacts" --jq '[.artifacts[] | select(.name == "look")] | length')" != 0 ] || { say "run $run was cancelled and left nothing, so a newer run of yours probably took its place"; exit 3; }
    say "run $run was stopped before it ended, probably at its time limit: something may be missing"
  fi
  say "run $run ended, getting what it found"
  mkdir -p "$to"
  to=$(cygpath -m "$to" 2>/dev/null || echo "$to")
  ! $app || gh run download "$run" -n app -D "$to/app" || say "the app is not there"
  gh run download "$run" -n look -D "$to" || stop "run $run ended with $result and left nothing: gh run view $run --log-failed"
  cat "$to/output.txt" 2>/dev/null || tail -40 "$to/build.txt"
  say "$result after $((SECONDS - start)) s: $to (run $run)"
  [ "$result" = success ]
}
if [ -n "$resume" ]; then
  await "/$resume" .
  exit
fi

IFS=+ read -ra parts <<< "$what"
base=$(resolve "${parts[0]}") || exit 2
if [ "${parts[0]}" != tip ] && [ "${parts[0]}" != train ]; then
  later=$(newer "$base")
  [ -z "$later" ] || say "there is a newer version of ${base:0:8}: $later"
fi
tree=$(git rev-parse "$base^{tree}")
for more in "${parts[@]:1}"; do
  more=$(resolve "$more") || exit 2
  later=$(newer "$more")
  [ -z "$later" ] || stop "${more:0:8} has been replaced: ${later/ / is }. Leave it out if the new one is on the branch"
  tree=$(git merge-tree --write-tree --merge-base="$more^" "$tree" "$more") || stop "${more:0:8} does not fit on top"
done

export GIT_INDEX_FILE="$store/port-look-index.$$"
slots="$store/port-look"
mkdir -p "$slots"
finish() {
  rm -f "${GIT_INDEX_FILE:?}"
  [ "$(cut -d' ' -f1 "$slots/$agent" 2>/dev/null)" != $$ ] || rm -f "${slots:?}/${agent:?}"
}
trap finish EXIT
trap '[ -z "$run" ] || gh run cancel "$run"; exit 2' INT TERM

git read-tree "$tree" || exit 2
[ ${#with[@]} -eq 0 ] || git add -A -- "${with[@]}" || exit 2
# What the app is built from. Tests are not a part of it.
built=$(git ls-files -s -- go.mod go.sum internal cmd web/fonts | grep -v '_test\.go$' | git hash-object --stdin)
put() { git update-index --add --cacheinfo "100644,$1,$2" || exit 2; }
# A commit from before this tool gets the one of the branch, or the one that lies here.
if [ -z "$(git ls-files .github/workflows/port-look.yml)" ]; then
  for file in .github/workflows/port-look.yml tools/webpreview/look.mjs tools/webpreview/shots.mjs; do
    blob=$(git rev-parse --verify -q "$branch:$file")
    [ -n "$(git ls-tree "$branch" .github/workflows/port-look.yml)" ] || blob=$(git hash-object -w "$(git rev-parse --show-toplevel)/$file") || exit 2
    put "$blob" "$file"
  done
fi
names=()
for file in "${scripts[@]}"; do
  names+=("$(basename "$file")")
  [[ ${names[-1]} =~ ^[A-Za-z0-9._-]+\.mjs$ ]] || stop "not the name of a script: $file"
  [ -f "$file" ] || file=$(git rev-parse --show-toplevel)/tools/webpreview/pages/$file
  if [ -f "$file" ]; then
    blob=$(git hash-object -w "$file") || exit 2
    put "$blob" "tools/webpreview/pages/${names[-1]}"
  else
    [ -n "$(git ls-files "tools/webpreview/pages/${names[-1]}")" ] || stop "no such script: ${names[-1]}"
  fi
done
# list prints words as the inside of a list in JSON. None of them has a quote in it.
list() { [ $# -eq 0 ] || printf ', "%s"' "$@" | cut -c3-; }
request=$(printf '{"asked": "%s", "app": "%s", "menu": %s, "paths": [%s], "scripts": [%s]}\n' "$(date -u +%FT%TZ)" "$built" $menu "$(list "${paths[@]}")" "$(list "${names[@]}")" | git hash-object -w --stdin)
put "$request" look.json
# The message is the same for every run of an agent: the workflow cancels an older run by it.
commit=$(printf 'look: %s (never lands)\n\nCo-Authored-By: Claude Code <noreply@anthropic.com>\n' "$agent" | git commit-tree "$(git write-tree)" -p "$base") || exit 2

# Who comes first goes first. A file here holds the process and the time of one that waits or runs, and
# a newer run of yours takes over the time of your older one, also of one that you stopped in the last three
# hours before it went. went holds the process that went last.
since=$(date +%s) went="$store/port-look-went"
mkdir -p "$went"
if read -r pid old < "$slots/$agent" && { kill -0 "$pid" || { [ "$(cat "$went/$agent")" != "$pid" ] && [ $((since - old)) -lt 10800 ]; }; }; then since=${old:-0}; fi 2>/dev/null
# The file port-look-first names the agents whose run a landing waits for. They go before all others.
! grep -qx "$agent" "$store/port-look-first" 2>/dev/null || since=0
echo "$$ $since" > "$slots/$agent"
# before counts those who came earlier and are still there.
before() {
  local file pid old others=0
  for file in "$slots"/*; do
    [ "$file" != "$slots/$agent" ] && read -r pid old < "$file" || continue
    [ "${old:-0}" -lt "$since" ] || { [ "${old:-0}" -eq "$since" ] && [ "$pid" -lt $$ ]; } || continue
    ! kill -0 "$pid" 2>/dev/null || others=$((others + 1))
  done
  echo $others
}
# trains counts the trains that wait for a runner, and the single checks that have done so for long.
trains() {
  gh api "repos/{owner}/{repo}/actions/runs?status=queued&per_page=100" --jq '[.workflow_runs[] | select(.head_branch == "port/check/all" or (.head_branch == "port/check/one" and (.created_at | fromdateiso8601) < now - 300))] | length'
}
# Trains and checks can wait for a runner without a gap for hours. So the one that came first goes anyway once
# it has waited for half an hour: then pictures take one runner at most from what goes first.
told=""
while :; do
  others=$(before)
  if [ "$others" -lt 4 ]; then
    waits=$(trains)
    [ "$waits" != 0 ] || break
    [ -z "$waits" ] || [ "$others" -gt 0 ] || [ $(($(date +%s) - since)) -lt 1800 ] || { say "waited for half an hour, so it goes now"; break; }
    why="a train waits for a runner and goes first"
    [ -n "$waits" ] || why="GitHub does not answer"
  else
    why="$others others came first, and four run at once"
  fi
  [ "$why" = "$told" ] || say "waiting: $why"
  told=$why
  sleep 60
  [ "$(cut -d' ' -f1 "$slots/$agent" 2>/dev/null)" = $$ ] || { say "a newer run of yours took its place"; exit 3; }
done

echo $$ > "$went/$agent"
start=$SECONDS
# Two pushes in the same second get in each other's way.
for try in 1 2 3 4 5; do
  said=$(git push -q -f origin "$commit:refs/heads/port/look" 2>&1) && break
  [ $try -lt 5 ] || stop "the push failed: $said"
  sleep $((RANDOM % 10 + 5))
done
say "pushed ${commit:0:8}, on ${base:0:8}"
await "?head_sha=$commit" '.workflow_runs[0] // empty'
exit
}
