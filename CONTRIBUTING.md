# Contributing to CashFlux

Thanks for being here! CashFlux is a **pure-Go, local-first budgeting suite that runs in the browser
via WebAssembly**, built on [GoWebFrameWerks](https://github.com/monstercameron/GoWebFrameWerks) and
[GoWebFrameWidgets](https://github.com/monstercameron/GoWebFrameWidgets).
Contributions of all sizes are welcome — bug reports, docs, tests, and code.

By participating you agree to the [Code of Conduct](./CODE_OF_CONDUCT.md).

> **Heads-up: this is an agent-built, agent-maintained project.** The codebase is AI-authored, and
> issues / PRs / feature requests are triaged and implemented by **AI coding agents** under human
> direction. Practically, that means: write clear, reproducible issues (the agents act on detail),
> and expect that even human PRs may be reviewed or refined by an agent before merge.
> [`AGENTS.md`](./AGENTS.md) (and [`CLAUDE.md`](./CLAUDE.md)) is the project rulebook — following it
> is the fastest path to a merge.

## Ways to help

- **Report a bug** — [open an issue](https://github.com/monstercameron/CashFlux/issues/new/choose).
  The [live demo](https://monstercameron.github.io/CashFlux/) opens directly on a rich sample
  household (append `?start=empty` to test an empty start, or reset from **Settings → Start over or erase**).
- **Request a feature** — file a feature-request issue. The roadmap is public in
  [`TODOS.md`](./TODOS.md), so check whether it's already planned and add your thoughts.
- **Send a pull request** — see below.

## Project shape (read this first)

The golden rule: **all business logic lives in pure packages and `internal/kernel`, and pages in
`internal/webui` only draw what the kernel returns and send it commands.** See
[`docs/adr/0001-kernel.md`](./docs/adr/0001-kernel.md),
[`docs/adr/0002-money.md`](./docs/adr/0002-money.md), and
[`docs/port/DESIGN_LANGUAGE.md`](./docs/port/DESIGN_LANGUAGE.md).

```text
internal/<domain>         pure Go logic — money, currency, ledger, budgeting, goals, payoff,
                          allocate, forecast, formula, rules, … (NO syscall/js, unit-tested)
internal/store            in-tab SQLite persistence (ncruces/go-sqlite3, no cgo)
internal/kernel/<area>    typed area APIs, consistent reads, reactions, invariants, and undo
internal/webui/pages/*    GoWebFrameWerks + GoWebFrameWidgets pages (tested natively via webuitest)
formal/                   Lean 4 proofs and TLA+ specifications
cmd/cashflux-web          browser WebAssembly entry point
cmd/cashflux-server       optional self-hosted sync & AI proxy server
```

**Good first issues** usually live in the pure logic packages or `internal/kernel/<area>` — no
browser needed, just `go test`.

## Dev setup

Requires **Go 1.28rc1+** (see `go.mod`).

```sh
# Build cmd/cashflux-web and serve the sample household at http://localhost:8090:
go run ./tools/webpreview

# Build the WebAssembly app directly:
GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web

# Run tests for a kernel area and its page on native Go:
go test -p 2 ./internal/kernel/events ./internal/webui/pages/events

# Run the kernel quality gates (format, imports, source rules, API listing, vet, tests & coverage):
go run ./tools/kernelgate -quick
```

See [`TESTING.md`](./TESTING.md) and [`docs/TESTING.md`](./docs/TESTING.md) for wasm-tagged tests
(`tools/wasm-test.sh` / `tools/wasm-test.ps1`), formal proofs (`formal/`), and browser screenshot
checks (`go run ./tools/webpreview -shots`).

## Pull request guidelines

The full engineering bar lives in [`AGENTS.md`](./AGENTS.md). The short version:

1. **Build bottom-up:** data model → tested logic → persistence → state → UI **last**. Never UI-first.
2. **Pure, idiomatic, beautiful Go.** Small composable packages, clear names, doc comments on exported
   symbols, errors wrapped with context. `gofmt`/`go vet` clean. No dead code.
3. **New logic ships with table-driven tests** in the same change. Export→import must stay lossless.
4. **One feature per commit**, with a clear [Conventional Commit](https://www.conventionalcommits.org)
   subject (`feat:`, `fix:`, `test:`, `docs:`, `refactor:`). Tests for that feature go in the same commit.
5. **Update [`CHANGELOG.md`](./CHANGELOG.md) and [`DEVLOG.md`](./DEVLOG.md)** as appropriate (check
   shared-branch rules in `AGENTS.md`).
6. **Money is integer minor units** (cents) with an explicit currency — never a float in domain logic.
7. **`log/slog` only** (via the project `logging` package) — no `fmt.Println` debugging.
8. **No `syscall/js` in logic packages** — keep them native-testable.

Make sure `GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web` and
`go run ./tools/kernelgate -quick` pass before you push. Keep PRs focused; if a change grows, split it.

## Reporting security issues

Please **don't** open a public issue for vulnerabilities — see [`SECURITY.md`](./SECURITY.md).

Happy hacking.
