// SPDX-License-Identifier: MIT
//
// Tests cmd/cashflux-web/sw.js in a browser: starting without a network, updates, and the way from the
// app before it and back (#755). The worker, the page and web/sw.js are the real ones. The program is a
// few bytes that say which version they are, so all of it takes seconds.
//
//	scripts/port-look.sh tip --script worker.mjs
//	node tools/webpreview/pages/worker.mjs
//
// Ends with 1 when something is wrong. Needs the packages of e2e.
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { createServer } from "node:http";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");
const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? join(root, "e2e"), "package.json"));
const { chromium } = require("playwright");
const text = (name) => readFileSync(join(root, name), "utf8").replaceAll("\r\n", "\n");
const pieces = (raw) => Array.from({ length: Math.ceil(raw.length / (8 << 20)) }, (_, i) => hash(raw.subarray(i * (8 << 20), (i + 1) * (8 << 20))));
const hash = (raw) => createHash("sha256").update(raw).digest("hex");

// ---- Versions. Each is a map from an address to {type, body}.

// program is a module whose only content is the number "v".
const program = (v) => Buffer.from([0, 97, 115, 109, 1, 0, 0, 0, 6, 6, 1, 127, 0, 65, v, 11, 7, 5, 1, 1, 118, 3, 0]);

// loader stands for wasm_exec.js and for what the app does about versions. It shows which loader and
// which program a window runs.
const loader = (v) => `class Go {
  importObject = {};
  run(instance) {
    hasStarted();
    document.getElementById("app").innerHTML = "<h1>new " + ${v} + "/" + instance.exports.v.value + "</h1><input>";
    fetch("/build.json", { cache: "no-store" }).then((r) => r.json()).then(({ buildId }) => { window.served = buildId; return navigator.serviceWorker.register("/sw.js?build=" + buildId); }).then((r) => { window.registration = r; }, () => {});
  }
}
async function agree() {
  const store = "cashflux-web-" + served;
  if (await caches.match("/whole", { cacheName: store })) {
    const note = await caches.open("cashflux-web-note"), now = await note.match("/chosen");
    if (now && !(await note.match("/before"))) await note.put("/before", now);
    await note.put("/chosen", new Response(store));
  } else registration.waiting.postMessage({ type: "SKIP_WAITING" });
  for (;;) {
    const chosen = await (await caches.match("/chosen", { cacheName: "cashflux-web-note" }))?.text();
    if (chosen === store || !(await caches.has("cashflux-web-note"))) break;
    await new Promise((done) => setTimeout(done, 20));
  }
  location.reload();
}`;

// starts is false for a version that is complete and cannot start, and a number for one that takes so long.
// It is "damaged" or "newer" for one that says so about the household.
function newApp(v, whenClosed = false, starts = true) {
  const build = `new-${v}`, wasm = program(v), js = Buffer.from(!starts ? `class Go { importObject = {}; async run() {} } // ${v}`
    : starts === true ? loader(v) : typeof starts === "string"
    ? loader(v).replace("run(instance) {", `async run(instance) {\n    if (await canAsk(${starts === "damaged"})) return new Promise(() => {});`)
    : loader(v).replace("run(instance) {", `async run(instance) {\n    await new Promise((done) => setTimeout(done, ${starts}));`));
  const wasmPath = `/app.${hash(wasm).slice(0, 16)}.wasm`, jsPath = `/wasm_exec.${hash(js).slice(0, 16)}.js`;
  const page = Buffer.from(text("cmd/cashflux-web/index.html").replace("/app.wasm", wasmPath).replace("/wasm_exec.js", jsPath).replace('const BUILD = "";', `const BUILD = "${build}";`));
  const files = new Map([["/index.html", { type: "text/html", body: page }], [jsPath, { type: "text/javascript", body: js }], [wasmPath, { type: "application/wasm", body: wasm }], ["/fonts/ledger/besley-latin.woff2", { type: "font/woff2", body: Buffer.from("font") }], ["/signed-in.html", { type: "text/html", body: Buffer.from(text("web/signed-in.html")) }], [`/fonts/only-${v}.woff2`, { type: "font/woff2", body: Buffer.from("font") }]]);
  const list = [...files].map(([path, { body }]) => ({ path, pieces: pieces(body) }));
  const empty = `const RELEASE = { build: "", whenClosed: false, files: [] };`, worker = text("cmd/cashflux-web/sw.js");
  if (!worker.includes(empty)) throw new Error("sw.js has no empty release");
  files.set("/sw.js", { type: "text/javascript", body: worker.replace(empty, `const RELEASE = ${JSON.stringify({ build, whenClosed, files: list })};`) });
  files.set("/build.json", { type: "application/json", body: JSON.stringify({ buildId: build, schema: 3 }) });
  return { name: `new ${v}/${v}`, build, files, wasmPath, own: `/fonts/only-${v}.woff2` };
}

