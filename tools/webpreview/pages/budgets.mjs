// SPDX-License-Identifier: MIT
//
// Uses Budgets with the keyboard only, with a finger, with text of 200 % and in a window of 640 pixels,
// which is 1280 at 200 % zoom. It saves nothing.
//
//	scripts/port-look.sh tip --script budgets.mjs                          on GitHub
//	node tools/webpreview/pages/budgets.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not work. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const picture = async (page, name) => { if (dir) await page.screenshot({ path: join(dir, `${name}.png`) }); };
const settled = async (page) => {
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(700);
};
const visit = async (page, address = "") => {
  await page.goto(`${url}/budgets${address}`);
  await page.waitForSelector("h1", { timeout: 120000 });
  await settled(page);
};
const step = async (page, name, does) => {
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  await picture(page, name.replaceAll(/[^a-z0-9]+/gi, "-"));
};

// The bars of the picture are the budgets. The first of them that can be pressed is one of the worst.
const firstBar = (page) => page.locator("button:has([data-lane])").first();
const dialog = (page) => page.getByRole("dialog");

// focused says where the focus is, and what is wrong with it for a person who sees it move.
const focused = (page) => page.evaluate(() => {
  const e = document.activeElement;
  if (!e || e === document.body) return { name: "", drawer: false, wrong: "" };
  const name = `${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") ?? e.innerText ?? "").trim().replace(/\s+/g, " ").slice(0, 40)}"`;
  const r = e.getBoundingClientRect();
  const wrong = [];
  // The ring may be drawn by the element, or by what is around it.
  let ring = false;
  for (let at = e, i = 0; at && i < 3; at = at.parentElement, i++) {
    const c = getComputedStyle(at);
    ring ||= (c.outlineStyle !== "none" && parseFloat(c.outlineWidth) > 0) || (at === e && c.boxShadow !== "none");
  }
  if (!ring) wrong.push("no ring");
  if (r.bottom <= 0 || r.top >= innerHeight) wrong.push("outside the window");
  else {
    const x = r.x + r.width / 2, y = Math.min(innerHeight - 1, Math.max(0, r.y + r.height / 2));
    const top = document.elementFromPoint(x, y);
    if (top && !e.contains(top) && !top.contains(e)) wrong.push(`under ${top.tagName.toLowerCase()} "${(top.innerText ?? "").slice(0, 20)}"`);
  }
  return { name, drawer: !!e.closest("[role=dialog]"), wrong: wrong.join(", ") };
});

const keys = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });

await step(keys, "every stop of the tab key can be seen", async () => {
  await visit(keys);
  const wrong = [];
  let bars = 0;
  for (let i = 0; i < 90; i++) {
    await keys.keyboard.press("Tab");
    const at = await focused(keys);
    if (!at.name && i > 5) break;
    if (at.wrong) wrong.push(`${at.name}: ${at.wrong}`);
    if (await keys.evaluate(() => !!document.activeElement.querySelector?.("[data-lane]"))) bars++;
  }
  if (!bars) wrong.push("no budget was reached");
  return wrong.join("; ");
});

await step(keys, "a budget opens with Enter and closes with Escape", async () => {
  await visit(keys);
  const bar = firstBar(keys);
  const name = (await bar.innerText()).split("\n")[0];
  await bar.focus();
  await keys.keyboard.press("Enter");
  await dialog(keys).waitFor({ timeout: 30000 });
  await settled(keys);
  for (let i = 0; i < 40; i++) {
    const at = await focused(keys);
    if (at.name && !at.drawer) return `after ${i} stops the focus left the drawer for ${at.name}`;
    if (at.wrong && at.wrong !== "no ring") return `${at.name}: ${at.wrong}`; // a drawer opened by hand shows a ring only from the first Tab on
    await keys.keyboard.press("Tab");
  }
  await keys.keyboard.press("Escape");
  await dialog(keys).waitFor({ state: "detached", timeout: 10000 });
  await keys.waitForTimeout(500);
  const back = await focused(keys);
  if (!back.name.includes(name)) return `the focus went to ${back.name || "nothing"} instead of ${name}`;
});

await step(keys, "the keys of the page", async () => {
  await visit(keys);
  const month = () => keys.locator('[aria-live="polite"]').filter({ hasText: /^[A-Z][a-z]+ \d{4}$/ }).first().innerText();
  const now = await month();
  await keys.keyboard.press("[");
  await settled(keys);
  const before = await month();
  if (before === now) return `[ did not leave ${now}`;
  await keys.keyboard.press("]");
  await settled(keys);
  if (await month() !== now) return `] went to ${await month()}, not ${now}`;
  await keys.keyboard.press("n");
  await dialog(keys).waitFor({ timeout: 30000 });
  await settled(keys);
  await keys.keyboard.type("n]");
  const at = await focused(keys);
  if (!at.drawer) return `the form has no focus, ${at.name || "nothing"} has`;
  if (await keys.evaluate(() => document.activeElement.value) !== "n]") return "a field did not get the letters that are keys of the page";
  await keys.keyboard.press("Escape"); // closes the list of the field
  await keys.keyboard.press("Escape");
  await keys.waitForTimeout(700);
  if (await dialog(keys).count() && !(await keys.getByText(/not saved|discard|leave/i).count())) return "Escape did not leave the form";
});
await keys.close();

const phone = await browser.newPage({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });

await step(phone, "a finger opens a budget and Back closes it", async () => {
  await visit(phone);
  await firstBar(phone).tap();
  await dialog(phone).waitFor({ timeout: 30000 });
  await settled(phone);
  await phone.goBack();
  await dialog(phone).waitFor({ state: "detached", timeout: 10000 });
});

