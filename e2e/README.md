# CashFlux end-to-end / regression suite

The trusted, CI-gated tests live in [`regression/`](./regression) and run on the
[Playwright Test](https://playwright.dev) runner. Everything else at the top of
`e2e/` is archived scratch (see [`_archive/`](./_archive)) and is **not** run.

## Run it

```bash
cd e2e
npm ci                        # first time only
npx playwright install chromium
npm test                      # runs the whole regression suite
npx playwright test smoke.spec.mjs   # one file
npm run report                # open the last HTML report
```

The runner is hermetic: a `globalSetup` builds the wasm apps and the sync server,
copies `wasm_exec.js`, and Playwright starts the static server (`serve.mjs`) itself
on port 8099 — you do **not** need a `gwc dev` running. Every wait keys off a real
signal (`data-app-ready`, `data-route`), never a sleep. Specs that reload after a
change wrap it in `afterSaved`, because storage writes are asynchronous.

## Speed

Each test boots the whole app, so the cost of a test is mostly CPU.

| Setting | Effect |
|---------|--------|
| `E2E_CHANNEL` | Browser build to drive. On Windows ARM64 it defaults to the installed Edge: the bundled x64 Chromium runs emulated there and boots the app about three times slower. `chromium` forces the bundled build (needed for the local visual baselines). |
| `E2E_WORKERS` | Parallel app instances. Defaults to a quarter of the cores (2–6) locally and 1 in CI; the Linux shards set 2. |
| `E2E_SKIP_BUILD=1` | Reuse the last build. CI compiles once and every shard downloads it. |
| `E2E_RETRIES`, `E2E_MAX_FAILURES` | Retries per failure, and how many failures stop a run early. |

```bash
npx playwright test --only-changed=origin/main   # just the specs you edited
node build.mjs && E2E_SKIP_BUILD=1 npm test      # build once, run many times
```

In CI the deploy gate (`ci.yml`) runs unit tests, three wasm component lanes and
the `@prod` browser subset side by side. The full suite (`e2e-full.yml`) runs on
every push to `main` and nightly, in twelve shards; it reports and does not block
a release.

## The layers

| Spec | Guards |
|------|--------|
| `smoke.spec.mjs` | every route loads with on-topic content + no app errors, both themes |
| `interactions.spec.mjs` | real user actions (add a to-do, Settings tabs) assert their result |
| `rhythm.spec.mjs` | the unified Bills & recurring surface (`/recurring`, `/bills`, `/subscriptions`): hero, overdue strip, review paging, agenda + calendar, roster |
| `coverage.spec.mjs` | **ratchet** — the set of interactive controls per route can't drift; new/removed controls fail until acknowledged |
| `invariants.spec.mjs` | theme tokens defined in both themes; no route scrolls the body horizontally |
| `a11y.spec.mjs` | **ratchet** — axe (WCAG 2 A/AA) structural violations can't regress past the baseline |
| `visual.spec.mjs` | pixel baselines for content-stable pages (Windows-native) |

### The test pyramid

- **Base — pure logic** (`go test ./...`): the `internal/*` logic packages (money,
  ledger, budgeting, widgetdata, bills, allocate, …) are table-tested natively.
- **Middle — component tests** (`tools/wasm-test.ps1`): real components mounted
  through GoWebComponents' `testkit/render` (mock DOM, no browser), plus the
  js/wasm-tagged registry/browserstore tests. These are **wasm-target** Go tests
  that `go test ./...` skips (build tag), so they run via a dedicated lane:

  ```bash
  pwsh tools/wasm-test.ps1        # Windows (uses tools/go_js_wasm_exec.ps1)
  # or, on Unix: PATH="$PATH:$(go env GOROOT)/lib/wasm" GOOS=js GOARCH=wasm go test ./internal/ui/ ./internal/screens/ ./internal/browserstore/
  ```

  See `internal/ui/meter_wasm_test.go` for the reference example. (Scope to specific
  packages — `./...` won't wasm-compile because `internal/server` is server-only.)
- **Top — end-to-end** (`regression/*.spec.mjs`): the Playwright layers above.

## Regenerating baselines (only after an intentional change)

```bash
# Interactive-element inventory:
UPDATE_COVERAGE=1 npx playwright test coverage.spec.mjs --project=chromium
# a11y baseline (ideally after REDUCING violations):
UPDATE_A11Y=1 npx playwright test a11y.spec.mjs --project=chromium
# Visual snapshots (run on Windows — baselines are -win32):
npm run visual:update
```

On Windows/PowerShell, set the env var separately: `$env:UPDATE_COVERAGE=1; npx playwright ...`.

## Notes

- **Visual is Windows-native.** Pixel baselines are committed as `-win32` snapshots
  and the visual spec skips on non-Windows, so Linux CI does not run it (the other
  five layers gate CI).
- **color-contrast** is excluded from the a11y gate — axe re-scores it against live
  backgrounds and it flakes run-to-run; it's covered by visual review instead.


## Two lanes: the deploy gate and the full suite

`prod` is the DEPLOY GATE. It runs only tests tagged `@prod`, and the droplet's
deploy hook fires when the `CI` workflow succeeds — so this lane has to be fast
enough to finish and stable enough to be believed. A gate that times out does not
fail loudly; it silently stops shipping.

```sh
npx playwright test --project=prod     # the gate, ~12 min
npx playwright test --project=chromium # everything, slow, may be red
```

Add a test to the gate by tagging its `describe` (or the test itself):

```js
test.describe("what a budget measures", { tag: "@prod" }, () => { /* … */ })
```

A test earns its place in the gate by passing IN CI, not locally. A cold
single-worker Windows runner is materially slower than a warm dev machine, and
this app re-renders briefly after screens mount — so a click that always lands
locally can be discarded there. Two specs (`category_merge`,
`uf_txn_and_budget_pickers`) were removed from the gate for exactly that: they
failed twice with a DIFFERENT test each time, which is a timing sensitivity in
the app rather than a bad assertion. They still run nightly.

Only put a test in the gate once you have seen it pass. Membership is "can this
ship?", not "is this important" — the app boots and every route renders, the
cross-cutting invariants hold, and the behaviour changed most recently works.
Everything else belongs in the full suite, which runs nightly via
`.github/workflows/e2e-full.yml` and reports without blocking a release.
