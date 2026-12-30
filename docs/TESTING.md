# Testing Guide

This guide describes how CashFlux v2 (`cmd/cashflux-web`) is tested locally and in CI. For a quick command cheat sheet, see the root [`TESTING.md`](../TESTING.md).

Almost all of CashFlux — pure domain packages, `internal/kernel/<area>`, `internal/store`, and `internal/webui/pages/<area>` — compiles and runs natively on host Go without a browser or WebAssembly build.

---

## 1. Kernel quality gates (`tools/kernelgate`)

Run the fast gate suite from the repository root before pushing:

```sh
go run ./tools/kernelgate -quick
```

`kernelgate -quick` checks formatting, import rules, test dependency cycles, source rules, kernel API listings (`docs/adr/kernel-api/*.txt`), screens budget, `go vet`, and kernel/UI tests with coverage (90% bar for kernel areas), including model-walking and proof-vector tests.

Useful flags:

| Flag | What it does |
|---|---|
| `-quick` | Everything except TLA+ and Lean (matches PR/commit CI). |
| `-listing` | Rewrite API listings (`docs/adr/kernel-api/*.txt`) and screens budget without running tests. |
| `-area accounts,rules` | Check only the core and named kernel areas. |
| `-web -part 1/4` | Vet and test only one shard of the web UI tests. |
| `-logic` | Run all non-UI gates and tests. |
| `-proofs` | Run only the TLA+ (TLC) and Lean 4 formal verification gates (requires Java/`tla2tools.jar` and `lake`). |
| `-since main` | Run tests only for packages changed since `main`. |

See [`docs/adr/0001-kernel.md`](./adr/0001-kernel.md) for the full gate contract.

---

## 2. Native Go tests (logic, kernel, and pages)

Test only the packages you changed (use `-p 2` when sharing a machine):

```sh
go test -p 2 ./internal/kernel/events ./internal/webui/pages/events
```

- **Pure domain packages** (`internal/money`, `internal/currency`, `internal/budgeting`, `internal/ledger`, `internal/goals`, `internal/payoff`, `internal/allocate`, `internal/forecast`, `internal/formula`, `internal/rules`, etc.): unit, table-driven, and property tests with no `syscall/js`.
- **Kernel areas** (`internal/kernel/<area>`): command, query, invariant, stamp/conflict, permission, Undo, and randomized cross-page consistency tests via `internal/kernel/kerneltest`.
- **Web UI pages** (`internal/webui/pages/<area>`, `internal/webui/design`, `internal/webui/shell`): in-process DOM tests driven through `internal/webui/webuitest` — no browser needed.
- **Language catalogs** (English and Spanish key parity):

```sh
go test -p 2 -run TestLanguagesSayEverything ./internal/webui
```

---

## 3. WebAssembly build & WASM-tagged tests

Check that `cmd/cashflux-web` compiles cleanly for `js/wasm`:

```sh
GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web
```

Build and verify the production release bundle (checks no dev-only code remains and generates hashed assets, service worker manifest, and `build.json`):

```sh
go run ./tools/webrelease -build -wasm ./bin/app.wasm
```

Run `//go:build js && wasm` tests in Node:

```powershell
# Windows (defaults to ./internal/webui/ and ./internal/browserstore/):
powershell -File tools/wasm-test.ps1
powershell -File tools/wasm-test.ps1 -Packages ./internal/webui/
```

```sh
# Linux / macOS (defaults to ./internal/webui/):
bash tools/wasm-test.sh
```

---

## 4. Local preview & headless browser checks (`tools/webpreview`)

Build `cmd/cashflux-web` and serve the sample household at `http://localhost:8090` (append `?start=empty` to open an empty household):

```sh
go run ./tools/webpreview
```

Use `-addr localhost:<port>` to bind a different port, or `-shots <dir> /events` to capture desktop and mobile screenshots (light and dark) with horizontal overflow, axe accessibility, broken-word, unseen-text, and console-error checks:

```sh
go run ./tools/webpreview -shots ./tmp/shots / /accounts /budgets
```

`tools/webpreview/shots.mjs` uses Playwright and `axe-core` from `e2e/` (override with `CASHFLUX_E2E`).

---

## 5. CI verification workflows

| Workflow | Purpose |
|---|---|
| [`.github/workflows/kernel-gates.yml`](../.github/workflows/kernel-gates.yml) | Sharded `kernelgate` checks across kernel areas, logic, and UI pages. |
| [`.github/workflows/proofs.yml`](../.github/workflows/proofs.yml) | Runs the 219 Lean 4 files and 72 TLA+ specs under `formal/` nightly and on demand. |
| [`.github/workflows/page-speed.yml`](../.github/workflows/page-speed.yml) | Measures page open, interaction, and memory budgets via `tools/webpreview/check-speed.mjs`. |
| [`.github/workflows/page-races.yml`](../.github/workflows/page-races.yml) | Runs race-detector checks on web UI and kernel workflows. |
| [`.github/workflows/offline.yml`](../.github/workflows/offline.yml) | Verifies offline PWA boot and service worker caching from a `webrelease` bundle. |
| [`.github/workflows/deploy-pages.yml`](../.github/workflows/deploy-pages.yml) | Builds `cmd/cashflux-web` with `tools/webrelease` and deploys the live demo to GitHub Pages. |

---

## 6. Quick reference

| Task | Command |
|---|---|
| Fast kernel quality gates | `go run ./tools/kernelgate -quick` |
| Update API listings & screens budget | `go run ./tools/kernelgate -listing` |
| Single kernel area + page | `go test -p 2 ./internal/kernel/events ./internal/webui/pages/events` |
| English / Spanish catalog parity | `go test -p 2 -run TestLanguagesSayEverything ./internal/webui` |
| Formal proofs (requires TLC & Lean) | `go run ./tools/kernelgate -proofs` |
| WASM compile check | `GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web` |
| Production WASM bundle check | `go run ./tools/webrelease -build -wasm ./bin/app.wasm` |
| WASM tests (Windows / POSIX) | `powershell -File tools/wasm-test.ps1` / `bash tools/wasm-test.sh` |
| Local preview server | `go run ./tools/webpreview` |
| Screenshot + axe check | `go run ./tools/webpreview -shots ./tmp/shots /` |
