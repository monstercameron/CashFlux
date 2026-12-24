// SPDX-License-Identifier: MIT
//
// Reads Plans like a visitor: what is free, what costs money, side by side on a desk and one below the
// other on a phone, with large letters, with the keyboard and with calm motion.
//
//	scripts/port-look.sh tip --script plans.mjs                          on GitHub
//	node tools/webpreview/pages/plans.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not do what it should. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
const phone = { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true };
const desk = { viewport: { width: 1280, height: 900 } };
let failed = 0;

// step opens the page in a new window. A step throws what is wrong.
const step = async (name, options, does) => {
  const context = await browser.newContext(options);
  const page = await context.newPage();
  const errors = [];
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  page.on("pageerror", (e) => errors.push(e.message));
  try {
    await page.goto(url + "/plans", { timeout: 120000 });
    await page.locator("main").getByText("Full budgeting, goals, and reports").first().waitFor({ timeout: 120000 });
    await page.waitForTimeout(1200);
    await does(page);
    if (errors.length) throw new Error(`the console says ${errors[0]}`);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 3).join(" "));
  }
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true });
  await context.close();
};

// fits checks that nothing is wider than its place, that no word is cut, and that axe finds nothing.
const fits = async (page) => {
  const wide = await page.evaluate(() => {
    const root = document.documentElement;
    if (root.scrollWidth > root.clientWidth) return `the page is ${root.scrollWidth - root.clientWidth} pixels wider than the window`;
    for (const e of document.querySelectorAll("main *")) {
      if (e.clientWidth > 1 && e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflowX !== "visible") return `"${e.textContent.trim().slice(0, 40)}" is cut or scrolls sideways`;
    }
    return "";
  });
  if (wide) throw new Error(wide);
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document.querySelector("main")));
  if (violations.length) throw new Error(`axe: ${violations[0].id}, ${violations[0].nodes[0].html.slice(0, 200)}`);
};
const count = (page, what) => page.locator(`main ${what}`).count();
const twice = (page) => page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });

// clear is what a visitor has to see before scrolling: what is free, and that Cloud cannot be bought.
const clear = async (page) => {
  const price = (await page.locator("main").innerText()).match(/\$(?:34|3)\.\d\d|trial|subscribe\b/i);
  if (price) throw new Error(`the page offers "${price[0]}", and nobody can subscribe`);
  // On a desk the bar of a phone is there, but takes no room.
  const bar = await page.evaluate(() => { const bar = document.querySelector("[data-bottom-bar]")?.getBoundingClientRect(); return bar?.height ? bar.top : innerHeight; });
  for (const text of ["$0, forever", "CashFlux Cloud is not open for subscriptions yet."]) {
    const box = await page.locator("main").getByText(text).first().boundingBox();
    if (!box || box.y + box.height > bar) throw new Error(`"${text}" is not to be seen without scrolling`);
  }
};

for (const colorScheme of ["light", "dark"]) {
  await step(`cards on a phone ${colorScheme}`, { ...phone, colorScheme }, async (page) => {
    if (await count(page, "table")) throw new Error("a phone gets the table");
    if ((await count(page, "h2")) < 2) throw new Error("a plan has no heading");
    await clear(page); await fits(page);
  });
  await step(`table on a desk ${colorScheme}`, { ...desk, colorScheme }, async (page) => {
    if ((await count(page, "table")) !== 1) throw new Error("there is no table");
    await clear(page); await fits(page);
  });
}
await step("table on a tablet", { viewport: { width: 768, height: 1024 } }, fits);
await step("a phone on its side", { ...phone, viewport: { width: 740, height: 360 } }, fits);
for (const [width, options] of [[320, phone], [360, phone], [768, desk], [1280, desk]]) {
  await step(`letters of twice the size ${width}`, { ...options, viewport: { width, height: 800 } }, async (page) => {
    await twice(page);
    await page.waitForTimeout(800);
    await fits(page);
  });
}
await step("a turned phone changes the layout", phone, async (page) => {
  await page.setViewportSize({ width: 1024, height: 740 });
  await page.locator("main table").waitFor({ timeout: 5000 });
  await fits(page);
});
await step("no way leads nowhere", desk, async (page) => {
  if (await count(page, "button")) throw new Error("there is a button, but nothing to buy");
  const links = await page.locator("main a[href]").evaluateAll((all) => all.map((a) => a.getAttribute("href")));
  for (const link of links) {
    await page.goto(url + link, { timeout: 120000 });
    await page.getByRole("heading", { level: 1 }).waitFor({ timeout: 60000 });
    if (/not found|no page/i.test(await page.locator("main").innerText())) throw new Error(`${link} leads nowhere`);
  }
});
for (const [name, options] of [["desk", desk], ["phone", phone]]) {
  await step(`only the keyboard on a ${name}`, options, async (page) => {
    // stop is where the tab key has come to: whether it can be seen and shows that it has the focus.
    const stop = () => page.evaluate(() => {
      const e = document.activeElement;
      if (!e || e === document.body) return null;
      const box = e.getBoundingClientRect(), look = getComputedStyle(e);
      window.stops ??= new Set();
      const again = window.stops.has(e);
      window.stops.add(e);
      return {
        again, name: (e.getAttribute("aria-label") ?? e.textContent).trim().slice(0, 40),
        shown: box.width > 0 && box.bottom > 0 && box.top < innerHeight,
        marked: look.outlineStyle !== "none" || look.boxShadow !== "none",
      };
    });
    let stops = 0;
    for (; stops < 150; stops++) {
      await page.keyboard.press("Tab");
      const at = await stop();
      if (!at || at.again) break;
      if (!at.shown) throw new Error(`"${at.name}" has the focus and is not to be seen`);
      if (!at.marked) throw new Error(`"${at.name}" does not show that it has the focus`);
    }
    if (stops < 3 || stops === 150) throw new Error(`the tab key makes ${stops} stops`);
    const missed = await page.evaluate(() => [...document.querySelectorAll('main a[href], main button, main [tabindex="0"]')]
      .filter((e) => e.checkVisibility() && !window.stops?.has(e)).map((e) => e.textContent.trim().slice(0, 40)));
    if (missed.length) throw new Error(`the tab key does not reach "${missed[0]}"`);
  });
}
await step("calm motion", { ...phone, reducedMotion: "reduce" }, async (page) => {
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 100).length);
  if (moving) throw new Error(`${moving} things still move`);
});

await browser.close();
process.exit(failed ? 1 : 0);
