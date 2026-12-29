# CashFlux — Project Instructions

CashFlux is a **local-first, household-aware budgeting suite** written in **Go compiled to
WebAssembly** on the **GoWebComponents** framework. It is an owned platform held to a high quality
bar. The full product spec is in [`SPEC.md`](./SPEC.md) — read it before implementing features.

> **Process rule:** Agree the spec before writing feature code. Do not infer requirements; confirm
> scope, then build. Scaffolding/tooling setup may proceed without asking.

## Quick reference (read first — for new/other sessions)

- **What:** local-first, household-aware budgeting *suite* (budgeting + planning + to-do + AI),
  Go → WebAssembly on GoWebComponents. AI = OpenAI, client-side, bring-your-own-key.
- **Read these:** [`SPEC.md`](./SPEC.md) (product), [`TODOS.md`](./TODOS.md) (priority-ordered
  backlog — what to build next), this file (rules),
  [`docs/GOWEBCOMPONENTS.md`](./docs/GOWEBCOMPONENTS.md) (framework API/patterns/gotchas),
  [`DEVLOG.md`](./DEVLOG.md) + [`CHANGELOG.md`](./CHANGELOG.md) (history/decisions).
- **Toolchain (already installed):** Go 1.27.3 (selected by `go.mod`), Git, GitHub CLI under
  `%LOCALAPPDATA%\Programs`, on user PATH. (Run via PowerShell on Windows.)
- **Framework:** versioned Go module via `go get` — **no local `replace`**. Tidy/build with
  `GOOS=js GOARCH=wasm`.
- **Dev tools:** `.tools\gwc.exe` (the `gwc` runner) and the **`gwc` MCP server** (`.mcp.json`) —
  use `gwc_*` MCP tools for build/test/run and browser-driving.
- **Entry point:** `main.go` (currently a Phase 0 smoke shell). App is mounted via the `router`.
- **Top gotcha:** never call `On*` prop options inside a variable-length loop — wrap per-row
  interactive elements in their own component (see framework notes §"CRITICAL gotchas").
- **Status:** Phases 1–2 essentially complete; Phase 3 = PWA done, multi-device sync is the only
  major item left (needs a hosted backend — out of scope for the local build). Pure tested logic
  packages: `money`/`currency`/`ledger`(+cleared balance)/`budgeting`(+weekly/quarterly
  `PeriodRange`)/`goals`(+`MonthlyNeeded`)/`freshness`/`validate`/`dateutil`/`id`/`payoff`/`allocate`
  (+`Constraints`/`RankWith`/`Distribute`)/`forecast`/`formula`/`rules`/`ai`(chat+vision codec)/
  `customfields`/`prefs`/`modules`/`categorytree`/`extract`. SQLite store + JSON/CSV import-export,
  `appstate` seam, candidate-C bento UI (reconfigurable + `localStorage`). **Every entity supports
  add / inline-edit / delete**; categories & members have reassign-on-delete. Highlights: transactions
  (transfers, filters incl. cleared + persisted, sort, tags, repeat, duplicate, bulk
  delete/recategorize/clear, CSV export, inline edit); accounts (liability + allocation sub-forms,
  archive, stale + Mark-all-updated, update-balance reconcile, lock-until, → ledger drill-down);
  budgets (periods + owner edit); goals (pace + linked account + owner); sub-categories (tree +
  rollup); custom fields (defs + per-entity forms); preferences (week-start/date-format/theme(light
  +dark)/accent/density, reload-persistent); module-visibility toggles; Planning, Allocate (rank +
  exclude + amount split + AI), Customize (formula), Documents (CSV + **vision image import** w/
  review+dedupe), Insights (explain + Q&A + save-as-task), freshness nudge → task. **Phase 3 (PWA)**:
  manifest + offline SW + install prompt; GitHub Actions CI. See `TODOS.md` for the live checklist.
- **Hard rules:** build **bottom-up** (data model → services/logic with tests → persistence → state
  → UI last; never UI-first); one feature per commit; update CHANGELOG + DEVLOG each commit; pure
  idiomatic Go; logic packages have no `syscall/js` and are unit-tested; `log/slog` only;
  plain-English UI.

## The kernel and the port (read this before touching logic or pages)

