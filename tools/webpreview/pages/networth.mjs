// SPDX-License-Identifier: MIT
//
// Uses Net worth with a finger, with the keys, with large text and without motion, and takes a picture
// of each state. Tests in testkit cannot see where things lie, what has the focus or what moves.
//
//	scripts/port-look.sh tip --script networth.mjs                          on GitHub
//	node tools/webpreview/pages/networth.mjs <url> [folder for pictures]    on a preview that runs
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

// A browser forgets that it has a touch screen when its size or colours change, so each look is a
// window of its own.
const phone = { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true };
const tablet = { viewport: { width: 768, height: 1024 }, hasTouch: true, isMobile: true };
const desk = { viewport: { width: 1280, height: 900 } };
// A window of 1280 pixels at 200 % has room for 640, drawn twice as large.
const doubled = { viewport: { width: 640, height: 450 }, deviceScaleFactor: 2 };

const settle = (page) => page.waitForTimeout(700);
const search = (page) => new URL(page.url()).search;
const history = (page) => page.locator('[data-showpiece="history"] [role=slider]');

// step opens the page anew, so that no step depends on another. does returns what is wrong, if anything.
const step = async (name, look, does, address = "/networth") => {
  const context = await browser.newContext(look);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  const wrong = [];
  page.on("pageerror", (e) => wrong.push("error: " + e.message.slice(0, 200)));
  page.on("console", (m) => { if (m.type() === "error") wrong.push("console: " + m.text().slice(0, 200)); });
  try {
    await page.goto(url + address, { timeout: 120000 });
    await page.waitForSelector('[data-showpiece="changes"]', { timeout: 120000 });
    await settle(page);
    wrong.push(...[(await does(page)) ?? []].flat());
  } catch (e) {
    wrong.push(String(e).split("\n")[0]);
  }
  if (dir) await page.screenshot({ path: join(dir, `networth-${name.replace(/[^a-z0-9]+/gi, "-")}.png`), fullPage: !address.includes("open=") }).catch(() => {});
  if (wrong.length) failed++;
  console.log(wrong.length ? "FAIL" : "ok  ", name, wrong.join("\n       "));
  await context.close();
};

// layout finds what is wider than the screen, cut off, broken into letters or too small for a finger.
// While a sheet is open it looks only at that.
const layout = (page) => page.evaluate(() => {
  const wrong = [];
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const wide = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  if (wide > 0) wrong.push(`the page is ${wide} px wider than the screen`);
  const shown = (e) => { const r = e.getBoundingClientRect(); return r.width > 1 && r.height > 1 && getComputedStyle(e).visibility !== "hidden"; };
  const name = (e) => `"${(e.getAttribute("aria-label") || e.textContent || e.id).trim().slice(0, 40)}"`;
  for (const e of root.querySelectorAll("*")) {
    if (!shown(e) || ![...e.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim())) continue;
    const look = getComputedStyle(e), box = e.getBoundingClientRect();
    if (e.scrollWidth > e.clientWidth + 1 && look.overflowX !== "visible" && look.display !== "inline") wrong.push(`cut off: ${name(e)}`);
    if (look.position !== "absolute" && (box.right > innerWidth + 1 || box.left < -1)) wrong.push(`off the screen: ${name(e)}`);
    const range = document.createRange();
    range.selectNodeContents(e);
    const lines = new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size;
    if (lines > e.textContent.trim().split(/\s+/).length + 1) wrong.push(`broken into letters: ${name(e)}, ${lines} lines in ${Math.round(box.width)} px`);
  }
  if (matchMedia("(pointer: coarse)").matches) {
    for (const e of root.querySelectorAll("a, button, select, input, summary, [role=slider], [role=radio]")) {
      if (!shown(e)) continue;
      e.scrollIntoView({ block: "center" });
      const box = e.getBoundingClientRect(), x = box.left + box.width / 2, y = box.top + box.height / 2;
      // What a finger hits counts, which can be more than what is drawn: a whole row opens its link.
      const reach = (dx, dy) => {
        let n = 0;
        for (; n < 30; n++) {
          const at = document.elementFromPoint(x + dx * (n + 1), y + dy * (n + 1));
          if (!at || !(at === e || e.contains(at) || at.closest("label")?.contains(e))) break;
        }
        return n;
      };
      const across = reach(-1, 0) + reach(1, 0) + 1, down = reach(0, -1) + reach(0, 1) + 1;
      if (across < 44 || down < 44) wrong.push(`too small for a finger: ${name(e)}, ${across} by ${down} px`);
    }
    scrollTo(0, 0);
  }
  return wrong;
});

for (const [size, look] of [["360", phone], ["768", tablet], ["1280", desk]]) {
  for (const colorScheme of ["light", "dark"]) await step(`${size} ${colorScheme}`, { ...look, colorScheme }, layout);
}
await step("200 percent zoom", doubled, layout);
await step("200 percent text on a phone", phone, async (page) => {
  await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
  await settle(page);
  return layout(page);
});

