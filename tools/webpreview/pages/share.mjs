// SPDX-License-Identifier: MIT
//
// Tests the Web Share Target manifest entry and cmd/cashflux-web/sw.js share handler in Chromium (#484):
// offline intake into cashflux-web-share, 303 redirect to /documents?shared=1, accepted formats
// (pictures, PDF, CSV, TSV, TXT, OFX, QFX, QBO, QIF, XLSX), refusals for unsupported kinds, > 10 MB,
// empty files, and > 10 files, preservation across service-worker updates, and leaving normal requests alone.
//
//	node tools/webpreview/pages/share.mjs
//
// Ends with 1 when something is wrong. Needs the packages of e2e.
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? join(root, "e2e"), "package.json"));
const { chromium } = require("playwright");
const text = (name) => readFileSync(join(root, name), "utf8").replaceAll("\r\n", "\n");
const hash = (raw) => createHash("sha256").update(raw).digest("hex");
const pieces = (raw) => Array.from({ length: Math.ceil(raw.length / (8 << 20)) }, (_, i) => hash(raw.subarray(i * (8 << 20), (i + 1) * (8 << 20))));

function buildApp(v, whenClosed = false) {
  const build = `share-${v}`;
  const page = Buffer.from(`<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="manifest" href="/manifest.webmanifest"></head><body><h1>app ${v}</h1><script>
    navigator.serviceWorker.register("/sw.js?build=${build}").then((r) => { window.reg = r; });
  </script></body></html>`);
  const manifest = Buffer.from(text("cmd/cashflux-web/manifest.webmanifest"));
  const files = new Map([
    ["/index.html", { type: "text/html", body: page }],
    ["/manifest.webmanifest", { type: "application/manifest+json", body: manifest }],
  ]);
  const list = [...files].map(([path, { body }]) => ({ path, pieces: pieces(body) }));
  const empty = `const RELEASE = { build: "", whenClosed: false, files: [] };`;
  const worker = text("cmd/cashflux-web/sw.js");
  if (!worker.includes(empty)) throw new Error("sw.js has no empty release marker");
  files.set("/sw.js", {
    type: "text/javascript",
    body: Buffer.from(worker.replace(empty, `const RELEASE = ${JSON.stringify({ build, whenClosed, files: list })};`)),
  });
  files.set("/device-erase.js", {
    type: "text/javascript",
    body: Buffer.from(text("web/device-erase.js")),
  });
  return { build, files };
}

async function newSite() {
  const site = { served: buildApp(1), down: false, asked: [] };
  const server = createServer((req, res) => {
    if (site.down) return req.socket.destroy();
    const url = new URL(req.url, "http://localhost");
    const pathname = url.pathname === "/" ? "/index.html" : url.pathname;
    site.asked.push(`${req.method} ${pathname}${url.search}`);
    if (pathname.startsWith("/v1/")) return res.writeHead(200, { "Content-Type": "text/plain" }).end("server");
    const file = site.served.files.get(pathname) ?? ((req.headers.accept ?? "").includes("text/html") ? site.served.files.get("/index.html") : null);
    if (!file) return res.writeHead(404).end();
    res.writeHead(200, { "Content-Type": file.type, "Cache-Control": "no-cache" }).end(file.body);
  });
  await new Promise((done) => server.listen(0, "localhost", done));
  return Object.assign(site, {
    url: `http://localhost:${server.address().port}`,
    close: () => { server.closeAllConnections(); server.close(); },
  });
}

const same = (got, want, what) => {
  if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
};

let failures = 0;
const manifestRaw = JSON.parse(text("cmd/cashflux-web/manifest.webmanifest"));
try {
  const st = manifestRaw.share_target;
  same(st?.action, "/documents?share=1", "manifest share_target.action");
  same(st?.method, "POST", "manifest share_target.method");
  same(st?.enctype, "multipart/form-data", "manifest share_target.enctype");
  const accept = st?.params?.files?.[0]?.accept ?? [];
  for (const need of ["image/*", "application/pdf", "text/csv", ".csv", ".tsv", ".txt", ".ofx", ".qfx", ".qbo", ".qif", ".xlsx", ".pdf"]) {
    if (!accept.includes(need)) throw new Error(`manifest share_target.accept missing ${need}`);
  }
  console.log("good: manifest declares share_target for Documents formats");
} catch (e) {
  failures++;
  console.log(`FAILED: manifest check: ${e.message}`);
}

const browser = await chromium.launch();
async function runTest(name, fn) {
  const site = await newSite();
  const context = await browser.newContext();
  const first = await context.newPage();
  let page = first;
  try {
    await first.goto(site.url + "/");
    await first.waitForFunction(async () => {
      const reg = await navigator.serviceWorker.getRegistration();
      return reg?.active?.state === "activated" && !reg.waiting && !reg.installing && Boolean(await caches.match("/chosen", { cacheName: "cashflux-web-note" }));
    }, null, { timeout: 15000 });
    await first.close();
    page = await context.newPage();
    await page.goto(site.url + "/");
    await page.waitForFunction(() => Boolean(navigator.serviceWorker.controller), null, { timeout: 15000 });
    await fn(page, site, context);
    console.log(`good: ${name}`);
  } catch (e) {
    failures++;
    console.log(`FAILED: ${name}: ${e.message.split("\n")[0]}`);
  } finally {
    await context.close();
    site.close();
  }
}

