// SPDX-License-Identifier: MIT
//
// Puts the real app into a release, starts it without a network, and measures how long a start takes
// when the app was closed (#755). Run it on GitHub, it wants a computer for itself:
//
//	scripts/port-look.sh tip --script secondstart.mjs
//
// "network" asks the server, which says that nothing changed. "stored" has cmd/cashflux-web/sw.js and
// no network at all. Every start is a new process of the browser with the same profile. The first one is
// not counted: it fills the stores and stays open for a while, because browsers keep the compiled
// program only later. "Four times slower" is what the developer tools of Chromium offer: it slows down
// the page, but not the threads that compile beside it.
import { execSync, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { cpus, tmpdir } from "node:os";
import { extname, join, resolve } from "node:path";
import { gzipSync } from "node:zlib";

const e2e = process.env.CASHFLUX_E2E ?? "e2e";
const { chromium } = createRequire(resolve(e2e, "package.json"))("playwright");
const [app] = process.argv.slice(2);
const starts = 3, addresses = ["/", "/budgets", "/transactions", "/p/side-hustle"];
// The small browser of the other scripts is no measure for what a real one keeps, so this is the full one.
execSync("npx playwright install --no-shell chromium", { cwd: e2e, stdio: "ignore" });

const work = mkdtempSync(join(tmpdir(), "start-")), folder = join(work, "release");
for (const name of ["app.wasm", "wasm_exec.js"]) writeFileSync(join(work, name), Buffer.from(await (await fetch(`${app}/${name}`)).arrayBuffer()));
const made = spawnSync("go", ["run", "./tools/webrelease", "-compress=false", "-wasm", join(work, "app.wasm"), "-loader", join(work, "wasm_exec.js"), "-id", "measured-1", "-out", folder], { encoding: "utf8", env: { ...process.env, GOOS: "", GOARCH: "" } });
if (made.status !== 0) { console.log(`there is no release: ${made.stderr}`); process.exit(1); }

const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".html": "text/html; charset=utf-8", ".json": "application/json", ".woff2": "font/woff2", ".svg": "image/svg+xml", ".png": "image/png", ".ico": "image/x-icon", ".webmanifest": "application/manifest+json" };
const programName = readdirSync(folder).find((name) => name.endsWith(".wasm")), program = readFileSync(join(folder, programName)), packed = gzipSync(program, { level: 6 });
console.log(`program ${(program.length / 1e6).toFixed(1)} MB, with gzip ${(packed.length / 1e6).toFixed(1)} MB, ${cpus().length} processors: ${cpus()[0].model}`);
let down = false, sent = 0;
const server = createServer((asked, answer) => {
  if (down) return asked.socket.destroy();
  const { pathname } = new URL(asked.url, "http://localhost");
  let file = join(folder, pathname);
  if (!existsSync(file) || !statSync(file).isFile()) file = join(folder, "index.html");
  const headers = { "Content-Type": types[extname(file)] ?? "application/octet-stream", "Cache-Control": "no-cache", ETag: `"${programName}"` };
  if (asked.headers["if-none-match"] === headers.ETag) return answer.writeHead(304, headers).end();
  if (!pathname.endsWith(".wasm")) return answer.writeHead(200, headers).end(readFileSync(file));
  sent++;
  answer.writeHead(200, { ...headers, "Content-Encoding": "gzip", "Content-Length": packed.length }).end(packed);
});
await new Promise((done) => server.listen(0, "localhost", done));
const url = `http://localhost:${server.address().port}`;

const maxPostShownGap = 2000;

// waitShown waits on a timer (not rAF, which starves under heavy WASM work) and reports route details on failure.
async function waitShown(page, address, timeout, errors) {
  try {
    await page.waitForFunction(() => window.shownAt || document.querySelector("h1"), null, { timeout, polling: 200 });
  } catch (e) {
    let seen = "page unreachable";
    try {
      const info = await Promise.race([
        page.evaluate(() => ({
          h1: document.querySelector("h1")?.textContent ?? "",
          shownAt: window.shownAt ?? null,
          body: (document.body?.innerText ?? "").slice(0, 120).replace(/\s+/g, " "),
        })),
        new Promise((_, rej) => setTimeout(() => rej(new Error("page did not answer within 2 s")), 2000)),
      ]);
      seen = `h1=${JSON.stringify(info.h1)} shownAt=${info.shownAt} body=${JSON.stringify(info.body)}`;
    } catch (evalErr) {
      seen = evalErr.message;
    }
    const extra = errors.length ? ` errors=${JSON.stringify(errors)}` : "";
    throw new Error(`${address}: ${e.message.split("\n")[0]} (${seen}${extra})`);
  }
}

// checkResponsive verifies the page keeps answering within 2 s after its heading is shown.
async function checkResponsive(page, address, slower) {
  const limit = maxPostShownGap * slower;
  await page.waitForTimeout(2500);
  let info;
  try {
    info = await Promise.race([
      page.evaluate(() => {
        window.__stopTicks = true;
        const shown = window.shownAt ?? 0;
        const end = Math.min(performance.now(), shown + 2500);
        const maxGap = (arr) => {
          let best = 0, prev = shown;
          for (const t of arr) {
            if (t >= shown && t <= end) {
              best = Math.max(best, t - prev);
              prev = t;
            }
          }
          if (end > prev) best = Math.max(best, end - prev);
          return Math.round(best);
        };
        return {
          shown: Math.round(shown),
          h1: document.querySelector("h1")?.textContent ?? "",
          rafGap: maxGap(window.__rafTicks ?? []),
          timerGap: maxGap(window.__timerTicks ?? []),
        };
      }),
      new Promise((_, rej) => setTimeout(() => rej(new Error(`page did not answer within ${limit} ms`)), limit)),
    ]);
  } catch (e) {
    throw new Error(`${address}: ${e.message}`);
  }
  if (info.timerGap > limit || info.rafGap > limit) {
    throw new Error(`${address}: page froze after ${JSON.stringify(info.h1)} was shown (timerGap=${info.timerGap}ms rafGap=${info.rafGap}ms limit=${limit}ms)`);
  }
}

