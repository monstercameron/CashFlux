// SPDX-License-Identifier: MIT
//
// The way to a new version and back with the real app and a household that it saves, in a browser (#755).
//
//	CASHFLUX_E2E=/path/to/e2e node tools/webpreview/pages/savedupdate.mjs
//
// The versions are one program with different ids, and one that is complete and does nothing. What a version
// does that saves in a newer form is not tried here, since there is none.
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { extname, join, resolve } from "node:path";

const { chromium } = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"))("playwright");
const work = mkdtempSync(join(tmpdir(), "saved-")), ids = ["saved-test-0001", "saved-test-0002", "saved-test-0003", "saved-test-0004", "saved-test-0005"];
const go = (env, ...args) => {
  const { status, stdout, stderr } = spawnSync("go", args, { encoding: "utf8", env: { ...process.env, ...env } });
  if (status !== 0) throw new Error(`go ${args[0]}: ${stderr}`);
  return stdout.trim();
};
const start = Date.now(), say = (text) => console.log(`${((Date.now() - start) / 1000).toFixed(0)} s: ${text}`);

if (process.env.CASHFLUX_SAVED_WASM && existsSync(process.env.CASHFLUX_SAVED_WASM)) {
  writeFileSync(join(work, "0.wasm"), readFileSync(process.env.CASHFLUX_SAVED_WASM));
} else {
  go({ GOOS: "js", GOARCH: "wasm" }, "build", "-p", "2", "-buildvcs=false", "-ldflags", `-s -w -X github.com/monstercameron/CashFlux/internal/buildinfo.BuildID=${ids[0]}`, "-o", join(work, "0.wasm"), "./cmd/cashflux-web");
}
const program = readFileSync(join(work, "0.wasm"));
if (!program.includes(ids[0])) throw new Error("the program does not have its id");
for (const i of [1, 3, 4]) {
  const other = Buffer.from(program);
  for (let at = other.indexOf(ids[0]); at >= 0; at = other.indexOf(ids[0], at)) other.write(ids[i], at);
  writeFileSync(join(work, `${i}.wasm`), other);
}
writeFileSync(join(work, "2.wasm"), Buffer.from([0, 97, 115, 109, 1, 0, 0, 0]));
const loader = join(go({}, "env", "GOROOT"), "lib", "wasm", "wasm_exec.js");
const releases = ids.map((id, i) => {
  go({ GOOS: "", GOARCH: "" }, "run", "./tools/webrelease", "-when-closed", "-compress=false", "-wasm", join(work, `${i}.wasm`), "-loader", loader, "-id", id, "-out", join(work, id));
  return join(work, id);
});
say("five releases are built");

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
async function open(path = "/todo") {
  const page = await context.newPage();
  await page.goto(url + path);
  await page.waitForSelector("h1");
  return page;
}
const build = (page) => page.evaluate("BUILD");
const note = (page, path) => page.evaluate(async (at) => (await (await caches.match(at, { cacheName: "cashflux-web-note" }))?.text()) ?? "", path);
async function until(what, ask, limitMs = 90000) {
  for (const end = Date.now() + limitMs; Date.now() < end; await new Promise((done) => setTimeout(done, 250))) if (await ask()) return;
  throw new Error(`in vain: ${what}`);
}
const stored = (page, id) => until(`${id} to be stored`, () => page.evaluate(async (name) => !!(await caches.match("/whole", { cacheName: name })), "cashflux-web-" + id));
const waits = (page, id) => until(`the worker of ${id} to wait`, () => page.evaluate(async (end) => (await navigator.serviceWorker.getRegistration())?.waiting?.scriptURL.endsWith(end), id));

const name = (i) => "cashflux-web-" + ids[i];

// What a person does.
const add = async (page, title) => {
  await page.getByRole("textbox", { name: "Add a to-do" }).fill(title);
  await page.keyboard.press("Enter");
};
const has = (page, title) => until(`the to-do ${title}`, async () => await page.getByText(title, { exact: true }).count() === 1);
const quiet = async (page) => {
  const said = await page.locator("body").innerText();
  for (const trouble of ["not saved", "could not be opened", "in another window", "A newer CashFlux"]) if (said.includes(trouble)) throw new Error(`the app says "${trouble}"`);
};
const saved = (page) => page.waitForTimeout(5000); // it saves a moment after a change
const closeAll = async () => {
  for (const page of context.pages().slice(1)) await page.close(); // the first one is empty and keeps the browser open
  await new Promise((done) => setTimeout(done, 1500));
};

