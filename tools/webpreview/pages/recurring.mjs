// SPDX-License-Identifier: MIT
//
// Taps on Bills & recurring like a finger on a phone of 360 pixels: a bill on the picture, the empty part
// of a row, the menu of a row, and a payment tried on another day, planned and taken back. Tests in testkit
// cannot see whether something else lies on top.
//
//	scripts/port-look.sh tip --script recurring.mjs                          on GitHub
//	node tools/webpreview/pages/recurring.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when a tap does not do what it should. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });
let failed = 0;

const picture = async (name) => { if (dir) await page.screenshot({ path: join(dir, `touch-${name}.png`) }); };
// middle puts something in the middle of the window, clear of the bars at the top and the bottom.
const middle = async (locator) => {
  await locator.evaluate((e) => e.scrollIntoView({ block: "center" }));
  await page.waitForTimeout(300);
  return locator.boundingBox();
};
const step = async (name, does) => {
  try {
    await page.goto(url + "/recurring");
    await page.waitForSelector("[data-drop]", { timeout: 120000 });
    await page.waitForTimeout(1000);
    const wrong = await does();
    if (wrong) failed++;
    console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e).split("\n")[0]);
  }
  await picture(name.replaceAll(" ", "-"));
};

await step("a bill on the picture", async () => {
  // The last mark is never today's, which is read out from the start. A finger only reads a day out, and
  // the link below the picture opens it.
  const reads = page.locator('[data-showpiece="cash"] [data-reads]');
  const before = await reads.innerText();
  const box = await middle(page.locator("[data-drop] svg").last());
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.waitForTimeout(700);
  if ((await reads.innerText()) === before) return `a tap reads out no other day: "${before}"`;
  await page.getByText("Open this day", { exact: true }).tap();
  await page.waitForTimeout(1500);
  const day = page.getByRole("dialog");
  if (!(await day.count())) return `no drawer at ${page.url()}`;
  const text = await day.innerText();
  if (!text.includes("left at the end of the day") || !text.includes("−")) return `the drawer says "${text}"`;
});

const menus = page.getByRole("button", { name: /^More for / });
const firstRow = async () => (await menus.first().getAttribute("aria-label")).replace(/^More for /, "");

await step("the empty part of a row", async () => {
  const name = await firstRow();
  const box = await middle(page.getByRole("link", { name, exact: true }).first());
  await page.touchscreen.tap(box.x + box.width + 15, box.y + box.height / 2);
  await page.waitForTimeout(1500);
  if (!new URL(page.url()).searchParams.has("open")) return `${name}: the address is still ${page.url()}`;
  if (!(await page.getByRole("dialog").count())) return `${name}: no drawer at ${page.url()}`;
});

await step("the menu of a row", async () => {
  const box = await middle(menus.first());
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.waitForTimeout(700);
  const entries = await page.getByRole("menuitem").evaluateAll((all) => all.map((e) => {
    const r = e.getBoundingClientRect();
    return { text: e.textContent.trim(), w: Math.round(r.width), h: Math.round(r.height), left: r.left, right: r.right };
  }).filter((e) => e.w));
  if (!entries.length) return "no entries";
  const small = entries.filter((e) => e.h < 44);
  if (small.length) return `lower than 44 pixels: ${small.map((e) => `${e.text} ${e.h}`).join(", ")}`;
  if (entries.some((e) => e.left < 0 || e.right > 360)) return "the menu leaves the window";
});

