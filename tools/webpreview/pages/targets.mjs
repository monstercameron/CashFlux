// SPDX-License-Identifier: MIT
//
// Opens every page of the menu on a phone, 360 pixels wide. It lists the buttons, folds and fields that
// a finger can miss, because it reaches less than 44 pixels of them. Then it makes the text twice as
// large and lists the words that break in their middle, those that are cut off, and what is wider than
// the window. Last it opens a drawer and a question while a message with Undo is there, and lists the
// buttons that the message covers. It saves nothing.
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
    if (x < 0 || y < 0 || x > innerWidth || y > innerHeight) continue; // comes into view for the keyboard only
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
// Each address has a page of its own: a picture of a whole page ends the touch emulation of that page, and
// what is only larger for a finger would then look too small everywhere else.
const fresh = async () => {
  const page = await phone.newPage();
  page.on("pageerror", (e) => { failed++; console.log("FAIL", new URL(page.url()).pathname, "error:", e.message.slice(0, 200)); });
  return page;
};

// A wide window shows the menu with all its pages.
const desk = await browser.newPage({ viewport: { width: 1280, height: 900 } });
await visit(desk, "/");
const pages = await desk.evaluate(() => [...new Set([...document.querySelectorAll("nav a[href^='/']")].map((a) => a.getAttribute("href")))]);
if (!pages.includes("/notifications")) pages.push("/notifications");
await desk.close();
if (pages.length < 10) { failed++; console.log("FAIL", `the menu has only ${pages.length} pages`); }
// Pages reached outside the menu and debt views that share /debt.
for (const path of ["/setup", "/admin", "/duplicates", "/plans", "/debt?view=loans", "/debt?view=credit"]) {
  if (!pages.includes(path)) pages.push(path);
}

const each = async (address) => {
  const page = await fresh(), said = [];
  const list = async (when, does) => {
    const wrong = await does().catch((e) => [String(e).split("\n")[0]]);
    failed += wrong.length;
    said.push(`${wrong.length ? "FAIL" : "ok  "} ${address} ${when}`, ...wrong.map((what) => `       ${what}`));
  };
  await list("with a finger", async () => {
    await visit(page, address);
    if (!(await page.evaluate(() => matchMedia("(pointer: coarse)").matches))) return ["the browser does not act like a phone"];
    return small(page);
  });
  await list("with text at 200 %", async () => {
    await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
    await page.waitForTimeout(800);
    return large(page);
  });
  if (dir) await page.screenshot({ path: join(dir, `${address.replace(/[^a-z0-9]+/gi, "") || "home"}-200.png`), fullPage: true }).catch(() => {});
  await page.close();
  console.log(said.join("\n"));
};
const waiting = [...pages];
await Promise.all([1, 2, 3].map(async () => { while (waiting.length) await each(waiting.shift()); }));

const page = await fresh();

// covered lists the buttons of what lies on top that a message covers, each scrolled to where it can be
// pressed. Undo itself has to be in the window, with nothing over it.
const covered = (page, top) => page.evaluate(async (top) => {
  const found = [], open = [...document.querySelectorAll(top)].filter((e) => e.checkVisibility()).at(-1);
  const message = document.querySelector("[data-toast-width] [data-tone]");
  if (!open || !message) return [open ? "there is no message" : `there is no ${top}`];
  const pressed = (e) => {
    const r = e.getBoundingClientRect(), hit = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
    return !!hit && (e.contains(hit) || hit.contains(e));
  };
  for (const e of open.querySelectorAll("button, a[href], input")) {
    e.scrollIntoView({ block: "end" });
    await new Promise((done) => requestAnimationFrame(done));
    const r = e.getBoundingClientRect(), m = message.getBoundingClientRect();
    const over = r.left < m.right && m.left < r.right && r.top < m.bottom - 1 && m.top < r.bottom - 1;
    if (over || !pressed(e)) found.push(`"${(e.getAttribute("aria-label") || e.innerText || e.labels?.[0]?.innerText || e.id).trim()}" is covered`);
  }
  for (const e of message.querySelectorAll("button")) if (!pressed(e)) found.push(`"${e.innerText.trim() || e.getAttribute("aria-label")}" of the message cannot be pressed`);
  return found;
}, top);

for (const size of ["100%", "200%"]) {
  const large = async () => { await page.evaluate((size) => { document.documentElement.style.fontSize = size; }, size); await page.waitForTimeout(800); };
  const list = async (what, does) => {
    const wrong = await does().catch((e) => [String(e).split("\n")[0]]);
    failed += wrong.length;
    console.log(wrong.length ? "FAIL" : "ok  ", "a message over", what, "with text at", size);
    for (const each of wrong) console.log("      ", each);
    if (dir) await page.screenshot({ path: join(dir, `message-${what.replace(/ /g, "-")}-${size.slice(0, -1)}.png`) }).catch(() => {});
  };
  await list("a drawer", async () => {
    await visit(page, "/specimen?view=message");
    await large();
    await page.locator("#say").tap();
    // With large text the message lies over the button on this short page. Only the drawer matters here.
    await page.locator("#open").evaluate((e) => e.click());
    await page.waitForTimeout(800);
    return covered(page, '[role="dialog"][data-side]');
  });
  await list("a question", async () => {
    await page.locator("#record-delete").tap();
    await page.waitForTimeout(800);
    return covered(page, '[role="alertdialog"]');
  });
  await list("a dock", async () => {
    await visit(page, "/specimen?view=dock");
    await large();
    await page.locator("[data-dock] button").tap();
    await page.waitForTimeout(800);
    return covered(page, "[data-dock]");
  });
}