// oldApp has the worker of the app before this one and a page that treats it as web/index.html and
// internal/app/swupdate.go do.
function oldApp(v) {
  const build = `old-${v}`, worker = text("web/sw.js");
  const page = `<!doctype html><h1>old ${v}</h1><script>
    let wanted = false;
    navigator.serviceWorker.addEventListener("controllerchange", () => { if (wanted) location.reload(); });
    fetch("./build.json", { cache: "no-store" }).then((r) => r.json()).then(({ buildId }) => navigator.serviceWorker.register("./sw.js?build=" + buildId, { updateViaCache: "none" })).then((r) => { window.registration = r; }, () => {});
    function agree() { wanted = true; registration.waiting.postMessage({ type: "SKIP_WAITING" }); }
  </script>`;
  const files = new Map([["/index.html", { type: "text/html", body: page }], ["/erase-device.html", { type: "text/html", body: "erase" }]]);
  const names = worker.slice(worker.indexOf("CORE_REQUIRED"), worker.indexOf("const CORE_ALL")).matchAll(/"\.\/([^"]+)"/g);
  for (const [, name] of names) if (!files.has("/" + name)) files.set("/" + name, { type: "application/octet-stream", body: "x" });
  files.set("/sw.js", { type: "text/javascript", body: worker });
  files.set("/build.json", { type: "application/json", body: JSON.stringify({ buildId: build, schema: 2 }) });
  return { name: `old ${v}`, build, files };
}

// ---- A server that can be moved to another version, break a file and go away.
async function newSite() {
  const site = { served: null, down: false, broken: null, asked: [] };
  const server = createServer((request, answer) => {
    if (site.down) return request.socket.destroy();
    const pathname = new URL(request.url, "http://localhost").pathname.replace(/^\/$/, "/index.html");
    site.asked.push(`${request.method} ${pathname}`);
    if (pathname.startsWith("/v1/") || request.method !== "GET") return answer.writeHead(200, { "Content-Type": "text/html" }).end("<h1>server</h1>");
    if (site.broken && pathname === site.broken.path) return site.broken.answer(answer);
    const file = site.served.files.get(pathname) ?? ((request.headers.accept ?? "").includes("text/html") ? site.served.files.get("/index.html") : null);
    if (!file) return answer.writeHead(404).end();
    answer.writeHead(200, { "Content-Type": file.type, "Cache-Control": "no-cache" }).end(file.body);
  });
  await new Promise((done) => server.listen(0, "localhost", done));
  return Object.assign(site, { url: `http://localhost:${server.address().port}`, close: () => { server.closeAllConnections(); server.close(); } });
}

