// SPDX-License-Identifier: MIT
//
// Erasing this device with two windows open in one browser context (#441, #755).
//
//	CASHFLUX_E2E=/path/to/e2e node tools/webpreview/pages/erasedevice.mjs
//
// The second window holds an unsaved change while the first erases the device through Settings
// ("Start over or erase"). Afterwards IndexedDB, localStorage, sessionStorage, Cache Storage, OPFS
// files and service workers hold nothing of the household, the second window has not written anything
// back, and the app starts new after a reload.
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { extname, join, resolve } from "node:path";

const { chromium } = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"))("playwright");
const work = mkdtempSync(join(tmpdir(), "erase-")), id = "erase-test-0001";
const go = (env, ...args) => {
  const { status, stdout, stderr } = spawnSync("go", args, { encoding: "utf8", env: { ...process.env, ...env } });
  if (status !== 0) throw new Error(`go ${args[0]}: ${stderr}`);
  return stdout.trim();
};
const start = Date.now(), say = (text) => console.log(`${((Date.now() - start) / 1000).toFixed(0)} s: ${text}`);

let served = "";
if (process.env.CASHFLUX_ERASE_DIR && existsSync(process.env.CASHFLUX_ERASE_DIR)) {
  served = resolve(process.env.CASHFLUX_ERASE_DIR);
} else {
  const wasm = process.env.CASHFLUX_ERASE_WASM && existsSync(process.env.CASHFLUX_ERASE_WASM)
    ? resolve(process.env.CASHFLUX_ERASE_WASM)
    : join(work, "app.wasm");
  if (wasm === join(work, "app.wasm")) {
    go({ GOOS: "js", GOARCH: "wasm" }, "build", "-p", "2", "-buildvcs=false", "-ldflags", `-s -w -X github.com/monstercameron/CashFlux/internal/buildinfo.BuildID=${id}`, "-o", wasm, "./cmd/cashflux-web");
  }
  const loader = join(go({}, "env", "GOROOT"), "lib", "wasm", "wasm_exec.js");
  served = join(work, id);
  go({ GOOS: "", GOARCH: "" }, "run", "./tools/webrelease", "-when-closed", "-compress=false", "-wasm", wasm, "-loader", loader, "-id", id, "-out", served);
}
say(`serving release from ${served}`);

const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".html": "text/html; charset=utf-8", ".json": "application/json", ".woff2": "font/woff2", ".svg": "image/svg+xml", ".png": "image/png", ".webmanifest": "application/manifest+json" };
const server = createServer((asked, answer) => {
  let file = join(served, new URL(asked.url, "http://localhost").pathname);
  if (!existsSync(file) || !statSync(file).isFile()) file = join(served, "index.html");
  answer.writeHead(200, { "Content-Type": types[extname(file)] ?? "application/octet-stream", "Cache-Control": "no-cache" }).end(readFileSync(file));
});
await new Promise((done) => server.listen(0, "localhost", done));
const url = `http://localhost:${server.address().port}`;