await step(phone, "a budget that exists can count more", async () => {
  await visit(phone);
  await phone.getByText("Make a budget", { exact: true }).first().tap();
  await dialog(phone).waitFor({ timeout: 30000 });
  await settled(phone);
  if (!(await dialog(phone).getByText("Count it in").count())) return "the form has no choice of a budget";
  const choice = dialog(phone).locator("select").first();
  await choice.selectOption({ index: 2 });
  await settled(phone);
  if (!(await dialog(phone).getByText("Its amount stays").count())) return "nothing says what changes";
});

// small finds what a finger presses and that is smaller than 44 pixels. An invisible area around it counts.
const small = (page) => page.evaluate(() => {
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main") ?? document.body, wrong = [];
  for (const e of root.querySelectorAll("a[href], button, input, select, textarea, summary")) {
    let all = (e.matches("input") && e.closest("label")) || e;
    // Words are typed into a box, which may be larger than the input inside it.
    for (let at = e, i = 0; i < 4 && at && e.matches("input:not([type=radio], [type=checkbox])"); at = at.parentElement, i++) {
      if (parseFloat(getComputedStyle(at).borderTopWidth) > 0) { all = at; break; }
    }
    if (e.disabled || !all.getBoundingClientRect().width || getComputedStyle(e).visibility === "hidden") continue;
    if (e.matches("a") && getComputedStyle(e).display === "inline") continue; // a link in a sentence
    all.scrollIntoView({ block: "center" });
    const r = all.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    const hits = (dx, dy) => { const at = document.elementFromPoint(x + dx, y + dy); return !!at && (all.contains(at) || !!at.closest("label")?.contains(e)); };
    const wide = r.width >= 43.5 || (hits(-21, 0) && hits(21, 0)), high = r.height >= 43.5 || (hits(0, -21) && hits(0, 21));
    if (!wide || !high) wrong.push(`${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") ?? all.innerText ?? "").trim().slice(0, 30)}" ${Math.round(r.width)} x ${Math.round(r.height)}`);
  }
  return wrong.join("; ");
});
for (const address of ["", "?open=new", "?cover=all", "?open=plan", "?view=year"]) {
  await step(phone, `targets for a finger ${address}`, async () => {
    await visit(phone, address);
    return small(phone);
  });
}

await step(phone, "fields stay in sight above the keyboard of a phone", async () => {
  await visit(phone, "?open=new");
  await phone.setViewportSize({ width: 360, height: 400 });
  try {
    for (const field of await phone.locator("[role=dialog] input:visible, [role=dialog] select:visible").all()) {
      await field.focus();
      await phone.waitForTimeout(250);
      const at = await focused(phone);
      if (at.wrong) return `${at.name}: ${at.wrong}`;
    }
  } finally {
    await picture(phone, "keyboard-of-a-phone");
    await phone.setViewportSize({ width: 360, height: 740 });
  }
});

// cut finds what does not fit: the page or the drawer moves sideways, or words are cut off.
const cut = (page) => page.evaluate(() => {
  const wide = document.documentElement.clientWidth, wrong = [];
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.body;
  if (root !== document.body && root.scrollWidth > root.clientWidth + 1) wrong.push(`the drawer is ${root.scrollWidth - root.clientWidth} pixels too wide`);
  for (const e of root.querySelectorAll("*")) {
    const own = [...e.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
    const r = e.getBoundingClientRect(), c = getComputedStyle(e);
    if (!own || r.width < 2 || r.height < 2 || c.clipPath !== "none" || c.visibility === "hidden") continue;
    const says = `"${e.textContent.trim().slice(0, 40)}"`;
    // A table may scroll sideways in itself.
    let scrolls = false;
    for (let at = e; at && at !== root; at = at.parentElement) scrolls ||= ["auto", "scroll"].includes(getComputedStyle(at).overflowX) && at.scrollWidth > at.clientWidth;
    if (!scrolls && (r.right > wide + 1 || r.left < -1)) wrong.push(`${says} leaves the window`);
    if (c.overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1 && !scrolls) wrong.push(`${says} is cut off`);
  }
  return wrong.slice(0, 8).join("; ");
});

const addresses = ["", "?open=new", "?cover=all", "?open=close", "?open=plan", "?open=rules", "?open=adjust", "?open=categories", "?view=year"];
for (const address of addresses) {
  await step(phone, `text of 200 % ${address}`, async () => {
    await visit(phone, address);
    const size = () => phone.locator("main h1, h1").first().evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
    const before = await size();
    await phone.addStyleTag({ content: "html{font-size:200% !important}" });
    await phone.waitForTimeout(700);
    if (await size() < before * 1.5) return `the title stays at ${await size()} pixels, was ${before}`;
    return cut(phone);
  });
}
await step(phone, "text of 200 % in a budget", async () => {
  await visit(phone);
  await firstBar(phone).tap();
  await dialog(phone).waitFor({ timeout: 30000 });
  await settled(phone);
  await phone.addStyleTag({ content: "html{font-size:200% !important}" });
  await phone.waitForTimeout(700);
  return cut(phone);
});
await phone.close();

const zoomed = await browser.newPage({ viewport: { width: 640, height: 450 }, deviceScaleFactor: 2, reducedMotion: "reduce" });
for (const address of ["", "?open=new", "?view=year"]) {
  await step(zoomed, `zoom of 200 % ${address}`, async () => {
    await visit(zoomed, address);
    return cut(zoomed);
  });
}

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
