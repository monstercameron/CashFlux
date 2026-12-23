// SPDX-License-Identifier: MIT
//
// Uses Categories with a finger, with the keyboard only, with text of 200 % and in a window of 640
// pixels, which is 1280 at 200 % zoom. It saves nothing. Tests in testkit cannot see where things lie,
// how large they are or where a word breaks.
//
//	scripts/port-look.sh tip --script categories.mjs                          on GitHub
//	node tools/webpreview/pages/categories.mjs <url> [folder for pictures]    on a preview that runs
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
  await page.goto(`${url}/categories${address}`);
  await page.waitForSelector('[data-control="title"]', { timeout: 120000 });
  await settled(page);
};
const step = async (page, name, does) => {
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  await picture(page, name.replaceAll(/[^a-z0-9]+/gi, "-")).catch(() => {});
};

const dialog = (page) => page.getByRole("dialog");
const words = (page) => new URL(page.url()).searchParams;
const titles = (page) => page.locator('[data-control="title"]');
// parent is the row of the category that the drawers are opened for.
const parent = (page) => page.locator(`[data-row="${id}"]`).first();
const middle = async (page, locator) => {
  await locator.evaluate((e) => e.scrollIntoView({ block: "center" }));
  await page.waitForTimeout(300);
  return locator.boundingBox();
};
// tap presses the place on the glass and not the element, so it finds what lies on top.
const tap = async (page, locator) => {
  const box = await middle(page, locator);
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.waitForTimeout(700);
};

// focused says where the focus is, and what is wrong with it for a person who sees it move.
const focused = (page) => page.evaluate(() => {
  const e = document.activeElement;
  if (!e || e === document.body) return { name: "", drawer: false, wrong: "" };
  const name = `${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") ?? e.innerText ?? "").trim().replace(/\s+/g, " ").slice(0, 40)}"`;
  const wrong = [];
  // The ring may be drawn by the element, or by what is around it.
  let ring = false;
  for (let at = e, i = 0; at && i < 3; at = at.parentElement, i++) {
    const c = getComputedStyle(at);
    ring ||= (c.outlineStyle !== "none" && parseFloat(c.outlineWidth) > 0) || (at === e && c.boxShadow !== "none");
  }
  if (!ring) wrong.push("no ring");
  const r = e.getBoundingClientRect();
  if (r.bottom <= 0 || r.top >= innerHeight) wrong.push("outside the window");
  else {
    const x = r.x + r.width / 2, y = Math.min(innerHeight - 1, Math.max(0, r.y + r.height / 2));
    const top = document.elementFromPoint(x, y);
    if (top && !e.contains(top) && !top.contains(e)) wrong.push(`under ${top.tagName.toLowerCase()} "${(top.innerText ?? "").slice(0, 20)}"`);
  }
  return { name, drawer: !!e.closest("[role=dialog]"), wrong: wrong.join(", ") };
});

// small are the controls a finger can miss: from their middle it reaches less than 44 pixels. What
// enlarges a control without being seen counts, and so does the label of a field.
const small = (page) => page.evaluate(() => {
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main") ?? document.body;
  const found = {};
  for (const e of root.querySelectorAll("button, input, select, textarea, [role=button], [role=menuitem], [role=menuitemradio], [role=combobox], a[href]")) {
    if (!e.checkVisibility({ visibilityProperty: true }) || e.closest("[inert]")) continue;
    // A link in a row leads where the row does, so the row is its place for a finger. A link in a
    // sentence has the height of the line.
    if (e.matches('a[href]') && getComputedStyle(e).display === "inline") continue;
    e.scrollIntoView({ block: "center" });
    const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (r.width <= 1 || r.height <= 1) continue;
    const mine = (dx, dy) => {
      const hit = document.elementFromPoint(x + dx, y + dy);
      if (!hit) return false;
      return e === hit || e.contains(hit) || hit.closest("label")?.control === e || (e.matches('[data-control="title"]') && !!e.closest("[data-row]").contains(hit));
    };
    const reach = (dx, dy) => { let n = 0; while (n < 60 && mine(dx * (n + 1), dy * (n + 1))) n++; return n; };
    const w = Math.max(Math.round(r.width), reach(-1, 0) + reach(1, 0) + 1), h = Math.max(Math.round(r.height), reach(0, -1) + reach(0, 1) + 1);
    if (w >= 43 && h >= 43) continue; // half pixels at both edges
    (found[`${w}x${h}`] ??= []).push((e.getAttribute("aria-label") ?? e.innerText ?? e.name ?? "").trim().slice(0, 30));
  }
  return Object.entries(found).map(([size, names]) => `${names.length} of ${size}, such as "${names[0]}"`).join("; ");
});