// A payment on another day: tried with a finger, planned, and taken back.
let tried = "";
await step("a payment on another day", async () => {
  const start = page.getByRole("button", { name: "Try a payment on another day" });
  await middle(start);
  await start.tap();
  await page.waitForTimeout(500);
  const bills = page.getByRole("menuitem");
  const hoa = bills.filter({ hasText: "HOA dues" });
  await ((await hoa.count()) ? hoa.first() : bills.last()).tap();
  const slider = page.getByRole("slider", { name: /^When to pay / });
  await slider.waitFor({ timeout: 15000 });
  const says = async (text) => (await page.locator("main").innerText()).includes(text);
  if (!(await says("Nothing changes until you say so."))) return "does not say before that nothing changes";
  const box = await middle(slider);
  await page.touchscreen.tap(box.x + box.width * 0.75, box.y + box.height / 2);
  await page.waitForTimeout(1000);
  if (!new URL(page.url()).searchParams.has("on")) return `a tap on the slider chose no day: ${page.url()}`;
  if (!(await says("Nothing is changed yet."))) return "does not say after that nothing is changed";
  tried = page.url();
  // One line of buttons, or the picture is out of sight while somebody drags.
  const rows = new Set();
  for (const name of ["Move it", "Add a to-do", "Back"]) rows.add(Math.round((await page.getByRole("button", { name, exact: true }).boundingBox()).y));
  if (rows.size > 1) return "the buttons take more than one line";
  // The words above the slider change with every day. The slider must not walk away from the finger.
  const places = new Set(), above = new Set();
  const high = (what) => page.locator(`[data-showpiece] ${what}`).first().evaluate((e) => Math.round(e.getBoundingClientRect().height));
  for (const at of [0.1, 0.3, 0.5, 0.7, 0.9]) {
    const now = await slider.boundingBox();
    places.add(Math.round(now.y));
    above.add(`title ${await high("h2")}, reading ${await high("[data-reads]")}`);
    await page.touchscreen.tap(now.x + now.width * at, now.y + now.height / 2);
    await page.waitForTimeout(500);
  }
  places.add(Math.round((await slider.boundingBox()).y));
  // How long the line takes to follow: from the change to the first frame in which it is another one.
  const took = await slider.evaluate(async (e) => {
    const line = () => [...document.querySelectorAll('[data-showpiece="cash"] svg path')].map((p) => p.getAttribute("d")).join();
    const frame = () => new Promise(requestAnimationFrame);
    const out = [];
    for (let at = 1; at < 13; at++) {
      const before = line(), began = performance.now();
      e.value = String(at);
      e.dispatchEvent(new Event("input", { bubbles: true }));
      while (line() === before && performance.now() - began < 1000) await frame();
      if (line() !== before) out.push(Math.round(performance.now() - began));
      await frame();
    }
    return out;
  });
  console.log("info", "the line follows the slider after", took.join(", "), "ms");
  if (places.size > 1) return `the slider moves up and down: ${[...places].join(", ")} (${[...above].join("; ")})`;
  if (box.height < 44) return `the slider is ${Math.round(box.height)} pixels high`;
});

// At once, as each has a page of its own. Nothing is measured meanwhile.
await Promise.all((tried && dir ? [[360, "dark"], [768, "light"], [1280, "dark"], [1280, "light"]] : []).map(async ([width, colorScheme]) => {
  const wide = await browser.newPage({ viewport: { width, height: 900 }, colorScheme, reducedMotion: "reduce" });
  await wide.goto(tried);
  await wide.getByRole("slider", { name: /^When to pay / }).waitFor({ timeout: 120000 });
  await wide.waitForTimeout(1000);
  await wide.screenshot({ path: join(dir, `try-${width}-${colorScheme}.png`), fullPage: true });
  await wide.close();
}));

await step("planning it, and undo", async () => {
  if (!tried) return "no day was tried";
  await page.goto(tried);
  const plan = page.getByRole("button", { name: "Move it", exact: true });
  await plan.waitFor({ timeout: 120000 });
  await middle(plan);
  await plan.tap();
  const undo = page.getByRole("button", { name: "Undo" });
  await undo.waitFor({ timeout: 15000 });
  await picture("planned");
  if (new URL(page.url()).searchParams.has("try")) return `still trying at ${page.url()}`;
  // The new day may lie in the folded part of its group.
  for (const more of await page.getByRole("button", { name: /^Show \d+ more/ }).all()) await more.evaluate((e) => e.click());
  await page.waitForTimeout(700);
  if (!(await page.locator("main").innerText()).includes("Moved from")) return "no row says from which day it moved";
  await undo.evaluate((e) => e.click()); // it leaves after eight seconds, so no time for scrolling
  await page.waitForTimeout(1500);
  if ((await page.locator("main").innerText()).includes("Moved from")) return "Undo left the payment on the other day";
});

