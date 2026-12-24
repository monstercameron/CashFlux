// SPDX-License-Identifier: MIT
//
// Uses Activity with a finger, with the keys, at 200 % and without motion, and takes a picture of each
// state. Tests in testkit cannot see where things lie, what has the focus or what moves.
//
//	scripts/port-look.sh tip --script activity.mjs                          on GitHub
//	node tools/webpreview/pages/activity.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not do what it should. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const phone = { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true };
const desk = { viewport: { width: 1280, height: 900 } };
// A window of 1280 pixels at 200 % has room for 640, drawn twice as large.
const doubled = { viewport: { width: 640, height: 450 }, deviceScaleFactor: 2 };

// step opens the page anew, so that no step depends on another.
const step = async (name, look, address, does) => {
  const context = await browser.newContext(look);
  const page = await context.newPage();
  let wrong;
  try {
    await page.goto(url + address);
    await page.waitForSelector("[data-row]", { timeout: 120000 });
    await page.waitForTimeout(1200);
    wrong = await does(page);
  } catch (e) {
    wrong = String(e).split("\n")[0];
  }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`) }).catch(() => {});
  await context.close();
};

const middle = async (page, locator) => {
  await locator.evaluate((e) => e.scrollIntoView({ block: "center" }));
  await page.waitForTimeout(300);
  return locator.boundingBox();
};
const tap = async (page, locator) => {
  const box = await middle(page, locator);
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.waitForTimeout(700);
};
const word = (page, name) => new URL(page.url()).searchParams.get(name);
const strip = (page) => page.getByRole("slider").first();
const spoken = (page) => strip(page).getAttribute("aria-valuetext");
const focused = (page) => page.evaluate(() => document.activeElement?.textContent?.trim() || document.activeElement?.tagName);

// quietDay is a day with changes that is not the one the picture reads out by itself.
const quietDay = async (page) => {
  await strip(page).focus();
  const rest = await spoken(page);
  await page.keyboard.press("End");
  for (let i = 0; i < 28; i++) {
    const now = await spoken(page);
    if (now !== rest && /\d+ changes?/.test(now)) break;
    await page.keyboard.press("ArrowLeft");
  }
  const now = await spoken(page);
  const id = await page.evaluate(() => document.querySelector('[data-day][data-on="true"]')?.dataset.day);
  await page.keyboard.press("Escape");
  return { id, text: now };
};

await step("a finger chooses a day", phone, "/activity", async (page) => {
  const day = await quietDay(page);
  await tap(page, page.locator(`[data-day="${day.id}"]`));
  if ((await spoken(page)) !== day.text) return `a tap on ${day.text} reads "${await spoken(page)}"`;
  if (word(page, "day")) return "a tap alone already changes the list";
  await tap(page, page.getByRole("button", { name: "Show only this day" }));
  const chosen = word(page, "day");
  if (chosen?.replaceAll("-", "") !== day.id) return `the link under the picture chose ${chosen}, not ${day.id}`;
  const groups = await page.getByRole("heading", { level: 3 }).count();
  if (groups > 1) return `${groups} days are still listed`;
  await tap(page, page.getByRole("button", { name: "Show all days" }));
  if (word(page, "day")) return "there is no way back to all days";
});

await step("fingers find the buttons", phone, "/activity", async (page) => {
  const small = await page.locator("[data-row] button, [data-row] a").evaluateAll((all) => all.map((e) => {
    // A link may be larger to the finger than its words are: what lies 22 pixels above and below counts.
    const r = e.getBoundingClientRect(), x = r.left + r.width / 2;
    e.scrollIntoView({ block: "center" });
    const now = e.getBoundingClientRect(), y = now.top + now.height / 2;
    const row = e.closest("[data-row]");
    const mine = (at) => { const hit = document.elementFromPoint(x, at); return hit && (hit === e || e.contains(hit) || (e.tagName === "A" && row.contains(hit))); };
    return { text: e.textContent.trim().slice(0, 40), good: now.height >= 44 || (mine(y - 21) && mine(y + 21)) };
  }).filter((e) => !e.good).map((e) => e.text));
  if (small.length) return `too small for a finger: ${[...new Set(small)].slice(0, 5).join(", ")}`;
});

await step("the keys choose a day", desk, "/activity", async (page) => {
  const day = await quietDay(page);
  await page.keyboard.press("End");
  for (let i = 0; i < 28 && (await spoken(page)) !== day.text; i++) await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("Enter");
  await page.waitForTimeout(700);
  if (!word(page, "day")) return "Enter chose nothing";
  if (!(await page.getByRole("slider").evaluate((e) => e === document.activeElement))) return `the focus went to "${await focused(page)}"`;
  await page.keyboard.press("Enter");
  await page.waitForTimeout(700);
  if (word(page, "day")) return "a second Enter does not list all days again";
});

await step("the keys take a change back", desk, "/activity", async (page) => {
  const undo = page.locator("[data-row]").getByRole("button", { name: "Undo" }).or(page.locator("[data-row]").getByRole("link", { name: "Undo" })).first();
  await undo.focus();
  await page.keyboard.press("Enter");
  const drawer = page.getByRole("dialog");
  await drawer.waitFor({ timeout: 10000 });
  await page.waitForTimeout(700);
  const says = await drawer.textContent();
  if (!/will be removed|will be back|to how (it was|they were)/.test(says)) return `it does not say what will happen: ${says.slice(0, 200)}`;
  if (!(await drawer.evaluate((e) => e.contains(document.activeElement)))) return `the focus is outside of the drawer, at "${await focused(page)}"`;
  await page.keyboard.press("Escape");
  await page.waitForTimeout(700);
  if (await drawer.count()) return "Escape does not close it";
  if ((await focused(page)) !== "Undo") return `afterwards the focus is at "${await focused(page)}"`;
  if (await page.getByText("Undone by").count() > 1) return "looking at it has already undone something";
});

await step("taking a change back shows it", desk, "/activity", async (page) => {
  const before = await page.getByRole("button", { name: "Put back" }).or(page.getByRole("link", { name: "Put back" })).count();
  await page.locator("[data-row]").getByRole("button", { name: "Undo" }).or(page.locator("[data-row]").getByRole("link", { name: "Undo" })).first().click();
  await page.getByRole("dialog").getByRole("button", { name: /^Undo (this change|\d+ changes)$/ }).click();
  await page.getByRole("dialog").waitFor({ state: "detached", timeout: 10000 });
  await page.waitForTimeout(700);
  const after = await page.getByRole("button", { name: "Put back" }).or(page.getByRole("link", { name: "Put back" })).count();
  if (after <= before) return `${after} changes can be put back, and ${before} before`;
});

// The example gets its history anew with every load, so what is open is opened by hand and not by its address.
for (const [name, press] of [["page"], ["open", "[data-row] a"], ["undo", '[data-row] :is(a, button):has-text("Undo")']]) {
  await step(`200 percent ${name}`, doubled, "/activity", async (page) => {
    if (press) {
      await page.locator(press).first().click();
      const drawer = page.getByRole("dialog");
      await drawer.waitFor({ timeout: 10000 });
      await page.waitForTimeout(1200);
      if (/no longer exists/.test(await drawer.textContent())) return "the change is not there";
      if (name === "undo" && !(await drawer.getByRole("button", { name: /^Undo (this change|\d+ changes)$/ }).count())) return "it cannot be taken back here";
    }
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (wide > 0) return `the page is ${wide} pixels wider than the window`;
    const cut = await page.locator("[data-row] a, [role=dialog] h2, [data-reads] span").evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow !== "visible").map((e) => e.textContent.trim().slice(0, 40)));
    if (cut.length) return `cut off: ${cut.slice(0, 3).join(", ")}`;
  });
}

await step("nothing moves for who asked for that", { ...desk, reducedMotion: "reduce" }, "/activity", async (page) => {
  // Short fades are allowed; what travels or grows is not.
  await page.evaluate(() => {
    window.moved = new Set();
    const watch = () => {
      for (const a of document.getAnimations()) {
        const frames = a.effect?.getKeyframes?.() ?? [];
        const travels = frames.some((f) => ["transform", "translate", "scale", "rotate", "height", "width", "top", "left"].some((p) => p in f));
        if (travels && a.effect.getComputedTiming().duration > 1) window.moved.add(a.effect.target?.className || a.effect.target?.tagName);
      }
      requestAnimationFrame(watch);
    };
    watch();
  });
  await strip(page).focus();
  await page.keyboard.press("Enter");
  await page.waitForTimeout(600);
  await page.locator("[data-row] a").first().click();
  await page.getByRole("dialog").waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);
  const moved = await page.evaluate(() => [...window.moved]);
  if (moved.length) return `still moves: ${moved.slice(0, 5).join("; ")}`;
});

await browser.close();
process.exit(failed ? 1 : 0);
