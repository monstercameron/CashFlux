// SPDX-License-Identifier: MIT
//
// Imports on a phone of 360 pixels, with a finger: everything to press is at least 44 pixels high, also
// for a finger that misses the middle, and with letters twice as large nothing is cut off sideways.
//
//	scripts/port-look.sh tip --script imports-phone.mjs                          on GitHub
//	node tools/webpreview/pages/imports-phone.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something is wrong. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let page, measures, failed = 0;
const fail = (where, what) => { failed++; console.log("FAIL", where, what); };

const calm = async () => {
  await page.waitForFunction(() => !document.querySelector('main [aria-busy="true"]'));
  await page.waitForTimeout(500);
};
const letters = (size) => page.evaluate((size) => { document.documentElement.style.fontSize = size; }, size);
// small lists what can be pressed and has less than 44 pixels for a finger. A finger counts wherever it
// still reaches the control, so a control may be drawn smaller than it is. Links inside a sentence are free.
const small = () => page.evaluate(() => {
  const root = [...document.querySelectorAll("[role=dialog]")].at(-1) ?? document.querySelector("main");
  const found = [];
  for (const e of root.querySelectorAll("a[href], button, select, summary, input:not([type=file]):not([type=hidden]), textarea, [role=switch]")) {
    if (e.closest("p") || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) || e.disabled) continue;
    e.scrollIntoView({ block: "center" });
    const r = e.getBoundingClientRect();
    if (r.width <= 1 || r.height <= 1) continue;
    const label = e.closest("label") ?? (e.id && document.querySelector(`label[for="${CSS.escape(e.id)}"]`));
    const x = r.x + r.width / 2, middle = r.y + r.height / 2;
    const reaches = (y) => { const at = document.elementFromPoint(x, y); return !!at && (e.contains(at) || at.contains(e) && getComputedStyle(at).cursor === "pointer" || !!label && label.contains(at)); };
    if (!reaches(middle)) continue;
    let up = 0, down = 0;
    while (up < 30 && reaches(middle - up - 1)) up++;
    while (down < 30 && reaches(middle + down + 1)) down++;
    if (up + down + 1 < 43) found.push(`${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") || e.innerText || e.id).trim().slice(0, 40)}" ${up + down + 1} high`);
  }
  window.scrollTo(0, 0);
  return found;
});
// cut lists the texts that reach out of the window, or out of something that hides the rest.
const cut = () => page.evaluate(() => {
  const found = [];
  const root = [...document.querySelectorAll("[role=dialog]")].at(-1) ?? document.querySelector("main");
  for (const e of root.querySelectorAll("*")) {
    if (![...e.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.data.trim()) || !e.checkVisibility({ visibilityProperty: true })) continue;
    const r = e.getBoundingClientRect();
    if (r.width > 1 && (r.right > innerWidth + 1 || r.left < -1)) found.push(`"${e.textContent.trim().slice(0, 40)}" from ${Math.round(r.left)} to ${Math.round(r.right)}`);
  }
  return found;
});
// look measures a state, or takes its pictures. A picture of a whole page can make the browser forget that
// it has a finger, so the two never share a page.
const look = async (name) => {
  await calm();
  if (measures) {
    const finger = await page.evaluate(() => `${matchMedia("(pointer: coarse)").matches} ${getComputedStyle(document.documentElement).fontSize} ${innerWidth}`);
    if (finger !== "true 16px 360") return fail(name, `the browser is no phone any more: ${finger}`);
    for (const what of await small()) fail(name, `is small for a finger: ${what}`);
  } else await page.screenshot({ path: join(dir, `${name}.png`), fullPage: true });
  await letters("200%");
  await calm();
  if (measures) {
    for (const what of await cut()) fail(name, `is cut off with large letters: ${what}`);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (over > 0) fail(name, `is ${over} pixels too wide with large letters`);
  } else await page.screenshot({ path: join(dir, `${name}-large.png`), fullPage: true });
  await letters("");
  await calm();
};
const step = async (name, does) => {
  try {
    await does();
    console.log("done ", name);
  } catch (e) {
    fail(name, `${String(e).split("\n").slice(0, 3).join(" ")} at ${page.url()}`);
    if (dir) await page.screenshot({ path: join(dir, `failed-${name}.png`) }).catch(() => {});
  }
};

const day = (ago) => new Date(Date.now() - ago * 86400000).toISOString().slice(0, 10);
const csv = (...lines) => Buffer.from(["Date,Description,Amount", ...lines].join("\n") + "\n");
let drawer;
const button = (name) => page.getByRole("button", { name }).first();
const bring = async (name, buffer) => {
  await button("Import a file").tap();
  await drawer.locator("select").first().selectOption({ index: 1 });
  await drawer.locator("input[type=file]").first().setInputFiles({ name, mimeType: "text/csv", buffer });
  await page.waitForURL((at) => at.searchParams.has("review"));
  await calm();
};

for (measures of dir ? [true, false] : [true]) {
  page = await browser.newPage({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });
  page.setDefaultTimeout(15000);
  drawer = page.getByRole("dialog");
  await page.goto(url + "/documents");
  await page.waitForSelector("h1", { timeout: 120000 });
  await step("list", () => look("list"));
  await step("add", async () => {
    await button("Import a file").tap();
    await drawer.waitFor();
    await look("add");
    await page.goBack();
    await drawer.waitFor({ state: "detached" });
  });
  await step("review", async () => {
    await bring("first.csv", csv(`${day(9)},Blue Bottle,-5.50`));
    await button(/^Add \d/).tap();
    await page.waitForURL((at) => at.searchParams.has("open"));
    await look("finished");
    await page.keyboard.press("Escape");
    await drawer.waitFor({ state: "detached" });
    await bring("a statement with a rather long name of December.csv", csv(`${day(9)},SQ *BLUE BOTTLE 123,-5.50`, `${day(6)},Corner Market,-42.10`));
    await look("review");
  });
  await step("question", async () => {
    await button("Next question").tap();
    await drawer.waitFor();
    await look("question");
    await drawer.getByRole("button", { name: "Same payment" }).first().tap();
    await button(/^Add \d/).waitFor();
    await look("answered");
  });
  await page.close();
}

await browser.close();
process.exit(failed ? 1 : 0);