CashFlux is moving from GoWebComponents to GoWebFrameWerks and GoWebFrameWidgets (tracker: #295,
branch `port/gowebframewerks`). [`docs/adr/0001-kernel.md`](./docs/adr/0001-kernel.md) is the
contract for all business logic and [`docs/port/DESIGN_LANGUAGE.md`](./docs/port/DESIGN_LANGUAGE.md)
for all new pages. Both bind every contributor, human or agent. Where an older rule in this file
disagrees with them, they win.

**Quality gates.** CI runs `go run ./tools/kernelgate -quick` on every commit, train and push to
`port/gowebframewerks`: format, imports, test circles, source rules, API listing, screens budget,
vet, and tests and coverage (90%), including the Go tests that walk models and check proof numbers.
TLA+ and Lean run nightly on `port/proofs` and on demand (`.github/workflows/proofs.yml`); a red
proof files a `port:verify` issue and does not block the queue, while a green nightly run on the
release commit stays a release condition. Never weaken, skip or work around a gate.

1. **All logic is in `internal/kernel`.** Move it, do not copy it: the old screen calls the kernel
   in the same commit, and the code it replaces is deleted.
2. **Follow the reference area**, `internal/kernel/events`: one `API` interface, `New`, commands and
   queries, stamps on edits, ids from the caller, problem codes that are copy keys.
3. **Money is exact, and the books balance.** [`docs/adr/0002-money.md`](./docs/adr/0002-money.md) is
   the standard; a money bug comes before all other work. `money.Money`, `money.Rate`, `money.Allocate`, `kernel.Total`. No `float64`, and no
   total that hides a missing exchange rate. Formulas that produce money are proved in Lean, and Go
   is tested against the proved model.
4. **Sequences are specified in TLA+**, with a broken configuration for every guard.
5. **Never say a proof, check or test passed without having run it.** Say what you did not check.
6. **Fix defects as you move code.** Open an issue labelled `defect` with what a person sees, the
   cause and the fix; add a test that fails without it; reference the issue in the commit. Suspected
   security problems do not go into public issues: report them to the coordinator.
7. **Pages use only GoWebFrameWerks APIs and GoWebFrameWidgets components**, plus `internal/stopgap`.
   No `syscall/js`, no hand-made controls, no raw colours or sizes.
8. **Report every gap** in Werks or Widgets (defect, rough spot, missing component, option or
   documentation) as an issue in that repository with `gh`. Search open and closed issues first.
   Say what you tried to build, what got in the way, and the API you would have liked. Do not patch
   those repositories.
9. **Stay in your lane.** Edit only the areas you were given. `internal/kernel/*.go`, `apphost` apart from
   your own lines, `kerneltest`, `tools/kernelgate`, the ADR and the design language belong to the
   coordinator. If you need a change there, say so in your report.
10. **Several agents share one checkout.** Read "Working at the same time" in the ADR. Commit only with
    `scripts/port-commit.sh`, which has CI check the commit before it lands, and ends at once. Run one
    `go` command at a time, with `-p 2`, and only for the package you are changing: no `./...`, no linter,
    TLC, Lean or browser pictures here while CI can do it, and no waiting loops. Never switch branches,
    stash, reset, clean, or stage by hand. Leave `CHANGELOG.md` and `DEVLOG.md` to the
    coordinator and put your entries in your report.

## Audit rounds: the agents and their dimensions

A round looks at the whole new app (`cmd/cashflux-web`) and fixes what it finds. **A round always has all 18 agents below**:
four squads, each with a group of pages, and fourteen specialists, each with one dimension across every page. "Start a round" means
all 18 do their part, but **never more than five agents run at a time, fixers included** (the owner's laptop crashed when 18 started at
once): start five, and the next one when a place becomes free, and say which ones are waiting. Never replace the team with a few general agents.