// ---- Tests. Each gets a browser profile and a server of its own, and four run side by side.
const browser = await chromium.launch(), only = process.env.ONLY, tests = [];
let failures = 0;
const test = (name, run) => { if (!only || name.includes(only)) tests.push({ name, run }); };
async function runTest({ name, run }) {
  const site = await newSite(), start = Date.now();
  const context = await browser.newContext();
  context.setDefaultTimeout(8000);
  const windows = {
    context, site,
    async open(path = "/") { const page = await context.newPage(); await page.goto(site.url + path); await page.waitForSelector("h1"); return page; },
  };
  try {
    await run(windows);
    console.log(`good: ${name} (${Date.now() - start} ms)`);
  } catch (e) {
    failures++;
    console.log(`FAILED: ${name}: ${e.message.split("\n").slice(0, 3).join(" ")}`);
  } finally {
    await context.close();
    site.close();
  }
}
const same = (got, want, what) => { if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); };
const runs = (page) => page.locator("h1").textContent();
const shows = (page, version) => page.waitForFunction((name) => document.querySelector("h1")?.textContent === name, version.name).catch(async () => { throw new Error(`the window shows ${await runs(page)}, want ${version.name}`); });
const stores = (page) => page.evaluate(() => caches.keys().then((all) => all.sort()));
// until asks the page again and again. waitForFunction takes the first answer of a promise.
async function until(page, what, ask, given) {
  for (const end = Date.now() + 8000; Date.now() < end; await new Promise((done) => setTimeout(done, 30))) {
    const got = await page.evaluate(ask, given).catch((e) => { if (!/navigation|navigating/.test(e.message)) throw e; }); // it loads itself again just then
    if (got) return got;
  }
  throw new Error(`in vain: ${what}`);
}
const whole = (page, version) => until(page, `${version.name} to be stored`, async (name) => !!(await caches.match("/whole", { cacheName: name })), "cashflux-web-" + version.build);
const waiting = (page) => page.waitForFunction(() => window.registration?.waiting);
// settled waits until the worker of a version is the only one and has cleared up.
const settled = (page, version) => until(page, `the worker of ${version.name} to take over`, async (build) => {
  const r = await navigator.serviceWorker.getRegistration();
  return r?.active?.state === "activated" && r.active.scriptURL.endsWith("build=" + build) && !r.waiting && !r.installing;
}, version.build);
// cleared opens windows until the worker of a version has taken the place of the one before.
async function cleared(w, version) {
  for (const end = Date.now() + 8000; Date.now() < end;) {
    await new Promise((done) => setTimeout(done, 100));
    const page = await w.open();
    if (await page.evaluate(async (build) => { const r = await navigator.serviceWorker.getRegistration(); return r.active?.state === "activated" && r.active.scriptURL.endsWith("=" + build) && !r.waiting; }, version.build)) return page;
    await page.close();
  }
  throw new Error(`the worker of ${version.name} never came`);
}
// opensInTheEnd opens windows until one has the version. The browser starts a waiting worker soon after
// the last window is gone.
async function opensInTheEnd(w, version, path = "/chosen", value = "cashflux-web-" + version.build, chosen = value) {
  let last;
  for (let i = 0; i < 40; i++) {
    await new Promise((done) => setTimeout(done, 100));
    const page = await w.context.newPage();
    await page.goto(w.site.url);
    await page.waitForSelector("h1");
    // A page can load itself again just then.
    last = await runs(page).catch(() => "");
    const settled = last === version.name && await note(page, "/chosen").catch(() => "") === chosen && await note(page, path).catch(() => "") === value;
    await page.close();
    if (settled) return;
  }
  same(last, version.name, "the version after a new start");
}
const failed = (page) => until(page, "the reason", async () => (await caches.match("/failed", { cacheName: "cashflux-web-note" }))?.text());

// installed opens a version for the first time and waits until it could start alone.
async function installed(w, version, path) {
  w.site.served = version;
  const page = await w.open(path);
  if (version.build.startsWith("new")) await whole(page, version);
  await settled(page, version);
  await page.waitForFunction(() => window.registration);
  return page;
}
async function startsAlone(w, version, paths = ["/"]) {
  const was = w.site.down;
  w.site.down = true;
  for (const path of paths) {
    const page = await w.open(path);
    await shows(page, version);
    if (version.own) same(await page.evaluate((own) => fetch(own).then((r) => r.status, () => 0), version.own), 200, "the file that only this version has");
    await page.close();
  }
  w.site.down = was;
}
// updated moves the server on and has a window ask for the new version, as it does now and then.
async function updated(w, page, version) {
  w.site.served = version;
  await page.evaluate((build) => { window.served = build; return navigator.serviceWorker.register("/sw.js?build=" + build).then((r) => { window.registration = r; }); }, version.build);
}

const one = newApp(1), two = newApp(2), three = newApp(3);

test("starts without a network at any address after one visit", async (w) => {
  await installed(w, one);
  await startsAlone(w, one, ["/", "/budgets", "/p/side-hustle", "/accounts?open=1"]);
});

test("stores only its own files and leaves everything else to the server", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  await page.waitForFunction(() => window.registration);
  w.site.asked.length = 0;
  same(await page.evaluate(async () => [await (await fetch("/v1/me")).text(), await (await fetch("/p/x", { method: "POST" })).text(), (await fetch("/nothing")).status]), ["<h1>server</h1>", "<h1>server</h1>", 404], "the answers");
  same(w.site.asked, ["GET /v1/me", "POST /p/x", "GET /nothing"], "what the server was asked");
  const console = await w.context.newPage();
  await console.goto(w.site.url + "/v1/page");
  same(await runs(console), "server", "a page of the server");
  const kept = await page.evaluate(async () => { const out = []; for (const name of await caches.keys()) for (const r of await (await caches.open(name)).keys()) out.push(new URL(r.url).pathname); return out.sort(); });
  same(kept, [...[...one.files.keys()].filter((p) => !["/sw.js", "/build.json"].includes(p)), "/whole", "/chosen"].sort(), "what is stored");
});

