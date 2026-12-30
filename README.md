<p align="center">
  <img src="design/branding/cashflux-poster.webp" alt="CashFlux — see where your money moves" width="820">
</p>

# CashFlux

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](./LICENSE)
[![Go](https://img.shields.io/badge/Go-1.28rc1+-00ADD8.svg?logo=go&logoColor=white)](https://go.dev)
[![WebAssembly](https://img.shields.io/badge/WebAssembly-654FF0.svg?logo=webassembly&logoColor=white)](https://webassembly.org)
[![Live demo](https://img.shields.io/badge/demo-GitHub_Pages-181717.svg?logo=github)](https://monstercameron.github.io/CashFlux/)
[![Built with GoWebFrameWerks](https://img.shields.io/badge/built%20with-GoWebFrameWerks-00ADD8.svg)](https://github.com/monstercameron/GoWebFrameWerks)
[![Status: alpha](https://img.shields.io/badge/status-alpha-orange.svg)](./TODOS.md)

**A local-first, household-aware budgeting suite written in pure Go and compiled to WebAssembly.**  
Your accounts, transactions, budgets, goals, forecasts, bills, and reports run inside your browser tab on an in-tab SQLite database — no account or server required. Your data stays on this device by default, and leaves only when you turn on Cloud sync or use an AI feature.

- **Try it live:** **[monstercameron.github.io/CashFlux](https://monstercameron.github.io/CashFlux/)** — deploys from `main`. Click **Load sample data** to explore immediately.
- **Read the case study:** **[earlcameron.com/projects/cashflux](https://www.earlcameron.com/projects/cashflux)** — architecture, trade-offs, and honest status.
- **Status:** **Alpha.** The pure-Go domain core is thoroughly tested and the app is usable day-to-day; polish and optional self-hosted sync are actively evolving (see [`TODOS.md`](./TODOS.md)).

![CashFlux dashboard — reconfigurable bento layout](docs/screenshots/dashboard.png)

---

## What it does

| Area | Highlights |
|---|---|
| **Dashboard & Custom Pages** | Reconfigurable bento grid (drag, resize, focus modes), net worth & cash-flow KPIs, daily budget adherence, upcoming bills, smart nudges, and user-built custom pages with a sandboxed formula engine. |
| **Accounts & Reconciliation** | Assets, liabilities, investments, and property; multi-currency balances through an editable FX table; statement-date reconciliation; staleness tracking; archive/restore. |
| **Transactions & Review** | Income, expenses, paired transfers (including cross-currency), split transactions with per-line owners, rule-based auto-categorization, duplicate detection, bulk actions, and a single-card/batch Review inbox. |
| **Budgets & Year Planner** | Zero-based or envelope methodologies; weekly/monthly/quarterly/yearly periods; rollover tracking; parent-category roll-ups; 12-month Year Planner. |
| **Goals, Planning & Allocate** | Savings & habit goals, non-moving account earmarks, payday waterfalls, round-ups, snowball/avalanche debt payoff, net-worth forecasting, and transparent allocation scoring. |
| **Reports, Bills & AI** | Cash flow, savings rate, runway, category & payee breakdowns, per-member attribution, recurring bill/subscription detection, household expense splitting, lossless JSON/CSV import-export, and optional client-side BYO-key AI (receipt/statement scanning & Q&A). |

## Screenshots

| Transactions | Reports |
|---|---|
| ![Transactions](docs/screenshots/transactions.png) | ![Reports](docs/screenshots/reports.png) |
| **Planning** | **Allocate** |
| ![Planning](docs/screenshots/planning.png) | ![Allocate](docs/screenshots/allocate.png) |

---

## Architecture: pure Go in the browser

```text
Browser tab (offline-capable PWA)
 ├─ cmd/cashflux-web      → index.html + app.wasm (GoWebFrameWerks + GoWebFrameWidgets)
 │   ├─ internal/webui/pages · design · shell  ← typed Go pages & shared design system
 │   ├─ internal/kernel/<area>                 ← business logic, consistent reads, hooks & undo
 │   ├─ internal/store                         ← pure-Go SQLite (ncruces/go-sqlite3, no cgo)
 │   └─ pure logic packages                    ← money · currency · ledger · budgeting · goals ·
 │                                                payoff · allocate · forecast · formula · rules
 └─ optional self-hosted backend               ← cmd/cashflux-server (sync & AI proxy over /grpc)
```

- **One language end-to-end:** UI pages, reactive state, routing, design-system components, kernel business logic, SQLite persistence, and money math all compile from Go via **[GoWebFrameWerks][GoWebFrameWerks]** and **[GoWebFrameWidgets][GoWebFrameWidgets]** — no `node_modules`, no bundler, no CSS preprocessor.
- **Correct, explainable math:** Money is always integer minor units (cents) with an explicit currency — never floats. Every budget, allocation, forecast, and formula exposes its breakdown.
- **Platform-independent core & native page tests:** Domain packages, `internal/kernel/<area>`, and `internal/webui/pages/<area>` all run natively on host Go without a browser.
- **Local-first & portable:** Everything runs offline as an installable PWA and round-trips losslessly through plain JSON/CSV.
- **Honest trade-off:** A Go/WASM binary is larger on first download than a minimal JS app; for an offline-capable, privacy-first finance suite, one cached binary with zero JS supply-chain churn is a trade we're happy to make.

[GoWebFrameWerks]: https://github.com/monstercameron/GoWebFrameWerks
[GoWebFrameWidgets]: https://github.com/monstercameron/GoWebFrameWidgets
[GoGRPCBridge]: https://github.com/monstercameron/GoGRPCBridge

---

## Build & run locally

Requires **Go 1.28rc1+** (see `go.mod`).

```sh
# Build cmd/cashflux-web and serve the sample household at http://localhost:8090
# (append ?start=empty to any URL to start with an empty household):
go run ./tools/webpreview

# Run the kernel quality gates (format, imports, source rules, API listing, vet, tests & coverage):
go run ./tools/kernelgate -quick

# Run native tests for a kernel area and its page (pass ./... for the full native test suite):
go test -p 2 ./internal/kernel/events ./internal/webui/pages/events

# Build the WebAssembly app directly (or use ./tools/webrelease -build for a production bundle):
GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web
go run ./tools/webrelease -build -wasm ./bin/app.wasm

# Build the optional local server (sync/auth/AI proxy):
go build -o ./bin/cashflux-server ./cmd/cashflux-server
```

- **Windows PowerShell:** set `$env:GOOS="js"; $env:GOARCH="wasm"` before running `go build -o ./bin/app.wasm ./cmd/cashflux-web`, and use `powershell -File tools/wasm-test.ps1` for `js/wasm`-tagged tests.
- **Static hosting (SPA fallback):** CashFlux uses clean history routes, so static hosts must rewrite unknown non-asset paths to `index.html` (GitHub Pages `404.html` is generated automatically by CI; Netlify `/* /index.html 200`; nginx `try_files $uri $uri/ /index.html;`).
- **Self-hosted sync & AI proxy:** Optional Go backend (`cmd/cashflux-server`). See [`docs/SELF_HOSTING.md`](./docs/SELF_HOSTING.md) for Docker Compose, TLS, and backup/restore.

---

## Development & contributing

CashFlux is **MIT-licensed, free for local use, and free to self-host**. An optional paid hosted tier (multi-device sync, managed AI, out-of-app reminders) is planned for sustainability without ever paywalling local data. CashFlux Cloud is not open for subscriptions yet.

The codebase is built and maintained with AI coding agents under human direction, held to a strict bottom-up engineering bar (data model → tested pure logic → persistence → state → UI). Issues and PRs from humans and agents alike are welcome:

- **Report a bug or request a feature:** [Open an issue](https://github.com/monstercameron/CashFlux/issues) with repro steps (the live demo + **Load sample data** makes reproducing easy).
- **Send a PR:** Read [`AGENTS.md`](./AGENTS.md) and [`CONTRIBUTING.md`](./CONTRIBUTING.md) first — keep changes focused, `gofmt`/`go vet` clean, and covered by tests.

## Docs

- [`docs/GETTING_STARTED.md`](./docs/GETTING_STARTED.md) — adding kernel areas & pages
- [`docs/adr/0001-kernel.md`](./docs/adr/0001-kernel.md) · [`docs/adr/0002-money.md`](./docs/adr/0002-money.md) — kernel & money standards
- [`docs/port/DESIGN_LANGUAGE.md`](./docs/port/DESIGN_LANGUAGE.md) — page & component design language
- [`docs/SELF_HOSTING.md`](./docs/SELF_HOSTING.md) — running the optional backend
- [`SPEC.md`](./SPEC.md) · [`TODOS.md`](./TODOS.md) — product spec & roadmap
- [`AGENTS.md`](./AGENTS.md) · [`TESTING.md`](./TESTING.md) — engineering & testing guides
- [`CHANGELOG.md`](./CHANGELOG.md) · [`DEVLOG.md`](./DEVLOG.md) — history & decisions
- [`CONTRIBUTING.md`](./CONTRIBUTING.md) · [`CODE_OF_CONDUCT.md`](./CODE_OF_CONDUCT.md) · [`SECURITY.md`](./SECURITY.md)

## License

[MIT](./LICENSE) — © 2026 monstercameron.