const context = await chromium.launchPersistentContext(join(work, "profile"), { viewport: { width: 1280, height: 900 } });
context.setDefaultTimeout(60000);
const same = (got, want, what) => {
  if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
};
const until = async (what, ask, limitMs = 90000) => {
  for (const end = Date.now() + limitMs; Date.now() < end; await new Promise((done) => setTimeout(done, 250))) {
    if (await ask()) return;
  }
  throw new Error(`timed out waiting for ${what}`);
};
const add = async (page, title) => {
  const box = page.getByRole("textbox", { name: "Add a to-do" });
  await box.fill(title);
  await page.keyboard.press("Enter");
};
const has = (page, title) => until(`to-do "${title}"`, async () => await page.getByText(title, { exact: true }).count() === 1);
const inspectOrigin = (page) => page.evaluate(async () => {
  const dbs = (typeof indexedDB.databases === "function" ? await indexedDB.databases() : []).map((d) => d.name).filter(Boolean);
  const cacheNames = typeof caches?.keys === "function" ? await caches.keys() : [];
  const regs = navigator.serviceWorker
    ? (await navigator.serviceWorker.getRegistrations()).map((r) => r.active?.scriptURL || r.waiting?.scriptURL || r.installing?.scriptURL || "")
    : [];
  const local = {};
  for (let i = 0; i < localStorage.length; i++) {
    const k = localStorage.key(i);
    local[k] = localStorage.getItem(k);
  }
  const session = {};
  for (let i = 0; i < sessionStorage.length; i++) {
    const k = sessionStorage.key(i);
    session[k] = sessionStorage.getItem(k);
  }
  const opfs = [];
  if (navigator.storage?.getDirectory) {
    try {
      const root = await navigator.storage.getDirectory();
      for await (const [name] of root.entries()) opfs.push(name);
    } catch {
      // OPFS unavailable in this context.
    }
  }
  return { dbs, cacheNames, regs, local, session, opfs };
});
const checkClean = (state, label) => {
  const cfDbs = state.dbs.filter((n) => n === "cashflux" || n === "cashflux-kv" || n === "cashflux-sign-in" || n.startsWith("cashflux-kv-v2:") || n.startsWith("cashflux-atrest-keys-v1:") || n.startsWith("cashflux-refresh-v1:") || n.startsWith("cfv2:"));
  const cfCaches = state.cacheNames.filter((n) => n.startsWith("cashflux-"));
  const cfLocal = Object.keys(state.local).filter((k) => k.startsWith("cashflux:") || k.startsWith("cashflux.") || k === "cf.artifactSalt" || k === "cf.applockTries");
  const cfSession = Object.keys(state.session).filter((k) => k.startsWith("cashflux:") || k.startsWith("cashflux."));
  const cfOpfs = state.opfs.filter((n) => n.toLowerCase().includes("cashflux"));
  same(cfDbs, [], `${label}: remaining CashFlux databases`);
  same(cfCaches, [], `${label}: remaining CashFlux caches`);
  same(state.regs, [], `${label}: remaining service workers`);
  same(cfLocal, [], `${label}: remaining CashFlux localStorage keys`);
  same(cfSession, [], `${label}: remaining CashFlux sessionStorage keys`);
  same(cfOpfs, [], `${label}: remaining CashFlux OPFS entries`);
  same(state.local["gwfw.mode"], "light", `${label}: foreign gwfw.mode key`);
  same(state.local["unrelated:key"], "keep-me", `${label}: foreign unrelated:key`);
  same(state.local["cf-device-erased-v1"], "1", `${label}: erased flag`);
};

