# Testing CashFlux

CashFlux is a Go → WebAssembly app built on **GoWebFrameWerks** and **GoWebFrameWidgets**
(`cmd/cashflux-web`). Almost everything — pure domain packages, `internal/kernel/<area>`, and
`internal/webui/pages/<area>` — runs natively on host Go without a browser.

## Test surfaces

- **Pure logic & kernel areas** (`internal/money`, `internal/budgeting`, `internal/kernel/<area>`,
  `internal/store`, …): native Go unit, table, and model tests.
- **Web UI pages** (`internal/webui/pages/<area>`, `internal/webui/design`, `internal/webui/shell`):
  native Go tests driven through `internal/webui/webuitest` (in-process DOM harness — no browser
  needed).
- **WASM-only tests** (`//go:build js && wasm` files in `internal/webui`, `internal/browserstore`,
  `internal/keep/browserdisk`, etc.): compiled for `GOOS=js GOARCH=wasm` and run in Node through
  `tools/wasm-test.sh` (Linux/macOS) or `tools/wasm-test.ps1` (Windows).

## Kernel quality gates

Before pushing, run the fast gate suite:

```bash
go run ./tools/kernelgate -quick
```

This checks formatting, import rules, test dependency cycles, source rules, kernel API listings
(`docs/adr/kernel-api/*.txt`), screens budget, `go vet`, and kernel tests with coverage (90% bar).
When an exported symbol in `internal/kernel/<area>` changes, update the API listing with:

```bash
go run ./tools/kernelgate -listing
```

## Native tests (logic, kernel, and pages)

Test the packages you changed (with `-p 2` when sharing a machine):

```bash
go test -p 2 ./internal/kernel/events ./internal/webui/pages/events
```

To verify all language catalogs have matching English and Spanish keys:

```bash
go test -p 2 -run TestLanguagesSayEverything ./internal/webui
```

## WASM compile check & WASM tests

Verify that `cmd/cashflux-web` compiles for `js/wasm` (or run the production release check):

```bash
GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web
go run ./tools/webrelease -build -wasm ./bin/app.wasm
```

Run `js/wasm`-tagged tests in Node:

```powershell
# Windows (defaults to ./internal/webui/ and ./internal/browserstore/):
powershell -File tools/wasm-test.ps1
powershell -File tools/wasm-test.ps1 -Packages ./internal/webui/
```

```bash
# Linux / macOS (defaults to ./internal/webui/):
bash tools/wasm-test.sh
```

## Live preview & browser checks

Build `cmd/cashflux-web` and serve the sample household locally at `http://localhost:8090`
(append `?start=empty` to open an empty household):

```bash
go run ./tools/webpreview
```

Use `-addr localhost:<port>` to choose another port, or `-shots <dir> /events` to capture desktop
and mobile screenshots with overflow, axe accessibility, and console-error checks.

## CI & formal verification

Additional gates run in GitHub Actions:

- **Formal proofs** (`.github/workflows/proofs.yml`): checks the 219 Lean 4 files and 72 TLA+ specs
  under `formal/` nightly and on demand (run locally with `go run ./tools/kernelgate -proofs` when
  TLC and Lean are installed).
- **Page speed & races** (`.github/workflows/page-speed.yml`, `.github/workflows/page-races.yml`):
  tracks page open/interaction latency, held memory, and race-detector checks.
- **Offline PWA** (`.github/workflows/offline.yml`): verifies offline boot from a `webrelease`
  bundle.

See [`docs/TESTING.md`](./docs/TESTING.md) for the full guide.

## Summary

| Goal | Command |
|------|---------|
| Kernel quality gates | `go run ./tools/kernelgate -quick` |
| Formal proofs (TLC & Lean) | `go run ./tools/kernelgate -proofs` |
| Area + page tests (native) | `go test -p 2 ./internal/kernel/events ./internal/webui/pages/events` |
| Language catalog completeness | `go test -p 2 -run TestLanguagesSayEverything ./internal/webui` |
| WebAssembly build check | `GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web` |
| Production WebAssembly build | `go run ./tools/webrelease -build -wasm ./bin/app.wasm` |
| WASM tests (Windows) | `powershell -File tools/wasm-test.ps1 -Packages ./internal/webui/` |
| Local preview server | `go run ./tools/webpreview` |
