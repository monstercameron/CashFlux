#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Drives the commits of the port to the branch. One agent runs it, in the background:

    python -u scripts/port-train.py $$

The number is the process of the shell: port-commit.sh cannot see a Python process on Windows, and
would take a lock of it for a dead one.

scripts/port-commit.sh writes a ticket into .git/port-trains. This program looks there every 40
seconds:

1. It checks each new commit alone on the tip, all at the same time. A commit is checked on top of
   those it needs. Up to four small ones share a check; when that is red, those that touch what failed
   get one of their own.
   It runs the tests of the packages the commit touches, and all the other gates.
2. The green ones leave together, at most 15, and run everything. The next train stands on the one
   before it and does not wait for it, but fewer than five wait for others while checks are open.
   When the first train is green, the branch moves to it, and files that nobody is changing are
   placed in the shared folder.
3. A red commit goes back at once: its answer is in done/<ticket>. It runs a second time only if
   each failed test did nothing but wait in vain, in a package that the commit neither changes nor
   changes anything for. The file chance keeps a note of each such run.
   A commit that changes the same lines as the branch goes back as well, unless both only add or
   replace different entries of a list that all pages or areas share (LISTS).
4. A commit that adds or changes a browser test (js/wasm) travels only after that test has run by
   name in a browser. scripts/port-browser.py runs them and writes the results into proof.
5. A red train loses the commits that touch what failed; the others leave again.

Files in .git/port-trains, one entry on a line, commits as hashes:
  needs   a commit, and then those that have to land before it
  order   commits that go first, in this order
  alone   commits that travel before all others and without them; their train is their check
  hold    commits that are checked but do not travel until they are taken off this list
  land    an older train that turned out green after all
  stop    create it to end the program after the present step; the queue is kept
