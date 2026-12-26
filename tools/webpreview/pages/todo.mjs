// SPDX-License-Identifier: MIT
//
// Uses To-do like a finger on a phone and like a keyboard: ticks, moves a late pile, adds a very long
// name, opens the shortened list, the board and the calendar, with letters of twice the size, calm
// motion and nothing on the list yet.
//
//	scripts/port-look.sh tip --script todo.mjs                          on GitHub
//	node tools/webpreview/pages/todo.mjs <url> [folder for pictures]    on a preview that runs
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

// step opens an address in a new window. A step throws what is wrong.
const step = async (name, options, address, does) => {
  const context = await browser.newContext(options);
  const page = await context.newPage();
  const errors = [];
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  page.on("pageerror", (e) => errors.push(e.message));
  try {
    await page.goto(url + address, { timeout: 120000 });
    await page.locator("h1").first().waitFor({ timeout: 120000 });
    await page.locator("[data-row], main h2").first().waitFor({ timeout: 60000 });
    await page.waitForTimeout(1200);
    const skipped = (await does(page)) === "skip";
    if (errors.length) throw new Error(`the console says ${errors[0]}`);
    // Only a build for previews can start without a household.
    console.log(skipped ? "SKIP" : "ok  ", name, skipped ? "this build shows a household here" : "");
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 3).join(" "));
  }
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true });
  await context.close();
};

// until waits for something to become true.
const until = async (what, is) => {
  for (const end = Date.now() + 15000; Date.now() < end;) {
    if (await is().catch(() => false)) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw new Error(`waited in vain for ${what}`);
};
const answer = (page) => page.locator("[data-answer]").first().innerText();
const lead = (page) => page.locator("[data-answer] p").first();
const says = (page, text) => until(`"${text}"`, async () => (await page.locator("body").innerText()).includes(text));

// short is the answer as the design language wants it: at most three lines, with at most one figure.
const short = async (page) => {
  const { lines, figures } = await lead(page).evaluate((e) => ({
    lines: Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)), figures: e.querySelectorAll("strong").length,
  }));
  if (lines > 3 || figures > 1) throw new Error(`the answer has ${lines} lines and ${figures} figures`);
};

// fits checks that nothing is wider than the window, and that axe finds nothing.
const fits = async (page) => {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  if (wide > 0) throw new Error(`the page is ${wide} pixels wider than the window`);
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document.querySelector("[role=dialog]") ?? document.querySelector("main")));
  if (violations.length) throw new Error(`axe: ${violations[0].id}, ${violations[0].nodes[0].html.slice(0, 200)}`);
};

// known are gaps of the shared parts that have an issue. They are printed, so that nobody forgets them,
// but they are not this page's to repair. Anything else that is wrong fails.
const known = [
  { what: /^icon .* 3[12]x4\d$/, issue: "GoWebFrameWidgets#265" },
  { what: /^cut off (List|Board|Calendar)$/, issue: "GoWebFrameWidgets#282" },
  { what: /^torn (calendar .*|(January|February|March|April|May|June|July|August|September|October|November|December))$/, issue: "GoWebFrameWidgets#285" },
];
const judge = (what, found) => {
  const news = found.filter((text) => !known.some((k) => k.what.test(text)));
  for (const k of known) {
    const n = found.filter((text) => k.what.test(text)).length;
    if (n) console.log(`     known: ${n} ${what} (${k.issue})`);
  }
  if (news.length) throw new Error(`${news.length} ${what}: ${news.slice(0, 6).join("; ")}`);
};