// start opens the app in a new browser and says when the program was compiled and when a heading was there.
async function start(profile, address, slower, after) {
  const context = await chromium.launchPersistentContext(profile, { channel: "chromium", viewport: { width: 1280, height: 900 } });
  const errors = [];
  try {
    const page = context.pages()[0] ?? await context.newPage();
    page.on("pageerror", (err) => errors.push(`pageerror: ${err.message}`));
    page.on("console", (msg) => {
      if (msg.type() === "error" || msg.text().includes("panic:")) errors.push(`${msg.type()}: ${msg.text()}`);
    });
    if (slower > 1) await (await context.newCDPSession(page)).send("Emulation.setCPUThrottlingRate", { rate: slower });
    await page.addInitScript(() => {
      window.__rafTicks = [];
      window.__timerTicks = [];
      window.__stopTicks = false;
      const rafLoop = () => {
        if (window.__stopTicks) return;
        if (window.shownAt) window.__rafTicks.push(performance.now());
        requestAnimationFrame(rafLoop);
      };
      requestAnimationFrame(rafLoop);
      const timer = setInterval(() => {
        if (window.__stopTicks) { clearInterval(timer); return; }
        if (window.shownAt) window.__timerTicks.push(performance.now());
      }, 100);
      const real = WebAssembly.instantiateStreaming;
      WebAssembly.instantiateStreaming = (...given) => real.apply(WebAssembly, given).then((made) => { window.compiledAt = performance.now(); return made; });
      new MutationObserver((_, seen) => { if (document.querySelector("h1")) { window.shownAt = performance.now(); seen.disconnect(); } }).observe(document, { childList: true, subtree: true });
    });
    await page.goto(url + address, { timeout: 180000 });
    await waitShown(page, address, slower > 1 ? 180000 : 60000, errors);
    await checkResponsive(page, address, slower);
    await after?.(page);
    return await page.evaluate(() => ({ compiled: window.compiledAt, shown: window.shownAt, heading: document.querySelector("h1").textContent }));
  } finally {
    await context.close();
  }
}

const size = (path) => statSync(path).isDirectory() ? readdirSync(path).reduce((all, name) => all + size(join(path, name)), 0) : statSync(path).size;
const megabytes = (...parts) => existsSync(join(...parts)) ? (size(join(...parts)) / 1e6).toFixed(0) : 0;
const kept = (profile) => `${megabytes(profile, "Default", "Code Cache", "wasm")} MB of compiled program and ${megabytes(profile, "Default", "Service Worker", "CacheStorage")} MB in the store`;
const middle = (numbers) => [...numbers].sort((a, b) => a - b)[Math.floor(numbers.length / 2)];
const seconds = (ms) => (ms / 1000).toFixed(1);
let bad = 0;
for (const way of ["network", "stored"]) {
  const profile = mkdtempSync(join(tmpdir(), "profile-"));
  try {
    down = false; sent = 0;
    const first = await start(profile, "/", 1, async (page) => {
      if (way === "stored") {
        const before = Date.now();
        await page.evaluate(() => navigator.serviceWorker.register("/sw.js?build=measured-1").then(() => navigator.serviceWorker.ready));
        for (let i = 0; !(await page.evaluate(async () => !!(await caches.match("/chosen", { cacheName: "cashflux-web-note" })))); i++) { if (i > 600) throw new Error("the release was not stored"); await page.waitForTimeout(100); }
        console.log(`stored: the release was stored within ${seconds(Date.now() - before)} s, the program was sent ${sent} times`);
        await page.reload();
        await page.waitForFunction(() => window.shownAt || document.querySelector("h1"), null, { timeout: 180000, polling: 200 });
      }
      await page.waitForTimeout(15000);
    });
    console.log(`${way}: first start ${seconds(first.shown)} s, then ${kept(profile)}`);
    down = way === "stored";
    if (down) for (const address of addresses) {
      const { heading } = await start(profile, address, 1);
      console.log(`stored: ${address} starts without a network: ${heading}`);
    }
    for (const slower of [1, 4]) {
      const times = [];
      for (let i = 0; i < starts; i++) times.push(await start(profile, "/", slower));
      console.log(`${way}, ${slower === 1 ? "full speed" : `${slower} times slower`}: compiled after ${seconds(middle(times.map((t) => t.compiled)))} s, heading after ${seconds(middle(times.map((t) => t.shown)))} s (${times.map((t) => seconds(t.shown)).join(", ")})`);
    }
    console.log(`${way}: ${kept(profile)} in the end`);
  } catch (e) {
    bad++;
    console.log(`${way}: ${e.message.split("\n")[0]}`);
  } finally {
    rmSync(profile, { recursive: true, force: true, maxRetries: 5 });
  }
}
server.close();
rmSync(work, { recursive: true, force: true, maxRetries: 5 });
process.exit(bad ? 1 : 0);
