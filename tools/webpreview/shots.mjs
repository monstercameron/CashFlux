// SPDX-License-Identifier: MIT
//
// Takes pictures of pages for scripts/port-look.sh and "go run ./tools/webpreview -shots", and looks for
// what is wrong on them. Needs the packages of e2e.
//
//   node tools/webpreview/shots.mjs <url> <dir> [--twice] [--looks 360-light,1280-dark] <address>...
//
// Without --looks it takes all six: 360, 768 and 1280 pixels wide, light and dark.
// With --twice it takes every picture two times and says when they are not the same: then something
// on the page still moves, or the camera moves it.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const words = process.argv.slice(2);
const twice = words.includes("--twice");
if (twice) words.splice(words.indexOf("--twice"), 1);
const only = words.includes("--looks") ? words.splice(words.indexOf("--looks"), 2)[1].split(",") : null;
const [url, dir, ...paths] = words;
mkdirSync(dir, { recursive: true });
const looks = [360, 768, 1280].flatMap((width) => ["light", "dark"].map((colorScheme) => ({ width, colorScheme, viewport: { width, height: width < 600 ? 740 : 900 } })))
  .filter(({ width, colorScheme }) => !only || only.includes(`${width}-${colorScheme}`));
const browser = await chromium.launch();
// Compiling the app takes most of the time. So every address is loaded once and then changes its
// size and colours, and all of them share one context, which keeps the compiled program. Motion is
// on, because something can stay invisible when its entrance goes wrong; the pictures wait for its end.
const context = await browser.newContext({ viewport: looks[0].viewport, colorScheme: looks[0].colorScheme, reducedMotion: "no-preference" });
let failures = 0;
const amount = (n) => `${n || "no"} problem${n === 1 ? "" : "s"}`;
const fail = (where, what) => { failures++; console.log(`${where}: ${what}`); return false; };

// rest waits until nothing moves: no animation runs, the fonts are there, and every box, those of
// drawings included, is in the same place in three looks 300 ms apart. It gives up after five
// seconds and says so.
const rest = (page) => page.evaluate(async () => {
  const places = () => [...document.querySelectorAll("body *")].map((e) => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].map((n) => n.toFixed(1)).join(); }).join(" ");
  const moves = () => document.fonts.status !== "loaded" || document.getAnimations().some((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime !== Infinity);
  let before = "", same = 0;
  for (const end = performance.now() + 5000; same < 2 && performance.now() < end;) {
    await new Promise((done) => setTimeout(() => requestAnimationFrame(done), 300));
    const now = places();
    same = now === before && !moves() ? same + 1 : 0;
    before = now;
  }
  return same >= 2;
});

// grown makes the window as high as the page, for a picture of all of it. The option fullPage is no
// good for that: it makes the page one pixel wide for a moment, and what it then photographs is the
// app laying itself out again. An open drawer stays as high as the screen, with the page behind it.
async function grown(page, { width, height }) {
  if (await page.locator("[role=dialog]:visible").count()) return true;
  let high = height;
  for (let i = 0; i < 3; i++) {
    const all = await page.evaluate(() => document.documentElement.scrollHeight);
    if (all <= high) break;
    high = all;
    await page.setViewportSize({ width, height: high });
    if (!(await rest(page))) return false;
  }
  return true;
}

// unseen are the texts that have a place on the page but no ink, because they or something around
// them stayed at opacity 0. widgets.Alert can do that: monstercameron/GoWebFrameWerks#238. What is
// hidden from screen readers as well is meant to be, such as the words of a swipe before it begins.
const unseen = (page) => page.evaluate(() => {
  const clear = (e) => getComputedStyle(e).opacity === "0";
  const found = new Set();
  for (const e of document.querySelectorAll("body *")) {
    const { width, height } = e.getBoundingClientRect();
    const speaks = [...e.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.data.trim());
    if (!speaks || width <= 1 || height <= 1 || e.closest("[aria-hidden=true]") || !e.checkVisibility({ visibilityProperty: true })) continue;
    let outer = null;
    for (let at = e; at; at = at.parentElement) if (clear(at)) outer = at;
    if (outer) found.add(outer);
  }
  return [...found].map((e) => `${e.closest("[role=alert]") ? "alert" : e.closest("[role=status]") ? "status" : e.tagName.toLowerCase()}: ${e.textContent.trim().replace(/\s+/g, " ").slice(0, 160)}`);
});

for (const path of paths) {
  const address = path.replace(/^\//, "").replace(/[^a-z0-9]+/gi, "-") || "home";
  const page = await context.newPage(), before = failures;
  let name = `${address}-${looks[0].width}-${looks[0].colorScheme}`;
  page.on("console", (m) => { if (m.type() === "error") fail(name, m.text()); });
  page.on("pageerror", (e) => fail(name, e.message));
  // What one address keeps in the browser is not there for the next. The compiled program stays.
  const devtools = await context.newCDPSession(page);
  await devtools.send("Storage.clearDataForOrigin", { origin: new URL(url).origin, storageTypes: "cookies,file_systems,indexeddb,local_storage,websql" });
  await page.setViewportSize(looks[0].viewport);
  // On a busy computer the app takes long to start. An address that never comes costs only itself.
  const there = await page.goto(url + path, { timeout: 120000 }).then(() => true, (e) => fail(name, `the page did not open: ${e.message.split("\n")[0]}`));
  if (!there) { await page.close(); console.log(`${path}: ${amount(failures - before)}`); continue; }
  await page.waitForSelector("h1", { timeout: 120000 }).catch(() => fail(name, "no heading appeared"));
  await page.evaluate(axe);
  for (const { width, colorScheme, viewport } of looks) {
    name = `${address}-${width}-${colorScheme}`;
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize(viewport);
    await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 10000 }).catch(() => fail(name, "still loading after 10 seconds"));
    if (!(await rest(page))) fail(name, "something still moves or loads after 5 seconds, so the picture can show it on its way");
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (wide > 0) fail(name, `the page is ${wide} pixels wider than the screen`);
    for (const text of await unseen(page)) fail(name, `nobody can see this, its opacity is 0: ${text}`);
    // widgets.Drawer is an <aside role="dialog">: monstercameron/GoWebFrameWidgets#192.
    const { violations } = await page.evaluate(() => window.axe.run({ exclude: ["aside[role=dialog]"] }, { runOnly: ["aria-allowed-role"] })
      .then(async (role) => ({ violations: [...role.violations, ...(await window.axe.run(document, { rules: { "aria-allowed-role": { enabled: false } } })).violations] })));
    for (const v of violations) fail(name, `${v.id}: ${v.help} (${v.nodes.length}) ${v.nodes[0].html.slice(0, 160)}`);
    if (!(await grown(page, viewport))) fail(name, "the page moves when the window is as high as it, so the picture can show it on its way");
    const picture = await page.screenshot({ path: join(dir, name + ".png") });
    if (twice && !picture.equals(await page.screenshot())) fail(name, "two pictures in a row are not the same");
  }
  await page.close();
  console.log(`${path}: ${amount(failures - before)}`);
}
await browser.close();
process.exit(failures ? 1 : 0);