// reachable finds what a finger cannot hit well. It asks the window what lies under each point, because
// a control may reach further than it looks. Links inside a sentence are as high as their line.
const reachable = async (page, inside) => {
  const small = await page.locator(inside).evaluateAll(async (roots) => {
    const out = [];
    for (const e of roots.flatMap((root) => [...root.querySelectorAll("a[href], button, input, select, textarea, summary")])) {
      if (e.closest("p, [inert]") || e.disabled || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      e.scrollIntoView({ block: "center" });
      await new Promise((done) => requestAnimationFrame(done));
      const box = e.getBoundingClientRect(), x = box.x + box.width / 2, y = box.y + box.height / 2;
      if (box.width < 2 || box.height < 2) continue;
      const mine = (px, py) => { const at = document.elementFromPoint(px, py); return !!at && (e.contains(at) || [...(e.labels ?? [])].some((label) => label.contains(at))); };
      if (!mine(x, y)) continue;
      const far = (dx, dy) => { let n = 0; while (n < 44 && mine(x + dx * (n + 1), y + dy * (n + 1))) n++; return n; };
      const width = far(-1, 0) + far(1, 0) + 1, height = far(0, -1) + far(0, 1) + 1;
      if (width < 43 || height < 43) out.push(`${/\p{L}/u.test(e.textContent) ? "" : "icon "}${(e.ariaLabel || e.textContent || e.name || e.type).trim().slice(0, 40)} ${width}x${height}`);
    }
    return out;
  });
  judge("smaller than 44 pixels", small);
};
// whole finds what large letters break: words torn apart where nothing divides them with a hyphen, a chosen option outside of its
// strip, and headings, links and buttons that lie on each other.
const whole = async (page, inside = "main") => {
  const found = await page.locator(inside).first().evaluate((root) => {
    const out = [], seen = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true });
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const e = node.parentElement;
      if (!seen(e) || e.getBoundingClientRect().width < 2 || getComputedStyle(e).hyphens === "auto") continue;
      for (const { 0: word, index } of node.data.matchAll(/(?<![\p{L}\p{N}])[\p{L}\p{N}]{2,14}(?![\p{L}\p{N}])/gu)) {
        const range = document.createRange();
        range.setStart(node, index);
        range.setEnd(node, index + word.length);
        const tops = [...range.getClientRects()].filter((r) => r.width > 1).map((r) => r.top);
        if (Math.max(...tops) - Math.min(...tops) > 8) out.push(`torn ${e.closest("[role=grid], table") ? "calendar " : ""}${word}`);
      }
    }
    for (const e of root.querySelectorAll("[aria-pressed=true], [aria-selected=true][role=tab]")) {
      let strip = e.parentElement;
      while (strip && strip !== root && strip.scrollWidth <= strip.clientWidth + 1) strip = strip.parentElement;
      if (!strip || strip === root) continue;
      const at = e.getBoundingClientRect(), box = strip.getBoundingClientRect();
      if (at.left < box.left - 4 || at.right > box.right + 4) out.push(`cut off ${(e.ariaLabel || e.textContent || e.labels?.[0]?.textContent || "").trim()}`);
    }
    // The lines of a text, because the last one often leaves room for a button beside it.
    const lines = (e) => {
      if (e.matches("button") || !e.textContent.trim()) return [e.getBoundingClientRect()];
      const range = document.createRange();
      range.selectNodeContents(e);
      return [...range.getClientRects()];
    };
    const things = [...root.querySelectorAll("h1, h2, h3, a[href], button")].filter(seen);
    for (const [i, a] of things.entries()) for (const b of things.slice(i + 1)) {
      if (a.contains(b) || b.contains(a)) continue;
      if (lines(a).some((p) => lines(b).some((q) => Math.min(p.right, q.right) - Math.max(p.left, q.left) > 4 && Math.min(p.bottom, q.bottom) - Math.max(p.top, q.top) > 4))) {
        out.push(`"${a.textContent.trim().slice(0, 24)}" under "${(b.ariaLabel || b.textContent).trim().slice(0, 24)}"`);
      }
    }
    return out;
  });
  judge("broken by large letters", found);
};
const twice = (page) => page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
const undo = (page) => page.getByRole("button", { name: "Undo" }).last();
const tick = (page) => page.getByRole("checkbox", { name: /^Mark .* as done$/ }).first();
const late = (page) => page.locator('[data-group="overdue"]');
const long = "Donaudampfschifffahrtsgesellschaftskapitaensmuetzenabzeichen and all the other papers that somebody has to find, sort and send to the insurance company before the year ends, twice";

