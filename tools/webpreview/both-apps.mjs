// SPDX-License-Identifier: MIT
//
// Opens one household with the current app and with the new one, there and back, in one browser and at
// one address, as a person has it after the switch. Both are real builds.
//
//	node tools/webpreview/both-apps.mjs <web folder of the current app> <folder of the new app> <pictures> [<folder of goback>]
//
// The new app has to be built with keepsHousehold. REFUSES=yes says that the new app writes a newer form
// than the current one knows, which then has to refuse it. Then the new app keeps a copy from before, and
// tools/webpreview/goback puts that back for the current app. Ends with 1 when something is wrong. Needs the
// packages of e2e, like shots.mjs.
import { createReadStream, existsSync, mkdirSync, statSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { extname, join, normalize, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [current, next, pictures, goback] = process.argv.slice(2);
const refuses = process.env.REFUSES === "yes";
mkdirSync(pictures, { recursive: true });

// Both lie at one address, so they share what the browser keeps for it. serves is the one that answers.
let serves = current;
const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".mjs": "text/javascript", ".html": "text/html; charset=utf-8", ".woff2": "font/woff2", ".css": "text/css", ".json": "application/json", ".svg": "image/svg+xml" };
const server = createServer((asked, answer) => {
  const path = normalize(decodeURIComponent(new URL(asked.url, "http://localhost").pathname));
  let file = join(serves, path);
  if (!existsSync(file) || !statSync(file).isFile()) {
    if (extname(path)) { answer.writeHead(404).end(); return; }
    file = join(serves, "index.html");
  }
  answer.writeHead(200, { "Content-Type": types[extname(file)] ?? "application/octet-stream", "Content-Length": statSync(file).size, "Cache-Control": "no-store" });
  createReadStream(file).pipe(answer);
});
await new Promise((done) => server.listen(0, "localhost", done));
const url = `http://localhost:${server.address().port}`;

const browser = await chromium.launch();
// The service worker of the current app would answer in place of the server.
const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, serviceWorkers: "block", reducedMotion: "reduce" });
context.setDefaultTimeout(30000);
const errors = [];
// clock moves the day of this page, for what the app does by itself when time has passed.
const open = async (app, path, clock = 0) => {
  serves = app;
  const page = await context.newPage();
  if (clock) await page.addInitScript((ahead) => {
    const Real = Date;
    globalThis.Date = class extends Real {
      constructor(...given) { if (given.length) super(...given); else super(Real.now() + ahead); }
      static now() { return Real.now() + ahead; }
    };
  }, clock);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(url + path, { timeout: 120000 });
  if (app === current) await page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 120000 });
  else await page.locator("h1, h2").first().waitFor({ timeout: 120000 });
  return page;
};

const until = async (what, is) => {
  for (const end = Date.now() + 30000; Date.now() < end;) {
    if (await is().catch(() => false)) return;
    await new Promise((done) => setTimeout(done, 200));
  }
  throw new Error(`waited in vain for ${what}`);
};
const pause = (ms) => new Promise((done) => setTimeout(done, ms));

// What a person does in the current app.
const old = {
  add: async (page, title) => {
    await page.getByTestId("todo-add").click();
    await page.locator("#task-add").fill(title);
    await page.getByTestId("task-add-submit").click();
    await old.has(page, title);
  },
  has: async (page, title) => {
    await page.getByTestId("filter-toolbar-search").fill(title);
    await until(`the current app to show ${title}`, async () => (await page.getByTestId("task-card").filter({ hasText: title }).count()) === 1);
  },
};
// And in the new one.
const now = {
  shows: async (page, title) => (await page.getByText(title, { exact: true }).count()) === 1,
  add: async (page, title) => {
    await page.getByRole("textbox", { name: "Add a to-do" }).fill(title);
    await page.keyboard.press("Enter");
    await until("the new app to say that it was added", async () => (await page.locator("body").innerText()).includes("To-do added"));
  },
  has: async (title) => {
    const page = await open(next, `/todo?q=${encodeURIComponent(title)}`);
    await until(`the new app to show ${title}`, () => now.shows(page, title));
    return page;
  },
  quiet: async (page) => {
    const text = await page.locator("body").innerText();
    for (const trouble of ["are not saved", "is not saved", "could not be opened", "in another window", "A newer CashFlux", "kept on a server"]) {
      if (text.includes(trouble)) throw new Error(`the new app says "${trouble}"`);
    }
  },
};
// What lies in the browser under the names that begin like this, as it lies there.
const lies = (page, prefix) => page.evaluate((prefix) => new Promise((done, failed) => {
  const asked = indexedDB.open("cashflux-kv", 1);
  asked.onerror = () => failed(asked.error);
  asked.onsuccess = () => {
    const kv = asked.result.transaction("kv").objectStore("kv"), out = {};
    const names = kv.getAllKeys();
    names.onsuccess = () => { for (const name of names.result.filter((n) => n.startsWith(prefix))) { const value = kv.get(name); value.onsuccess = () => { out[name] = value.result; }; } };
    kv.transaction.oncomplete = () => { asked.result.close(); done(out); };
    kv.transaction.onabort = () => failed(kv.transaction.error);
  };
}), prefix);
const before = "cashflux:before:", recovery = "cashflux:journal-recovery:";
let kept = "", rescued = 0;

