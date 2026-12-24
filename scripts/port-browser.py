#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Runs browser tests (js/wasm) on GitHub for the commits that wait. One agent runs it, in the background:

    python -u scripts/port-browser.py

It looks every minute whether there is room for a run: at most two go at once, and none starts while a
train waits for a runner. What a run holds, in this order:

1. The browser tests that waiting commits add or change, by name, for up to eight commits together. A
   commit whose tests fail beside others gets a run of its own. The answer is .git/port-trains/proof/<commit>:
   "ok" or "red", the number of the run, and what the tests said. scripts/port-train.py lets a commit
   travel only with "ok".
2. All browser tests of the packages somebody asked for. A request is a file in
   .git/port-trains/wasm/queue whose name is a number: a commit, then packages like ./internal/app.
   Requests whose commits fit together share a run; the word "alone" after the commit prevents that.
   The address of the run comes in <request>.run.

Create .git/port-trains/wasm/queue/stop to end it, and .../wait to start no requests for a while.
"""
import importlib.util
import json
import os
import re
import sys
import tempfile
import time

_place = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'port-train.py')
_spec = importlib.util.spec_from_file_location('port_train', _place)
train = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(train)
git, run, say, write = train.git, train.run, train.say, train.write

QUEUE = f'{train.QUEUE}/wasm/queue'
PROOF = f'{train.QUEUE}/proof'
BRANCH = 'port/wasm'
TOGETHER = 8
RUNS = 2
OWN_JOB = ('./internal/app', './internal/screens')  # they take minutes each
HEAD = '''name: Browser package tests
on:
  push:
    branches: ["port/wasm"]
permissions:
  contents: read
jobs:
'''
JOB = '''  {name}:
    name: {name}
    runs-on: ubuntu-latest
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version-file: go.mod
          cache: false
      - uses: actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0
        with:
          path: |
            ~/go/pkg/mod
            ~/.cache/go-build
          key: go-app-${{{{ hashFiles('go.sum') }}}}
          restore-keys: go-app-
      - uses: actions/setup-node@8fccf151e3ba8038c300f83b40c8fd1e94f9c5ce # v7.2.0
        with:
          node-version: 22
'''
STEP = '''      - name: {package}
        if: ${{{{ !cancelled() }}}}
        run: |
          echo "PACKAGE {package}"
          bash tools/wasm-test.sh {package} -v -timeout 10m -run '^({tests})$'
'''
told = set()  # commits that did not merge, each said once
SIGNED = '\n\nCo-Authored-By: Claude Code <noreply@anthropic.com>'


def words(path):
    """Returns the words of a file, or none when it is not there."""
    try:
        with open(path, encoding='utf8') as file:
            return file.read().split()
    except FileNotFoundError:
        return []


def groups(packages):
    """Returns the packages of each job: the long ones have one of their own."""
    rest = sorted(set(packages) - set(OWN_JOB))
    return [('app' if p == OWN_JOB[0] else 'screens', [p]) for p in OWN_JOB if p in packages] + ([('others', rest)] if rest else [])


def push(top, jobs, title):
    """Starts a run of the jobs on the commit top. It returns its number, or nothing."""
    blob = git('hash-object', '-w', '--stdin', data=(HEAD + jobs).encode())[1].strip()
    with tempfile.TemporaryDirectory() as folder:
        os.environ['GIT_INDEX_FILE'] = folder + '/index'
        try:
            git('read-tree', top)
            git('update-index', '--add', '--cacheinfo', f'100644,{blob},.github/workflows/browser-tests.yml')
            tree = git('write-tree')[1].strip()
        finally:
            del os.environ['GIT_INDEX_FILE']
    made = git('commit-tree', tree, '-p', top, '-m', title + ' (never lands)' + SIGNED)[1].strip()
    code, _, wrong = git('push', '-q', '-f', 'origin', f'{made}:refs/heads/{BRANCH}')
    if code:
        say('the push failed:', wrong[:200])
        return None
    for _ in range(6):
        time.sleep(8)
        number = run('gh', 'run', 'list', '-c', made, '-L', '1', '--json', 'databaseId', '--jq', '.[].databaseId')[1].strip()
        if number:
            return number
    say('GitHub gave no run for', made[:8])
    return None


def couple(commits, need, top):
    """Puts commits, each after those it needs, on the commit top. It returns the result and who fits."""
    stack, aboard, on = train.Stack(), set(), []
    try:
        for commit in commits:
            at, new = top, []
            for one in [c for c in need.get(commit, []) + [commit] if c not in aboard]:
                at = stack.put(at, one)[0]
                if not at:
                    break
                new.append(one)
            if at:
                top, aboard = at, aboard | set(new)
                on.append(commit)
    finally:
        stack.close()
    return top, on


def prove():
    """Starts a run by name for waiting commits whose browser tests nobody has seen. Says whether it did."""
    waiting = list(dict.fromkeys(c for _, c in train.tickets()))
    train.learn(waiting)
    train.learn_tests(waiting)
    first = [train.full(name) for line in train.listing('order') + train.listing('alone') for name in line]
    todo = [c for c in waiting if train.proof(c) == ['']]
    todo.sort(key=lambda c: first.index(c) if c in first else len(first))
    apart = words(f'{PROOF}/apart')
    todo = todo[:1] if todo and todo[0] in apart else [c for c in todo if c not in apart][:TOGETHER]
    top, on = couple(todo, train.needs(), train.tip())
    for commit in todo:
        if commit not in on and commit not in told:
            told.add(commit)
            say('does not merge, so its browser tests wait', commit[:8], train.subject(commit))
    if not on:
        return False
    tests = {}
    for commit in on:
        for package, names in train.browser_tests(commit).items():
            tests.setdefault(package, set()).update(names)
    jobs = ''.join(JOB.format(name=name) + ''.join(STEP.format(package=p, tests='|'.join(sorted(tests[p]))) for p in packages) for name, packages in groups(tests))
    number = push(top, jobs, 'test: by name, the browser tests of ' + ', '.join(c[:8] for c in on))
    if not number:
        return False
    write(f'{PROOF}/running', json.dumps({'run': number, 'on': {c: {p: sorted(n) for p, n in train.browser_tests(c).items()} for c in on}}))
    say('by name', number, 'with', *(c[:8] for c in on), {p: len(n) for p, n in tests.items()})
    return True


def results(number):
    """Returns what became of each test of a run, and the telling lines each of them wrote."""
    became, wrote = {}, {}
    jobs = run('gh', 'run', 'view', number, '--json', 'jobs', '--jq', '.jobs[].databaseId')[1].split()
    for job in jobs:
        log = run('gh', 'api', '--allow-escape-sequences', f'repos/{{owner}}/{{repo}}/actions/jobs/{job}/logs')[1]
        log = re.sub(r'\x1b\[[0-9;?]*[A-Za-z]|[\x00-\x08\x0b-\x1f\x7f]', '', log)
        package = test = ''
        for line in log.split('\n'):
            line = re.sub(r'^\S*\d{4}-\d\d-\d\dT[\d:.]+Z ', '', line)
            if line.startswith('PACKAGE '):
                package = line[8:].strip()
            seen = re.match(r'(?:=== (?:RUN|CONT) +|--- (PASS|FAIL|SKIP): )(\w+)', line)
            if seen:
                test = seen[2]
                if seen[1]:
                    became[package, test] = seen[1]
            if re.search(r'_test\.go:\d+: |##\[error|panic:|ran too long|undefined|build failed', line):
                wrote.setdefault((package, test), []).append(line.strip()[:300])
    return became, wrote


def judge(state, conclusion):
    """Writes an answer for each commit of a run by name that has ended."""
    os.remove(f'{PROOF}/running')
    number, on = state['run'], state['on']
    if conclusion == 'cancelled':
        say('by name', number, 'was cancelled, it runs again')
        return
    became, wrote = results(number)
    for commit, tests in on.items():
        bad = [(p, t) for p, names in tests.items() for t in names if became.get((p, t)) not in ('PASS', 'SKIP')]
        if not bad:
            write(f'{PROOF}/{commit}', f'ok\n{number}\n')
            say('browser tests passed for', commit[:8], train.subject(commit))
        elif len(on) > 1:  # another commit may have broken them
            with open(f'{PROOF}/apart', 'a', encoding='utf8') as file:
                file.write(commit + '\n')
            say('browser tests again, by itself', commit[:8], *(t for _, t in bad[:6]))
        else:
            lines = []
            for test in bad:
                lines += [f'{became.get(test, "did not run")}: {test[0]} {test[1]}', *('    ' + x for x in wrote.get(test, [])[:6])]
            lines += wrote.get(('', ''), [])[:6]
            write(f'{PROOF}/{commit}', f'red\n{number}\n' + '\n'.join(lines[:80]) + '\n')
            say('browser tests RED for', commit[:8], train.subject(commit), '|', *lines[:3])


def requests():
    """Returns the requests that wait: name, commit and packages."""
    names = sorted(name for name in os.listdir(QUEUE) if name.isdigit())
    return [(name, line[0], line[1:]) for name in names if (line := words(f'{QUEUE}/{name}'))]


def answer(waiting):
    """Starts one run for the requests that fit together."""
    if 'alone' in waiting[0][2]:
        waiting, top = waiting[:1], waiting[0][1]
    else:
        waiting, top = [r for r in waiting if 'alone' not in r[2]], train.tip()
    on, want = [], set()
    for name, commit, packages in waiting:
        if git('merge-base', '--is-ancestor', commit, top)[0]:
            code, tree = git('merge-tree', '--write-tree', top, commit)[:2]
            if code and not on:  # not even with the branch
                write(f'{QUEUE}/{name}', ' '.join([commit, 'alone', *packages]) + '\n')
            if code:
                continue
            top = git('commit-tree', tree.strip(), '-p', top, '-p', commit, '-m', 'test: several commits together' + SIGNED)[1].strip()
        on.append((name, commit))
        want.update(p for p in packages if p != 'alone')
    if not on:
        return
    jobs = ''.join(JOB.format(name=name) + f'      - run: bash tools/wasm-test.sh {" ".join(packages)}\n' for name, packages in groups(want))
    number = push(top, jobs, 'test: browser packages of ' + ', '.join(c[:8] for _, c in on))
    if not number:
        return
    address = run('gh', 'run', 'view', number, '--json', 'url', '--jq', '.url')[1].strip()
    for name, _ in on:
        write(f'{QUEUE}/{name}.run', address + '\n')
        os.remove(f'{QUEUE}/{name}')
    say('run', address, 'with', *(c[:8] for _, c in on), '|', *sorted(want))


def step(open_runs):
    """Judges what has ended, and starts what there is room for."""
    code, out, wrong = run('gh', 'run', 'list', '-L', '100', '--json', 'headBranch,status,conclusion,databaseId,url')
    if code:
        say('GitHub does not answer:', wrong[:200])
        return
    seen = json.loads(out)
    mine = {str(r['databaseId']): r for r in seen if r['headBranch'] == BRANCH}
    for number, one in mine.items():
        if one['status'] != 'completed':
            open_runs.add(number)
        elif number in open_runs:
            open_runs.discard(number)
            say('END', one['conclusion'], one['url'])
    named = f'{PROOF}/running'
    if os.path.exists(named):
        with open(named, encoding='utf8') as file:
            state = json.load(file)
        ended = mine.get(state['run'], {})
        if ended.get('status') == 'completed':
            judge(state, ended['conclusion'])
    if sum(one['status'] != 'completed' for one in mine.values()) >= RUNS:
        return
    if any(r['headBranch'] == 'port/check/all' and r['status'] == 'queued' for r in seen):
        return
    if not os.path.exists(named) and prove():
        return
    waiting = requests()
    if waiting and not os.path.exists(f'{QUEUE}/wait'):
        answer(waiting)


def main():
    if len(sys.argv) != 1:
        sys.exit(__doc__)
    os.makedirs(QUEUE, exist_ok=True)
    os.makedirs(PROOF, exist_ok=True)
    say('collecting browser tests')
    open_runs = set()
    while not os.path.exists(f'{QUEUE}/stop'):
        try:
            step(open_runs)
        except (OSError, KeyError, ValueError) as wrong:  # the next look starts from the files again
            say('stopped in the middle:', repr(wrong)[:300])
        time.sleep(60)


if __name__ == '__main__':
    main()