await step("answer and list", phone, "/todo", async (page) => { await short(page); await fits(page); });
await step("a finger reaches everything", phone, "/todo", (page) => reachable(page, "main"));
await step("tick and undo", phone, "/todo", async (page) => {
  const before = await answer(page);
  await tick(page).tap();
  await says(page, "To-do done");
  await until("a new answer", async () => (await answer(page)) !== before);
  await undo(page).tap();
  await until("the answer to return", async () => (await answer(page)) === before);
});
await step("late pile to today and back", phone, "/todo", async (page) => {
  const before = await answer(page);
  const all = parseInt((await late(page).locator("h2").innerText()).match(/\d+/)[0], 10);
  const more = late(page).getByRole("button", { name: /^\d+ more$/ });
  if (all > 11) {
    if ((await late(page).locator("[data-row]").count()) !== 10) throw new Error(`${await late(page).locator("[data-row]").count()} of ${all} are shown at first`);
    await more.tap();
    await until("all late ones", async () => (await late(page).locator("[data-row]").count()) === all);
  }
  await page.getByRole("button", { name: "Move all to today" }).tap();
  await says(page, "Nothing is late.");
  await undo(page).tap();
  await until("the answer to return", async () => (await answer(page)) === before);
});
await step("a very long name", phone, "/todo", async (page) => {
  await page.getByRole("textbox", { name: "Add a to-do" }).fill(`${long} today`);
  await says(page, "Adds “");
  await page.keyboard.press("Enter");
  await says(page, "To-do added");
  await short(page);
  await fits(page);
  await page.getByRole("link", { name: long }).first().tap();
  await page.getByRole("dialog").waitFor();
  await page.waitForTimeout(800);
  await fits(page);
  await reachable(page, "[role=dialog]");
});
await step("a to-do in its drawer", phone, "/todo", async (page) => {
  const before = await answer(page);
  await late(page).locator("[data-row] a").first().tap();
  const dialog = page.getByRole("dialog");
  await dialog.waitFor();
  await page.waitForTimeout(800);
  await fits(page);
  await dialog.getByRole("button", { name: "Mark as done" }).tap();
  await until("a new answer", async () => (await answer(page)) !== before);
  await undo(page).tap();
  await until("the answer to return", async () => (await answer(page)) === before);
});
await step("the form for a new one", phone, "/todo?open=new", async (page) => {
  await page.getByRole("dialog").waitFor();
  await fits(page);
  await reachable(page, "[role=dialog]");
});
await step("board on a phone", phone, "/todo?view=board", async (page) => { await fits(page); await reachable(page, "main"); });
await step("board on a desk", desk, "/todo?view=board", async (page) => {
  const lanes = page.locator('[data-group="high"], [data-group="med"], [data-group="low"]');
  const tops = await lanes.evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().top)));
  if (tops.length !== 3 || new Set(tops).size !== 1) throw new Error(`the lanes stand at ${tops}`);
  await fits(page);
  const row = page.locator('[data-group="high"] [data-row]').first(), id = await row.getAttribute("data-row");
  await row.getByRole("button", { name: /^More for / }).click();
  await page.getByRole("menuitemradio", { name: "Low" }).click();
  await says(page, "Priority changed");
  await until("the row in the other lane or behind its button", async () => (await page.locator(`[data-group="high"] [data-row="${id}"]`).count()) === 0);
  await undo(page).click();
  await until("the row to return", async () => (await page.locator(`[data-group="high"] [data-row="${id}"]`).count()) === 1);
});
await step("calendar on a phone", phone, "/todo?view=calendar", async (page) => {
  await fits(page);
  await reachable(page, "main");
  const days = () => page.locator("[data-group] h2").count(), all = await days();
  if (all < 2) throw new Error(`the whole month has ${all} days with to-dos`);
  await page.locator('td[aria-label*="to-do"]').first().tap();
  await until("only the chosen day", async () => (await days()) === 1);
  await page.getByRole("button", { name: "Show the whole month" }).tap();
  await until("the whole month to return", async () => (await days()) === all);
});
await step("only the keyboard", desk, "/todo", async (page) => {
  await page.keyboard.press("/");
  await until("the search to have the focus", () => page.getByRole("searchbox", { name: "Search to-dos" }).evaluate((e) => e === document.activeElement));
  await page.keyboard.press("Escape");
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press("n");
  const field = page.getByRole("textbox", { name: "Add a to-do" });
  await until("the add field to have the focus", () => field.evaluate((e) => e === document.activeElement));
  await page.keyboard.type("Call the insurer tomorrow");
  await says(page, "Adds “Call the insurer”, due tomorrow.");
  await page.keyboard.press("Enter");
  await says(page, "To-do added");
  await until("an empty field that keeps the focus", () => field.evaluate((e) => e === document.activeElement && e.value === ""));
  const title = late(page).locator("[data-row] a").first();
  await title.focus();
  await page.keyboard.press("ArrowDown");
  await until("the second row", () => late(page).locator("[data-row] a").nth(1).evaluate((e) => e === document.activeElement));
  await page.keyboard.press("Enter");
  await page.getByRole("dialog").waitFor();
  await page.waitForTimeout(500);
  await page.keyboard.press("Escape");
  await until("the drawer to close", async () => (await page.getByRole("dialog").count()) === 0);
  await until("the row to have the focus", () => late(page).locator("[data-row] a").nth(1).evaluate((e) => e === document.activeElement));
  await page.keyboard.press("Space");
  await says(page, "1 selected");
  await page.keyboard.press("Escape");
});
for (const [name, address] of [["list", "/todo"], ["board", "/todo?view=board"], ["calendar", "/todo?view=calendar"], ["form", "/todo?open=new"]]) {
  await step(`letters of twice the size ${name}`, phone, address, async (page) => {
    await twice(page);
    await page.waitForTimeout(800);
    await fits(page);
    await whole(page, name === "form" ? "[role=dialog]" : "main");
  });
}
await step("calm motion", { ...phone, reducedMotion: "reduce" }, "/todo", async (page) => {
  await tick(page).tap();
  await says(page, "To-do done");
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 100).length);
  if (moving) throw new Error(`${moving} things still move`);
  await undo(page).tap();
});
for (const [name, options] of [["phone", phone], ["desk", desk]]) {
  await step(`nothing on the list ${name}`, options, "/todo?start=empty", async (page) => {
    if (await page.locator("[data-row]").count()) return "skip";
    await says(page, "Keep your money chores in one place");
    await fits(page);
    await page.getByRole("textbox", { name: "Add a to-do" }).fill("Call the insurer today");
    await page.keyboard.press("Enter");
    await says(page, "1 to-do is due today.");
  });
}

await browser.close();
process.exit(failed ? 1 : 0);