test("an update waits for the person, and changes only the window that agreed", async (w) => {
  const first = await installed(w, one), second = await w.open("/budgets");
  await second.fill("input", "not saved yet");
  await updated(w, first, two);
  await waiting(first);
  same([await runs(first), await runs(second)], [one.name, one.name], "the windows before anybody agreed");
  const third = await w.open("/goals");
  await shows(third, one);
  await first.evaluate(() => { agree(); });
  await shows(first, two);
  same([await runs(second), await second.inputValue("input"), await runs(third)], [one.name, "not saved yet", one.name], "the other windows");
  await second.reload();
  await shows(second, two);
  await startsAlone(w, two, ["/", "/budgets"]);
  // The worker of the new version comes when no window is left, and clears up.
  for (const page of [first, second, third]) await page.close();
  const next = await cleared(w, two);
  same(await stores(next), ["cashflux-web-new-2", "cashflux-web-note"], "the stores afterwards");
  await startsAlone(w, two, ["/", "/budgets"]);
});

test("asks also when all windows were closed meanwhile", async (w) => {
  let page = await installed(w, one);
  await page.reload();
  await updated(w, page, two);
  await waiting(page);
  await page.close();
  await startsAlone(w, one);
  page = await w.open();
  await shows(page, one);
  await page.waitForFunction(() => window.registration);
  await page.evaluate(() => { agree(); });
  await shows(page, two);
  await startsAlone(w, two);
});

test("takes over when all windows were closed, where that is allowed", async (w) => {
  const allowed = newApp(4, true), page = await installed(w, one);
  await page.reload();
  await updated(w, page, allowed);
  await waiting(page);
  await page.close();
  // From here on there is no network, so whatever starts comes from the store.
  w.site.down = true;
  await opensInTheEnd(w, allowed);
  await startsAlone(w, allowed, ["/", "/budgets"]);
  same(await stores(await w.open()), ["cashflux-web-new-4", "cashflux-web-note"], "the stores afterwards");
});

test("a version that may take over leaves open windows alone", async (w) => {
  const allowed = newApp(4, true), first = await installed(w, one);
  await first.reload();
  await shows(first, one);
  const second = await w.open("/budgets");
  await second.fill("input", "not saved yet");
  let loaded = 0;
  for (const page of [first, second]) page.on("load", () => loaded++);
  await updated(w, first, allowed);
  await waiting(first);
  await first.waitForTimeout(1500);
  await first.close();
  await second.waitForTimeout(1500);
  same([await runs(second), await second.inputValue("input"), loaded], [one.name, "not saved yet", 0], "the window that stayed open");
  await startsAlone(w, one);
  await second.close();
  await opensInTheEnd(w, allowed);
});

for (const agreed of [false, true]) {
  test(`a version that cannot start gives way to the one before, ${agreed ? "after somebody agreed" : "after all windows were closed"}`, async (w) => {
    const broken = newApp(5, true, false), good = newApp(6, true), page = await installed(w, one);
    await page.reload();
    await shows(page, one);
    const other = agreed ? await w.open("/budgets") : null;
    await other?.fill("input", "not saved yet");
    await updated(w, page, broken);
    await waiting(page);
    if (agreed) {
      await page.evaluate(() => { agree(); });
      await until(page, "the version before to come back", async (bad) => (await (await caches.match("/bad", { cacheName: "cashflux-web-note" }))?.text()) === bad, "cashflux-web-new-5");
      await shows(page, one);
      same([await runs(other), await other.inputValue("input")], [one.name, "not saved yet"], "the other window");
      await other.close();
    }
    await page.close();
    w.site.down = true;
    // The worker of the broken version comes now. Each window has to end up with the version before.
    for (let i = 0; i < 6; i++) {
      await new Promise((done) => setTimeout(done, 200));
      const next = await w.context.newPage();
      await next.goto(w.site.url + "/budgets");
      await shows(next, one);
      await next.close();
    }
    const last = await w.open();
    same(await last.evaluate(async () => { const r = await navigator.serviceWorker.getRegistration(); return [r.active.scriptURL.split("=")[1], await (await caches.match("/bad", { cacheName: "cashflux-web-note" })).text()]; }), ["new-5", "cashflux-web-new-5"], "the worker, and what is marked as broken");
    // The next good version takes over as if nothing had happened.
    w.site.down = false;
    await updated(w, last, good);
    await waiting(last);
    await last.close();
    await opensInTheEnd(w, good);
    await startsAlone(w, good);
  });
}