// The three kinds of sheets, by the thing that opens each.
const sheets = {
  "what this counts": (page) => page.getByRole("link", { name: /^Counts/ }),
  "a reason": (page) => page.locator('[data-showpiece="changes"] li button').first(),
  "an account": (page) => page.locator("#movers li a").first(),
};
for (const [name, find] of Object.entries(sheets)) {
  for (const [way, look] of [["finger", phone], ["finger on a tablet", tablet], ["keys", phone]]) {
    await step(`${name} by ${way}`, look, async (page) => {
      const opener = find(page), sheet = page.locator("[role=dialog]").first();
      if (way === "keys") {
        await opener.focus();
        await page.keyboard.press("Enter");
      } else await opener.tap();
      await sheet.waitFor({ state: "visible" });
      await settle(page);
      const wrong = await layout(page);
      if (!(await page.evaluate(() => !!document.activeElement.closest("[role=dialog]")))) wrong.push("the focus is not in the sheet");
      if (dir) await page.screenshot({ path: join(dir, `networth-sheet-${name}-${way}.png`.replaceAll(" ", "-")) });
      if (way === "keys") await page.keyboard.press("Escape");
      else await page.getByRole("button", { name: "Close" }).first().tap();
      await sheet.waitFor({ state: "hidden" });
      await settle(page);
      if (!(await opener.evaluate((e) => e === document.activeElement))) wrong.push("the focus is not back where the sheet was opened");
      if (search(page) !== "") wrong.push(`the address still has ${search(page)}`);
      return wrong;
    });
  }
}

await step("a stretch by two taps", phone, async (page) => {
  await history(page).scrollIntoViewIfNeeded();
  const box = await history(page).boundingBox();
  for (const part of [0.34, 0.84]) {
    await page.touchscreen.tap(box.x + box.width * part, box.y + box.height * 0.4);
    await settle(page);
  }
  if (!/from=.*to=/.test(search(page))) return `two taps chose nothing: ${search(page)}`;
  if (!(await page.locator('[data-showpiece="changes"] h2').textContent()).startsWith("What changed from")) return "the steps are not about the stretch";
  await page.getByRole("button", { name: "Show all of it" }).tap();
  await settle(page);
  if (search(page) !== "") return `the stretch is still there: ${search(page)}`;
});
await step("a stretch by dragging", desk, async (page) => {
  const box = await history(page).boundingBox(), y = box.y + box.height * 0.4;
  await page.mouse.move(box.x + box.width * 0.2, y);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width * 0.7, y, { steps: 8 });
  await page.mouse.up();
  await settle(page);
  if (!/from=.*to=/.test(search(page))) return `dragging chose nothing: ${search(page)}`;
});
await step("a stretch by keys", phone, async (page) => {
  await history(page).focus();
  for (const key of ["Home", "ArrowRight", "Shift+ArrowRight", "Shift+ArrowRight"]) await page.keyboard.press(key);
  await settle(page);
  if (!/from=.*to=/.test(search(page))) return `the keys chose nothing: ${search(page)}`;
  await page.keyboard.press("Escape");
  await settle(page);
  if (search(page) !== "") return `Escape left ${search(page)}`;
});
await step("what you own and owe", phone, async (page) => {
  const says = () => history(page).getAttribute("aria-valuetext");
  const before = await says();
  await page.getByText("What you own and owe", { exact: true }).tap();
  await settle(page);
  const wrong = await layout(page);
  if (search(page) !== "?view=sides") wrong.push(`the address says ${search(page)}`);
  if (before.includes("You own") || !(await says()).includes("You own")) wrong.push("the picture does not add what is owned");
  return wrong;
});

// moving lists what is animated just after another time is chosen, with how long it takes.
const moving = async (page) => {
  await page.locator("#months").selectOption("12");
  const seen = new Set();
  for (let i = 0; i < 25; i++) {
    for (const ms of await page.evaluate(() => document.getAnimations().map((a) => Number(a.effect?.getComputedTiming().endTime ?? 0)))) seen.add(ms);
    await page.waitForTimeout(20);
  }
  return [...seen];
};
await step("motion", phone, async (page) => {
  const long = (await moving(page)).filter((ms) => ms > 400);
  if (long.length) return `something moves for ${Math.max(...long)} ms`;
});
await step("reduced motion", { ...phone, reducedMotion: "reduce" }, async (page) => {
  const seen = (await moving(page)).filter((ms) => ms > 1);
  if (seen.length) return `something still moves, for ${Math.max(...seen)} ms`;
});

await browser.close();
console.log(failed ? `${failed} steps went wrong` : "all steps are good");
process.exit(failed ? 1 : 0);