// The keyboard reaches Undo after the last button of an open drawer, its time stands still meanwhile, and
// Escape still closes the drawer.
for (const width of [360, 1280]) {
  const keys = await browser.newPage({ viewport: { width, height: 740 }, reducedMotion: "reduce" });
  const wrong = [], where = () => keys.evaluate(() => {
    const e = document.activeElement;
    return { id: e.id, says: e.innerText?.trim(), in: e.closest("[data-toast-width]") ? "message" : e.closest('[role="dialog"]') ? "drawer" : "page" };
  });
  const expect = async (what, is) => { const at = await where(); if (!is(at)) wrong.push(`${what}: the focus is on ${JSON.stringify(at)}`); };
  const message = () => keys.locator("[data-toast-width] [data-tone]").count();
  try {
    await visit(keys, "/specimen?view=message");
    await keys.locator("#say-short").click();
    await keys.locator("#open").click();
    await keys.mouse.move(1, 1);
    await keys.waitForTimeout(500);
    await expect("a message takes the focus of the drawer away", (at) => at.in === "drawer");
    await keys.locator("#record-close").focus();
    await keys.keyboard.press("Tab");
    await expect("Tab after the last button", (at) => at.in === "message" && at.says === "Undo");
    await keys.waitForTimeout(9000);
    if (!(await message())) wrong.push("the message went away with the focus on it");
    await keys.keyboard.press("Tab");
    await keys.keyboard.press("Tab");
    await expect("Tab after the message", (at) => at.in === "drawer" && at.id !== "record-close");
    await keys.keyboard.press("Shift+Tab");
    await keys.keyboard.press("Shift+Tab");
    await expect("back from the first button", (at) => at.in === "message" && at.says === "Undo");
    await keys.keyboard.press("Shift+Tab");
    await expect("back from the message", (at) => at.id === "record-close");
    await keys.keyboard.press("Tab");
    await keys.keyboard.press("Enter");
    await keys.waitForTimeout(700);
    if (await message()) wrong.push("Undo did not take the message away");
    await expect("after Undo", (at) => at.id === "record-close");
    await keys.locator("#record-save").click();
    await keys.locator("#record-close").focus();
    await keys.keyboard.press("Tab");
    await keys.keyboard.press("Escape");
    await keys.waitForTimeout(700);
    if (await message()) wrong.push("Escape on a focused message did not close it");
    await expect("after Escape on message", (at) => at.id === "record-close");
    if (!(await keys.locator('[role="dialog"][data-side]').count())) wrong.push("Escape on the message also closed the drawer");
    await keys.keyboard.press("Escape");
    await keys.waitForTimeout(700);
    if (await keys.locator('[role="dialog"][data-side]').count()) wrong.push("second Escape did not close the drawer");
  } catch (e) { wrong.push(String(e).split("\n")[0]); }
  failed += wrong.length;
  console.log(wrong.length ? "FAIL" : "ok  ", "Undo with the keyboard, over a drawer at", width);
  for (const each of wrong) console.log("      ", each);
  await keys.close();
}

// Closing a message with × returns focus to where it came from, even with motion switched on (R7-specialist-6-2).
{
  const keys = await browser.newPage({ viewport: { width: 1280, height: 740 }, reducedMotion: "no-preference" });
  const wrong = [], where = () => keys.evaluate(() => {
    const e = document.activeElement;
    return { id: e.id, tag: e.tagName, in: e.closest("[data-toast-width]") ? "message" : e.closest('[role="dialog"]') ? "drawer" : "page" };
  });
  try {
    await visit(keys, "/specimen?view=message");
    await keys.locator("#say").click();
    await keys.locator("#open").focus();
    const dismiss = keys.locator('[data-toast-width] button[data-icon="true"]').last();
    await dismiss.waitFor();
    await dismiss.focus();
    await keys.keyboard.press("Enter");
    await keys.waitForTimeout(700);
    const at = await where();
    if (at.id !== "open") wrong.push(`after × with motion on, focus is ${JSON.stringify(at)} (want #open)`);
  } catch (e) { wrong.push(String(e).split("\n")[0]); }
  failed += wrong.length;
  console.log(wrong.length ? "FAIL" : "ok  ", "dismiss message with × returns focus (motion on)");
  for (const each of wrong) console.log("      ", each);
  await keys.close();
}
await browser.close();
process.exit(failed ? 1 : 0);
