// SPDX-License-Identifier: MIT
//
// Measures every page of the app in one go, as a phone of the middle class would have it: how long a page
// takes to open, how long it takes to answer a finger, the longest time in which nothing reacts, and what
// memory it needs and does not give back. It compares them with tools/webpreview/limits.json. A page with
// limits of its own has them there under "pages". With "fail": false it only says what is over.
//
//	scripts/port-look.sh tip --script all-pages.mjs        on GitHub, as the only script of its run
//
//	node tools/webpreview/pages/all-pages.mjs - <results> /about,/events        some pages, with the app built in app/
//
// A second script beside it makes every time several times longer. Compare only the numbers of one run
// with each other: the runners have different processors. For one page with 50,000 transactions, and for
// where its time goes, see tools/webpreview/speed.mjs, which this builds on. The times are those of the
// app as it was built for this run, and the memory that of tools/webpreview/speed, which can say it.
//
// What the numbers are:
//   open    from the change of the address until nothing moves any more, for the first time in this browser
//   tap     from a finger on one control of the page to the next picture, from the browser's Event Timing: one
//           that opens a drawer where there is one. What leads to another page is not tapped, or not counted
//   pause   the longest task while the page opens
//   holds   what the app needs more while the page is open, after everything it can do without is given back
//   kept    what every further visit leaves behind, after the page is closed
// The thread of the page is four times slower for open, tap and pause. That is no phone: its memory, its
// network and its other processors are those of the runner.
import { appendFileSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { cpus } from "node:os";
import { join, resolve } from "node:path";
import { gzipSync } from "node:zlib";
import { build, middle, serve, shown } from "../speed.mjs";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium, devices } = require("playwright");

const dir = process.argv[3] ?? "all-pages";
mkdirSync(dir, { recursive: true });
const limits = JSON.parse(readFileSync("tools/webpreview/limits.json", "utf8"));
const addresses = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)].map(([, path]) => path.replace("{slug}", "side-hustle"))
  .filter((path) => !process.argv[4] || process.argv[4].split(",").includes(path));
const most = 3, slower = 4, visits = 3;
const began = Date.now(), seconds = () => Math.round((Date.now() - began) / 1000);
// A script gets fifteen minutes. The last part, the memory, has to fit in as well.
const enough = 9 * 60, latest = 13 * 60;
const say = (text) => { console.log(text); appendFileSync(join(dir, "all-pages.txt"), text + "\n"); };

// inPage watches the page from inside.
const inPage = () => {
  const w = window.visit = { start: 0, last: 0, long: [], taps: [] };
  const long = new PerformanceObserver((list) => w.long.push(...list.getEntries()));
  long.observe({ type: "longtask" });
  const taps = new PerformanceObserver((list) => w.taps.push(...list.getEntries()));
  taps.observe({ type: "event", durationThreshold: 16 });
  new MutationObserver(() => { w.last = performance.now(); }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true });
  const begin = () => { Object.assign(w, { start: performance.now(), last: 0, long: [], taps: [] }); };
  w.open = (address) => { begin(); history.pushState({}, "", address); dispatchEvent(new PopStateEvent("popstate", { state: history.state })); };
  // calm answers once nothing has moved for half a second and nothing says that it is busy.
  // A section further down than NearMargin (internal/stopgap/near.go) loads once somebody scrolls to
  // it, so the page is ready although that section still says it is busy.
  w.busy = () => [...document.querySelectorAll('main [aria-busy="true"]')].some((e) => {
    const r = e.getBoundingClientRect();
    return r.bottom > -300 && r.top < innerHeight + 300;
  });
  w.calm = () => {
    w.long.push(...long.takeRecords());
    const mine = w.long.filter((l) => l.startTime + l.duration > w.start), end = Math.max(w.last, ...mine.map((l) => l.startTime + l.duration));
    if (!w.last || performance.now() - end < 500 || w.busy()) return null;
    return { time: end - w.start, pause: Math.max(0, ...mine.map((l) => l.duration)), title: document.querySelector("h1")?.textContent ?? "" };
  };
  // choose finds the control that a person would press first to open something. A plain button is left alone: one
  // of them takes the sample household away, and every page after it is empty and fast.
  w.choose = () => {
    const stays = (e) => !e.href || new URL(e.href).pathname === location.pathname;
    const seen = (e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== "hidden" && !e.disabled && e.getAttribute("aria-disabled") !== "true"; };
    for (const kind of ['a[href*="open="]', "button[aria-haspopup]", "button[aria-expanded]", '[role="tab"]:not([aria-selected="true"])', "summary", 'a[href*="?"]']) {
      const found = [...document.querySelectorAll("main " + kind)].find((e) => stays(e) && seen(e));
      if (!found) continue;
      document.querySelector("[data-measured]")?.removeAttribute("data-measured");
      found.setAttribute("data-measured", "");
      begin();
      return (found.getAttribute("aria-label") || found.textContent).trim().slice(0, 40) || kind;
    }
    return null;
  };
  w.tapped = () => { w.taps.push(...taps.takeRecords()); return Math.max(0, ...w.taps.filter((e) => e.interactionId).map((e) => e.duration)); };
};

