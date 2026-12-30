# Getting Started — Adding Kernel Areas & Pages

A practical guide to building features in CashFlux on **[GoWebFrameWerks]** and
**[GoWebFrameWidgets]**, wired through **`internal/kernel`** and served by **`cmd/cashflux-web`**.

Read these first:
- [`docs/adr/0001-kernel.md`](./adr/0001-kernel.md) — kernel architecture and rules for every area
- [`docs/adr/0002-money.md`](./adr/0002-money.md) — exact money and multi-currency rules
- [`docs/port/DESIGN_LANGUAGE.md`](./port/DESIGN_LANGUAGE.md) — page structure, components, and wording
- [`internal/kernel/events`](../internal/kernel/events) and
  [`internal/webui/pages/events`](../internal/webui/pages/events) — the reference area and page

[GoWebFrameWerks]: https://github.com/monstercameron/GoWebFrameWerks
[GoWebFrameWidgets]: https://github.com/monstercameron/GoWebFrameWidgets

---

## 0. Mental model

```text
cmd/cashflux-web               ← browser entry point (mounts internal/webui)
        │
internal/webui/pages/<area>    ← GoWebFrameWerks + GoWebFrameWidgets + internal/webui/design
        │  typed area API (events.API, accounts.API, …)
internal/kernel/<area>         ← business logic, queries, commands, hooks, undo
        │  kernel.Query / Kernel.Do
internal/kernel + internal/store (in-tab SQLite) + pure domain packages (money, ledger, …)
```

**Golden rule:** build **bottom-up** — data model and pure logic first, then `internal/kernel/<area>`
with unit/model tests, then the page in `internal/webui/pages/<area>` last. Pages never compute
money, compare dates, or touch `syscall/js`; they render what the kernel returns and send commands.

Start the local preview while you work (serves the sample household on `http://localhost:8090`, or
append `?start=empty` for an empty household):

```sh
go run ./tools/webpreview
```

---

## 1. Anatomy of a kernel area (`internal/kernel/<area>`)

Follow [`internal/kernel/events`](../internal/kernel/events):

1. **`api.go`** defines one `type API interface`, the request/response structs, and problem codes
   named `"<area>.problem.<word>"`. `New(k *kernel.Kernel) API` returns an unexported implementation.
2. **Queries** use `kernel.Query` to read a consistent snapshot and return data already sorted,
   filtered, totalled (`money.Money`, `kernel.Total`), and classified for the page.
3. **Commands** use `Kernel.Do` with a repeatable transaction plan (`kernel.Tx`). IDs come from the
   caller (`kernel.NewID`), edits carry a `kernel.Stamp` checked by `kernel.RequireStamp`, and Undo
   works automatically via the returned `kernel.Receipt`.
4. **Reactions & invariants** are registered as `kernel.Hook`s — kernel areas never import each
   other. Share pure calculations in a package under `internal/`.
5. **Copy keys** for kernel problem codes live in `internal/kerneltext` (English) and
   `internal/webui/language/texts/es.kernel.json` (Spanish).

Whenever you add or change an exported symbol in `internal/kernel/<area>`, update the API listing:

```sh
go run ./tools/kernelgate -listing
```

---

## 2. Anatomy of a page (`internal/webui/pages/<area>`)

Follow [`internal/webui/pages/events`](../internal/webui/pages/events):

- **`page.go`** exports `Page(area <area>.API) router.PageFunc`, using GoWebFrameWerks (`h`, `rx`,
  `i18n`, `router`) and GoWebFrameWidgets (`kit`, `widgets`) through `internal/webui/design`.
- **`design.Read` / `design.ReadBy`** load kernel queries reactively and refresh when kernel commits
  invalidate them.
- **`design.Page`** renders the standard page header, opening answer (`design.Opening`), main
  action, view-only banner, and body (`design.Load`).
- **`design.Drawer` & `design.Editor`** handle detail panels and validated forms, mapping kernel
  `Problem` codes to field errors automatically.
- **`copy.go`** exports `Copy` (`i18n.Catalog`) for English page copy; matching Spanish entries go
  in `internal/webui/language/texts/es.pages.json`.

A minimal page skeleton looks like:

```go
package events

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func Page(area events.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		data := design.Read(ctx, area.Page)
		return design.Page(ctx, design.PageOpts{
			Title: kit.Msg("web.events.title"),
			Body: func(ctx context.Context) h.Node {
				return design.Load(ctx, design.LoadOpts[events.Page]{
					Data:  data,
					Lines: 6,
					View:  func(ctx context.Context, page rx.Getter[events.Page]) h.Node { /* ... */ },
				})
			},
		})
	}
}
```

Do not import `syscall/js`, another page package, or `internal/kernel/apphost` in non-test page
code, and do not hard-code raw colours or sizes (`kernelgate` enforces these rules).

---

## 3. Writing native page tests (`webuitest`)

Pages run natively on host Go (no browser required) using `internal/webui/webuitest` and
`internal/kernel/kerneltest`:

- Seed domain records into `app.Fixture` with `kerneltest.Seed`.
- Construct the real kernel area (`events.New(app.Kernel)`).
- Mount the page with `app.Open(t, "/events", "/events", page.Page(api), page.Copy)`.
- Drive forms and buttons (`s.Field(...)`, `s.Press(...)`, `s.WaitFor(...)`) and assert both UI
  output and kernel state (including Undo).

Verify language completeness whenever you add or edit copy keys:

```sh
go test -p 2 -run TestLanguagesSayEverything ./internal/webui
```

---

## 4. Verifying & finishing

Run these before committing:

```sh
# Test the area and page you changed:
go test -p 2 ./internal/kernel/events ./internal/webui/pages/events

# Run the kernel quality gates (format, imports, source rules, API listing, vet, tests & coverage):
go run ./tools/kernelgate -quick

# Verify the WebAssembly bundle builds cleanly:
GOOS=js GOARCH=wasm go build -o ./bin/app.wasm ./cmd/cashflux-web
```

See [`TESTING.md`](../TESTING.md) and [`docs/TESTING.md`](./TESTING.md) for `js/wasm`-tagged tests
(`tools/wasm-test.ps1` / `tools/wasm-test.sh`), formal proofs (`formal/`), and screenshot/accessibility
checks (`go run ./tools/webpreview -shots`).