// Text of 200 % on a phone, a window of 1280 pixels at 200 % zoom, and a phone whose keyboard takes half of
// the window. Each has a page of its own, so they go at once.
const addresses = { list: "/recurring", form: "/recurring?open=new", day: tried && `/recurring?open=day&due=${new URL(tried).searchParams.get("was")}`, trial: tried && tried.slice(url.length) };
const ways = {
  "text of 200 %": { options: { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true }, css: "html { font-size: 200% !important }" },
  "zoom of 200 %": { options: { viewport: { width: 640, height: 450 }, deviceScaleFactor: 2 } },
  "half a window": { options: { viewport: { width: 360, height: 370 }, hasTouch: true, isMobile: true }, only: ["form"] },
};
await Promise.all(Object.entries(ways).map(async ([way, { options, css, only }]) => {
  const large = await browser.newPage({ ...options, reducedMotion: "reduce" });
  for (const [name, address] of Object.entries(addresses)) {
    if (only && !only.includes(name)) continue;
    let wrong = "";
    try {
      if (!address) throw new Error("no day was tried");
      await large.goto(url + address);
      await large.waitForSelector(name === "form" || name === "day" ? '[role="dialog"]' : "[data-drop]", { timeout: 60000 });
      if (css) await large.addStyleTag({ content: css });
      await large.waitForTimeout(1000);
      wrong = await large.evaluate(() => {
        const wide = document.documentElement.scrollWidth - innerWidth;
        if (wide > 1) return `the page is ${wide} pixels wider than the window`;
        const root = document.querySelector('[role="dialog"]') ?? document.querySelector("main");
        for (const e of root.querySelectorAll("button, a, input, select, h1, h2, h3, p, span, label")) {
          const r = e.getBoundingClientRect(), style = getComputedStyle(e);
          if (r.width < 2 || r.height < 2 || style.visibility === "hidden" || style.clipPath !== "none") continue;
          const text = (e.getAttribute("aria-label") ?? e.textContent).trim().slice(0, 40);
          if (text && (r.left < -1 || r.right > innerWidth + 1)) return `"${text}" leaves the window`;
          if (text && style.overflowX !== "visible" && e.tagName !== "INPUT" && e.scrollWidth > e.clientWidth + 1) return `"${text}" is cut off`;
        }
        return "";
      });
      if (!wrong && name === "trial") {
        const slider = large.getByRole("slider", { name: /^When to pay / });
        await slider.evaluate((e) => e.scrollIntoView({ block: "center" }));
        const places = new Set();
        for (const at of [0.1, 0.5, 0.9]) {
          const box = await slider.boundingBox();
          places.add(Math.round(box.y));
          await large.mouse.click(box.x + box.width * at, box.y + box.height / 2);
          await large.waitForTimeout(400);
        }
        places.add(Math.round((await slider.boundingBox()).y));
        if (places.size > 1) wrong = `the slider moves up and down: ${[...places].join(", ")}`;
      }
      if (!wrong && name === "form") {
        // Every field has to come into sight when it gets the focus, and the button that saves as well.
        const fields = large.getByRole("dialog").locator("input:visible, select:visible, button:visible");
        for (let i = 0; i < await fields.count() && !wrong; i++) {
          wrong = await fields.nth(i).evaluate((e) => {
            e.focus();
            e.scrollIntoView({ block: "nearest" });
            const r = e.getBoundingClientRect(), hit = document.elementFromPoint(r.left + r.width / 2, r.top + Math.min(r.height / 2, 20));
            const name = e.getAttribute("aria-label") ?? e.labels?.[0]?.textContent ?? e.textContent;
            return hit && (e.contains(hit) || hit.contains(e) || e.closest("label")?.contains(hit)) ? "" : `"${name.trim().slice(0, 40)}" cannot be brought into sight`;
          });
        }
      }
    } catch (e) {
      wrong = String(e).split("\n")[0];
    }
    if (wrong) failed++;
    console.log(wrong ? "FAIL" : "ok  ", `${way}: ${name}`, wrong);
    if (dir) await large.screenshot({ path: join(dir, `${way.replace(" %", "").replaceAll(" ", "-")}-${name}.png`) });
  }
  await large.close();
}));

// The picture draws itself once, in at most 900 ms (docs/port/DESIGN_LANGUAGE.md).
{
  const moving = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "no-preference" });
  await moving.addInitScript(() => {
    globalThis.longest = 0;
    const look = () => {
      for (const a of document.getAnimations()) {
        const t = a.effect?.getComputedTiming();
        if (t) globalThis.longest = Math.max(globalThis.longest, Number(t.endTime));
      }
      requestAnimationFrame(look);
    };
    look();
  });
  await moving.goto(url + "/recurring");
  await moving.waitForSelector("[data-drop]", { timeout: 120000 });
  await moving.waitForTimeout(2500);
  const longest = Math.round(await moving.evaluate(() => globalThis.longest));
  const wrong = longest === 0 || longest > 900;
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", "the picture draws itself in", longest, "ms at 1280");
  await moving.close();
}

await browser.close();
process.exit(failed ? 1 : 0);
