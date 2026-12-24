// SPDX-License-Identifier: MIT
//
// Uses Household with the keyboard only, with a finger, with text of 200 % and in a window of 640 pixels,
// which is 1280 at 200 % zoom. It works on the example household and takes back what it saves.
//
//	scripts/port-look.sh tip /household "/household?view=split" "/household?open=new" --script household.mjs
//	node tools/webpreview/pages/household.mjs <url> [folder for pictures]    on a preview that runs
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

const settled = async (page) => {
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(700);
};
const visit = async (page, address = "") => {
  await page.goto(`${url}/household${address}`);
  await page.waitForSelector("h1", { timeout: 120000 });
  await settled(page);
};
const step = async (page, name, does) => {
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(/[^a-z0-9]+/gi, "-")}.png`) });
};

const dialog = (page) => page.getByRole("dialog");
const closed = (page) => dialog(page).waitFor({ state: "detached", timeout: 10000 });
const opens = async (page) => {
  await dialog(page).waitFor({ timeout: 30000 });
  await settled(page);
};
const tab = (page, name) => page.getByRole("tab", { name });
const firstPerson = (page) => page.locator('main a[href*="open="]').first();

// small finds what a finger can hardly hit: less than 44 pixels high or wide, words in a line left out.
const small = (page) => page.evaluate(() => {
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const wrong = [];
  for (const e of root.querySelectorAll('button, [role=tab], select, input:not([type="hidden"])')) {
    const r = (e.closest("label") ?? e).getBoundingClientRect();
    if (r.width < 2 || r.height < 2 || getComputedStyle(e).visibility === "hidden") continue;
    if (r.height < 44 || r.width < 44) wrong.push(`"${(e.getAttribute("aria-label") ?? e.innerText ?? e.name ?? "").trim().slice(0, 30)}" is ${Math.round(r.width)}×${Math.round(r.height)}`);
  }
  return wrong.slice(0, 8).join("; ");
});

// focused says where the focus is, and what is wrong with it for a person who sees it move.
const focused = (page) => page.evaluate(() => {
  const e = document.activeElement;
  if (!e || e === document.body) return { name: "", drawer: false, wrong: "" };
  const name = `${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") ?? e.innerText ?? "").trim().replace(/\s+/g, " ").slice(0, 40)}"`;
  const r = e.getBoundingClientRect();
  const wrong = [];
  let ring = false; // the element may draw it, or what is around it
  for (let at = e, i = 0; at && i < 3; at = at.parentElement, i++) {
    const c = getComputedStyle(at);
    ring ||= (c.outlineStyle !== "none" && parseFloat(c.outlineWidth) > 0) || (at === e && c.boxShadow !== "none");
  }
  if (!ring) wrong.push("no ring");
  if (r.bottom <= 0 || r.top >= innerHeight) wrong.push("outside the window");
  else {
    const top = document.elementFromPoint(r.x + r.width / 2, Math.min(innerHeight - 1, Math.max(0, r.y + r.height / 2)));
    if (top && !e.contains(top) && !top.contains(e)) wrong.push(`under ${top.tagName.toLowerCase()} "${(top.innerText ?? "").slice(0, 20)}"`);
  }
  return { name, drawer: !!e.closest("[role=dialog]"), wrong: wrong.join(", ") };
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
    let scrolls = false; // a table may scroll sideways in itself
    for (let at = e; at && at !== root; at = at.parentElement) scrolls ||= ["auto", "scroll"].includes(getComputedStyle(at).overflowX) && at.scrollWidth > at.clientWidth;
    if (!scrolls && (r.right > wide + 1 || r.left < -1)) wrong.push(`${says} leaves the window`);
    if (c.overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1 && !scrolls) wrong.push(`${says} is cut off`);
  }
  return wrong.slice(0, 8).join("; ");
});

const keys = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });

for (const address of ["", "?view=split"]) {
  await step(keys, `every stop of the tab key can be seen ${address}`, async () => {
    await visit(keys, address);
    const wrong = [];
    let rows = 0;
    for (let i = 0; i < 90; i++) {
      await keys.keyboard.press("Tab");
      const at = await focused(keys);
      if (!at.name && i > 5) break;
      if (at.wrong) wrong.push(`${at.name}: ${at.wrong}`);
      if (await keys.evaluate(() => !!document.activeElement.closest("main a[href*='open=']"))) rows++;
    }
    if (!rows) wrong.push("no row was reached");
    return wrong.join("; ");
  });
}

await step(keys, "the arrow keys change the tab", async () => {
  await visit(keys);
  await tab(keys, "People").focus();
  await keys.keyboard.press("ArrowRight");
  await keys.keyboard.press("Enter");
  await settled(keys);
  if (await tab(keys, "Shared costs").getAttribute("aria-selected") !== "true") return "Shared costs is not chosen";
  if (new URL(keys.url()).searchParams.get("view") !== "split") return `the address is ${keys.url()}`;
});

await step(keys, "a person opens with Enter and closes with Escape", async () => {
  await visit(keys);
  const person = firstPerson(keys);
  const href = await person.getAttribute("href");
  await person.focus();
  await keys.keyboard.press("Enter");
  await opens(keys);
  for (let i = 0; i < 30; i++) {
    const at = await focused(keys);
    if (at.name && !at.drawer) return `after ${i} stops the focus left the drawer for ${at.name}`;
    if (at.wrong && at.wrong !== "no ring") return `${at.name}: ${at.wrong}`; // the first focus of a drawer shows no ring
    await keys.keyboard.press("Tab");
  }
  await keys.keyboard.press("Escape");
  await closed(keys);
  await keys.waitForTimeout(500);
  const back = await keys.evaluate(() => document.activeElement.getAttribute("href"));
  if (back !== href) return `the focus went to ${(await focused(keys)).name || "nothing"} and not back to the row`;
});
await keys.close();

const phone = await browser.newPage({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });

for (const address of ["", "?view=split", "?open=new", "?view=split&open=new"]) {
  await step(phone, `a finger can hit everything ${address}`, async () => {
    await visit(phone, address);
    if (address.includes("open=")) await opens(phone);
    return small(phone);
  });
}

await step(phone, "a finger opens a person and Back closes them", async () => {
  await visit(phone);
  await firstPerson(phone).tap();
  await opens(phone);
  await phone.goBack();
  await closed(phone);
});

await step(phone, "a debt is paid, and undone", async () => {
  await visit(phone, "?view=split");
  const paid = phone.getByRole("button", { name: "Mark as paid" });
  const before = await paid.count();
  if (!before) return "the example has nothing to settle";
  await paid.first().tap();
  const undo = phone.getByRole("button", { name: "Undo" });
  await undo.waitFor({ timeout: 15000 });
  await settled(phone);
  if (await paid.count() !== before - 1) return `${await paid.count()} of ${before} debts are left`;
  await undo.tap();
  await settled(phone);
  if (await paid.count() !== before) return `Undo brought back ${await paid.count()} of ${before}`;
});

for (const address of ["?open=new", "?view=split&open=new"]) {
  await step(phone, `fields stay in sight above the keyboard of a phone ${address}`, async () => {
    await visit(phone, address);
    await opens(phone);
    await phone.setViewportSize({ width: 360, height: 400 });
    try {
      for (const field of await phone.locator("[role=dialog] input:visible, [role=dialog] select:visible").all()) {
        await field.focus();
        await phone.waitForTimeout(250);
        const at = await focused(phone);
        if (at.wrong) return `${at.name}: ${at.wrong}`;
      }
    } finally {
      await phone.setViewportSize({ width: 360, height: 740 });
    }
  });
}

for (const address of ["", "?view=split", "?open=new", "?view=split&open=new"]) {
  await step(phone, `text of 200 % ${address}`, async () => {
    await visit(phone, address);
    const size = () => phone.locator("h1").first().evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
    const before = await size();
    await phone.addStyleTag({ content: "html{font-size:200% !important}" });
    await phone.waitForTimeout(700);
    if (await size() < before * 1.5) return `the title stays at ${await size()} pixels, was ${before}`;
    return cut(phone);
  });
}
await step(phone, "text of 200 % in a person", async () => {
  await visit(phone);
  await firstPerson(phone).tap();
  await opens(phone);
  await phone.addStyleTag({ content: "html{font-size:200% !important}" });
  await phone.waitForTimeout(700);
  return cut(phone);
});
await phone.close();

const zoomed = await browser.newPage({ viewport: { width: 640, height: 450 }, deviceScaleFactor: 2, reducedMotion: "reduce" });
for (const address of ["", "?view=split", "?open=new"]) {
  await step(zoomed, `zoom of 200 % ${address}`, async () => {
    await visit(zoomed, address);
    return cut(zoomed);
  });
}

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