const calm = async (page) => (await page.waitForFunction(() => window.visit.calm(), null, { polling: 100, timeout: 60000 })).jsonValue();
// open goes to another page. Nothing moves when the page is there already, so that would never end.
const open = async (page, address) => {
  if (new URL(page.url()).pathname === address) return null;
  await page.evaluate((to) => window.visit.open(to), address);
  return calm(page);
};

// start opens the app in a browser of its own. Nothing is slowed down until it is there.
const start = async (url, errors) => {
  const browser = await chromium.launch();
  const page = await (await browser.newContext({ ...devices["Pixel 7"], reducedMotion: "reduce" })).newPage();
  page.on("pageerror", (e) => errors.push(e.message.split("\n")[0]));
  await page.goto(`${url}/about`, { waitUntil: "commit" });
  await page.waitForSelector("h1", { timeout: 120000 });
  await page.evaluate(inPage);
  await page.waitForTimeout(1500);
  return { browser, page };
};

const rows = [], held = [], errors = [];
let version = "", taken = "", rounds = 0, failed = 0;

// round opens every page once and taps on it. Each round begins at another page, so that no page is
// always the first to read something that the others find ready.
const round = async (url, number) => {
  const { browser, page } = await start(url, errors);
  version = browser.version();
  try {
    await (await page.context().newCDPSession(page)).send("Emulation.setCPUThrottlingRate", { rate: slower });
    const from = Math.floor(number * addresses.length / most);
    for (const address of [...addresses.slice(from), ...addresses.slice(0, from)]) {
      if (seconds() > latest) return;
      const row = { address, round: number };
      rows.push(row);
      try {
        if (new URL(page.url()).pathname === address) await open(page, "/help");
        Object.assign(row, await open(page, address));
        if (row.title === "This page does not exist") throw "the sample household is gone, so the pages after that are empty";
        row.control = await page.evaluate(() => window.visit.choose());
        if (!row.control) continue;
        await page.locator("[data-measured]").tap({ timeout: 5000 });
        await page.waitForTimeout(700);
        const now = new URL(page.url()).pathname;
        if (now === address) row.tap = await page.evaluate(() => window.visit.tapped());
        else row.control += ` (leads to ${now})`;
        await page.keyboard.press("Escape");
      } catch (e) { row.wrong = String(e).split("\n")[0].slice(0, 160); }
    }
  } finally { await browser.close(); }
};

