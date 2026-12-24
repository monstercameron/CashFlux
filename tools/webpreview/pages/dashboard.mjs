// SPDX-License-Identifier: MIT
//
// Uses Home with a finger, with the keys, with large text, with very long names and amounts and without
// any records, and takes a picture of each state. Tests in testkit cannot see where things lie, what has
// the focus or what moves.
//
//	scripts/port-look.sh tip --script dashboard.mjs                          on GitHub
//	node tools/webpreview/pages/dashboard.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not do what it should. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { availableParallelism } from "node:os";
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
const cash = (page) => page.locator('[data-showpiece="cash"] [role=slider]');

// step puts a step in line. Each opens the page anew, so that none depends on another and several can
// run at once. Those about motion look every few milliseconds and run by themselves.
const steps = [];
const step = (...what) => { steps.push(what); };

// run does a step. does returns what is wrong, if anything.
const run = async (name, look, does, address = "/", ready = '[data-showpiece="cash"]') => {
  const context = await browser.newContext(look);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  const wrong = [];
  page.on("pageerror", (e) => wrong.push("error: " + e.message.slice(0, 200)));
  page.on("console", (m) => { if (m.type() === "error" || m.text().includes("duplicate id")) wrong.push("console: " + m.text().slice(0, 200)); });
  try {
    await page.goto(url + address, { timeout: 120000 });
    await page.waitForSelector(ready, { timeout: 120000 });
    await settle(page);
    wrong.push(...[(await does(page)) ?? []].flat());
  } catch (e) {
    wrong.push(String(e).split("\n")[0]);
  }
  if (dir) await page.screenshot({ path: join(dir, `dashboard-${name.replace(/[^a-z0-9]+/gi, "-")}.png`), fullPage: !address.includes("open=") }).catch(() => {});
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
  const shown = (e) => { const r = e.getBoundingClientRect(); return e.checkVisibility() && r.width > 1 && r.height > 1 && getComputedStyle(e).visibility !== "hidden"; };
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
  if (root.matches("main")) {
    const end = (e) => e.getBoundingClientRect().bottom + scrollY, words = [...root.querySelectorAll("*")].filter((e) => shown(e) && [...e.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim()));
    const last = Math.max(...words.map(end)), blank = Math.round(document.documentElement.scrollHeight - Math.max(last, innerHeight));
    if (blank > 160) {
      const why = [...document.querySelectorAll("body *")].filter((e) => end(e) > last + 160).slice(-4).map((e) => `${e.tagName} ${e.id} ${getComputedStyle(e).position} ${Math.round(e.getBoundingClientRect().height)} px, ends at ${Math.round(end(e))}, ${name(e)}`);
      wrong.push(`${blank} px of nothing below the last words, which end at ${Math.round(last)}: ${why.join("; ")}`);
    }
  }
  if (matchMedia("(pointer: coarse)").matches) {
    for (const e of root.querySelectorAll("a, button, select, input, summary, [role=slider], [role=radio]")) {
      if (!shown(e)) continue;
      e.scrollIntoView({ block: "center" });
      // A link among words breaks like them, so its longest line counts. It would cover the lines around
      // it if it were as tall as a button (WCAG 2.5.5 and 2.5.8 leave such links out).
      const among = e.matches("a") && getComputedStyle(e).display === "inline" && [...e.parentElement.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
      const box = among ? [...e.getClientRects()].sort((a, b) => b.width - a.width)[0] : e.getBoundingClientRect();
      const x = box.left + box.width / 2, y = box.top + box.height / 2;
      // What a finger hits counts, which can be more than what is drawn: a whole row opens its link.
      const reach = (dx, dy) => {
        let n = 0;
        for (; n < 30; n++) {
          const at = document.elementFromPoint(x + dx * (n + 1), y + dy * (n + 1));
          if (!at || !(at === e || e.contains(at) || [...(e.labels ?? [])].some((l) => l.contains(at)))) break;
        }
        return n;
      };
      const across = reach(-1, 0) + reach(1, 0) + 1, down = reach(0, -1) + reach(0, 1) + 1;
      if (across < 44 || down < (among ? 24 : 44)) wrong.push(`too small for a finger: ${name(e)}, ${across} by ${down} px`);
    }
    scrollTo(0, 0);
  }
  return wrong;
});