// Both save a moment after a change, and look for other windows every few seconds.
const saved = () => pause(6000);

let failed = 0, count = 0;
// A step that does not apply to this pair of apps is said to be left out, and does not count as good.
const step = async (name, applies, does) => {
  if (!applies) { console.log("left out", name); return; }
  count++;
  try {
    await does();
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 3).join(" "));
  }
  for (const [i, page] of context.pages().entries()) await page.screenshot({ path: join(pictures, `${count}-${i + 1}.png`) }).catch(() => {});
  if (errors.length) console.log("     the console says", errors.splice(0).map((e) => e.split("\n")[0]).join(" | "));
};
const alone = async () => { for (const page of context.pages()) await page.close(); };

await step("the current app keeps a new to-do", true, async () => {
  const page = await open(current, "/todo");
  await old.add(page, "Water the plants");
  await saved();
  await alone();
  await old.has(await open(current, "/todo"), "Water the plants");
  await saved();
  await alone();
});
// Once the new app has saved a newer form, the current one no longer opens the household. So this is the
// one way in which both have it open: the tab of the current app was there before.
await step("a tab of the current app that was open before does not write over the newer form", refuses, async () => {
  const stayed = await open(current, "/todo");
  const page = await open(next, "/todo");
  await now.add(page, "Buy stamps");
  await saved();
  await stayed.bringToFront();
  await old.add(stayed, "Paint the fence").catch(() => {}); // it may not take it any more
  await saved();
  const said = (await stayed.locator("body").innerText()).includes("Another tab saved newer changes");
  const refused = await stayed.locator("#cashflux-quarantine-banner").count();
  kept = JSON.stringify(await lies(page, before));
  await alone();
  for (const title of ["Water the plants", "Buy stamps"]) await now.quiet(await now.has(title));
  await alone();
  if (!said && !refused) throw new Error("nothing is lost, but the current app does not say that it no longer saves");
});
await step("the new app opens that household, adds to it and saves", true, async () => {
  const page = await now.has("Water the plants");
  await now.quiet(page);
  await now.add(page, "Feed the cat");
  await saved();
  await now.quiet(page);
  await alone();
  await now.has("Water the plants");
  await now.quiet(await now.has("Feed the cat"));
  await alone();
});
await step("the current app refuses the newer form", refuses, async () => {
  const page = await open(current, "/todo");
  await page.locator("#cashflux-quarantine-banner").waitFor();
  await saved();
  await alone();
});
await step("the current app opens it with both to-dos, and adds one", !refuses, async () => {
  const page = await open(current, "/todo");
  if (await page.locator("#cashflux-quarantine-banner").count()) throw new Error("it calls the household unreadable");
  await old.has(page, "Water the plants");
  await old.has(page, "Feed the cat");
  await page.getByTestId("filter-toolbar-search").fill("");
  await old.add(page, "Call the bank");
  await saved();
  await alone();
});
await step("the new app opens it again and nothing is lost", true, async () => {
  for (const title of ["Water the plants", "Feed the cat", refuses ? "Buy stamps" : "Call the bank"]) await now.quiet(await now.has(title));
  await saved();
  await alone();
});
await step("a tab of the current app that stayed open does not write over the new app", !refuses, async () => {
  const stayed = await open(current, "/todo");
  const page = await open(next, "/todo");
  await now.add(page, "Buy stamps");
  await saved();
  await stayed.bringToFront();
  await until("the current app to say that it only shows", async () => (await stayed.locator("body").innerText()).includes("Another tab saved newer changes"));
  await saved();
  await alone();
  await now.has("Buy stamps");
  await alone();
});
await step("the new app notices what a tab of the current app saves", !refuses, async () => {
  const stayed = await open(current, "/todo");
  const page = await open(next, "/todo?q=Book%20the%20train");
  await stayed.bringToFront();
  await old.add(stayed, "Book the train");
  await saved();
  await page.bringToFront();
  await until("the new app to follow", () => now.shows(page, "Book the train"));
  await now.quiet(page);
  await alone();
});

