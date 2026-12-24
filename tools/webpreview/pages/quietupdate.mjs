// SPDX-License-Identifier: MIT
//
// Has the real app store itself, take over a new version and go back from a broken one, in a browser (#755).
// worker.mjs tries many more cases with a tiny program. This one shows that the app does its part with a
// window that saves nothing (?start=empty):
//
//	CASHFLUX_E2E=/path/to/e2e node tools/webpreview/pages/quietupdate.mjs
//
// The second version is the same program with another id, and the third one is a program that is complete
// and does nothing.
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { extname, join, resolve } from "node:path";

const { chromium } = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"))("playwright");
const work = mkdtempSync(join(tmpdir(), "quiet-")), ids = ["quiet-test-0001", "quiet-test-0002", "quiet-test-0003"];
const go = (env, ...args) => {
  const { status, stdout, stderr } = spawnSync("go", args, { encoding: "utf8", env: { ...process.env, ...env } });
  if (status !== 0) throw new Error(`go ${args[0]}: ${stderr}`);
  return stdout.trim();
};
const start = Date.now(), say = (text) => console.log(`${((Date.now() - start) / 1000).toFixed(0)} s: ${text}`);

if (process.env.CASHFLUX_QUIET_WASM && existsSync(process.env.CASHFLUX_QUIET_WASM)) {
  writeFileSync(join(work, "0.wasm"), readFileSync(process.env.CASHFLUX_QUIET_WASM));
} else {
  go({ GOOS: "js", GOARCH: "wasm" }, "build", "-p", "2", "-buildvcs=false", "-tags", "preview", "-ldflags", `-s -w -X github.com/monstercameron/CashFlux/internal/buildinfo.BuildID=${ids[0]}`, "-o", join(work, "0.wasm"), "./cmd/cashflux-web");
}
const program = readFileSync(join(work, "0.wasm"));
if (!program.includes(ids[0])) throw new Error("the program does not have its id");
for (let at = program.indexOf(ids[0]); at >= 0; at = program.indexOf(ids[0], at)) program.write(ids[1], at);
writeFileSync(join(work, "1.wasm"), program);
writeFileSync(join(work, "2.wasm"), Buffer.from([0, 97, 115, 109, 1, 0, 0, 0]));
const loader = join(go({}, "env", "GOROOT"), "lib", "wasm", "wasm_exec.js");
const releases = ids.map((id, i) => {
  go({ GOOS: "", GOARCH: "" }, "run", "./tools/webrelease", "-when-closed", "-compress=false", "-wasm", join(work, `${i}.wasm`), "-loader", loader, "-id", id, "-out", join(work, id));
  return join(work, id);
});
say("three releases are built");

const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".html": "text/html; charset=utf-8", ".json": "application/json", ".woff2": "font/woff2", ".svg": "image/svg+xml", ".png": "image/png", ".webmanifest": "application/manifest+json" };
let served = releases[0], down = false;
const server = createServer((asked, answer) => {
  if (down) return asked.socket.destroy();
  let file = join(served, new URL(asked.url, "http://localhost").pathname);
  if (!existsSync(file) || !statSync(file).isFile()) file = join(served, "index.html");
  answer.writeHead(200, { "Content-Type": types[extname(file)], "Cache-Control": "no-cache" }).end(readFileSync(file));
});
await new Promise((done) => server.listen(0, "localhost", done));
const url = `http://localhost:${server.address().port}`;

const context = await chromium.launchPersistentContext(join(work, "profile"), { viewport: { width: 1280, height: 900 } });
context.setDefaultTimeout(60000);
const same = (got, want, what) => { if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); };
async function open(path = "/?start=empty") {
  const page = await context.newPage();
  await page.goto(url + path);
  await page.waitForSelector("h1");
  return page;
}
const build = (page) => page.evaluate("BUILD");
const note = (page, path) => page.evaluate(async (at) => (await (await caches.match(at, { cacheName: "cashflux-web-note" }))?.text()) ?? "", path);
async function until(what, ask) {
  for (const end = Date.now() + 90000; Date.now() < end; await new Promise((done) => setTimeout(done, 250))) if (await ask()) return;
  throw new Error(`in vain: ${what}`);
}
const stored = (page, id) => until(`${id} to be stored`, () => page.evaluate(async (name) => !!(await caches.match("/whole", { cacheName: name })), "cashflux-web-" + id));
const waits = (page, id) => until(`the worker of ${id} to wait`, () => page.evaluate(async (end) => (await navigator.serviceWorker.getRegistration())?.waiting?.scriptURL.endsWith(end), id));

let bad = 0;
try {
  let first = await open();
  await stored(first, ids[0]);
  await until("the first version to be chosen", async () => await note(first, "/chosen") === "cashflux-web-" + ids[0]);
  await first.reload();
  await first.waitForSelector("h1");
  say("ok: the app has stored itself");

  // Another version comes while two windows are open and something is typed in one of them.
  const second = await open("/transactions?start=empty"), field = second.locator("input:visible").first();
  await field.fill("not saved yet");
  let loaded = 0;
  for (const page of [first, second]) page.on("load", () => loaded++);
  served = releases[1];
  const third = await open("/budgets?start=empty"); // it asks for a new version soon after its start
  await stored(third, ids[1]);
  await waits(third, ids[1]);
  await second.waitForTimeout(3000);
  same([loaded, await field.inputValue(), await build(first), await build(second), await build(third)], [0, "not saved yet", ids[0], ids[0], ids[0]], "the open windows");
  for (const page of [first, second, third]) if ((await page.locator("body").innerText()).includes("new version")) throw new Error("a window that saves nothing offers to load itself again");
  await first.close();
  await third.close();
  await second.waitForTimeout(2000);
  same([loaded, await field.inputValue()], [0, "not saved yet"], "the last open window");
  say("ok: open windows stay as they are");

  await second.close();
  await new Promise((done) => setTimeout(done, 1500));
  down = true;
  const both = await Promise.all([open("/budgets?start=empty"), open("/?start=empty")]);
  same([await build(both[0]), await build(both[1])], [ids[1], ids[1]], "the versions of two windows that open together");
  await until("the version before to go", () => both[0].evaluate(async (name) => !(await caches.has(name)), "cashflux-web-" + ids[0]));
  same([await note(both[0], "/chosen"), await note(both[0], "/before")], ["cashflux-web-" + ids[1], ""], "the note");
  say("ok: the new version took over and starts without a network");

  // The third version is complete and cannot start.
  for (const page of both) await page.close();
  down = false;
  served = releases[2];
  first = await open();
  await waits(first, ids[2]);
  await first.close();
  await new Promise((done) => setTimeout(done, 1500));
  down = true;
  for (const i of [0, 1]) {
    const pages = await Promise.all([open("/budgets?start=empty"), open("/?start=empty")]);
    same([await build(pages[0]), await build(pages[1])], [ids[1], ids[1]], "the versions after a broken one came");
    same([await note(pages[0], "/chosen"), await note(pages[0], "/bad")], ["cashflux-web-" + ids[1], "cashflux-web-" + ids[2]], "the note");
    for (const page of pages) await page.close();
  }
  say("ok: a version that cannot start gives way to the one before, and is not tried again");
} catch (e) {
  bad = 1;
  console.log(`FAIL: ${e.message.split("\n").slice(0, 3).join(" ")}`);
}
await context.close();
server.closeAllConnections();
server.close();
rmSync(work, { recursive: true, force: true, maxRetries: 5 });
process.exit(bad);