// stretch gives every amount ten digits and every record a name of seventy letters.
const stretch = () => {
  const walk = document.createTreeWalker(document.querySelector("main"), NodeFilter.SHOW_TEXT), nodes = [];
  while (walk.nextNode()) nodes.push(walk.currentNode);
  for (const n of nodes) {
    n.data = n.data.replace(/\$[\d,]+(\.\d\d)?/g, () => "$1,234,567.89");
    const word = n.parentElement;
    if (word.closest("[data-row], li li") && word.closest("a, strong, b") && !word.closest("p, button, svg, [role=alert]") && n.data.length > 5 && !n.data.includes("$")) {
      n.data = "Donaudampfschifffahrtsgesellschaft and the household of the grandparents";
    }
  }
};

for (const [size, look] of [["360", phone], ["768", tablet], ["1280", desk]]) {
  for (const colorScheme of ["light", "dark"]) await step(`${size} ${colorScheme}`, { ...look, colorScheme }, layout);
  await step(`long names and amounts at ${size}`, look, async (page) => {
    await page.evaluate(stretch);
    await settle(page);
    return layout(page);
  });
  await step(`empty at ${size}`, look, async (page) => {
    const wrong = await layout(page);
    const ways = [page.getByRole("link", { name: "Set up in a few minutes" }), page.getByRole("button", { name: "Look around in a sample household" })];
    for (const way of ways) {
      const box = await way.boundingBox();
      if (!box || box.y + box.height > look.viewport.height - (look.viewport.width < 768 ? 60 : 0)) wrong.push(`"${await way.innerText()}" needs scrolling`);
    }
    await page.locator("[data-showpiece=example]").waitFor();
    // Every amount belongs to the example, which says that it is one.
    const own = await page.evaluate(() => {
      const main = document.querySelector("main").cloneNode(true);
      main.querySelectorAll("[data-showpiece=example]").forEach((e) => e.remove());
      return main.textContent;
    });
    if (own.includes("$")) wrong.push("an empty Home has amounts of its own");
    return wrong.concat(await layout(page));
  }, "/?start=empty", "main a[href='/setup']");
}
await step("200 percent zoom", doubled, layout);
for (const [where, address, ready] of [["", "/", undefined], [" of an empty Home", "/?start=empty", "main a[href='/setup']"]]) {
  await step(`200 percent text on a phone${where}`, phone, async (page) => {
    await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
    await settle(page);
    return layout(page);
  }, address, ready);
}
await step("the first step", phone, async (page) => {
  await page.getByRole("link", { name: "Set up in a few minutes" }).tap();
  await page.waitForURL("**/setup*");
}, "/?start=empty", "main a[href='/setup']");

for (const [way, look] of [["finger", phone], ["finger on a tablet", tablet], ["keys", phone]]) {
  await step(`worth a look by ${way}`, look, async (page) => {
    const opener = page.getByRole("link", { name: /^\d+ (more )?things? to look at$/ }).first(), sheet = page.locator("[role=dialog]").first();
    if (way === "keys") {
      await opener.focus();
      await page.keyboard.press("Enter");
    } else await opener.tap();
    await sheet.waitFor({ state: "visible" });
    await settle(page);
    const wrong = await layout(page);
    if (!(await page.evaluate(() => !!document.activeElement.closest("[role=dialog]")))) wrong.push("the focus is not in the sheet");
    if (dir) await page.screenshot({ path: join(dir, `dashboard-sheet-${way}.png`.replaceAll(" ", "-")) });
    await sheet.getByText("What shows up here").click();
    await settle(page);
    wrong.push(...await layout(page));
    if (way === "keys") await page.keyboard.press("Escape");
    else await page.getByRole("button", { name: "Close" }).first().tap();
    await sheet.waitFor({ state: "hidden" });
    await settle(page);
    if (!(await opener.evaluate((e) => e === document.activeElement))) wrong.push("the focus is not back where the sheet was opened");
    if (search(page) !== "") wrong.push(`the address still has ${search(page)}`);
    return wrong;
  });
}
for (const open of ["/?open=tiles", "/?edit=budgets"]) await step(`the sheet of ${open.slice(2)}`, phone, layout, open);