// cut finds what does not fit: the page or the drawer moves sideways, words are cut off, or a word
// breaks in its middle. A word that takes more than half of the window may, where hyphens are asked for.
const cut = (page) => page.evaluate(() => {
  const wide = document.documentElement.clientWidth, wrong = [];
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.body;
  if (root !== document.body && root.scrollWidth > root.clientWidth + 1) wrong.push(`the drawer is ${root.scrollWidth - root.clientWidth} pixels too wide`);
  const broken = new Set();
  const range = document.createRange();
  for (const e of root.querySelectorAll("*")) {
    const own = [...e.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE && n.data.trim());
    const r = e.getBoundingClientRect(), c = getComputedStyle(e);
    if (!own.length || r.width < 2 || r.height < 2 || c.clipPath !== "none" || !e.checkVisibility({ visibilityProperty: true })) continue;
    const says = `"${e.textContent.trim().slice(0, 40)}"`;
    if (r.right > wide + 1 || r.left < -1) wrong.push(`${says} leaves the window`);
    if (c.overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`${says} is cut off`);
    for (const text of own) {
      for (const word of text.data.matchAll(/[\p{L}\p{N}$.,%]+/gu)) {
        range.setStart(text, word.index);
        range.setEnd(text, word.index + word[0].length);
        const pieces = [...range.getClientRects()].filter((q) => q.width > 0);
        const long = c.hyphens === "auto" && pieces.reduce((sum, q) => sum + q.width, 0) > wide / 2;
        if (!long && new Set(pieces.map((q) => Math.round(q.top))).size > 1) broken.add(word[0]);
      }
    }
  }
  if (broken.size) wrong.push(`${broken.size} words break in their middle: ${[...broken].slice(0, 6).join(", ")}`);
  return wrong.slice(0, 8).join("; ");
});

const phone = await browser.newPage({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });

await visit(phone);
// The drawers that need a category take the first one of the page that has others in it.
const id = await phone.locator('[data-control="fold"]').first().evaluate((e) => e.closest("[data-row]").dataset.row);
const drawers = { "a category": `?open=${id}`, "a new category": "?open=new", "a change": `?edit=${id}`, "a merge": "?open=merge", "a merge of one": `?merge=${id}`, "unused ones": "?open=unused" };

await step(phone, "a finger finds the controls of the page", () => small(phone));
for (const [name, address] of Object.entries(drawers)) {
  await step(phone, `a finger finds the controls of ${name}`, async () => {
    await visit(phone, address);
    if (!(await dialog(phone).count())) return `no drawer at ${address}`;
    if (await dialog(phone).getByRole("alert").count()) return `the drawer says ${await dialog(phone).getByRole("alert").first().innerText()}`;
    return small(phone);
  });
}

await step(phone, "a finger opens a category and Back closes it", async () => {
  await visit(phone);
  await tap(phone, titles(phone).first());
  await dialog(phone).waitFor({ timeout: 30000 });
  await settled(phone);
  await phone.goBack();
  await dialog(phone).waitFor({ state: "detached", timeout: 10000 });
});

await step(phone, "a finger shows what is in a category", async () => {
  await visit(phone);
  const fold = parent(phone).locator('[data-control="fold"]').first();
  const before = await titles(phone).count();
  await tap(phone, fold);
  if (await dialog(phone).count()) return "the drawer opened instead";
  if (words(phone).get("in") !== id) return `the address is ${phone.url()}`;
  if (await titles(phone).count() <= before) return "no row more than before";
  await tap(phone, fold);
  if (words(phone).has("in")) return "a second tap does not close it";
});

await step(phone, "a finger puts the names in order", async () => {
  await visit(phone);
  await tap(phone, phone.locator("header button[aria-haspopup=menu]:visible").filter({ hasText: "More" }).first());
  await tap(phone, phone.getByRole("menuitemradio", { name: "By name" }));
  await settled(phone);
  if (words(phone).get("by") !== "name") return `the address is ${phone.url()}`;
});

await step(phone, "the menu of a row fits", async () => {
  await visit(phone);
  await tap(phone, phone.locator('[data-control="menu"] button').first());
  const entries = await phone.getByRole("menuitem").evaluateAll((all) => all.map((e) => {
    const r = e.getBoundingClientRect();
    return { text: e.textContent.trim(), h: Math.round(r.height), out: r.left < 0 || r.right > innerWidth || r.top < 0 || r.bottom > innerHeight, seen: r.width > 0 };
  }).filter((e) => e.seen));
  if (!entries.length) return "no entries";
  return entries.filter((e) => e.h < 44 || e.out).map((e) => `"${e.text}" ${e.out ? "leaves the window" : `is ${e.h} pixels high`}`).join("; ");
});