await runTest("shares valid files offline, redirects 303 to /documents?shared=1, sends nothing", async (page, site) => {
  site.down = true;
  site.asked.length = 0;
  const result = await page.evaluate(async () => {
    const fd = new FormData();
    fd.append("file", new File(["Date,Description,Amount\n2026-01-01,Coffee,-4.50\n"], "bank.csv", { type: "text/csv" }));
    fd.append("file", new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47, 13, 10, 26, 10])], "receipt.png", { type: "image/png" }));
    fd.append("file", new File(["%PDF-1.4\n"], "stmt.pdf", { type: "application/pdf" }));
    fd.append("file", new File(["OFXHEADER:100\n"], "acct.ofx", { type: "" }));
    fd.append("file", new File(["!Type:Bank\n^\n"], "acct.qif", { type: "" }));
    fd.append("file", new File(["PK\x03\x04"], "sheet.xlsx", { type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" }));
    const res = await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    const cache = await caches.open("cashflux-web-share");
    const pending = await (await cache.match("/pending.json")).json();
    const first = await (await cache.match("/file-" + pending.files[0].id)).text();
    return { type: res.type, status: res.status, names: pending.files.map((f) => f.name), refused: pending.refused, first };
  });
  same(site.asked, [], "must not touch server when sharing offline");
  same(result.type, "opaqueredirect", "303 redirect from service worker");
  same(result.names, ["bank.csv", "receipt.png", "stmt.pdf", "acct.ofx", "acct.qif", "sheet.xlsx"], "accepted files");
  same(result.refused, [], "no refusals");
  if (!result.first.includes("Coffee")) throw new Error("shared CSV content not preserved");
});

await runTest("refuses unsupported kinds, script-capable types, empty files, >10 MB, and >10 files", async (page) => {
  const result = await page.evaluate(async () => {
    const fd = new FormData();
    fd.append("file", new File(["<html></html>"], "bad.html", { type: "text/html" }));
    fd.append("file", new File(["<svg></svg>"], "bad.svg", { type: "image/svg+xml" }));
    fd.append("file", new File(["MZ"], "app.exe", { type: "application/octet-stream" }));
    fd.append("file", new File([], "empty.csv", { type: "text/csv" }));
    fd.append("file", new File([new Uint8Array(10_000_001)], "huge.pdf", { type: "application/pdf" }));
    for (let i = 1; i <= 11; i++) {
      fd.append("file", new File([`a,${i}\n`], `f${i}.csv`, { type: "text/csv" }));
    }
    await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    const cache = await caches.open("cashflux-web-share");
    const pending = await (await cache.match("/pending.json")).json();
    const keys = (await cache.keys()).map((r) => new URL(r.url).pathname);
    return { count: pending.files.length, refused: pending.refused, keyCount: keys.length };
  });
  same(result.count, 10, "caps accepted files at 10");
  same(result.keyCount, 11, "stores only /pending.json and 10 accepted files");
  same(result.refused.map((r) => [r.code, r.name]), [
    ["kind", "bad.html"],
    ["kind", "bad.svg"],
    ["kind", "app.exe"],
    ["empty", "empty.csv"],
    ["size", "huge.pdf"],
    ["many", "f11.csv"],
  ], "refusals");
});

await runTest("keeps pending shared files across service worker activation", async (page, site, context) => {
  await page.evaluate(async () => {
    const fd = new FormData();
    fd.append("file", new File(["a,b\n1,2\n"], "keep.csv", { type: "text/csv" }));
    await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
  });
  site.served = buildApp(2, true);
  await page.evaluate(() => navigator.serviceWorker.register("/sw.js?build=share-2"));
  await page.waitForFunction(() => window.reg?.waiting);
  await page.close();
  const next = await context.newPage();
  for (let i = 0; i < 40; i++) {
    await next.goto(site.url + "/");
    const active = await next.evaluate(async () => (await navigator.serviceWorker.getRegistration())?.active?.scriptURL ?? "");
    if (active.includes("share-2")) break;
    await next.waitForTimeout(100);
  }
  const pending = await next.evaluate(async () => (await (await caches.open("cashflux-web-share")).match("/pending.json"))?.json());
  same(pending?.files?.map((f) => f.name), ["keep.csv"], "pending share survives activation");
});

await runTest("leaves other POST requests to the server", async (page, site) => {
  site.asked.length = 0;
  const answer = await page.evaluate(async () => (await fetch("/v1/sync", { method: "POST", body: "hi" })).text());
  same(answer, "server", "POST /v1/sync reaches server");
  same(site.asked, ["POST /v1/sync"], "only server POST hit the network");
});