// lies returns what lies in the browser of the household, as it lies there, and breaks it before that if asked to.
const lies = (page, breaks) => page.evaluate((breaks) => new Promise((done, failed) => {
  const asked = indexedDB.open("cashflux-kv");
  asked.onerror = () => failed(asked.error);
  asked.onsuccess = () => {
    const kv = asked.result.transaction("kv", "readwrite").objectStore("kv"), out = {}, names = kv.getAllKeys();
    names.onsuccess = () => {
      for (const name of names.result.filter((n) => n.startsWith("cashflux:dataset") && n !== "cashflux:dataset-owner")) {
        const value = kv.get(name);
        value.onsuccess = () => {
          out[name] = typeof value.result === "string" ? value.result : JSON.stringify(value.result);
          if (!breaks || !value.result) return;
          if (name !== "cashflux:dataset" && name !== "cashflux:dataset:checkpoint-backup") return;
          if (typeof value.result !== "string") return failed(new Error(`${name} is no text`));
          let next = value.result.slice(0, -12) + "AAAAAAAAAAAA";
          if (value.result.trimStart().startsWith("{")) {
            try {
              const env = JSON.parse(value.result);
              if (typeof env.ciphertext === "string" && env.ciphertext.length > 4) {
                env.ciphertext = (env.ciphertext[0] === "A" ? "B" : "A") + env.ciphertext.slice(1);
                next = JSON.stringify(env);
              }
            } catch {
              // Not a JSON envelope; fall back to tail corruption.
            }
          }
          out[name] = next;
          kv.put(out[name], name);
        };
      }
    };
    kv.transaction.oncomplete = () => { asked.result.close(); done(out); };
    kv.transaction.onabort = () => failed(kv.transaction.error);
  };
}), breaks);

// mismatch changes only the generation record, so that the household still opens but may lack something.
const mismatch = (page) => page.evaluate(() => new Promise((done, failed) => {
  const asked = indexedDB.open("cashflux-kv");
  asked.onerror = () => failed(asked.error);
  asked.onsuccess = () => {
    const kv = asked.result.transaction("kv", "readwrite").objectStore("kv");
    kv.put("g-missing", "cashflux:dataset:gen");
    kv.transaction.oncomplete = () => { asked.result.close(); done(); };
    kv.transaction.onabort = () => failed(kv.transaction.error);
  };
}));