// The sample household is paid on the first of every month, and the app books that by itself. These are two
// windows that start at the same moment, in the middle of the month after next.
await step("what came due is booked by itself, once, with two windows open", true, async () => {
  const today = new Date(), then = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth() + 2, 10, 12));
  const month = then.toISOString().slice(0, 7), path = `/transactions?from=${month}-01&to=${month}-28&q=Paycheck`;
  const paid = (page) => page.getByText("Paycheck (net)", { exact: true }).count();
  const page = await open(next, path);
  await saved();
  if (await paid(page)) throw new Error("it is booked before its day");
  await alone();
  const ahead = then.getTime() - Date.now();
  const both = await Promise.all([open(next, path, ahead), open(next, path, ahead)]);
  for (const page of both) await until("the paycheck to be booked", async () => (await paid(page)) > 0);
  await saved();
  for (const page of both) {
    if (await paid(page) !== 1) throw new Error(`a window shows it ${await paid(page)} times`);
    await now.quiet(page);
  }
  await alone();
  const again = await open(next, path, ahead);
  await until("the paycheck to be there", async () => (await paid(again)) > 0);
  await saved();
  if (await paid(again) !== 1) throw new Error(`the next time it is there ${await paid(again)} times`);
  await now.quiet(again);
  await alone();
});

await step("the copy from before the newer form is there, encrypted, and later saves leave it alone", refuses, async () => {
  const page = await open(next, "/todo");
  const copies = await lies(page, before);
  rescued = Object.keys(await lies(page, recovery)).length;
  await alone();
  if (Object.keys(copies).length !== 1) throw new Error(`there are ${Object.keys(copies).length} copies`);
  if (JSON.stringify(copies) !== kept) throw new Error("a later save has changed it");
  if (kept.includes("Water the plants")) throw new Error("it lies there for everybody to read");
});
// The household is the one from before: what the new app added is in a copy that Settings hands out.
await step("after going back the current app opens the household from before and saves again", refuses && goback, async () => {
  const goes = async () => {
    serves = goback;
    const way = await context.newPage();
    await way.goto(url);
    await way.waitForFunction(() => document.title !== "", null, { timeout: 120000 });
    const said = await way.title();
    await alone();
    return said;
  };
  const said = await goes();
  if (said !== "went back") throw new Error(said);
  let page = await open(current, "/todo");
  await old.has(page, "Water the plants");
  await page.getByTestId("filter-toolbar-search").fill("");
  await old.add(page, "Sweep the yard");
  await saved();
  await alone();
  page = await open(current, "/todo");
  await old.has(page, "Water the plants");
  await old.has(page, "Sweep the yard");
  // It shows this banner as long as any copy for recovery is there, whatever became of the household.
  const banner = page.locator("#cashflux-quarantine-banner p");
  if (await banner.count()) console.log("     the current app says", (await banner.allInnerTexts()).join(" "));
  const more = Object.keys(await lies(page, recovery)).length - rescued;
  if (more !== 1) throw new Error(`${more} copies of what the new app saved`);
  await alone();
  // What is deleted stays as an encrypted nothing, so its name does not tell.
  const twice = await goes();
  if (!twice.includes("no household from before")) throw new Error(`a second time: ${twice}`);
});

await browser.close();
server.close();
console.log(failed ? `${failed} of ${count} FAILED` : `all ${count} good`);
process.exit(failed ? 1 : 0);