"""
import collections
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import traceback

BRANCH = 'refs/heads/port/gowebframewerks'
TRAINS = 3  # so many are under way at once
SEATS = 15
FEW = 5  # fewer wait for others while a train is under way and checks are open
URGENT = 4  # and the first of the order need not wait for them
OPEN = 16  # so many checks are open at once; GitHub takes them as they come, so more would undo the order
TOGETHER = 4  # so many small commits share a check
PUSHES = 4  # new checks between two looks at the trains
DOCUMENTS = re.compile(r'^(docs/port/.*|docs/.*\.md|[^/]*\.md)$')
# Failures that are no chance: a second look would show the same.
HARD = re.compile(r'^\s*FAIL  (?!tests)|\.go:\d+:\d+: |budget is|calls business|covered, the|out of date|DATA RACE')
TELLING = re.compile(r'##\[error|--- FAIL|^\s*FAIL\t|waited in vain|timed out after|letters were lost|_test\.go:\d|^FAIL  |only$|\.go:\d+:|panic:|differ|API listing is|' + HARD.pattern)
# What happens by chance on a slow machine: a test waited too long, or the test kit lost a letter.
VAIN = re.compile(r'waited in vain|timed out after|letters were lost')
NOISE = re.compile(r'build failed|no test files|downloading|Process completed|go/pkg/mod|hostedtoolcache|Received|Image Release|port-changed|^ok ')


def run(*command, data=None):
    done = subprocess.run(command, cwd=ROOT, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    return done.returncode, done.stdout.decode('utf8', 'replace'), done.stderr.decode('utf8', 'replace')


def git(*arguments, data=None):
    return run('git', '-c', 'core.quotepath=off', *arguments, data=data)


def say(*words):
    print(time.strftime('%T'), *words, flush=True)


def write(path, text):
    with open(path + '.new', 'w', encoding='utf8', newline='') as file:
        file.write(text)
    os.replace(path + '.new', path)


ROOT = os.getcwd()
ROOT = git('rev-parse', '--show-toplevel')[1].strip()
STORE = git('rev-parse', '--absolute-git-dir')[1].strip()
QUEUE = STORE + '/port-trains'
STATE = QUEUE + '/train.json'


class Locked:
    """Holds a lock of port-commit.sh, which writes the process that has it into the file pid."""

    def __init__(self, name):
        self.path = f'{STORE}/{name}.lock'

    def __enter__(self):
        waited = 0
        while True:
            try:
                os.mkdir(self.path)
                break
            except FileExistsError:
                time.sleep(0.1)
                waited += 1
                if waited % 300 == 0:
                    self.look()
        write(self.path + '/pid', f'{sys.argv[1]}\n')

    def look(self):
        """Says who has the lock, and frees it when that process is gone."""
        try:
            with open(self.path + '/pid', encoding='utf8') as file:
                holder = file.read().strip()
        except OSError:
            return
        gone = holder.isdigit() and run('bash', '-c', f'kill -0 {holder}')[0] != 0
        say(os.path.basename(self.path), 'was held by', holder, '- free again' if gone else '- waiting')
        if gone:
            shutil.rmtree(self.path, ignore_errors=True)

    def __exit__(self, *_):
        shutil.rmtree(self.path, ignore_errors=True)


class Commits(dict):
    """Parent, tree and message by commit. One that is not here yet is looked up."""

    def __missing__(self, commit):
        learn([commit])
        return self[commit] if commit in self else ('', '', '')


known = Commits()


def learn(commits):
    new = [c for c in dict.fromkeys(commits) if c not in known]
    for i in range(0, len(new), 60):
        log = git('log', '--no-walk=unsorted', '--format=%H%x1f%P%x1f%T%x1f%B%x1e', *new[i:i + 60])[1]
        for entry in log.split('\x1e'):
            if entry.strip():
                commit, parent, tree, message = entry.lstrip('\n').split('\x1f', 3)
                known[commit] = (parent, tree, message.rstrip('\n') + '\n')


def subject(commit):
    return known[commit][2].split('\n')[0]


def tip():
    commit = git('rev-parse', BRANCH)[1].strip()
    learn([commit])
    return commit


def changed(before, after):
    return git('diff', '--name-only', '--no-renames', before, after)[1].splitlines()


def full(name):
    if re.fullmatch('[0-9a-f]{40}', name):
        return name  # a process for each of them takes a minute on a busy computer
    commit = git('rev-parse', '--verify', name + '^{commit}')[1].strip()
    learn([commit])
    return commit


IMPORT = r'\t"([\w./-]+)"$'
# The files in which each page or area keeps lines of its own, with how such a line starts.
LISTS = {
    'internal/webui/pages.go': [IMPORT, r'\t\t\{id: ("\w+"), '],
    'internal/kernel/apphost/apphost.go': [IMPORT, r'\t(\w+) +\w+\.\w+$', r'\t\t(\w+:) +.*,$'],
    'internal/kernel/recorded.go': [r'\t("[^"]+"): +(?:\{|allKept|allView)'],
    'internal/kernel/links.go': [IMPORT, r'\t(linked\(\w+, \w+), '],
}


def entries(text, starts):
    """Returns the entries of a list by name, each with the comment above it, or None when there is
    anything else in text."""
    found, comment, name, end = {}, '', '', ''
    for line in text.splitlines(keepends=True):
        if end:
            found[name] += line
            if re.match(end, line):
                end = ''
            continue
        if re.match(r'\t+//', line):
            comment += line
            continue
        start = next((m for m in (re.match(s, line) for s in starts) if m), None)
        if not start or start[1] in found:
            return None
        name = start[1]
        found[name], comment = comment + line, ''
        if line.endswith('{\n'):
            end = re.match(r'\t+', line)[0] + r'\}'
    return None if comment or end else found


def join_lists(text, starts):
    """Settles the conflicts in a list, given with diff3 markers. Each side may only add or replace
    entries that the other side leaves alone. Otherwise it returns None."""
    out, rest = [], text
    while '<<<<<<< ' in rest:
        hunk = re.search(r'^<<<<<<< .*\n((?:.*\n)*?)\|\|\|\|\|\|\| .*\n((?:.*\n)*?)=======\n((?:.*\n)*?)>>>>>>> .*\n', rest, re.M)
        sides = [entries(part, starts) for part in hunk.groups()] if hunk else [None]
        if None in sides:
            return None
        ours, base, theirs = sides
        if base.keys() - ours.keys() or base.keys() - theirs.keys():
            return None
        same = lambda a, b: a is not None and b is not None and a.split() == b.split()  # gofmt moves columns
        lines, before = dict(ours), None
        for name, entry in theirs.items():
            if not same(entry, base.get(name)) and not same(entry, ours.get(name)):
                if name not in base and name in ours or name in base and not same(ours[name], base[name]):
                    return None
                if name in lines:
                    lines[name] = entry
                else:
                    both = list(lines.items())
                    at = list(lines).index(before) + 1 if before in lines else 0
                    lines = dict([*both[:at], (name, entry), *both[at:]])
            before = name
        out += [rest[:hunk.start()], ''.join(lines.values())]
        rest = rest[hunk.end():]
    return ''.join(out) + rest


class Stack:
    """Puts commits on top of each other. One git process does all merges, and one writes the commits:
    a slow computer pays for every process."""

    def __init__(self):
        self.merger = subprocess.Popen(['git', '-c', 'merge.conflictStyle=diff3', 'merge-tree', '--stdin', '--name-only', '--no-messages'], cwd=ROOT,
                                       stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        self.made = {}
        self.committer = git('var', 'GIT_COMMITTER_IDENT')[1].strip()

    def merge(self, base, ours, theirs):
        self.merger.stdin.write(f'{base} -- {ours} {theirs}\n'.encode())
        self.merger.stdin.flush()
        parts, part = [], b''
        while True:
            byte = self.merger.stdout.read(1)
            if byte == b'':
                raise OSError('git merge-tree ended')
            if byte != b'\0':
                part += byte
            elif part == b'' and len(parts) >= 2:
                return parts[0] == b'1', parts[1].decode(), [p.decode() for p in parts[2:]]
            else:
                parts.append(part)
                part = b''

    def put(self, top, commit):
        """Returns the commit on top of top, or None and the files that do not fit."""
        parent, _, message = known[commit]
        if parent == top:
            return commit, []
        fits, tree, conflicts = self.merge(parent, known[top][1], commit)
        if not fits and set(conflicts) <= set(LISTS):
            settled = self.settle(tree, conflicts)
            if settled:
                fits, tree = True, settled
                say('joined the lists for', commit[:8], *conflicts)
        if not fits:
            return None, conflicts
        if tree == known[top][1]:
            return top, []
        body = f'tree {tree}\nparent {top}\nauthor {self.committer}\ncommitter {self.committer}\n\n{message}'.encode()
        made = hashlib.sha1(b'commit %d\0' % len(body) + body).hexdigest()
        self.made[made] = body
        known[made] = (top, tree, message)
        return made, []

    def settle(self, tree, names):
        """Returns the tree with the conflicts in the lists named settled, or None."""
        new = {}
        for name in names:
            text = join_lists(git('show', f'{tree}:{name}')[1], LISTS[name])
            if text is None:
                return None
            failed, text, _ = run('gofmt', data=text.encode())
            if failed:
                return None
            new[name] = git('hash-object', '-w', '--stdin', data=text.encode())[1].strip()
        with tempfile.TemporaryDirectory() as folder:
            env = dict(os.environ, GIT_INDEX_FILE=folder + '/index')
            subprocess.run(['git', 'read-tree', tree], cwd=ROOT, env=env, check=True)
            lines = ''.join(f'100644 {blob}\t{name}\n' for name, blob in new.items())
            subprocess.run(['git', 'update-index', '--index-info'], cwd=ROOT, env=env, check=True, input=lines.encode())
            return subprocess.run(['git', 'write-tree'], cwd=ROOT, env=env, check=True, capture_output=True, text=True).stdout.strip()

    def close(self):
        self.merger.stdin.close()
        self.merger.wait()
        if not self.made:
            return
        with tempfile.TemporaryDirectory() as folder:
            for commit, body in self.made.items():
                with open(os.path.join(folder, commit), 'wb') as file:
                    file.write(body)
            names = '\n'.join(f'{folder}/{c}'.replace('\\', '/') for c in self.made) + '\n'
            written = git('hash-object', '-t', 'commit', '-w', '--no-filters', '--stdin-paths', data=names.encode())[1]
        if written.split() != list(self.made):
            raise OSError('git wrote other commits than expected')


def tickets():
    found = []
    for name in os.listdir(QUEUE):
        if re.fullmatch(r'\d+-\d+', name):
            with open(f'{QUEUE}/{name}') as file:
                commit = file.read().strip()
            if re.fullmatch('[0-9a-f]{40}', commit):
                found.append((name, commit))
    return sorted(found, key=lambda t: int(t[0].split('-')[0]))


def listing(name):
    path = f'{QUEUE}/{name}'
    if not os.path.exists(path):
        return []
    with open(path) as file:
        return [line.split() for line in file if line.strip()]


def needs():
    """Returns for each commit all those that still have to land before it, in order."""
    landed = set(git('log', '-400', '--format=%s', BRANCH)[1].splitlines())
    direct = {}
    for line in listing('needs'):
        direct.setdefault(full(line[0]), []).extend(full(name) for name in line[1:])
    queued = {c for _, c in tickets()}
    learn([*queued, *direct, *(c for needed in direct.values() for c in needed)])
    for commit in queued:  # one made on top of another that waits needs it
        parent = known[commit][0]
        if parent in queued and parent not in direct.get(commit, []):
            direct.setdefault(commit, []).append(parent)
    newest = {subject(c): c for _, c in tickets()}

    def before(commit, seen):
        out = []
        for needed in direct.get(commit, []):
            needed = newest.get(subject(needed), needed)  # a later version takes its place
            if needed not in seen and subject(needed) not in landed:
                seen.add(needed)
                out += before(needed, seen) + [needed]
        return out

    return {commit: before(commit, {commit}) for commit in direct}


FUNCTION = re.compile(r'^func (?:\([^)]*\) )?(\w+)')
found_tests = {}


def learn_tests(commits):
    """Finds the browser tests that commits add or change, by package, with two processes for all of
    them. A change outside of a test counts for all tests of its file."""
    new = [c for c in dict.fromkeys(commits) if c not in found_tests]
    if not new:
        return
    found_tests.update((c, {}) for c in new)
    touched, commit, name = {}, '', ''
    diffs = git('show', '-U0', '--no-renames', '--no-color', '--format=@%H', *new, '--', '*_wasm_test.go', '*_js_test.go')[1]
    for line in diffs.split('\n'):
        hunk = re.match(r'@@ -\S+ \+(\d+)(?:,(\d+))? @@', line)
        if re.fullmatch('@[0-9a-f]{40}', line):
            commit = line[1:]
        elif line.startswith('+++ '):
            name = line[6:].rstrip('\t') if line.startswith('+++ b/') else ''
        elif hunk and name:
            start, count = int(hunk[1]), max(int(hunk[2] or 1), 1)
            touched.setdefault((commit, name), set()).update(range(start, start + count))
    places = list(touched)
    data = subprocess.run(['git', 'cat-file', '--batch'], cwd=ROOT, capture_output=True, input=''.join(f'{c}:{n}\n' for c, n in places).encode()).stdout
    for commit, name in places:
        head, _, data = data.partition(b'\n')
        size = int(head.split()[2])
        text, data = data[:size].decode('utf8', 'replace'), data[size + 1:]
        inside, current = [''], ''
        for line in text.split('\n'):
            start = FUNCTION.match(line)
            current = start.group(1) if start else current
            inside.append(current)
            if line == '}':
                current = ''
        every = {f for f in inside if re.match(r'Test[^a-z]', f)}
        tests = {inside[n] for n in touched[commit, name] if n < len(inside) and inside[n:n + 1] != ['']}
        found_tests[commit].setdefault('./' + name.rpartition('/')[0], set()).update(tests if tests <= every else every)
    for commit in new:
        found_tests[commit] = {package: sorted(names) for package, names in found_tests[commit].items() if names}


def browser_tests(commit):
    learn_tests([commit])
    return found_tests[commit]


def proof(commit):
    """Returns ok when the commit has no browser tests or all of them have passed, else what is known."""
    if not browser_tests(commit):
        return ['ok']
    path = f'{QUEUE}/proof/{commit}'
    if not os.path.exists(path):
        return ['']
    with open(path, encoding='utf8') as file:
        return file.read().split('\n')


def push(*what):
    for _ in range(5):
        code, _, problem = git('push', '-q', '-f', 'origin', *what)
        if code == 0:
            return True
        say('push failed:', problem.strip()[-200:])
        time.sleep(5)
    return False


def runs():
    """Returns the latest runs of CI by commit: id, status, conclusion and attempt."""
    out = {}
    query = '.workflow_runs[] | select(.name == "Port check") | "\\(.head_sha) \\(.id) \\(.status) \\(.conclusion) \\(.run_attempt)"'
    for page in 1, 2:
        code, text, problem = run('gh', 'api', f'repos/{{owner}}/{{repo}}/actions/runs?per_page=100&page={page}', '-q', query)
        if code:
            say('GitHub does not answer:', problem.strip()[-150:])
            return None
        for line in text.splitlines():
            commit, number, status, conclusion, attempt = line.split()
            out.setdefault(commit, (number, status, conclusion, int(attempt)))
    return out


def failures(number):
    lines, race = [], 0
    for line in run('gh', 'run', 'view', number, '--log-failed')[1].splitlines():
        line = line.split('\t', 2)[-1].partition(' ')[2]
        marked, line = '##[error]' in line, line.replace('##[error]', '')[:260]
        if NOISE.search(line):
            continue
        race = 26 if 'DATA RACE' in line else race - 1
        if line.strip() and line not in lines and (race > 0 or marked or TELLING.search(line)):
            lines.append(line)
    return lines[:90]


def cancel(sha, branch='port/check/one'):
    """Ends a check that nobody waits for any more, so that another one gets its place."""
    code, out, _ = run('gh', 'run', 'list', '-c', sha, '-b', branch, '--json', 'databaseId,status')
    for one in json.loads(out) if code == 0 else []:
        if one['status'] != 'completed':
            run('gh', 'run', 'cancel', str(one['databaseId']))
            say('ended the check', sha[:8], 'as nobody waits for it any more')


def only_waits(text):
    """Says whether tests failed and each of them only because it waited in vain."""
    failed = []  # for each failed test: how far in it stands, and whether each of its errors is a wait
    for line in text:
        head = re.match(r'(\s*)--- FAIL', line)
        if head:
            depth = len(head[1])
            if failed and failed[-1][0] < depth and not failed[-1][1]:
                failed.pop()  # it only holds the test that failed
            failed.append((depth, []))
        elif VAIN.search(line) or re.search(r'_test\.go:\d|panic:', line):
            if not failed:
                return False
            failed[-1][1].append(bool(VAIN.search(line)))
    return any(line.lstrip().startswith('FAIL\t') for line in text) and bool(failed) and all(waits and all(waits) for _, waits in failed)


MODULE = 'github.com/monstercameron/CashFlux/'


def reach(sha, packages):
    """Returns the folders whose code goes into the tests of the packages, as in go list -deps, but
    for every platform and without a checkout."""
    imports = {True: {}, False: {}}  # of the tests, and of the rest
    for line in git('grep', '-E', '"' + MODULE + '[^"]+"', sha, '--', '*.go')[1].splitlines():
        path, _, code = line[len(sha) + 1:].partition(':')
        name = re.search('"' + MODULE + '([^"]+)"', code)[1]
        imports[path.endswith('_test.go')].setdefault(os.path.dirname(path), set()).add(name)
    seen, ahead = set(packages), list(packages)
    for package in packages:
        ahead += imports[True].get(package, ())
    while ahead:
        package = ahead.pop()
        seen.add(package)
        ahead += imports[False].get(package, set()) - seen
    return seen


def blamed(text, commits, sha):
    """Returns the commits that changed a file the errors name, or else one in a failed package, or
    else one that a failed package depends on. sha is what was tested."""
    learn(commits)
    joined = '\n'.join(text)
    files = {c: changed(known[c][0], c) for c in commits}
    named = set(re.findall(r'((?:internal|cmd|tools)(?:/[\w.-]+)+\.go)(?::\d+| calls| imports|: \d+ lines)', joined))
    exact = [c for c in commits if named & set(files[c])]
    if exact:
        return exact
    packages = set(re.findall(r'FAIL\t[^\s/]+/[^\s/]+/[^\s/]+/(\S+)', joined))
    packages |= set(re.findall(r'((?:internal|cmd|tools)[/\w.-]*): [\d.]+% covered', joined))
    direct = [c for c in commits if packages & {os.path.dirname(f) for f in files[c]}]
    if direct or not packages:
        return direct
    used = reach(sha, packages)

    def counts(file):
        if file.endswith('.go'):
            return os.path.dirname(file) in used
        # What a package takes in besides its code lies in its folder or below it.
        return file in ('go.mod', 'go.sum') or any(file.startswith(u + '/') for u in used)

    return [c for c in commits if any(map(counts, files[c]))]


def place(before, after):
    """Writes what landed into the shared folder, except for files that somebody is changing."""
    rows = []
    for line in git('diff', '--raw', '--no-renames', '--no-abbrev', before, after)[1].splitlines():
        meta, path = line.split('\t')
        rows.append((path, *meta.split()[2:4]))
    none = '0' * 40
    for path, old, new in rows:
        target, now = f'{ROOT}/{path}', none
        if os.path.exists(target):
            with open(target, 'rb') as file:
                content = file.read().replace(b'\r\n', b'\n')
            now = hashlib.sha1(b'blob %d\0' % len(content) + content).hexdigest()
        if now == new:
            continue
        if now != old:
            print('      merge by hand:', path, flush=True)
        elif new == none:
            os.remove(target)
        else:
            blob = subprocess.run(['git', 'cat-file', 'blob', new], cwd=ROOT, stdout=subprocess.PIPE, check=True).stdout
            os.makedirs(os.path.dirname(target), exist_ok=True)
            with open(target + '.new~', 'wb') as file:
                file.write(blob)
            for wait in 0, 1, 3:
                time.sleep(wait)
                try:
                    os.replace(target + '.new~', target)
                    break
                except PermissionError:  # a program is reading it
                    continue
            else:
                os.remove(target + '.new~')
                print('      in use, place by hand:', path, flush=True)


class Conductor:
    def __init__(self):
        self.stuck = set()  # commits that wait for one that is not in the queue
        self.apart = set()  # commits that get a check of their own
        self.checks, self.trains = {}, []  # each train stands on the one before it
        self.seats = SEATS
        if os.path.exists(STATE):
            with open(STATE, encoding='utf8') as file:
                self.checks, self.trains = json.load(file)[:2]
            if not isinstance(self.trains, list):
                self.trains = [self.trains] if self.trains and 'sha' in self.trains else []

    def save(self):
        write(STATE, json.dumps([self.checks, self.trains], indent=1))

    def answer(self, ticket, code, text):
        os.makedirs(QUEUE + '/done', exist_ok=True)
        write(f'{QUEUE}/done/{ticket}', f'{code}\n{text}\n')
        if os.path.exists(f'{QUEUE}/{ticket}'):
            os.remove(f'{QUEUE}/{ticket}')
        self.checks.pop(ticket, None)

    def refuse(self, ticket, commit, number, text):
        say('RED', commit[:8], subject(commit))
        print('      ' + '\n      '.join(line[:200] for line in text[:14]), flush=True)
        for same in {ticket} | {t for t, c in tickets() if c == commit}:
            self.answer(same, 1, f'CI refused this commit, run {number}:\n' + '\n'.join(text))

    def land(self, base, top, commits):
        """Moves the branch from base to top. If the branch has moved on, the result has to be the
        tree that CI checked, or only documents may have come in between."""
        learn([top, *commits])  # after a restart they may be new to this process
        with Locked('port-land'):
            now = tip()
            if now != base:
                stack, on = Stack(), now
                for commit in commits:
                    on = on and stack.put(on, commit)[0]
                stack.close()
                if not on or known[on][1] != known[top][1] and not all(map(DOCUMENTS.match, changed(base, now))):
                    say('not the tree that was checked:', top[:8])
                    return False
                top = on
            code, _, problem = git('update-ref', '-m', 'port-commit', BRANCH, top, now)
            if code:
                say(problem.strip())
                return False
            git('reset', '-q', '--no-refresh')
        push(f'{top}:{BRANCH}')
        say('LANDED', top[:8], len(commits), 'commits')
        place(now, top)
        return True

    def forget(self):
        """Drops what is gone, and older versions of a commit: those with the subject of a newer one."""
        waiting, checks = tickets(), dict(self.checks)
        learn(c for _, c in waiting)
        newest = {subject(c): c for _, c in waiting}
        aboard = {t for train in self.trains for t, _ in train['on']}
        for ticket, commit in waiting:
            if newest[subject(commit)] != commit and ticket not in aboard:
                self.answer(ticket, 1, f'A newer version of this commit waits: {newest[subject(commit)]}.')
        waiting = tickets()
        for ticket in set(checks) - {t for t, _ in waiting}:
            check = checks[ticket]  # an answer has taken it off the list already
            self.checks.pop(ticket, None)
            if not check['green'] and ticket not in aboard and check['sha'] not in {c['sha'] for c in self.checks.values()}:
                cancel(check['sha'])
        return waiting

    def small(self, commit, need):
        """Says whether a commit may share its check: it needs no other, touches few files, and nothing
        that decides how commits are checked or what is proved."""
        files = changed(known[commit][0], commit)
        return commit not in self.apart and not need.get(commit) and len(files) <= 8 and not any(
            f.startswith(('formal/', '.github/', 'scripts/', 'tools/', 'go.')) for f in files)

    def open(self):
        return len({c['sha'] for c in self.checks.values() if not c['green']})

    def send(self, waiting, base, need):
        """Sends each new commit to CI, on top of the tip and of those it needs. Small ones go together."""
        stack, pushes = Stack(), []
        urgent = {c for _, c in waiting[:URGENT]}
        for ticket, commit in waiting:
            if ticket in self.checks or commit in {c['commit'] for c in self.checks.values()}:
                continue
            if len(pushes) == PUSHES or self.open() >= OPEN + (URGENT if commit in urgent else 0):
                break
            under = base
            for needed in need.get(commit, []):
                under = under and stack.put(under, needed)[0]
            made, conflicts = stack.put(under, commit) if under else (None, [])
            if not made and need.get(commit):
                continue  # it may fit once those it needs are on the branch
            if not made:
                say('does not fit', commit[:8], subject(commit), conflicts)
                self.answer(ticket, 1, 'Somebody changed the same lines meanwhile, in ' + ', '.join(conflicts) + '. Look at them and commit again.')
            elif made == base:
                self.answer(ticket, 0, 'already on the branch')
            else:
                say('check', commit[:8], subject(commit))
                group = [(ticket, commit)]
                if commit not in urgent and self.small(commit, need):
                    checked = {c['commit'] for c in self.checks.values()} | {commit}
                    for other, its in waiting:
                        if len(group) == TOGETHER:
                            break
                        if its in checked or its in urgent or not self.small(its, need):
                            continue
                        more = stack.put(made, its)[0]
                        if more and more != made:
                            say('  with', its[:8], subject(its))
                            made = more
                            group.append((other, its))
                            checked.add(its)
                for one, its in group:
                    self.checks[one] = {'commit': its, 'sha': made, 'green': False, 'attempt': 1}
                pushes.append(([one for one, _ in group], made))
        stack.close()
        for group, made in pushes:  # one after the other, as each push is a check of its own
            if not push(f'{made}:refs/heads/port/check/one'):
                for ticket in group:
                    self.checks.pop(ticket, None)

    def look(self, seen, need):
        """Reads the results of the checks."""
        for ticket, check in list(self.checks.items()):
            if ticket not in self.checks:
                continue  # it shared a red check
            number, status, conclusion, attempt = seen.get(check['sha'], (None, None, None, 0))
            if check['green'] or status != 'completed' or attempt < check['attempt']:
                continue
            commit = check['commit']
            if conclusion == 'success':
                check['green'] = True
                say('green', commit[:8], subject(commit))
                continue
            text = failures(number) if conclusion == 'failure' else []
            group = {t: c['commit'] for t, c in self.checks.items() if c['sha'] == check['sha']}
            if len(group) > 1:
                guilty = blamed(text, list(group.values()), check['sha']) or list(group.values())
                say('red together, checked again alone:', *(c[:8] for c in guilty))
                print('      ' + '\n      '.join(line[:200] for line in text[:14]), flush=True)
                self.apart |= set(guilty)
                for one in group:
                    del self.checks[one]
                continue
            own = blamed(text, [commit] + need.get(commit, []), check['sha'])
            hard = any(map(HARD.search, text))
            chance = not hard and not own and only_waits(text)
            if text and chance:
                with open(QUEUE + '/chance', 'a', encoding='utf8') as file:
                    file.write('\n'.join([f'{commit[:8]}, run {number}, attempt {attempt}: {subject(commit)}', *text[:12], '', '']))
            if not text or attempt == 1 and chance:
                run('gh', 'run', 'rerun', number, *(['--failed'] if text else []))
                check['attempt'] = attempt + 1
            else:
                self.refuse(ticket, commit, number, text)

    def arrive(self, seen):
        """Ends the journey of the first train when CI has judged it, and says whether it did."""
        train = self.trains[0]
        number, status, conclusion, attempt = seen.get(train['sha'], (None, None, None, 0))
        if status != 'completed' or attempt < train['attempt']:
            return False
        aboard = train['on']
        if conclusion == 'success':
            if not self.land(train['base'], train['sha'], [c for _, c in aboard]):
                self.trains = []
                return False
            for ticket, commit in aboard:
                self.answer(ticket, 0, 'committed ' + subject(commit))
            self.trains.pop(0)
            self.seats = SEATS
            return True
        if conclusion == 'failure':
            text = failures(number)
            guilty = blamed(text, [c for _, c in aboard], train['sha'])
            say('TRAIN RED', train['sha'][:8], [c[:8] for c in guilty])
            print('      ' + '\n      '.join(line[:200] for line in text[:14]), flush=True)
            if attempt == 1 and not guilty and only_waits(text) and not any(map(HARD.search, text)):
                run('gh', 'run', 'rerun', number, '--failed')
                train['attempt'] = 2
                return False
            if len(aboard) == 1:
                self.refuse(*aboard[0], number, text)
            elif guilty and len(guilty) < len(aboard):
                for ticket, commit in aboard:
                    if commit in guilty:
                        self.checks.pop(ticket, None)  # checked alone again, on the next tip
            else:
                self.seats = (len(aboard) + 1) // 2
        for behind in self.trains[1:]:  # they stood on what failed
            cancel(behind['sha'], 'port/check/all')
        self.trains = []
        return False

    def depart(self, base, need):
        """Couples the green commits, those that others need first, behind the last train."""
        gone = {t for train in self.trains for t, _ in train['on']}
        riding = {c for train in self.trains for _, c in train['on']}
        held = {subject(full(line[0])) for line in listing('hold')}  # and so are later versions
        held = {c for _, c in tickets() if subject(c) in held}
        green = [(t, c) for t, c in tickets() if t not in gone and c not in held and self.checks.get(t, {}).get('green') and proof(c)[0] == 'ok']
        first = [full(name) for line in listing('order') for name in line]
        green.sort(key=lambda t: first.index(t[1]) if t[1] in first else len(first))
        by_commit = {c: (t, c) for t, c in green}
        ordered = []
        for ticket in green:
            for commit in need.get(ticket[1], []) + [ticket[1]]:
                if commit in by_commit and by_commit[commit] not in ordered:
                    ordered.append(by_commit[commit])
        # A commit on the list "alone" travels before all others and without them. Its train is its check.
        single = [full(name) for line in listing('alone') for name in line]
        waiting = {c for _, c in tickets()} - riding
        single = sorted((s for s in tickets() if s[1] in single and proof(s[1])[0] == 'ok' and s[0] not in gone and s[1] not in held and not waiting & set(need.get(s[1], []))), key=lambda s: single.index(s[1]))
        if single:
            ordered = single[:1]
        stack, top, on = Stack(), base, []
        for ticket, commit in ordered:
            if len(on) == self.seats:
                break
            aboard = riding | {c for _, c in on}
            missing = [n for n in need.get(commit, []) if n not in aboard]
            if missing:
                gone_for_good = [n for n in missing if n not in {c for _, c in tickets()}]
                if gone_for_good and commit not in self.stuck:
                    self.stuck.add(commit)
                    say('stuck', commit[:8], 'needs', *(n[:8] for n in gone_for_good), 'which nobody has in the queue')
                continue
            made = stack.put(top, commit)[0]
            if made:
                top = made
                on.append((ticket, commit))
            elif not need.get(commit):  # the branch may have moved on since it was checked
                fits, conflicts = stack.put(tip(), commit)
                if not fits:
                    say('does not fit any more', commit[:8], subject(commit), conflicts)
                    self.answer(ticket, 1, 'Somebody changed the same lines meanwhile, in ' + ', '.join(conflicts) + '. Look at them and commit again.')
        stack.close()
        if top == base:
            for ticket, _ in on:
                self.answer(ticket, 0, 'already on the branch')
        elif self.trains and not single and len(on) < FEW and not {c for _, c in on} & set(first[:URGENT]) and not all(c['green'] for c in self.checks.values()):
            return  # each train takes a quarter of an hour, however many it carries
        elif push(f'{top}:refs/heads/port/check/all'):
            self.trains.append({'base': base, 'sha': top, 'on': on, 'attempt': 1})
            say('train', top[:8], 'leaves with', *(c[:8] for _, c in on))

    def step(self):
        """Lands, judges and sends trains first, and new checks after that, because a push of each takes
        long on a busy computer."""
        waiting = self.forget()
        riding = {t for train in self.trains for t, _ in train['on']}
        learn_tests(c for _, c in waiting)
        for ticket, commit in waiting:
            told = [''] if ticket in riding else proof(commit)
            if told[0] == 'red' and os.path.exists(f'{QUEUE}/{ticket}'):
                self.refuse(ticket, commit, told[1], ['its browser tests failed, run by name:', *told[2:]])
        self.travel()
        self.save()
        first, need = {full(name): i for i, line in enumerate(listing('order')) for name in line}, needs()
        # After those on the list "order" come those that most others wait for.
        others = collections.Counter(n for commit in {c for _, c in waiting} for n in need.get(commit, []))
        waiting = [w for w in sorted(waiting, key=lambda w: (first.get(w[1], len(first)), -others[w[1]])) if os.path.exists(f'{QUEUE}/{w[0]}')]
        self.send(waiting, tip(), need)
        self.save()

    def travel(self):
        need, base, seen = needs(), tip(), runs()
        if seen is None:
            return
        for line in listing('land'):
            commits = git('rev-list', '--reverse', f'{base}..{line[0]}')[1].split()
            learn(commits)
            if seen.get(line[0], ' ' * 4)[2] == 'success' and self.land(git('merge-base', base, line[0])[1].strip(), line[0], commits):
                landed = {subject(c) for c in commits}
                for ticket, commit in tickets():
                    if subject(commit) in landed:
                        self.answer(ticket, 0, 'committed ' + subject(commit))
                os.remove(QUEUE + '/land')
        self.look(seen, need)
        for last in range(len(self.trains) - 1, 0, -1):
            if seen.get(self.trains[last]['sha'], ' ' * 4)[2] == 'success':
                # It holds everything of those before it, so what failed in them was chance.
                together = self.trains[:last + 1]
                whole = {**together[-1], 'base': together[0]['base'], 'on': [seat for train in together for seat in train['on']]}
                self.trains = [whole, *self.trains[last + 1:]]
                break
        while self.trains and self.arrive(seen):
            pass
        if len(self.trains) < TRAINS:
            self.depart(self.trains[-1]['sha'] if self.trains else tip(), needs())


def main():
    if len(sys.argv) != 2 or not sys.argv[1].isdigit():
        sys.exit(__doc__)
    os.makedirs(QUEUE, exist_ok=True)
    with Locked('port-train'):
        say('conducting, process', sys.argv[1])
        conductor = Conductor()
        while not os.path.exists(QUEUE + '/stop'):
            try:
                conductor.step()
            except (OSError, KeyError, ValueError, subprocess.CalledProcessError):
                traceback.print_exc()
                sys.stderr.flush()
            time.sleep(40)
        say('stopped')


if __name__ == '__main__':
    main()