for (const name of ["a new category", "a change", "a merge"]) {
  await step(phone, `the fields of ${name} stay in sight above the keyboard`, async () => {
    await visit(phone, drawers[name]);
    await phone.setViewportSize({ width: 360, height: 400 });
    try {
      const fields = await dialog(phone).locator("input:visible, select:visible").all();
      if (!fields.length) return "no fields";
      for (const field of fields) {
        await field.focus();
        await phone.waitForTimeout(250);
        const at = await focused(phone);
        if (at.wrong) return `${at.name}: ${at.wrong}`;
      }
    } finally {
      await picture(phone, `keyboard-${name.replaceAll(" ", "-")}`);
      await phone.setViewportSize({ width: 360, height: 740 });
    }
  });
}

for (const [name, address] of Object.entries({ "the page": "", "an open category": `?in=${id}`, ...drawers })) {
  await step(phone, `text of 200 percent, ${name}`, async () => {
    await visit(phone, address);
    const size = () => phone.locator("h1").first().evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
    const before = await size();
    await phone.addStyleTag({ content: "html{font-size:200% !important}" });
    await phone.waitForTimeout(700);
    if (await size() < before * 1.5) return `the title stays at ${await size()} pixels, was ${before}`;
    return cut(phone);
  });
}
await phone.close();

const keys = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });

await step(keys, "every stop of the tab key can be seen", async () => {
  await visit(keys);
  const wrong = new Set();
  let rows = 0;
  for (let i = 0; i < 150; i++) {
    await keys.keyboard.press("Tab");
    const at = await focused(keys);
    if (!at.name && i > 5) break;
    if (at.wrong) wrong.add(`${at.name}: ${at.wrong}`);
    if (await keys.evaluate(() => !!document.activeElement.closest?.("[data-row]"))) rows++;
  }
  if (!rows) wrong.add("no category was reached");
  return [...wrong].slice(0, 6).join("; ");
});

await step(keys, "the arrows walk and open", async () => {
  await visit(keys);
  const at = () => keys.evaluate(() => (document.activeElement?.dataset.control === "title" ? document.activeElement.closest("[data-row]").dataset.row : ""));
  const title = parent(keys).locator('[data-control="title"]').first();
  await title.focus();
  await keys.keyboard.press("ArrowDown");
  const next = await at();
  if (!next || next === id) return `Down went to "${next}"`;
  await keys.keyboard.press("ArrowUp");
  if (await at() !== id) return `Up went to "${await at()}"`;
  await keys.keyboard.press("ArrowRight");
  await settled(keys);
  if (words(keys).get("in") !== id) return "Right does not show what is in it";
  if (await at() !== id) return `Right moved the focus to "${await at()}"`;
  await keys.keyboard.press("ArrowLeft");
  await settled(keys);
  if (words(keys).has("in")) return "Left does not close it";
  if (await at() !== id) return `Left moved the focus to "${await at()}"`;
});

await step(keys, "a category opens with Enter and closes with Escape", async () => {
  await visit(keys);
  const title = titles(keys).first();
  const name = (await title.innerText()).trim();
  await title.focus();
  await keys.keyboard.press("Enter");
  await dialog(keys).waitFor({ timeout: 30000 });
  await settled(keys);
  for (let i = 0; i < 30; i++) {
    const at = await focused(keys);
    if (at.name && !at.drawer) return `after ${i} stops the focus left the drawer for ${at.name}`;
    if (at.wrong && at.wrong !== "no ring") return `${at.name}: ${at.wrong}`; // a drawer shows a ring only from the first Tab on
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
  await keys.keyboard.press("/");
  await keys.keyboard.type("in");
  await settled(keys);
  if (words(keys).get("q") !== "in") return `the search got "${words(keys).get("q")}"`;
  await visit(keys);
  await keys.keyboard.press("n");
  await dialog(keys).waitFor({ timeout: 30000 });
  await settled(keys);
  await keys.keyboard.type("n/");
  const at = await focused(keys);
  if (!at.drawer) return `the form has no focus, ${at.name || "nothing"} has`;
  if (await keys.evaluate(() => document.activeElement.value) !== "n/") return "a field did not get the letters that are keys of the page";
});
await keys.close();

const zoomed = await browser.newPage({ viewport: { width: 640, height: 450 }, deviceScaleFactor: 2, reducedMotion: "reduce" });
for (const [name, address] of Object.entries({ "the page": "", ...drawers })) {
  await step(zoomed, `zoom of 200 percent, ${name}`, async () => {
    await visit(zoomed, address);
    return cut(zoomed);
  });
}

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
