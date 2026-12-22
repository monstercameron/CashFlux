#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Drives the commits of the port to the branch. One agent runs it, in the background:

    python -u scripts/port-train.py $$

The number is the process of the shell: port-commit.sh cannot see a Python process on Windows, and
would take a lock of it for a dead one.

scripts/port-commit.sh writes a ticket into .git/port-trains. This program looks there every 40
seconds:

1. It checks each new commit alone on the tip, all at the same time. A commit is checked on top of
   those it needs.
   It runs the tests of the packages the commit touches, and all the other gates.
2. The green ones leave together, at most 15, and run everything. The next train stands on the one
   before it and does not wait for it, but fewer than five wait for others while checks are open. When the first train is green, the branch moves to it, and files
   that nobody is changing are placed in the shared folder.
3. A red commit goes back at once: its answer is in done/<ticket>. It runs a second time only if
   each failed test did nothing but wait in vain, in a package that the commit neither changes nor
   changes anything for.
   The file chance keeps a note of each such run.
4. A red train loses the commits that touch what failed; the others leave again.

Files in .git/port-trains, one entry on a line, commits as hashes:
  needs   a commit, and then those that have to land before it
  order   commits that go first, in this order
  alone   commits that travel before all others and without them; their train is their check
  land    an older train that turned out green after all
  stop    create it to end the program after the present step; the queue is kept
"""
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


class Stack:
    """Puts commits on top of each other. One git process does all merges, and one writes the commits:
    a slow computer pays for every process."""

    def __init__(self):
        self.merger = subprocess.Popen(['git', 'merge-tree', '--stdin', '--name-only', '--no-messages'], cwd=ROOT,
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
        if not fits:
            return None, conflicts
        if tree == known[top][1]:
            return top, []
        body = f'tree {tree}\nparent {top}\nauthor {self.committer}\ncommitter {self.committer}\n\n{message}'.encode()
        made = hashlib.sha1(b'commit %d\0' % len(body) + body).hexdigest()
        self.made[made] = body
        known[made] = (top, tree, message)
        return made, []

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

    def before(commit, seen):
        out = []
        for needed in direct.get(commit, []):
            if needed not in seen and subject(needed) not in landed:
                seen.add(needed)
                out += before(needed, seen) + [needed]
        return out

    return {commit: before(commit, {commit}) for commit in direct}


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
        line = line.split('\t', 2)[-1].partition(' ')[2].replace('##[error]', '')[:260]
        if NOISE.search(line):
            continue
        race = 26 if 'DATA RACE' in line else race - 1
        if line.strip() and line not in lines and (race > 0 or TELLING.search(line)):
            lines.append(line)
    return lines[:90]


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
    named = set(re.findall(r'((?:internal|cmd|tools)(?:/[\w.-]+)+\.go)(?::\d+| calls| imports)', joined))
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
        self.answer(ticket, 1, f'CI refused this commit, run {number}:\n' + '\n'.join(text))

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
        waiting = tickets()
        learn(c for _, c in waiting)
        newest = {subject(c): c for _, c in waiting}
        aboard = {t for train in self.trains for t, _ in train['on']}
        for ticket, commit in waiting:
            if newest[subject(commit)] != commit and ticket not in aboard:
                self.answer(ticket, 1, f'A newer version of this commit waits: {newest[subject(commit)]}.')
        waiting = tickets()
        for ticket in set(self.checks) - {t for t, _ in waiting}:
            del self.checks[ticket]
        return waiting

    def send(self, waiting, base, need):
        """Sends each new commit to CI, on top of the tip and of those it needs."""
        stack, pushes = Stack(), []
        for ticket, commit in waiting:
            if ticket in self.checks:
                continue
            if len(pushes) == PUSHES:
                break
            under = base
            for needed in need.get(commit, []):
                under = stack.put(under, needed)[0] or under
            made, conflicts = stack.put(under, commit)
            if not made and need.get(commit):
                continue  # it may fit once those it needs are on the branch
            if not made:
                say('does not fit', commit[:8], subject(commit), conflicts)
                self.answer(ticket, 1, 'Somebody changed the same lines meanwhile, in ' + ', '.join(conflicts) + '. Look at them and commit again.')
            elif made == base:
                self.answer(ticket, 0, 'already on the branch')
            else:
                say('check', commit[:8], subject(commit))
                self.checks[ticket] = {'commit': commit, 'sha': made, 'green': False, 'attempt': 1}
                pushes.append((ticket, made))
        stack.close()
        for ticket, made in pushes:  # one after the other, as each push is a check of its own
            if not push(f'{made}:refs/heads/port/check/one'):
                self.checks.pop(ticket, None)

    def look(self, seen, need):
        """Reads the results of the commits that are checked alone."""
        for ticket, check in list(self.checks.items()):
            number, status, conclusion, attempt = seen.get(check['sha'], (None, None, None, 0))
            if check['green'] or status != 'completed' or attempt < check['attempt']:
                continue
            commit = check['commit']
            if conclusion == 'success':
                check['green'] = True
                say('green', commit[:8], subject(commit))
                continue
            text = failures(number) if conclusion == 'failure' else []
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
        self.trains = []  # those behind it stood on what failed
        return False

    def depart(self, base, need):
        """Couples the green commits, those that others need first, behind the last train."""
        gone = {t for train in self.trains for t, _ in train['on']}
        riding = {c for train in self.trains for _, c in train['on']}
        green = [(t, c) for t, c in tickets() if t not in gone and self.checks.get(t, {}).get('green')]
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
        single = sorted((s for s in tickets() if s[1] in single and s[0] not in gone), key=lambda s: single.index(s[1]))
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
        elif self.trains and not single and len(on) < FEW and not all(c['green'] for c in self.checks.values()):
            return  # each train takes a quarter of an hour, however many it carries
        elif push(f'{top}:refs/heads/port/check/all'):
            self.trains.append({'base': base, 'sha': top, 'on': on, 'attempt': 1})
            say('train', top[:8], 'leaves with', *(c[:8] for _, c in on))

    def step(self):
        """Lands, judges and sends trains first, and new checks after that, because a push of each takes
        long on a busy computer."""
        waiting = self.forget()
        self.travel()
        self.save()
        first = {full(name): i for i, line in enumerate(listing('order')) for name in line}
        waiting = [w for w in sorted(waiting, key=lambda w: first.get(w[1], len(first))) if os.path.exists(f'{QUEUE}/{w[0]}')]
        self.send(waiting, tip(), needs())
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
    if len(sys.argv) != 2:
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