// tookOver has a version take over with no window open, and does not start it yet.
async function tookOver(w, version) {
  const page = await installed(w, one);
  await page.reload();
  await shows(page, one);
  await updated(w, page, version);
  await waiting(page);
  // A page that the worker leaves to the server can look at the stores without starting any version.
  const look = await w.context.newPage();
  await look.goto(w.site.url + "/v1/page");
  await page.close();
  await look.close();
  for (const end = Date.now() + 8000; Date.now() < end;) {
    await new Promise((done) => setTimeout(done, 200));
    const after = await w.context.newPage();
    await after.goto(w.site.url + "/v1/page");
    if (await note(after, "/chosen") === "cashflux-web-" + version.build) return after;
    await after.close();
  }
  throw new Error(`${version.name} never took over`);
}
const note = (page, path) => page.evaluate(async (at) => (await (await caches.match(at, { cacheName: "cashflux-web-note" }))?.text()) ?? "", path);

for (const starts of [true, false]) {
  test(`two windows that open at the same moment get the same version, when the new one ${starts ? "starts" : "cannot start"}`, async (w) => {
    const next = newApp(5, true, starts);
    await tookOver(w, next);
    w.site.down = true;
    const both = await Promise.all(["/", "/budgets"].map(async (path) => { const page = await w.context.newPage(); await page.goto(w.site.url + path); return page; }));
    for (const page of both) await shows(page, starts ? next : one);
    await both[0].waitForTimeout(500);
    for (const page of both) await shows(page, starts ? next : one);
  });
}

for (const [says, ends] of [[true, "the one before"], ["damaged", "the new one"], ["newer", "the new one"]]) {
  test(`a new version finds the household damaged, and the one before ${says === true ? "can read it" : `says ${says}`}`, async (w) => {
    const old = newApp(5, true, says), next = newApp(6, true, "damaged"), good = newApp(7, true);
    const page = await installed(w, old);
    await page.reload();
    await shows(page, old);
    await updated(w, page, next);
    await waiting(page);
    await page.close();
    w.site.down = true;
    const want = ends === "the new one" ? next : old;
    await opensInTheEnd(w, want, "/bad", says === true ? "cashflux-web-new-6" : "", "cashflux-web-" + want.build);
    // Nothing goes to and fro after that, also when two windows open together.
    for (let i = 0; i < 3; i++) {
      const both = await Promise.all(["/", "/budgets"].map(async (path) => { const each = await w.context.newPage(); await each.goto(w.site.url + path); return each; }));
      for (const each of both) await shows(each, want);
      let loaded = 0;
      for (const each of both) each.on("load", () => loaded++);
      await both[0].waitForTimeout(400);
      same([loaded, await note(both[0], "/asked"), await note(both[0], "/before")], [0, "", ""], "what happens afterwards");
      for (const each of both) await each.close();
    }
    w.site.down = false;
    const last = await w.open();
    await updated(w, last, good);
    await waiting(last);
    await last.close();
    await opensInTheEnd(w, good);
  });
}

test("a slow start is no failure", async (w) => {
  const slow = newApp(5, true, 5000), look = await tookOver(w, slow);
  w.site.down = true;
  const page = await w.context.newPage();
  await page.goto(w.site.url);
  await page.waitForTimeout(2500);
  same([await note(look, "/chosen"), await note(look, "/before"), await note(look, "/bad")], ["cashflux-web-new-5", "cashflux-web-new-1", ""], "the note while it starts");
  await shows(page, slow);
  await until(look, "the version before to go", async () => !(await caches.has("cashflux-web-new-1")));
  same([await note(look, "/chosen"), await note(look, "/before"), await note(look, "/bad")], ["cashflux-web-new-5", "", ""], "the note afterwards");
});