await step("the days of the cash by keys", phone, async (page) => {
  await cash(page).focus();
  const says = () => cash(page).getAttribute("aria-valuetext");
  await page.keyboard.press("Home");
  const first = await says();
  await page.keyboard.press("ArrowRight");
  const second = await says();
  if (!first || first === second) return `the keys do not go from day to day: ${first}, ${second}`;
});
await step("the days of the cash by touch", phone, async (page) => {
  await cash(page).scrollIntoViewIfNeeded();
  const box = await cash(page).boundingBox(), says = () => cash(page).getAttribute("aria-valuetext");
  await page.touchscreen.tap(box.x + box.width * 0.1, box.y + box.height * 0.4);
  await settle(page);
  const early = await says();
  await page.touchscreen.tap(box.x + box.width * 0.5, box.y + box.height * 0.4);
  await settle(page);
  if (early === (await says())) return `a tap reads out nothing else than ${early}`;
});
await step("a to-do is done, and Undo brings it back", phone, async (page) => {
  const boxes = page.locator("main [role=checkbox], main input[type=checkbox]"), name = await boxes.first().getAttribute("aria-label");
  await boxes.first().tap();
  await page.getByRole("button", { name: "Undo" }).first().waitFor();
  await settle(page);
  if (await page.getByLabel(name, { exact: true }).count()) return `"${name}" is still there`;
  await page.getByRole("button", { name: "Undo" }).first().tap();
  await page.getByLabel(name, { exact: true }).first().waitFor();
});

// A tile that somebody makes in Studio shows on Home and is arranged there like the others. Loading a page
// would forget it, so the way from Studio to Home is a link.
const made = "Money for each day";
const large = (page) => page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
for (const [way, look] of [["finger", phone], ["finger and large text", phone], ["keys", desk]]) {
  await step(`a tile from Studio by ${way}`, look, async (page) => {
    const wrong = [], tile = page.locator("main li[data-tile^='us:']"), sheet = page.locator("[role=dialog]").first();
    const press = async (control) => {
      await control.scrollIntoViewIfNeeded();
      if (way === "keys") {
        // An open menu follows the arrows, and Enter chooses the entry that they reached.
        const there = () => control.evaluate((e) => e === document.activeElement);
        if ((await control.getAttribute("role")) !== "menuitem") await control.focus();
        for (let i = 0; i < 12 && !(await there()); i++) await page.keyboard.press("ArrowDown");
        if (!(await there())) throw new Error("the arrows do not reach an entry of the menu");
        await page.keyboard.press("Enter");
      } else await control.tap();
      await settle(page);
    };
    const picture = async (name) => { if (dir) await page.screenshot({ path: join(dir, `dashboard-own-${name}-${way}.png`.replaceAll(" ", "-")) }); };
    await page.getByLabel("Title", { exact: false }).first().fill(made);
    await press(page.getByRole("button", { name: "Save tile" }));
    await press(page.locator("a[href='/']:visible").first());
    await page.waitForSelector('[data-showpiece="cash"]');
    if (way.includes("large")) await large(page);
    await settle(page);
    await tile.waitFor();
    // Its message lies over the middle of a phone at large text, where layout measures.
    const message = page.locator("[data-toast-width] button").last();
    if (await message.isVisible()) await press(message);
    await tile.scrollIntoViewIfNeeded();
    const text = await tile.innerText();
    if (!text.includes(made) || !/\$[\d,.]+/.test(text)) wrong.push(`the tile says ${text}`);
    wrong.push(...await layout(page));
    await tile.scrollIntoViewIfNeeded();
    await picture("tile");

    await press(page.getByRole("main").getByRole("button", { name: /^More/ }).first());
    await press(page.getByRole("menuitem", { name: "Arrange tiles" }));
    await sheet.waitFor();
    const menu = sheet.getByRole("button", { name: `More for ${made}` });
    await menu.scrollIntoViewIfNeeded();
    wrong.push(...await layout(page));
    await press(menu);
    for (const entry of ["Change in Studio", "Take off"]) if (!(await page.getByRole("menuitem", { name: entry }).count())) wrong.push(`the menu has no "${entry}"`);
    await picture("menu");
    await press(page.getByRole("menuitem", { name: "Take off" }));
    await tile.waitFor({ state: "detached" });
    await press(sheet.getByRole("button", { name: `Add ${made}` }));
    await tile.waitFor({ state: "attached" });
    return wrong;
  }, "/studio?edit=new&from=daily&on=home", "text=Save tile");
}

// moving lists what is animated after another day of the cash is chosen, with how long it takes.
const moving = async (page) => {
  await cash(page).focus();
  const seen = new Set();
  for (let i = 0; i < 25; i++) {
    if (i < 5) await page.keyboard.press("ArrowLeft");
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

const alone = steps.filter(([name]) => name.includes("motion")), together = steps.filter((what) => !alone.includes(what));
await Promise.all(Array.from({ length: Math.min(4, availableParallelism()) }, async () => {
  while (together.length) await run(...together.shift());
}));
for (const what of alone) await run(...what);
await browser.close();
console.log(failed ? `${failed} steps went wrong` : "all steps are good");
process.exit(failed ? 1 : 0);
