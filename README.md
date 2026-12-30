<p align="center">
  <img src="design/branding/cashflux-poster.webp" alt="CashFlux — see where your money moves" width="820">
</p>

# CashFlux

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](./LICENSE)
[![Status: v2 Alpha](https://img.shields.io/badge/status-v2.0.0--alpha.1-orange.svg)](https://github.com/monstercameron/CashFlux/releases/tag/v2.0.0-alpha.1)
[![Go](https://img.shields.io/badge/Go-1.28rc1+-00ADD8.svg?logo=go&logoColor=white)](https://go.dev)
[![WebAssembly](https://img.shields.io/badge/WebAssembly-654FF0.svg?logo=webassembly&logoColor=white)](https://webassembly.org)
[![Live demo](https://img.shields.io/badge/demo-GitHub_Pages-181717.svg?logo=github)](https://monstercameron.github.io/CashFlux/)
[![Built with GoWebFrameWerks](https://img.shields.io/badge/built%20with-GoWebFrameWerks-00ADD8.svg)](https://github.com/monstercameron/GoWebFrameWerks)

**A local-first, household-aware budgeting suite written in pure Go and compiled to WebAssembly.**  
CashFlux v2 (`cmd/cashflux-web`) runs **36 page packages** (33 routed pages) and **37 kernel areas** (`39` packages under `internal/kernel/`) directly inside your browser tab on an in-tab pure-Go SQLite database (`ncruces/go-sqlite3`) — no account, no bundler, no `node_modules`, and no server required. Your data stays on this device by default, and leaves only when you turn on encrypted Sync or use an AI feature.

- **Try it live:** **[monstercameron.github.io/CashFlux](https://monstercameron.github.io/CashFlux/)** — deploys from `main` and opens directly on a rich sample household (append `?start=empty` to start empty).
- **Read the case study:** **[earlcameron.com/projects/cashflux](https://www.earlcameron.com/projects/cashflux)** — architecture, trade-offs, and honest status.
- **Status — Back in Alpha (`v2.0.0-alpha.1`):** CashFlux v2 is a ground-up rewrite on `main` (v1 removed) and is **back in alpha state**. Core daily-money, budgeting, categories, bills, debt/loans/credit, and settings/sync/backup/lock flows have gone through multi-pass audits, formal verification, and CI speed/race gates, while remaining pages are still being audited and refined — expect rough edges and occasional breaking changes before `v2.0.0`, and keep regular `.cfbak` backups (see [`TODOS.md`](./TODOS.md)).

![CashFlux v2 Home — light mode](docs/screenshots/dashboard.png)

---

## Highlights

| Area | What CashFlux v2 includes |
|---|---|
| **Exact money & formal verification** | Integer minor units everywhere (never `float64`), explicit currencies and FX rates (no totals that silently hide missing rates), **219 Lean 4 files** and **72 TLA+ specs** under `formal/`, plus randomized cross-page consistency tests in `internal/kernel/`. |
| **Budgeting & daily money** | Home with customizable tile board, Accounts & statement reconciliation, Transactions (splits, paired & cross-currency transfers, rules, bulk edits, calendar view, Review inbox), **4 budgeting methods** (**Plan everything**, **One amount**, **Limit**, **Envelope**) with carry-over, spread bills with history & landings, and a 12-month Year Planner; Categories tree with merge/reparent impact previews; Bills & subscriptions; To-do (list, board, calendar). |
| **Debt, wealth & planning** | Combined **Debt** hub (avalanche/snowball payoff plan, **Loans** amortization & extra-payment simulator, **Cards** utilization & payment tracking), Goals (earmarks, photos, round-ups, pace), Allocate (weighted ranking & apply-with-undo), Planning (runway, affordability, what-ifs, retirement), Investments, Net worth, Reports & Taxes, Financial health, Fix my finances, Studio (custom tiles, formulas, pages & workflows), Imports (CSV/OFX/statement/receipt AI), Duplicates, Rules, Assistant & Insights. |
| **Privacy, sync, backups & accessibility** | Local-first by default; optional **blind end-to-end encrypted multi-device sync** (passcode-sealed data, conflict preview & Combine, recovery codes) via self-hosted `cmd/cashflux-server`; encrypted `.cfbak` backups + lossless JSON/SQLite/CSV export & import; device app lock with encrypted saved sign-ins; multi-member households with view-only (**Can look**) roles; full **English & Spanish** support, light/dark/high-contrast themes, keyboard navigation, print layouts, and WCAG 2.2 AA focus. |

---

## Screenshots

| Transactions | Budgets |
|---|---|
| ![Transactions](docs/screenshots/transactions.png) | ![Budgets](docs/screenshots/budgets.png) |
| **Accounts** | **Reports** |
| ![Accounts](docs/screenshots/accounts.png) | ![Reports](docs/screenshots/reports.png) |
| **Settings** | **Dark mode** |
| ![Settings](docs/screenshots/settings.png) | ![Home in dark mode](docs/screenshots/dark.png) |

---

## Architecture: pure Go in the browser

```text
Browser tab (offline-capable installable PWA)
 ├─ cmd/cashflux-web             → index.html + app.wasm (GoWebFrameWerks + GoWebFrameWidgets)
 │   ├─ internal/webui/
 │   │   ├─ pages/               ← 36 page packages (33 routes + Debt sub-views + specimen)
 │   │   ├─ design/              ← shared design system, reactive loaders & drawers
 │   │   └─ shell/               ← navigation groups, search, person/PIN switch, notifications
 │   ├─ internal/kernel/<area>/  ← 37 kernel areas: typed APIs, snapshots, invariants, hooks & undo
 │   ├─ internal/store/          ← pure-Go SQLite (ncruces/go-sqlite3, no cgo)
 │   └─ pure domain packages     ← money · currency · ledger · budgeting · goals · payoff ·
 │                                 allocate · forecast · formula · rules · backup · …
 ├─ formal/                      ← 219 Lean 4 files & 72 TLA+ specs (nightly & on-demand CI)
 └─ cmd/cashflux-server          ← optional self-hosted sync, auth & AI proxy backend
```

- **One language end-to-end:** UI pages, reactive state, routing, design-system components, kernel business logic, SQLite persistence, and money math all compile from Go via **[GoWebFrameWerks]** and **[GoWebFrameWidgets]** — no `node_modules`, no bundler, no CSS preprocessor.
- **Strict separation of logic and UI:** Pages only render what `internal/kernel/<area>` returns and dispatch typed commands. Every calculation runs natively on host Go with no `syscall/js` dependency.
- **Local-first & portable:** Everything runs offline as an installable PWA and exports losslessly via encrypted `.cfbak` backups, JSON, SQLite, and CSV.
- **Honest trade-off:** A Go/WASM binary is larger on first download than a minimal JS app; for an offline-capable, privacy-first finance suite, one cached binary with zero JS supply-chain churn is a trade we're happy to make.

[GoWebFrameWerks]: https://github.com/monstercameron/GoWebFrameWerks
[GoWebFrameWidgets]: https://github.com/monstercameron/GoWebFrameWidgets

---

## Build & run locally

Requires **Go `1.28rc1+`** (see [`go.mod`](./go.mod)).

```sh
# Build cmd/cashflux-web and serve the sample household at http://localhost:8090
# (append ?start=empty to any URL to start with an empty household):
go run ./tools/webpreview

# Run the kernel quality gates (format, imports, source rules, API listing, vet, tests & coverage):
go run ./tools/kernelgate -quick

# Run native tests for a kernel area and its page:
go test -p 2 ./internal/kernel/events ./internal/webui/pages/events

# Build the WebAssembly app and production release bundle:
GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web
go run ./tools/webrelease -build -wasm ./bin/app.wasm

# Build the optional self-hosted server (sync, auth & AI proxy):
go build -o ./bin/cashflux-server ./cmd/cashflux-server
```

- **Windows PowerShell:** set `$env:GOOS="js"; $env:GOARCH="wasm"` before `go build`, and run `js/wasm`-tagged tests with `powershell -File tools/wasm-test.ps1` (POSIX: `bash tools/wasm-test.sh`).
- **Static hosting (SPA fallback):** CashFlux uses clean history routes, so static hosts rewrite unknown non-asset paths to `index.html` (GitHub Pages `404.html` is generated automatically by CI; Netlify `/* /index.html 200`; nginx `try_files $uri $uri/ /index.html;`).
- **Self-hosted sync & AI proxy:** See [`docs/SELF_HOSTING.md`](./docs/SELF_HOSTING.md) for Docker Compose, Caddy TLS, runtime hardening, and backup/restore.

---

## Development & contributing

CashFlux is **MIT-licensed, free for local use, and free to self-host**. The codebase is built and maintained with AI coding agents under human direction, held to strict bottom-up, kernel-first engineering standards.

- **Report a bug or request a feature:** [Open an issue](https://github.com/monstercameron/CashFlux/issues) with repro steps (the live demo makes reproducing easy; append `?start=empty` for a blank household).
- **Send a PR:** Read [`AGENTS.md`](./AGENTS.md) and [`CONTRIBUTING.md`](./CONTRIBUTING.md) first — keep changes focused, `gofmt`/`go vet` clean, and covered by tests.

## Docs

- [`docs/FEATURE_MAP.md`](./docs/FEATURE_MAP.md) — complete map of all 36 v2 page packages, routes, and redirects
- [`docs/GETTING_STARTED.md`](./docs/GETTING_STARTED.md) — adding kernel areas & pages
- [`TESTING.md`](./TESTING.md) · [`docs/TESTING.md`](./docs/TESTING.md) — testing, `kernelgate`, WASM tests, proofs & CI workflows
- [`docs/adr/0001-kernel.md`](./docs/adr/0001-kernel.md) · [`docs/adr/0002-money.md`](./docs/adr/0002-money.md) — kernel & money contracts
- [`docs/port/DESIGN_LANGUAGE.md`](./docs/port/DESIGN_LANGUAGE.md) — page & component design language
- [`docs/SELF_HOSTING.md`](./docs/SELF_HOSTING.md) — running the optional `cmd/cashflux-server` backend
- [`SPEC.md`](./SPEC.md) · [`TODOS.md`](./TODOS.md) — product spec & roadmap
- [`AGENTS.md`](./AGENTS.md) · [`CONTRIBUTING.md`](./CONTRIBUTING.md) — engineering rules & contributor guide
- [`CHANGELOG.md`](./CHANGELOG.md) · [`DEVLOG.md`](./DEVLOG.md) — history & decisions
- [`CODE_OF_CONDUCT.md`](./CODE_OF_CONDUCT.md) · [`SECURITY.md`](./SECURITY.md)

## License

[MIT](./LICENSE) — © 2026 monstercameron.
