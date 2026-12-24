// Playwright Test configuration for the CashFlux regression suite.
//
// Enterprise properties this encodes:
//   - Hermetic: globalSetup builds the wasm + wasm_exec.js; webServer owns the
//     static server (e2e/serve.go) on a fixed port, torn down after the run. No
//     dependency on a hand-started `gwc dev`.
//   - Deterministic: no test may sleep on the wall clock — web-first assertions
//     only (enforced by convention + the shared fixtures). Retries only in CI.
//   - Diagnosable: trace + screenshot + video retained on failure, HTML report.
//
// The trusted, CI-gated tests live in ./regression/*.spec.mjs. Everything under
// e2e/_archive/ is legacy scratch and is NOT run here.
import os from "node:os";
import { defineConfig, devices } from "@playwright/test";

const PORT = process.env.E2E_PORT || "8099";
const RPC_PORT = process.env.E2E_RPC_PORT || "8198";
// EXTERNAL mode: the app is already built and served elsewhere (e.g. a host
// serve.go reached from inside the Playwright Docker container via
// host.docker.internal). In that mode we skip globalSetup's wasm build and the
// webServer, and just point at E2E_BASE_URL. Used to generate/compare visual
// snapshots in the same Linux env CI uses.
const EXTERNAL = process.env.E2E_BASE_URL;
const BASE = EXTERNAL || `http://127.0.0.1:${PORT}`;

// Playwright ships an x64 Chromium for Windows, which an ARM64 machine runs under
// emulation: one app boot took 12.5s there against 4s in the native Edge, and a
// page change 9s against 2s. That is slow enough to trip 10s expectations that
// pass everywhere else, so local ARM64 runs drive the installed Edge (the same
// engine). E2E_CHANNEL overrides; "chromium" forces the bundled build, which the
// local visual baselines need.
const CHANNEL =
  process.env.E2E_CHANNEL ||
  (!process.env.CI && process.platform === "win32" && process.arch === "arm64" ? "msedge" : "");
const CHANNEL_USE = CHANNEL && CHANNEL !== "chromium" ? { channel: CHANNEL } : {};

// A boot is CPU-bound, so workers follow cores. CI sets E2E_WORKERS to suit its
// runner; locally leave headroom for the build and the browser's own threads.
const WORKERS =
  Number(process.env.E2E_WORKERS) ||
  (process.env.CI ? 1 : Math.min(6, Math.max(2, Math.floor(os.availableParallelism() / 4))));

export default defineConfig({
  testDir: "./regression",
  testMatch: "**/*.spec.mjs",
  fullyParallel: true,
  forbidOnly: !!process.env.CI, // a stray test.only fails the CI build
  // One local retry (two in CI): interaction tests drive a CPU-heavy wasm app and
  // can flake transiently under worker contention; a test that fails twice is a
  // real failure, not noise. The full suite sets E2E_RETRIES=1 so a broken build
  // is not paid for three times over.
  retries: Number(process.env.E2E_RETRIES ?? (process.env.CI ? 2 : 1)),
  // Stop a badly broken run early instead of letting it hit the job time limit and
  // report nothing. 0 (the default) never stops early.
  maxFailures: Number(process.env.E2E_MAX_FAILURES || 0),
  // CI lanes shard across runners and keep a small worker count per runner: two
  // app instances need two free cores each to clear the readiness gate. (A clean
  // GitHub Windows runner could not boot two at once, hence the default of one.)
  workers: WORKERS,
  reporter: process.env.CI
    ? [["list"], ["html", { open: "never" }], ["github"]]
    : [["list"], ["html", { open: "never" }]],
  // Visual baselines live next to the specs, committed to the repo. The platform
  // suffix keeps Linux (CI + container) baselines separate from any generated
  // elsewhere — visual snapshots are only trustworthy when made in the same env.
  snapshotPathTemplate: "{testDir}/__screenshots__/{testFilePath}/{arg}-{platform}{ext}",
  // A test that reloads pays for two or three boots, and a shared CI runner boots
  // several times slower than a developer machine: a boot-heavy test ran past 60s
  // there while passing in seconds locally. CI gets room; the assertions are the same.
  timeout: process.env.CI ? 120_000 : 60_000,
  expect: { timeout: process.env.CI ? 15_000 : 10_000 },
  globalSetup: EXTERNAL ? undefined : "./global-setup.mjs",
  use: {
    baseURL: BASE,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
    // Blocking service workers keeps a stale cached wasm from masking a change.
    serviceWorkers: "block",
    reducedMotion: "reduce",
    launchOptions: { args: ["--disable-gpu"] },
    ...CHANNEL_USE,
  },
  // Two lanes, because one lane was doing two incompatible jobs.
  //
  //   prod  — the DEPLOY GATE. Every test tagged @prod, and nothing else. It has
  //           to be fast enough to finish and stable enough to be believed,
  //           because the droplet's deploy hook fires on this workflow
  //           succeeding: a gate that times out does not fail loudly, it
  //           silently stops shipping (see deploy/production/README.md).
  //   chromium — the FULL suite, for development and the nightly run. Free to be
  //           slow, free to be exhaustive, free to include the specs that are
  //           currently red for known reasons.
  //
  // Membership is by tag rather than by file so a big spec can contribute its
  // load-bearing case to the gate without dragging its long tail along.
  projects: [
    {
      name: "prod",
      grep: /@prod/,
      use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } },
    },
    { name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } },
    // Safari's engine, for what differs per engine and stops the app from starting
    // when wrong. Needs `npx playwright install webkit`.
    {
      name: "webkit",
      testMatch: "**/csp.spec.mjs",
      use: { ...devices["Desktop Safari"], viewport: { width: 1440, height: 900 }, launchOptions: { args: [] }, channel: undefined },
    },
  ],
  webServer: EXTERNAL
    ? undefined
    : [{
        command: `node e2e/serve.mjs web ${PORT}`,
        cwd: "..",
        url: BASE,
        reuseExistingServer: !process.env.CI,
        timeout: 120_000,
        stdout: "ignore",
        stderr: "pipe",
      }, {
        command: `node e2e/backend.mjs ${RPC_PORT} ${PORT}`,
        cwd: "..",
        url: `http://127.0.0.1:${RPC_PORT}/v1/version`,
        reuseExistingServer: false,
        timeout: 120_000,
        stdout: "ignore",
        stderr: "pipe",
      }],
});