**One page per round (the owner's rule since 28 December 2026).** After round 8 a round is about one page and stays on it until nothing
is left. Only then the next page begins. The order and the state of every page are in
[`docs/port/PAGE_ROUNDS.md`](./docs/port/PAGE_ROUNDS.md).

The dimensions of the table below all stay. Five agents carry them for the page of the round, so that all of them can work at once:

| Role | Dimensions | Faults mostly lie in |
|---|---|---|
| Numbers | The page's squad, 15 and 16: every amount against an own calculation, against every page that shows the same, Undo, currencies, proofs | the kernel and logic packages |
| Garbage and rights | 18, and of 10 two devices, viewers and members, damaged data | commands, reading and saving |
| Use | 8, 9 and 14: whole journeys, every link and Back, what stands first, the page against `SPEC.md` and its file in `docs/port/pages` | what the page offers and in which order |
| Look and language | 5, 6, 7, 12 and 13, in a real browser: phone and desktop, light and dark, keyboard, English and Spanish, nothing jumps | drawing and texts |
| Code and speed | 17, 11, and of 10 logic and interface apart, tests that cannot fail | tidying without a change of behaviour, last |

**One agent for taste stays through all rounds.** It is the only one that looks at more than the page of the round: how the pages work together
and whether they feel like one app. The same thing has the same name, place, order, control, colour and sentence everywhere; a way that begins
on one page goes on naturally on the next; and the page of the round fits those that are closed and those that are still to come. It always is the same
agent, because it has to remember. What it settles is in [`docs/port/CONSISTENCY.md`](./docs/port/CONSISTENCY.md), which every other role reads
first. It decides small matters of taste itself, within the design language, and repairs them in the shared parts and not page by page. What would
change how the app looks or works as a whole goes to the owner. No page closes without its yes.

1. **Look first, then repair** (the owner's rule since 29 December 2026, to lower the cost). The five look and change nothing: each fault goes
   into their report with the steps, the right result worked out by hand, the cause with file and line, the smallest repair and the test that
   would catch it. When all five are done, the coordinator divides the faults by areas of files, and other agents repair them, each with a test
   that fails without the repair. The next pass tries every repair again.
2. **Again, with new eyes.** When all five are done, five agents who have not worked on this page look at all of it anew. That repeats
   until a whole pass finds nothing. "Nothing" means no fault of any size; matters of taste go to the agent for taste, and wishes to a list for the owner.
3. **Close the page.** Nobody pushes while the full tests, `kernelgate`, proofs, page speed and page races run once on the last commit. All
   green: the page is closed in `PAGE_ROUNDS.md`, with the commit.
4. **Stay on the page**, all but the agent for taste. A fault that only another page has is written on the list of that page. The exception is wrong money or lost
   data: that is repaired at once, wherever it is.
5. **Closed stays closed.** A page leaves behind the tests that compare its numbers with the other pages. Whoever changes something that a closed
   page uses runs them, and opens the page again if one fails.

| Agent | Dimension | What it covers |
|---|---|---|
| Squad 1 | Daily money | Home, Transactions, Accounts, Bills, To-do, Household |
| Squad 2 | Budgets, goals and planning | Budgets ("Plan everything" deepest, then the other three kinds), Goals, Planning, Allocate, Debt payoff, Loans, Health |
| Squad 3 | Analysis, wealth and AI | Reports, Taxes, Investments, Retirement, Credit, Insights, Assistant |
| Squad 4 | Organization, Studio and system | Categories, Rules, Documents, Artifacts, Duplicates, Studio, Settings, setup and first start, notifications, search, menus, backup and restore, lock, Admin, Help |
| Specialist 5 | Languages | English and Spanish: missing or raw texts, plurals, dates, amounts, switching while something is open |
| Specialist 6 | Accessibility and keyboard | WCAG 2.2 AA, focus, screen reader, zoom, reduced motion, axe on every page |
| Specialist 7 | Clear and beautiful pages | Pictures at every width, light and dark, against the design language |
| Specialist 8 | Ease of use | Whole journeys of people who have never seen the app; pages that contradict each other |
| Specialist 9 | Completeness and links | Every link opens what it promises, Back returns to the same place, the app against `SPEC.md` |
| Specialist 10 | Logic and interface apart, server, sync, tests | Rules in the wrong place, every `kernel.Cached`, two devices, what the server can read, tests that cannot fail |
| Specialist 11 | Speed | Work done twice; open within 1000 ms, a tap answered within 200 ms, 10 MB held memory |
| Specialist 12 | Signs and icons | Missing letters, currency signs and icons, other scripts, app and notification icons |
| Specialist 13 | Things that move | Measured layout shift on opening, hover, focus, scrolling, drawers, after a change |
| Specialist 14 | Order of a page | The most urgent thing first, also with a household in trouble, on phone and desktop |
| Specialist 15 | Existing proofs | Are the Lean and TLA+ proofs true, useful and tied to the function that the page calls |
| Specialist 16 | Missing proofs | Which amount, rate, share, date or order on a page has no Lean proof |
| Specialist 17 | Code of magazine quality | Every package of the new app read as if it were going to print (see below) |
| Specialist 18 | Garbage in | Wrong, extreme and hostile input at every place that takes any: is it refused, and is everything as it was before (see below) |

**Code of magazine quality (Specialist 17).** The owner's bar: a page of this code could be printed in a magazine as an example of
good Go. The specialist reads whole packages, not only what changed, and asks of each:

- **Does it read from top to bottom?** The important thing comes first, one function does one thing, and names say what something is
  for. Whoever does not know the app understands a file at the first reading.
- **Is there one way to do it?** No rule or helper twice, no second pattern beside the one of the reference area
  (`internal/kernel/events`), no option, layer or parameter that nobody uses, no dead code and no traces of earlier attempts.
- **Is it as small as it can be?** Shorter and simpler wins over clever. Splitting a function only to pass a limit is no improvement.
- **Do comments say why?** They give the reason and the rule, in plain words, and never repeat the line below or tell its history.
- **Are the tests as good as the code?** They read as the description of a rule, and fail when the rule is broken.

Its fixes change no behaviour: tests stay as they are and pass before and after, one package at a time, and never a package that a
fixer is working on. What it finds wrong on the way goes to the squad of that page.

**Garbage in (Specialist 18).** Its job is to break the app. It goes through a list of every place that takes something from outside and
reports which ones it tried with what, so that the next round sees what is left:

- **Fields:** nothing, spaces, zero, minus, "1,5" beside "1.5", "1e9", "$$5", more decimals than the currency has, the largest amount and
  one more, letters for numbers, 31 February, the years 0001 and 9999, a thousand and a million letters, emoji, text from right to left,
  invisible characters, HTML, script and formulas (`=1+1` in a CSV that somebody opens in a spreadsheet).
- **Files:** empty, cut off, the wrong kind under the right name, wrong encoding, a million lines, repeated or missing columns, backups
  and workbooks changed by hand, from a newer version, or with a record that names one that is not there.
- **Addresses, stored values and messages:** unknown IDs and filters in a link, changed or damaged storage, answers of the bank, the AI
  service and the sync server that are late, twice, incomplete or made up.
- **Order:** pressing twice, saving while it saves, Undo in the middle, closing the page halfway, two windows, a full disk, no network,
  the clock turned back, a day with 23 hours.
- **Commands without the page:** every command of `internal/kernel` directly with values that no form would send. A check that only the
  form makes is a fault.

What is right is always the same: the app refuses it with a sentence that says what to do, or accepts it and shows exactly what it
stored; it never crashes, hangs, guesses or changes the value silently, and after a refusal the whole store is as it was before. Every
fault becomes a test, and readers of text and files get a Go fuzz test whose finds are kept as cases. It works only on its own local
copy and its own local server, never on the live site or somebody else's service. A hole in security goes to the coordinator and not
into a public issue.

**Business logic and interface code never mix.** This binds every agent, not only Specialists 10 and 17. What an amount, a date, a
state, an order, a right or a warning *is* is decided in `internal/kernel` or a plain logic package and tested there without a page. A
page asks, draws the answer and passes on what a person did: no sums, no comparison of amounts or days to decide something, no rule
in a handler or a text. The other way round, logic knows no widgets, colours, addresses of controls or wording: it returns values and
codes. Both directions are faults of the first rank, and a mixture found in passing is moved, not noted.

**How a round runs**

1. **Audit.** Each agent first tries every finding of its predecessor again (fixed, still there, decided against), then looks at its
   dimension anew, most at what changed since. A finding has steps or numbers, the cause with file and line, the smallest fix and the
   test that would catch it. Wrong money and lost data come first. "Nothing left" is a good answer.
2. **Fix.** One fault, one commit, with a test that fails without it. Areas of files are divided so that two agents never own the same one.
3. **Check again.** Somebody who did not write the fixes tries to prove them wrong. Sync always gets its own independent test.
4. **Finish.** Full tests, `kernelgate`, proofs, page speed, offline and page races on the final commit, then the coordinator writes
   `CHANGELOG.md` and `DEVLOG.md`.

**Rules for every agent of a round**

- **One branch.** Everybody works in an own worktree and pushes each finished, tested fix at once to the one shared feature branch
  (since 27 December 2026 `speed-pages`, pull request #924). No other branches. This wins over older rules in this file about branches
  and `scripts/port-commit.sh`. `main` only with the owner's yes, because a green `main` releases.
- **Models.** Who looks: Claude Opus 5.6 at high effort for numbers, garbage and code, Gemini 4 Neon at high thinking for use and look, so that
  neither is used up. Who repairs: Gemini Helium at high thinking. When one of them answers 429, another one takes the task.
- **Sharing the computer.** Five agents at a time: one headless browser with one page each, `go` with `-p 1` on named packages, never
  `./...`. Close what you started and never kill by name.
- **Finish.** Run tests in the foreground. A turn ends only when the whole list is done, the worktree is clean and nothing is unpushed.
  The coordinator sends an agent that stopped early back to work, and removes a worktree only when everything in it has landed.

## Stack & layout

- **Language:** Go (target `GOOS=js GOARCH=wasm`). Requires Go 1.27+, with toolchain Go 1.27.3.
- **Framework:** consumed as a **normal versioned Go module** via `go get`
  (`github.com/monstercameron/GoWebComponents/v8`, pinned `v8.0.0`) — **no local `replace`
  / file-path dependency**. Update with `go get <module>@<commit-or-tag>` then `go mod tidy`.
- **UI:** `html/shorthand` (dot-imported) element + control-flow funcs (`If`, `IfElse`, `Map`,
  `MapKeyed`). State via `ui` hooks and `state` atoms; pages via `router` (history).
- **Local store:** pure-Go in-memory SQLite (`ncruces/go-sqlite3`, no cgo — builds for js/wasm).
- **AI (Phase 2):** OpenAI, called client-side with the user's own key (from Settings).

## Dev tooling: `gwc` + its MCP server (use these while developing)

The framework ships the **`gwc`** runner. A prebuilt copy lives at **`.tools/gwc.exe`** (git-ignored;
rebuild from the v7 framework's nested `tools/` module, without `-trimpath`; see
[`docs/DEPENDENCY_UPGRADE_2026-10-21.md`](./docs/DEPENDENCY_UPGRADE_2026-10-21.md)).

`gwc mcp` is also wired as a **project MCP server** (`.mcp.json`, server name `gwc`), exposing every
gwc command as a `gwc_*` MCP tool (`gwc_dev`, `gwc_build`, `gwc_test`, `gwc_doctor`, `gwc_dom`,
`gwc_eval`, `gwc_click`, `gwc_screenshot`, …). **Prefer the gwc MCP tools / `.tools/gwc.exe` for
build, run, test, and browser-driving while developing** rather than ad-hoc `go` invocations.

## Build / run / test

```powershell
# Inner loop (live reload):
.\.tools\gwc.exe dev -app .\main.go -root .

# Health check the toolchain:
.\.tools\gwc.exe doctor

# Build wasm directly:
$env:GOOS="js"; $env:GOARCH="wasm"; go build -o .\static\bin\main.wasm .

# Tests — native logic packages (no wasm needed) MUST pass here:
go test ./...

# Wasm / browser lanes via the runner:
.\.tools\gwc.exe test -lane unit -lane wasm
```

Build artifacts (`bin/`, `static/bin/`, `static/wasm_exec.js`) and `.tools/` are git-ignored.

## Code-quality rules (non-negotiable)

1. **Pure, idiomatic, beautiful Go.** Small composable packages; clear, intention-revealing names;
   doc comments on every exported symbol; errors wrapped with context (`fmt.Errorf("...: %w", err)`).
   Run `gofmt`/`go vet` clean. No dead code, no commented-out blocks, no hacks.
2. **Clean architecture — logic is platform-independent.** Domain types and all business logic
   (money/FX, balances, freshness, allocation scoring, formula evaluation, import/export) live in
   plain Go packages with **NO `syscall/js`**, so they unit-test on native Go. The wasm/UI layer is
   a thin shell that calls into them. Never put computation in view code.
3. **Thorough testing.** Table-driven unit tests for every logic package; test edge cases and
   round-trips (export→import must be lossless). UI flows covered by wasm/browser tests. New logic
   ships with tests in the same change.
4. **Structured logging with `log/slog`.** Use the project `logging` package (custom `slog.Handler`
   → browser console + in-app ring buffer). Levelled, contextual (`slog.With(...)`). **Never**
   `fmt.Println`-debug.
5. **Determinism & explainability.** User-facing computations (allocations, forecasts, formulas,
   budgets) must expose their breakdown. No black boxes.
6. **Money is never a float in domain logic.** Represent money as integer minor units (e.g. cents)
   with an explicit currency; format only at the edge. Multi-currency aggregation goes through the
   FX table with the chosen base currency.
7. **Strong core schema + additive extensibility.** Core entity types stay strongly typed; user
   flexibility comes from validated custom fields and the sandboxed formula engine — never by
   loosening core types into untyped maps.

## Build order — SDLC (strict, non-negotiable)

Build **bottom-up**. Never build a feature's UI before its model and services exist and are tested.
For every feature, in order:

1. **Data model** — define the domain types in `internal/domain` (pure Go, no `syscall/js`).
2. **Services / business logic** — implement the behavior in pure packages
   (`internal/money`, `internal/currency`, `internal/freshness`, `internal/allocate`,
   `internal/formula`, …) with **table-driven tests that pass on native Go** before anything else.
3. **Persistence** — wire the entity into `internal/store` (in-memory SQLite) with export/import + tests.
4. **State** — expose it via atoms and the single load/persist path.
5. **UI** — build the screen last, as a thin shell over the tested services. No business logic in
   view code.

A feature is not "started" by drawing its screen. It is started by modelling its data and proving
its logic with tests. The current routed shell + screen stubs are **navigational scaffolding only**;
each stub is replaced strictly in the order above. See `TODOS.md` (ordered by this exact priority).

## UI & writing rules

- **Modern, clean, exceptionally readable UI.** Strong typography hierarchy, generous spacing and
  contrast, calm color. Prefer clarity over density.
- **Plain, friendly English everywhere.** No jargon, no abbreviations users must decode. Labels,
  empty states, errors, and nudges read like a helpful person wrote them.
- **Accessible by default** — use the framework a11y primitives; every control is labelled and
  keyboard-reachable.
- **Friendly, never naggy.** Freshness nudges and AI suggestions are dismissible and low-pressure.

## Hooks & framework gotchas (learned from the framework source)

- **`On*` prop options register hooks on the wasm build.** Only call them at stable render
  positions — **never** inside a variable-length loop. For per-row interactive elements, make the
  row its own component (`ui.CreateElement(Row, props)`) and pass plain `func` callbacks down as
  props; the row owns its handler hook.
- Build keyed lists with `MapKeyed(items, keyFn, render)`; results flatten into element children
  automatically (so `Div(Class(...), MapKeyed(...))` is fine).
- Components return `ui.Node`; mount the router with `router.NewHistoryRouter(...).Mount("#app")`.

## Configuration

The app is heavily configurable (see SPEC §12): layered defaults → household → member → screen.
Every option needs a plain-English label and a sane default. Nothing should require editing code to
reconfigure a workflow/modality.

## Version control & journaling (STRICT — aggressively enforced)

These rules are non-negotiable and apply to every change:

- **One feature per commit.** Each commit is exactly one logical feature or fix — no bundling
  unrelated changes, no mega-commits. If a change grows, split it. Tests for that feature go in the
  same commit, and the build/tests must pass before committing.
- **Conventional, descriptive commit messages** (e.g. `feat: add multi-currency FX table`,
  `fix: …`, `test: …`, `docs: …`, `refactor: …`). The subject says what and why in plain English.
- **Maintain `CHANGELOG.md`.** Every commit is recorded there under an `Unreleased` section
  (Keep-a-Changelog style: Added / Changed / Fixed / Removed). Update it in the same commit as the
  change — never retroactively.
- **Maintain `DEVLOG.md`** — a developer journal/devlog: dated entries capturing what was worked
  on, decisions and trade-offs made, problems hit and how they were solved, and what's next. Append
  an entry whenever meaningful work happens; it is the narrative companion to the changelog.
- **Commit AND push — never just commit.** After every commit, immediately `git push` to
  `origin/main`. A feature isn't done until it's pushed. (Remote: `origin` →
  `github.com/monstercameron/CashFlux`; `main` tracks `origin/main`.) If a push fails (e.g. non-
  fast-forward), pull/rebase and resolve before continuing — don't leave commits unpushed.
- **Auth via the `gh` CLI.** Use the GitHub CLI's credential helper for pushes — it's already wired
  (`gh auth setup-git`, account `monstercameron`, token in keyring), so `git push` authenticates
  non-interactively with no OS credential dialog. The bare-git/Windows credential prompt is
  unreliable here (it pops a GUI dialog that fails in a non-interactive shell — "could not read
  Username for github.com"); gh avoids that. Re-run `gh auth setup-git` if a push ever 401s.
- **Run the push in the background (fire-and-forget).** Even with gh, launch `git push` as a
  background command and don't block on its result; keep working. Commits stay local and go out on the
  next push if one is interrupted.
- Do not let work accumulate uncommitted. Commit each completed feature immediately, with its
  CHANGELOG + DEVLOG updates.
