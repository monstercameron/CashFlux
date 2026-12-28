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
- **Toolchain (already installed):** Go 1.26.4, Git, GitHub CLI under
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

**Quality gates.** Run `go run ./tools/kernelgate` before every commit that touches
`internal/kernel`, `internal/webui`, `internal/money`, `internal/currency` or `formal`, and paste its
output in your report. All nine gates must pass: format, imports, source rules, API listing,
screens budget, vet, tests and coverage (90%), TLA+, Lean. Never weaken, skip or work around a gate.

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
    `scripts/port-commit.sh`, which checks the commit in a clean tree and pushes it. Never switch
    branches, stash, reset, clean, or stage by hand. Leave `CHANGELOG.md` and `DEVLOG.md` to the
    coordinator and put your entries in your report.

## Audit rounds

After round 8 a round is about **one page** and stays on it until nothing is left (order and state: [`docs/port/PAGE_ROUNDS.md`](./docs/port/PAGE_ROUNDS.md)).
Five roles carry the dimensions of the 18 agents, and one agent for taste stays through all rounds and keeps the pages consistent. A round over the whole app always has all 18 agents: four squads and fourteen specialists, one of them for code of magazine quality and one that throws garbage at
every input.
Business logic and interface code never mix, in either direction. Their dimensions, the steps of a round and the rules for its
agents are in [`AGENTS.md`](./AGENTS.md), section "Audit rounds: the agents and their dimensions". Read it before you start, continue
or report on a round.

## Stack & layout

- **Language:** Go (target `GOOS=js GOARCH=wasm`). Requires Go 1.26+.
- **Framework:** consumed as a **normal versioned Go module** via `go get`
  (`github.com/monstercameron/GoWebComponents`, pinned pseudo-version) — **no local `replace`
  / file-path dependency**. Update with `go get <module>@<commit-or-tag>` then `go mod tidy`.
- **UI:** `html/shorthand` (dot-imported) element + control-flow funcs (`If`, `IfElse`, `Map`,
  `MapKeyed`). State via `ui` hooks and `state` atoms; pages via `router` (history).
- **Local store:** pure-Go in-memory SQLite (`ncruces/go-sqlite3`, no cgo — builds for js/wasm).
- **AI (Phase 2):** OpenAI, called client-side with the user's own key (from Settings).

## Dev tooling: `gwc` + its MCP server (use these while developing)

The framework ships the **`gwc`** runner. A prebuilt copy lives at **`.tools/gwc.exe`** (git-ignored;
rebuild with `go build -o .tools/gwc.exe` from the GoWebComponents checkout's `./tools/gwc`).

`gwc mcp` is also wired as a **project MCP server** (`.mcp.json`, server name `gwc`), exposing every
gwc command as a `gwc_*` MCP tool (`gwc_dev`, `gwc_build`, `gwc_test`, `gwc_doctor`, `gwc_dom`,
`gwc_eval`, `gwc_click`, `gwc_screenshot`, …). **Prefer the gwc MCP tools / `.tools/gwc.exe` for
build, run, test, and browser-driving while developing** rather than ad-hoc `go` invocations.

## Build / run / test

The app's static assets (vendored JS — d3/mermaid/chart/marked/purify/flip/muzak —
`wasm_exec.js`, `manifest.webmanifest`, `sw.js`) and the built wasm (`bin/main.wasm`) all
live under **`web/`**, and `web/index.html` references them root-relative (`<base href="/">`).
So **the server's static root must be `web/`**, not the project root.

```powershell
# Inner loop (live reload — rebuilds wasm on change, serves the app on :8080).
# CRITICAL: -root MUST be .\web (where the vendored JS + manifest + wasm live), NOT . —
# with -root . the static assets (d3/mermaid/chart/...) 404. Point -wasm at web\bin so the
# built wasm lands where index.html expects it (./bin/main.wasm).
.\.tools\gwc.exe dev -app .\main.go -root .\web -html .\web\index.html -wasm .\web\bin\main.wasm

# Health check the toolchain:
.\.tools\gwc.exe doctor

# Build wasm directly (into the served dir):
$env:GOOS="js"; $env:GOARCH="wasm"; go build -o .\web\bin\main.wasm .

# Tests — native logic packages (no wasm needed) MUST pass here:
go test ./...

# Wasm / browser lanes via the runner:
.\.tools\gwc.exe test -lane unit -lane wasm
```

Note: `gwc dev` serves the shell at `/` and SPA routes work via in-app navigation, but it has
no history fallback, so a **hard-refresh directly on a sub-route** (e.g. `/workflows`) 404s the
route itself (B1) — load `/` and navigate, or use the deep-link-aware server in `e2e/serve.go`.

Build artifacts (`web/bin/`, `web/wasm_exec.js`) and `.tools/` are git-ignored.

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