// memory opens every page several times, with a plain page in between.
const memory = async (url) => {
  const { browser, page } = await start(url, errors);
  try {
    const used = async () => (await page.evaluate(() => window.speedMemory())).used;
    for (const address of addresses) {
      if (seconds() > latest) return;
      const plain = address === "/about" ? "/help" : "/about", row = { address };
      try {
        await open(page, plain);
        const before = await used(), after = [];
        for (let visit = 0; visit < visits; visit++) {
          await open(page, address);
          if (visit === 0) row.holds = await used() - before;
          await open(page, plain);
          after.push(await used());
        }
        row.kept = (after.at(-1) - after[0]) / (visits - 1);
        held.push(row);
      } catch (e) { failed++; say(`memory of ${address}: ${String(e).split("\n")[0]}`); }
    }
    const { processInfo } = await (await browser.newBrowserCDPSession()).send("SystemInfo.getProcessInfo");
    const read = (pid, key) => { try { return Number(new RegExp(key + ":\\s+(\\d+)").exec(readFileSync(`/proc/${pid}/status`, "utf8"))[1]) / 1024; } catch { return 0; } };
    const pids = processInfo.filter((p) => p.type === "renderer").map((p) => p.id);
    taken = `The process of the page took ${Math.max(...pids.map((p) => read(p, "VmHWM"))).toFixed(0)} MB at most and ${Math.max(...pids.map((p) => read(p, "VmRSS"))).toFixed(0)} MB after all visits. The most comes from the browser compiling the program, so it is about the same for every page.`;
  } finally { await browser.close(); }
};

const shipped = readFileSync("app/app.wasm");
const size = `The program is ${(shipped.length / 1e6).toFixed(1)} MB, ${(gzipSync(shipped, { level: 6 }).length / 1e6).toFixed(1)} MB with gzip. All pages are in it, so opening a page downloads nothing more.`;
// Times first: they need the machine for themselves.
const real = await serve("app");
while (rounds < most && (rounds === 0 || seconds() < enough * (rounds + 1) / (most + 1))) { await round(real.url, rounds++); say(`${seconds()} s: round ${rounds}`); }
real.stop();
build("speed-app");
say(`${seconds()} s: built, ${(statSync("speed-app/app.wasm").size / 1e6).toFixed(1)} MB with the names of its functions`);
const { url, stop } = await serve("speed-app");
await memory(url);
say(`${seconds()} s: memory`);
stop();

const over = [];
const judge = (address, key, list, digits = 0) => {
  const real = list.filter(Number.isFinite), limit = limits.pages[address]?.[key] ?? limits["every page"][key];
  if (!real.length) return "–";
  const high = limit !== undefined && middle(real) > limit;
  if (high) over.push(`${address}: ${key} ${middle(real).toFixed(digits)}, limit ${limit}`);
  return (high ? "**" : "") + (real.length > 1 ? shown(real, digits) : real[0].toFixed(digits)) + (high ? "**" : "");
};
const table = addresses.map((address) => {
  const mine = rows.filter((r) => r.address === address), of = (key) => mine.map((r) => r[key]), m = held.find((h) => h.address === address);
  const wrong = [...new Set(of("wrong").filter(Boolean))].join("; ");
  if (wrong) failed++;
  return `| ${address} | ${judge(address, "open", of("time"))} | ${judge(address, "pause", of("pause"))} | ${judge(address, "tap", of("tap"))} | ${of("control").find(Boolean) ?? "none"} | ${judge(address, "holds", [m?.holds], 1)} | ${judge(address, "kept", [m?.kept], 2)} |${wrong ? ` ${wrong}` : ""}`;
});
const report = [
  `## All ${addresses.length} pages, ${rounds} rounds: the middle one (least–most)`, "",
  `${process.env.GITHUB_ACTIONS ? "GitHub runner" : "Here"}: ${cpus().length} × ${cpus()[0].model}, Chromium ${version}, a window like a Pixel 7, the page's thread ${slower} times slower, the sample household, without motion. Times in ms, memory in MB.`, "",
  size, taken, "",
  "| Page | Open | Longest pause | Tap | Tapped on | Holds | Kept after each visit |", "|---|---|---|---|---|---|---|", ...table, "",
  over.length ? `${over.length} over a limit${limits.fail ? "" : " (only said, nothing fails)"}:\n${over.map((o) => `- ${o}`).join("\n")}` : "Nothing is over a limit.",
  ...(errors.length ? ["", `Errors of the pages: ${[...new Set(errors)].join(" | ")}`] : []),
].join("\n");
say(report);
writeFileSync(join(dir, "numbers.json"), JSON.stringify({ rows, held, over, errors }, null, 1));
if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, report + "\n");
if (failed || errors.length || (limits.fail && over.length)) process.exitCode = 1;