const partArg = process.argv.find((a) => a.startsWith("--part="))?.split("=")[1] ?? "all";
const wantPart = (p) => partArg === "all" || partArg === p;
let bad = 0;
try {
  let page;
  if (wantPart("1")) {
    page = await open();
    await add(page, "Water the plants");
    await has(page, "Water the plants");
    await saved(page);
    await stored(page, ids[0]);
    await page.reload();
    await has(page, "Water the plants");
    await quiet(page);
    say("ok: the app saves the household and has stored itself");

    // A new version is there, and the person opens it right after an entry.
    const other = await open("/budgets");
    let loaded = 0;
    other.on("load", () => loaded++);
    served = releases[1];
    await page.reload();
    await has(page, "Water the plants");
    const now = page.getByRole("button", { name: "Open it", exact: true });
    await now.waitFor({ timeout: 90000 });
    await add(page, "Buy stamps");
    await now.click();
    await until("the new version to open", async () => await build(page).catch(() => "") === ids[1]);
    await has(page, "Buy stamps");
    await until("the version before to go", () => page.evaluate(async (old) => !(await caches.has(old)), name(0)));
    await add(page, "Feed the cat"); // saved by the new version, once its start is noted
    await saved(page);
    await quiet(page);
    same([loaded, await build(other)], [0, ids[0]], "the other window");
    say("ok: what was entered a moment before the update is there, and the other window was left alone");
    await closeAll();
  }

  if (wantPart("2")) {
    if (partArg !== "all") {
      served = releases[1];
      page = await open();
      for (const title of ["Water the plants", "Buy stamps", "Feed the cat"]) {
        await add(page, title);
        await has(page, title);
      }
      await saved(page);
      await stored(page, ids[1]);
      await closeAll();
    }
    // The next one cannot start.
    served = releases[2];
    page = await open();
    for (const title of ["Water the plants", "Buy stamps", "Feed the cat"]) await has(page, title);
    await waits(page, ids[2]);
    await saved(page);
    const before = await lies(page);
    await closeAll();
    page = await open();
    same([await build(page), await note(page, "/bad")], [ids[1], name(2)], "the version after a broken one came");
    for (const title of ["Water the plants", "Buy stamps", "Feed the cat"]) await has(page, title);
    same(await lies(page), before, "the household after a broken version");
    await add(page, "Call the bank");
    await saved(page);
    await quiet(page);
    say("ok: the version before opens the household after a broken one, and saves again");
    await closeAll();
  }

  if (wantPart("3")) {
    if (partArg !== "all") {
      served = releases[1];
      page = await open();
      await add(page, "Call the bank");
      await has(page, "Call the bank");
      await saved(page);
      await stored(page, ids[1]);
    } else {
      page = await open();
      await has(page, "Call the bank");
    }
    // Another version comes, and the household still opens but may lack something (a wrong generation).
    served = releases[3];
    await page.reload();
    await has(page, "Call the bank");
    await waits(page, ids[3]);
    await saved(page);
    await closeAll();
    const empty = context.pages()[0];
    await empty.goto(url + "/build.json"); // the worker leaves this one alone, and the app does not run on it
    await mismatch(empty);
    await empty.goto("about:blank");
    await new Promise((done) => setTimeout(done, 1500));
    let versions = [];
    page = await context.newPage();
    page.on("domcontentloaded", async () => versions.push(await build(page).catch(() => "?")));
    await page.goto(url + "/todo");
    await until("the new version to come back and repair the household", async () => await build(page).catch(() => "") === ids[3] && await note(page, "/chosen") === name(3) && await note(page, "/asked") === "" && await note(page, "/before") === "");
    await has(page, "Call the bank");
    await saved(page);
    await quiet(page);
    console.log(`      the versions in turn (may lack): ${versions.join(", ")}`);
    same(versions, [ids[3], ids[1], ids[3]], "the versions that looked at a household that may lack something");
    const repaired = await lies(page);
    if (repaired["cashflux:dataset:gen"] === "g-missing") throw new Error("the household was not repaired after coming back");
    say("ok: the version before looked once when something may be missing, then the new one came back and repaired it");
    await closeAll();
  }

  if (wantPart("4")) {
    if (partArg !== "all") {
      served = releases[3];
      page = await open();
      await add(page, "Call the bank");
      await has(page, "Call the bank");
      await saved(page);
      await stored(page, ids[3]);
    } else {
      page = await open();
      await has(page, "Call the bank");
    }
    // Another version comes, and the household is damaged, so that no version can read it.
    served = releases[4];
    await page.reload();
    await has(page, "Call the bank");
    await waits(page, ids[4]);
    await saved(page);
    await closeAll();
    const empty = context.pages()[0];
    await empty.goto(url + "/build.json"); // the worker leaves this one alone, and the app does not run on it
    const broken = await lies(empty, true);
    if (Object.values(broken).filter(Boolean).length === 0) throw new Error("there is no household to break");
    await empty.goto("about:blank");
    await new Promise((done) => setTimeout(done, 1500));
    const versions = [];
    page = await context.newPage();
    page.on("domcontentloaded", async () => versions.push(await build(page).catch(() => "?")));
    await page.goto(url + "/todo");
    await until("the message about a household that does not open", async () => (await page.locator("body").innerText().catch(() => "")).includes("could not be opened") && await note(page, "/chosen") === name(4) && await note(page, "/asked") === "" && await note(page, "/before") === "", 45000);
    await page.waitForTimeout(8000); // in case it still changes back and forth
    console.log(`      the versions in turn: ${versions.join(", ")}`);
    same(versions, [ids[4], ids[3], ids[4]], "the versions that looked at the damaged household");
    same(await lies(page), broken, "the damaged household");
    await page.reload();
    await until("the message again", async () => (await page.locator("body").innerText()).includes("could not be opened"));
    same([await build(page), versions.length], [ids[4], 4], "the version afterwards");
    say("ok: the version before looked once at a damaged household, the new one shows the ways out, and nothing was written");
  }
} catch (e) {
  bad = 1;
  console.log(`FAIL: ${e.message.split("\n").slice(0, 3).join(" ")}`);
  const p = context.pages().at(-1);
  if (p) {
    console.log(`  url=${p.url()} chosen=${await note(p, "/chosen").catch(() => "?")} asked=${await note(p, "/asked").catch(() => "?")} before=${await note(p, "/before").catch(() => "?")}`);
    console.log(`  body=${JSON.stringify((await p.locator("body").innerText().catch(() => "")).slice(0, 300))}`);
  }
}
await context.close();
server.closeAllConnections();
server.close();
rmSync(work, { recursive: true, force: true, maxRetries: 5 });
process.exit(bad);
