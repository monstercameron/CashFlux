"""Reads `go test -json` from stdin: how many tests ran, what failed, and what became of the named tests."""
import json, os, sys

done, output, packages, broken = {}, {}, {}, []
for line in sys.stdin:
    try:
        e = json.loads(line)
    except ValueError:
        print("| " + line.rstrip())
        continue
    action, name, package = e.get("Action"), e.get("Test"), e.get("Package") or e.get("ImportPath", "")
    package = package.replace("github.com/monstercameron/CashFlux/", "")
    if action in ("output", "build-output"):
        output.setdefault((package, name), []).append(e.get("Output", ""))
    elif action == "build-fail":
        broken.append(package)
    elif action in ("pass", "fail", "skip"):
        if name:
            done[package, name] = action
        else:
            packages[package] = action

count = lambda what: sum(1 for v in done.values() if v == what)
print(f"RESULT {count('pass')} passed, {count('fail')} failed, {count('skip')} skipped, "
      f"{len(packages)} packages ({sum(v == 'fail' for v in packages.values())} failed), {len(broken)} not built")
for package in broken:
    print("NOT BUILT", package, "".join(output.get((package, None), []))[:3000])
for package, v in sorted(packages.items()):
    if v == "fail":
        print("FAILED PACKAGE", package)
        if not any(p == package and a == "fail" for (p, _), a in done.items()):
            print("".join(output.get((package, None), []))[-2500:])
for (package, name), v in sorted(done.items()):
    if v == "fail":
        print("FAILED", package, name)
        if "/" not in name:
            print("    " + "    ".join(output.get((package, name), []))[:1200])
for want in os.environ.get("NAMED", "").split():
    got = [f"{p}: {v}" for (p, n), v in done.items() if n == want]
    print("NAMED", want, ", ".join(got) or "DID NOT RUN")
started = {k for k in output if k[1]} - set(done)
for package, name in sorted(started):
    print("NOT FINISHED", package, name)