test("a program that does not come without a network is no failure", async (w) => {
  const next = newApp(5, true), look = await tookOver(w, next);
  await look.evaluate(async (path) => (await caches.open("cashflux-web-new-5")).delete(path), next.wasmPath);
  w.site.down = true;
  const page = await w.context.newPage();
  await page.goto(w.site.url);
  await page.waitForFunction(() => document.getElementById("app")?.textContent.startsWith("CashFlux could not start"));
  same([await note(look, "/chosen"), await note(look, "/before"), await note(look, "/bad")], ["cashflux-web-new-5", "cashflux-web-new-1", ""], "the note");
  w.site.down = false;
  await page.reload();
  await shows(page, next);
});

test("a version that comes while another one waits", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  await updated(w, page, two);
  await waiting(page);
  await updated(w, page, three);
  await whole(page, three);
  await page.waitForFunction(() => registration.waiting?.scriptURL.endsWith("new-3"));
  await startsAlone(w, one);
  await page.evaluate(() => { agree(); });
  await shows(page, three);
  await page.close();
  same(await stores(await cleared(w, three)), ["cashflux-web-new-3", "cashflux-web-note"], "the stores afterwards");
});

test("an app that is never closed does not pile up versions", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  for (const next of [two, three, newApp(7), newApp(8)]) {
    await updated(w, page, next);
    await whole(page, next);
    await page.waitForFunction((build) => registration.waiting?.scriptURL.endsWith("=" + build), next.build);
    await page.evaluate(() => { agree(); });
    await shows(page, next);
    await page.waitForFunction(() => window.registration);
  }
  same(await stores(page), ["cashflux-web-new-8", "cashflux-web-note"], "the stores");
  await startsAlone(w, newApp(8));
});

for (const [name, answer] of [
  ["cut off in the middle", (a) => { a.writeHead(200, { "Content-Length": 1000 }); a.write("half"); setTimeout(() => a.destroy(), 50); }],
  ["a page in place of the program", (a) => a.writeHead(200, { "Content-Type": "text/html" }).end("<h1>Sign in</h1>")],
  ["the program of another version", (a) => a.writeHead(200, { "Content-Type": "application/wasm" }).end(program(9))],
  ["an error of the server", (a) => a.writeHead(503).end()],
]) {
  test(`a broken download changes nothing: ${name}`, async (w) => {
    const page = await installed(w, one);
    await page.reload();
    w.site.broken = { path: two.wasmPath, answer };
    await updated(w, page, two);
    same(await failed(page), "other", "the reason");
    same(await stores(page), ["cashflux-web-new-1", "cashflux-web-note"], "the stores");
    await page.reload();
    await shows(page, one);
    await startsAlone(w, one);
    w.site.broken = null;
    await updated(w, page, two);
    await waiting(page);
    same(await page.evaluate(() => caches.match("/failed", { cacheName: "cashflux-web-note" }).then((r) => !!r)), false, "the reason is still there");
    await page.evaluate(() => { agree(); });
    await shows(page, two);
  });
}

test("a program of several pieces is checked to its end", async (w) => {
  const large = newApp(6), font = large.files.get("/fonts/ledger/besley-latin.woff2"), old = JSON.stringify(pieces(font.body));
  font.body = Buffer.alloc((8 << 20) * 2 + 5, 7);
  const worker = large.files.get("/sw.js");
  worker.body = worker.body.replace(old, JSON.stringify(pieces(font.body)));
  const page = await installed(w, one);
  await page.reload();
  const wrong = Buffer.from(font.body);
  wrong[wrong.length - 1] = 8;
  w.site.broken = { path: "/fonts/ledger/besley-latin.woff2", answer: (a) => a.writeHead(200, { "Content-Type": "font/woff2" }).end(wrong) };
  await updated(w, page, large);
  same(await failed(page), "other", "the reason");
  w.site.broken = null;
  await updated(w, page, large);
  await waiting(page);
});

test("a full device changes nothing and is named", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  const large = newApp(5), devtools = await w.context.newCDPSession(page);
  const font = large.files.get("/fonts/ledger/besley-latin.woff2"), old = JSON.stringify(pieces(font.body));
  font.body = Buffer.alloc(4e6, 1);
  large.files.get("/sw.js").body = large.files.get("/sw.js").body.replace(old, JSON.stringify(pieces(font.body)));
  const { usage } = await devtools.send("Storage.getUsageAndQuota", { origin: w.site.url });
  await devtools.send("Storage.overrideQuotaForOrigin", { origin: w.site.url, quotaSize: usage + 1e6 });
  await updated(w, page, large);
  same(await failed(page), "room", "the reason");
  await startsAlone(w, one);
});

