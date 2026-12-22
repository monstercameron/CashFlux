// SPDX-License-Identifier: MIT
//
// Opens every page of the menu on a phone, 360 pixels wide. It lists the buttons, folds and fields that
// a finger can miss, because it reaches less than 44 pixels of them. Then it makes the text twice as
// large and lists the words that break in their middle, those that are cut off, and what is wider than
// the window. It saves nothing.
//
//	scripts/port-look.sh tip --script targets.mjs                          on GitHub
//	node tools/webpreview/pages/targets.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when it lists something. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const visit = async (page, address) => {
  await page.goto(url + address, { timeout: 120000 });
  await page.waitForSelector("h1", { timeout: 120000 });
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(1200);
};

// small are the controls a finger can miss. What enlarges a control without being seen counts, and so
// does the label of a field, and the row for the link in its title.
const small = (page) => page.evaluate(() => {
  const found = new Map();
  const controls = "button, summary, input, select, textarea, [role=button], [role=combobox], [role=switch], [role=checkbox], [role=radio], [role=tab], [role=slider], a[href]";
  for (const e of document.querySelectorAll(controls)) {
    if (!e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) || e.closest("[inert]") || e.disabled) continue;
    // A link in a sentence has the height of its line, which WCAG 2.2 allows.
    if (e.matches("a[href]") && getComputedStyle(e).display === "inline") continue;
    e.scrollIntoView({ block: "center", inline: "center" });
    const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (r.width <= 1 || r.height <= 1) continue;
    const mine = (dx, dy) => {
      const hit = document.elementFromPoint(x + dx, y + dy);
      return !!hit && (e.contains(hit) || hit.closest("label")?.control === e || (e.matches('[data-control="title"]') && !!e.closest("[data-row]")?.contains(hit)));
    };
    const reach = (dx, dy) => { let n = 0; while (n < 60 && mine(dx * (n + 1), dy * (n + 1))) n++; return n; };
    const wide = Math.max(Math.round(r.width), reach(-1, 0) + reach(1, 0) + 1), high = Math.max(Math.round(r.height), reach(0, -1) + reach(0, 1) + 1);
    if (wide >= 43 && high >= 43) continue; // half pixels at both edges
    const name = (e.getAttribute("aria-label") || e.innerText || e.labels?.[0]?.innerText || e.name || "").trim().replace(/\s+/g, " ").slice(0, 40);
    const size = `${e.tagName.toLowerCase()} ${wide}x${high}`;
    found.set(size, [...(found.get(size) ?? []), name]);
  }
  scrollTo(0, 0);
  return [...found].map(([size, names]) => `a finger can miss ${names.length} ${size}, such as "${names[0]}"`);
});

// large lists what goes wrong with text at 200 %. A word that is divided with a hyphen is not broken.
const large = (page) => page.evaluate(() => {
  const found = new Set(), wide = document.documentElement.clientWidth;
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) found.add(`the page is ${over} pixels wider than the window`);
  const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT), range = document.createRange();
  for (let text = texts.nextNode(); text; text = texts.nextNode()) {
    const e = text.parentElement;
    if (!text.data.trim() || e.closest("svg, script, style, pre, code, [aria-hidden=true]") || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
    if (e.getBoundingClientRect().width <= 1) continue; // only for screen readers
    const says = e.textContent.trim().replace(/\s+/g, " ").slice(0, 60), style = getComputedStyle(e);
    if (e.scrollWidth > e.clientWidth + 1 && style.overflowX === "hidden" && style.display !== "inline") found.add(`"${says}" is cut off`);
    if (style.hyphens === "auto") continue;
    for (const { 0: word, index } of text.data.matchAll(/[\p{L}\p{N}]{2,30}/gu)) {
      range.setStart(text, index);
      range.setEnd(text, index + word.length);
      const lines = new Set([...range.getClientRects()].filter((r) => r.width > 0).map((r) => Math.round(r.top))).size;
      if (lines > 1) { found.add(`"${word}" breaks in "${says}"`); break; }
    }
  }
  return [...found];
});

const phone = await browser.newContext({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });
const page = await phone.newPage();
page.on("pageerror", (e) => { failed++; console.log("FAIL", new URL(page.url()).pathname, "error:", e.message.slice(0, 200)); });

// A wide window shows the menu with all its pages.
const desk = await browser.newPage({ viewport: { width: 1280, height: 900 } });
await visit(desk, "/");
const pages = await desk.evaluate(() => [...new Set([...document.querySelectorAll("nav a[href^='/']")].map((a) => a.getAttribute("href")))]);
await desk.close();
if (pages.length < 10) { failed++; console.log("FAIL", `the menu has only ${pages.length} pages`); }

for (const address of pages) {
  const list = async (when, does) => {
    const wrong = await does().catch((e) => [String(e).split("\n")[0]]);
    failed += wrong.length;
    console.log(wrong.length ? "FAIL" : "ok  ", address, when);
    for (const what of wrong) console.log("      ", what);
  };
  await list("with a finger", async () => { await visit(page, address); return small(page); });
  await list("with text at 200 %", async () => {
    await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
    await page.waitForTimeout(800);
    return large(page);
  });
  if (dir) await page.screenshot({ path: join(dir, `${address.replace(/[^a-z0-9]+/gi, "") || "home"}-200.png`), fullPage: true }).catch(() => {});
}
await browser.close();
process.exit(failed ? 1 : 0);