let bad = 0;
try {
  // 1. Tab 1 opens the app, saves a to-do, waits for the worker (if a release), and sets foreign keys.
  const tab1 = await context.newPage();
  let tab1Dialog = false;
  tab1.on("dialog", async (d) => { tab1Dialog = true; await d.dismiss(); });
  await tab1.goto(url + "/todo");
  await tab1.waitForSelector("h1");
  await add(tab1, "Before erase");
  await has(tab1, "Before erase");
  await tab1.waitForTimeout(3000);
  await tab1.evaluate(() => {
    localStorage.setItem("gwfw.mode", "light");
    localStorage.setItem("unrelated:key", "keep-me");
  });
  const activeBuild = await tab1.evaluate("BUILD");
  if (activeBuild) {
    await until(`release ${activeBuild} stored`, () => tab1.evaluate(async (name) => !!(await caches.match("/whole", { cacheName: name })), "cashflux-web-" + activeBuild));
  }
  say("ok: tab 1 saved household and seeded foreign keys");

  // 2. Tab 2 opens the same household and holds an unsaved change and typed draft.
  const tab2 = await context.newPage();
  let dialogSeen = false;
  tab2.on("dialog", async (d) => { dialogSeen = true; await d.dismiss(); });
  await tab2.goto(url + "/todo");
  await has(tab2, "Before erase");
  await add(tab2, "Unsaved entry in tab 2");
  await has(tab2, "Unsaved entry in tab 2");
  await tab2.getByRole("textbox", { name: "Add a to-do" }).fill("Still typing in tab 2");
  say("ok: tab 2 holds an unsaved change and draft");

  // 3. Tab 1 erases the device through Settings -> Start over or erase.
  await tab1.goto(url + "/settings?view=erase");
  const eraseRowBtn = tab1.getByRole("button", { name: "Erase", exact: true });
  await eraseRowBtn.waitFor({ timeout: 30000 });
  say("ok: tab 1 opened settings erase");
  await eraseRowBtn.click();
  const dialog = tab1.getByRole("alertdialog");
  await dialog.waitFor({ timeout: 15000 });
  const labelText = await dialog.locator("label").first().innerText();
  const match = labelText.match(/^Type (.+) to go on$/);
  if (!match) throw new Error(`unexpected confirm label: ${labelText}`);
  await dialog.getByRole("textbox").fill(match[1]);
  await dialog.getByRole("button", { name: "Erase this device", exact: true }).click();
  say(`ok: tab 1 confirmed erase for "${match[1]}"`);

  // 4. Both tabs leave for erase-device.html and finish cleanly.
  await tab1.waitForURL((u) => u.pathname.endsWith("/erase-device.html"), { timeout: 25000 });
  say(`ok: tab 1 at ${tab1.url()}`);
  await tab2.waitForURL((u) => u.pathname.endsWith("/erase-device.html") && u.hash === "#wait", { timeout: 15000 });
  say(`ok: tab 2 at ${tab2.url()}`);
  await until("tab 1 finishes erasing", async () => (await tab1.locator("#title").innerText().catch(() => "")) === "This device has been erased", 15000);
  await until("tab 2 sees erasure finished", async () => (await tab2.locator("#title").innerText().catch(() => "")) === "This device has been erased", 15000);
  if (tab1Dialog) throw new Error("beforeunload dialog blocked tab 1 from leaving during erase");
  if (dialogSeen) throw new Error("beforeunload dialog blocked tab 2 from leaving during erase");
  say("ok: both tabs completed erasure cleanly");

  // 5. Verify nothing remains immediately, and nothing is written back after waiting.
  checkClean(await inspectOrigin(tab1), "right after erase");
  await tab2.waitForTimeout(2000);
  checkClean(await inspectOrigin(tab1), "after waiting for tab 2");
  say("ok: storage, caches, OPFS, sessionStorage and workers are clean; tab 2 wrote nothing back");

  // 6. Close tab 2, open CashFlux again, and verify it starts new without old or demo data.
  await tab2.close();
  await tab1.getByRole("link", { name: "Open CashFlux", exact: true }).click();
  await tab1.waitForSelector("h1");
  await tab1.waitForTimeout(2000); // let dashboard.visit save before leaving Home
  await tab1.goto(url + "/todo");
  await tab1.waitForSelector("h1");
  await tab1.waitForTimeout(1000);
  const body = await tab1.locator("body").innerText();
  for (const oldText of ["Before erase", "Unsaved entry in tab 2", "could not be opened", "not saved"]) {
    if (body.includes(oldText)) throw new Error(`fresh start still shows "${oldText}"`);
  }
  await tab1.goto(url + "/accounts");
  await tab1.waitForSelector("h1");
  const accountsBody = await tab1.locator("body").innerText();
  for (const demo of ["Checking", "Emergency Fund", "Sapphire"]) {
    if (accountsBody.includes(demo)) throw new Error(`fresh start seeded demo account "${demo}"`);
  }
  say("ok: app starts new after reload without old or demo data");
} catch (e) {
  bad = 1;
  console.log(`FAIL: ${e.message.split("\n").slice(0, 3).join(" ")}`);
  for (const [i, p] of context.pages().entries()) {
    const title = await Promise.race([p.locator("#title, h1").first().innerText().catch(() => ""), new Promise((r) => setTimeout(() => r("<timeout>"), 2000))]);
    const ls = await Promise.race([p.evaluate(() => ({ erased: localStorage.getItem("cf-device-erased-v1"), marker: localStorage.getItem("cashflux:erase-in-progress") })).catch(() => ({})), new Promise((r) => setTimeout(() => r("<timeout>"), 2000))]);
    console.log(`  page[${i}] ${p.url()} title=${JSON.stringify(title)} ls=${JSON.stringify(ls)}`);
  }
}
await context.close();
server.closeAllConnections();
server.close();
rmSync(work, { recursive: true, force: true, maxRetries: 5 });
process.exit(bad);