await runTest("prunes files older than 7 days and records expired refusal", async (page) => {
  const result = await page.evaluate(async () => {
    const cache = await caches.open("cashflux-web-share");
    const eightDaysAgo = Date.now() - 8 * 24 * 60 * 60 * 1000;
    await cache.put("/file-old1", new Response("old"));
    await cache.put("/pending.json", new Response(JSON.stringify({
      files: [{ id: "old1", name: "old.csv", mime: "text/csv", size: 3, addedAt: eightDaysAgo }],
      refused: [],
    }), { headers: { "Content-Type": "application/json" } }));
    const fd = new FormData();
    fd.append("file", new File(["a,b\n1,2\n"], "fresh.csv", { type: "text/csv" }));
    await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    const pending = await (await cache.match("/pending.json")).json();
    const oldBlob = await cache.match("/file-old1");
    return { files: pending.files.map((f) => f.name), refused: pending.refused.map((r) => [r.code, r.name]), oldGone: !oldBlob };
  });
  same(result.files, ["fresh.csv"], "keeps fresh file");
  same(result.refused, [["expired", "old.csv"]], "records expired refusal");
  same(result.oldGone, true, "deletes expired blob");
});

await runTest("recovers from damaged pending.json once and stores new share", async (page) => {
  const result = await page.evaluate(async () => {
    const cache = await caches.open("cashflux-web-share");
    await cache.put("/file-orphan", new Response("junk"));
    await cache.put("/pending.json", new Response("{broken json", { headers: { "Content-Type": "application/json" } }));
    const fd = new FormData();
    fd.append("file", new File(["a,b\n1,2\n"], "after.csv", { type: "text/csv" }));
    await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    const pending = await (await cache.match("/pending.json")).json();
    const orphanGone = !(await cache.match("/file-orphan"));
    return { files: pending.files.map((f) => f.name), refused: pending.refused.map((r) => r.code), orphanGone };
  });
  same(result.files, ["after.csv"], "new file saved after corrupt cleanup");
  same(result.refused, ["corrupt"], "corrupt refusal recorded once");
  same(result.orphanGone, true, "orphan file removed");
});

await runTest("caps stored refusals at 20", async (page) => {
  const result = await page.evaluate(async () => {
    const fd = new FormData();
    for (let i = 1; i <= 25; i++) {
      fd.append("file", new File(["x"], `bad${i}.html`, { type: "text/html" }));
    }
    await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    const pending = await (await (await caches.open("cashflux-web-share")).match("/pending.json")).json();
    return { len: pending.refused.length, last: pending.refused[pending.refused.length - 1].name };
  });
  same(result.len, 20, "refusals capped at 20");
  same(result.last, "bad25.html", "keeps newest refusals");
});

await runTest("waits for cashflux:share lock so concurrent share is preserved", async (page) => {
  const result = await page.evaluate(async () => {
    let releaseLock;
    let lockHeld;
    const held = new Promise((r) => { lockHeld = r; });
    const waiter = navigator.locks.request("cashflux:share", async () => {
      lockHeld();
      await new Promise((r) => { releaseLock = r; });
      const cache = await caches.open("cashflux-web-share");
      await cache.put("/file-w1", new Response("1,2\n", { headers: { "Content-Type": "text/csv" } }));
      await cache.put("/pending.json", new Response(JSON.stringify({
        files: [{ id: "w1", name: "first.csv", mime: "text/csv", size: 4, addedAt: Date.now() }],
        refused: [],
      }), { headers: { "Content-Type": "application/json" } }));
    });
    await held;
    const fd = new FormData();
    fd.append("file", new File(["3,4\n"], "second.csv", { type: "text/csv" }));
    const shareReq = fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    await new Promise((r) => setTimeout(r, 100));
    releaseLock();
    await Promise.all([waiter, shareReq]);
    const pending = await (await (await caches.open("cashflux-web-share")).match("/pending.json")).json();
    return pending.files.map((f) => f.name);
  });
  same(result, ["first.csv", "second.csv"], "both concurrent shares kept");
});

await runTest("device-erase.js removes cashflux-web-share", async (page, site) => {
  await page.addScriptTag({ url: site.url + "/device-erase.js" });
  const result = await page.evaluate(async () => {
    const fd = new FormData();
    fd.append("file", new File(["a,b\n1,2\n"], "erase-me.csv", { type: "text/csv" }));
    await fetch("/documents?share=1", { method: "POST", body: fd, redirect: "manual" });
    const hadBefore = await caches.has("cashflux-web-share");
    await window.CashFluxDeviceErase.erase(window);
    const hasAfter = await caches.has("cashflux-web-share");
    return { hadBefore, hasAfter };
  });
  same(result, { hadBefore: true, hasAfter: false }, "erase removes share cache");
});

await browser.close();
process.exit(failures ? 1 : 0);