test("the window of a sign-in comes back to its own page and tells the app", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  await shows(page, one);
  w.site.down = true;
  const told = await page.evaluate(() => new Promise((done) => {
    new BroadcastChannel("cashflux-sign-in-window").onmessage = (event) => done(event.data);
    setTimeout(() => done("nothing"), 6000);
    window.open("/signed-in.html?for=try-1#oauthCode=code-1");
  }));
  same(told, { for: "try-1", code: "code-1" }, "what the app was told");
});

test("a store that the browser threw away", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  await page.evaluate(async () => { for (const name of await caches.keys()) await caches.delete(name); });
  await page.reload();
  await shows(page, one);
});

test("only the store of the version is gone, and the next version takes its place", async (w) => {
  const page = await installed(w, one);
  await page.reload();
  await shows(page, one); // else its program could be gone, and it would load itself again
  await page.evaluate((build) => caches.delete("cashflux-web-" + build), one.build);
  await updated(w, page, two);
  await waiting(page);
  await page.close();
  // Nothing is chosen any more, so the new one chooses itself once it runs.
  let last;
  for (let i = 0; i < 40 && last !== two.name; i++) { await new Promise((done) => setTimeout(done, 100)); const next = await w.open(); await settled(next, two).catch(() => {}); last = await runs(next).catch(() => ""); await next.close(); }
  await startsAlone(w, two);
});

test("a page whose program is gone loads itself again", async (w) => {
  // The first page comes from the version before, and the server has moved on when it asks for more.
  w.site.served = two;
  w.site.broken = { path: "/index.html", answer: (a) => { w.site.broken = null; a.writeHead(200, { "Content-Type": "text/html" }).end(one.files.get("/index.html").body); } };
  const page = await w.context.newPage();
  await page.goto(w.site.url);
  await shows(page, two);
});

test("from the app before to the new one, with a question", async (w) => {
  const before = oldApp(1), page = await installed(w, before);
  await page.reload();
  await page.evaluate(() => { localStorage.setItem("household", "mine"); return new Promise((done) => { const r = indexedDB.open("household", 1); r.onupgradeneeded = () => r.result.createObjectStore("records").put("mine", "one"); r.onsuccess = () => { r.result.close(); done(); }; }); });
  await updated(w, page, one);
  await waiting(page);
  await startsAlone(w, before);
  await page.evaluate(() => agree());
  await shows(page, one);
  await settled(page, one);
  same(await stores(page), ["cashflux-web-new-1", "cashflux-web-note"], "the stores afterwards");
  same(await page.evaluate(() => new Promise((done) => { const r = indexedDB.open("household", 1); r.onsuccess = () => { const q = r.result.transaction("records").objectStore("records").get("one"); q.onsuccess = () => done([localStorage.getItem("household"), q.result]); }; })), ["mine", "mine"], "the data of the household");
  await startsAlone(w, one, ["/", "/budgets"]);
});

test("from the app before to the new one, after all windows were closed", async (w) => {
  const page = await installed(w, oldApp(1));
  await page.reload();
  await updated(w, page, one);
  await waiting(page);
  await page.close();
  let last;
  for (let i = 0; i < 40 && last !== one.name; i++) { await new Promise((done) => setTimeout(done, 100)); const next = await w.open(); last = await runs(next); await next.close(); }
  same(last, one.name, "the version after a new start");
  await startsAlone(w, one);
});

test("back to the app before", async (w) => {
  const before = oldApp(2), page = await installed(w, one);
  await page.reload();
  await updated(w, page, before);
  await waiting(page);
  await startsAlone(w, one);
  await page.evaluate(() => { agree(); });
  await shows(page, before);
  await settled(page, before);
  same((await stores(page)).filter((name) => name.startsWith("cashflux-web")), [], "our stores afterwards");
  await startsAlone(w, before);
});

await Promise.all(Array.from({ length: 4 }, async () => { while (tests.length) await runTest(tests.shift()); }));
await browser.close();
console.log(failures ? `${failures} FAILED` : "all good");
process.exit(failures ? 1 : 0);
