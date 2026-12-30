# ADR 0001: The kernel

Status: accepted, 2026-12-21. Applies to the move from GoWebComponents to GoWebFrameWerks (#295).

## Context

About 6,460 calls into business logic sit in the current screens. Because of that, the same rule is written in several places, most of it can only be tested in a browser, and a page can save half of what it meant to. Examples found while writing this:

- Adding a transaction saved the row first and then updated sinking funds, tasks, bill matches and workflows one by one. A failure in between left the records disagreeing.
- Adding an event could save the event and then fail to tag its transactions. Trying again made a second event.
- Event totals added cents of different currencies together.
- A read-only member could change events, because that one path had no role check.
- Exchange rates went through binary floating point, so some conversions were a cent off.

## Decision

All reading, calculating and changing of household records happens in `internal/kernel`. Pages draw what the kernel returns and send it commands. Nothing else.

```
internal/webui        pages: GoWebFrameWerks and GoWebFrameWidgets only
      │  area interfaces (accounts.API, budgets.API, …)
internal/kernel/<area>   the business logic of one part of the app
      │  kernel.Query, Kernel.Do
internal/kernel       commands, consistent reads, hooks, undo
      │  kernel.Storage, Clock, Identity, Observer
internal/kernel/apphost  the only package that knows the store and the old App
```

Existing pure packages (`ledger`, `budgeting`, `payoff`, …) stay where they are and are used by the areas. The old screens call the same areas until each is replaced, so there is only ever one implementation of a rule.

## The core

Read `internal/kernel/doc.go` first. In short:

**Reads.** `kernel.Query` gives a function a `Reader` pinned to one version of the data. If something is written while it loads, it starts over. A page never shows two versions mixed.

**Writes.** `Kernel.Do` runs a `Command`: a name (`"accounts.archive"`), the access it needs, and a plan. The plan reads and stages records on a `Tx`. Then the registered reactions and invariants run. Then everything is committed in one step, only if the data is still at the version that was read. Otherwise the plan runs again.

**Reactions and invariants** are `kernel.Hook`s. A consequence that must happen together with a change (a transaction draws down a fund) is a reaction in the area that owns the consequence. A rule that must always hold (the two sides of a transfer cancel out) is an invariant. Neither is called by hand. An Undo or a Redo runs the invariants but no reactions, because it brings back what they wrote. A reaction with `Mends` runs then as well, for what later records depend on, such as the interest of a loan or a matched statement.

**Observers** hear about a commit afterwards. Network calls, notifications and saving to disk go there.

**Undo** comes with every command: pass the `Receipt` to `Kernel.Undo`. It takes a change back while its receipt has the last word, and otherwise whenever Activity would take back that change and no other. In every other case it refuses and changes nothing (`formal/activity/HistoryFollows.tla`).

**Sync** does not go through the commands. A rule that a command keeps on one device therefore needs a repair after a sync, in the same function, that comes to the same on every device.

## Rules for an area

`internal/kernel/events` is the reference. Copy its shape.

1. **One interface.** `api.go` holds `type API interface`, the types that cross it and the problem codes. `New(k *kernel.Kernel) API` returns it. The implementation is unexported.
2. **Names.** Queries are nouns (`Page`, `Statement`). Commands are plain verbs (`Add`, `Edit`, `Remove`, `Archive`). A type is not named after its package: `events.Draft`, not `events.EventDraft`. A field or argument that holds a record's id ends in `ID`, or `IDs` for several: `GoalID` is an id, `Goal` is a name or a record. A query with more than two arguments, or one that will get more, takes a `View`.
3. **Queries return what a page shows**, already sorted, filtered, totalled and classified, in types of the area's own. Pages do no arithmetic, comparison of dates or picking of colours by amount: return the classification (`Status`), not the ingredients.
4. **Values, not text.** Return `money.Money`, days and codes. Wording, formatting and icons belong to the page. A rejected input is a `kernel.Problem` whose code is the copy key.
5. **Ids come from the caller**, taken with `kernel.NewID` when a form opens, and new records go through `kernel.Create`. Submitting twice is then harmless. Links between records get ids made from both ends.
6. **Edits carry a stamp.** The query returns `kernel.StampOf` the record, the form keeps it, and the command calls `kernel.RequireStamp`. Nobody overwrites a change they never saw.
7. **One command, one user action.** If it touches five tables it is still one command.
8. **Plans are repeatable.** Set results inside the plan, never add to them. No network, no goroutines, no clock but `tx.Now`.
9. **Deleting is complete.** The command removes or reassigns every reference to the record.
10. **Areas do not import each other.** Share a calculation through a pure package. React to another area's change with a hook.
11. **Errors** wrap one of the kinds in `errors.go`. Return a `Notice` when the command decided something the person should know, such as a fund skipped for want of an exchange rate. Never only log it.
12. **Logs** name records by id. No names, amounts, payees or notes.
13. **The kernel reads what the household has saved.** A page passes what the person is looking at (days, member, filters), never a saved preference such as the first day of the week. Two areas that show the same figure then cannot disagree.

Every area already exists as an empty package and is registered in `internal/kernel/apphost`. Fill in `api.go`, `service.go` and `hooks.go`; `Reactions` and `Invariants` return the area's hooks, and `apphost/hooks.go` fixes the order they run in.

## Money

[0002](0002-money.md) is the standard for money: one sign, exact, tied out, once, and never silently wrong. In code it means:

- An amount is `money.Money`: whole minor units and a currency. Never `float64`.
- Add with `Add`, `SumMinor` or `kernel.Summer`. They report overflow and different currencies as errors.
- **A total over several currencies is a `kernel.Total`.** It lists the currencies that had no rate, and the page has to say so. Never treat a missing rate as 1, as 0 or as a reason to leave a row out quietly.
- A percentage, interest rate or exchange rate is a `money.Rate`. `money.RateOf` reads a stored `float64` as the decimal number the person typed. Combine rates exactly and round once, at the end, with an explicit mode. The default is half away from zero.
- Divide an amount with `money.Allocate`. The parts always add up to the whole.
- In repeated calculations such as a loan schedule, round each step the way a bank statement does, carry the rounded balance forward, and let the last payment absorb the difference.

## Days

A day is midnight UTC of the household's calendar date, as `Kernel.Today` returns it. Compare days with days. Say in the doc comment whether an end day is included; in the kernel it is, unless the name says `Before`.

## Proof and tests

| What | Tool | Where |
|---|---|---|
| Order and timing: commits, sync, retries, undo, state machines | TLA+, checked by TLC | `formal/<area>/*.tla` |
| Arithmetic: rounding, splitting, interest, schedules, totals | Lean 4 | `formal/lean/CashFlux/*.lean` |
| Everything else | Go tests | beside the code |

- **TLA+** is required where a sequence matters: a record moves through states, a command depends on an earlier one, or two devices can act at once. Next to `X.cfg` put an `X.<guard>.broken.cfg` for each guard, which switches it off and must fail. A specification that cannot fail says nothing. An area can have more than one: `formal/artifacts` has `Files.tla` for adding and tidying up files, `MoveOut.tla` for moving their contents out of the records after a restore, and `Older.tla` for storing older files the way new ones are stored.
- **Lean** is required for every formula that produces money. State what a person would be upset about if it were false (*the parts add up*, *the balance reaches zero and never goes below*). `sorry`, `axiom` and `native_decide` are rejected. A file in `formal/lean/generate` then writes inputs and results from the proved definitions, and a Go test compares the Go code with them. That step is what ties the proof to the program, so do not skip it.
- **Go tests** for each command: it works; bad input is rejected with the right codes; a viewer is refused; a second submit changes nothing; an outdated stamp is refused; a failed commit leaves the data untouched (`Store.Dump` before and after); undo restores it. Use `kerneltest`, whose clock is set late in the evening west of UTC on purpose.
- A defect gets a test that fails without the fix.

## Gates

```
go run ./tools/kernelgate          every gate, including TLA+ and Lean
go run ./tools/kernelgate -area x  only the core and area x, while others have unfinished work in the tree
go run ./tools/kernelgate -quick   everything except TLA+ and Lean (what CI runs on commits, trains and the port branch)
go run ./tools/kernelgate -quick -logic     the same without the tests of the interface, which CI runs beside it
go run ./tools/kernelgate -web -part 2/4    the interface alone, here the second of four parts of its tests
go run ./tools/kernelgate -proofs  only TLA+ and Lean (what proofs.yml runs nightly on port/proofs and on demand)
go run ./tools/kernelgate -update  after a deliberate API change
go run ./tools/kernelgate -listing only rewrites the API listings and the screens budget; enough before a commit, since CI checks it
```

| Gate | Fails when |
|---|---|
| format | a file is not gofmt-clean or lacks the licence line |
| imports | the kernel imports rendering, storage or I/O; an area imports another; a page reaches past the kernel |
| source rules | `time.Now`, `panic`, `fmt.Print*`, `math.Round` or an unexplained `float64`; a function over 80 lines or a file over 600; in a page also raw HTML, hand-made controls and colours or sizes written by hand |
| API listing | the exported API differs from its file in `docs/adr/kernel-api`, an export has no doc comment, or an area lacks `API` and `New` |
| screens budget | an old screen calls more business logic than before; the numbers only go down |
| vet | `go vet` complains, natively or for wasm |
| tests and coverage | a test fails, in shuffled order, or a kernel package is under 90% covered |
| TLA+ | a specification is violated, or a broken configuration passes |
| Lean | a proof does not check, contains a shortcut, or the test numbers are out of date |

What CI runs, and when:

| | A commit before it lands | The port branch | Nightly (`port/proofs`) and on demand |
|---|---|---|---|
| Kernel gates without TLA+ and Lean (`-quick`), and vet of the new app | always (includes Go tests that walk models and check proof numbers) | always | — |
| TLA+ and Lean (`-proofs`, `.github/workflows/proofs.yml`) | not run | not run | nightly around 02:00 on the tip of the port branch, and on demand |
| The current app: vet for wasm and all tests under `internal` | unless only the new interface changes, or an area that has no more than its interface | always | — |

`scripts/port-changed.sh` decides whether the current app job runs for a commit, and for everything on a train. On the port branch one run waits at most and a newer push takes its place, so a red run can come from any commit since the last green one. While the branch is red, only its repair lands. A red nightly proof does not stop the queue: it files one public `port:verify` issue naming the owner of the model. A green nightly proof run on the release commit stays a release condition.

A floating-point figure that is not money (a chart position, a score) is allowed on a line ending in `// float: <why>`.

Do not weaken a gate to get past it. If a gate is wrong, say so and leave it to the coordinator.

## Working at the same time

Several agents work in one checkout on `port/gowebframewerks`. Everyone sees everyone's changes at once, so interfaces cannot drift apart unnoticed. It works because no two agents write the same file:

- One area, one owner. Its files are `internal/kernel/<area>/`, `formal/<area>/`, `formal/lean/CashFlux/<Area>*.lean`, `formal/lean/generate/<Area>.lean`, `docs/adr/kernel-api/<area>.txt` and the old screen of its page.
- **A file that belongs to no area** (`appstate`, `uistate`, `i18n`, a shared pure package, `apphost`) is changed in small steps: read it again just before the edit, change only your lines, make sure the tree builds, and commit it straight away. Never leave it half changed.
- **Keep the tree building** for the others. New code goes into your own package first. Switch the old screen over at the end, in one go.
- If the build breaks in a file you do not own, its owner is in the middle of something. Work on something else and look again a few minutes later. Do not repair or revert it.
- **Commit with `scripts/port-commit.sh <message file> <path>...`**. It takes a picture of your paths, puts it in a queue, prints a ticket and ends. You may go on editing at once: only what was in the picture is committed. A picture with a Go file that does not parse, or one that changes while it is taken, is refused. Ask for the result later with `--answer <ticket>`. Documents land at once.
- **One agent runs `scripts/port-train.py`**; nobody else waits for CI or asks it. CI checks every commit on the tip first: a large one alone, up to four small ones together, and each of those alone when that check is red. The green ones leave together, at most 15 on a train, and when the train is green the branch moves to it. A red commit goes back at once with what failed. So does one that changes the same lines as the branch, unless both only add or replace different entries in the lists of `pages.go`, `apphost.go`, `recorded.go` or `links.go`: those are put together, and the result is checked as a whole. It runs a second time only if each failed test did nothing but wait in vain, in a package that the commit neither changes nor changes anything for.
- **A commit that needs another one that still waits** says so with `--needs <commit>`. It is made and checked on top of it and lands after it, so it can change what the other one adds. A new version of a waiting commit keeps the subject line, and takes the place of the old one.
- **The tree that was checked is the tree that lands.** Two commits that each pass on their own can break the branch together: one removes what the other uses. So a train only moves the branch if the result is exactly the tree that CI checked. Only documents may have come in between.
- **This computer runs no full check.** One `go` command at a time per agent, with `-p 2`, and only for the package you are changing. No `./...`, no golangci-lint, no TLC, no Lean and no browser pictures while CI can do it, and no loops in the background that wait for something. `scripts/port-race.sh` looks for a data race in one package.
- **Pages do not wait for the kernel.** The agent of a page writes the interface of its area (`api.go`), and `New` returns nil until the kernel answers all of it. Until then `tools/webpreview` shows the page on made-up records from its `Example()`, under a note that says so. The app itself never shows them.
- No `git stash`, `checkout`, `switch`, `reset`, `clean`, `add`, `commit --amend` or `rebase`. They act on other people's work.
- `docs/port/screens-budget.json` is lowered by the coordinator. `kernelgate -area x -update` leaves it alone.

## Tools

- **Race detector**: Go has none for Windows on ARM. `scripts/port-race.sh <package> [-run Name] [-count 30]` runs tests with it in WSL (Ubuntu 24.04 with gcc). Use it for anything a goroutine and an event handler share.
- **TLA+**: Java 11 or later and `tla2tools.jar` 1.7.4 from the tlaplus releases, in `~/tools/tla` (`tla2tools.jar` and `jre/<version>/bin/java`). `TLA_HOME` overrides the folder.
- **Lean**: the version in `formal/lean/lean-toolchain`, from the lean4 releases, unpacked in `~/tools/lean/dist`. `LEAN_HOME` overrides the folder. No Mathlib.

## Consequences

- A rule has one home, runs without a browser, and can be used by a page, the assistant, a workflow and an import alike.
- Writing a command takes more care than calling `PutAccount`. The core takes over what used to be forgotten: roles, atomicity, conflicts, undo.
- Until an area's follow-up work has become a reaction, `appstate.AfterKernelCommit` still does it after the commit. That function should end up empty. The "budget exceeded" workflow trigger is not in it, because it needs the state before the write: transactions must not be added through the kernel in the live app until that trigger is a reaction.
