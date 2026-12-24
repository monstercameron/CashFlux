// SPDX-License-Identifier: MIT
//
// Uses Notifications like a finger on a phone and like a keyboard: dismisses and hides alerts and takes
// that back, opens one, the past ones and the shortened list, with letters of twice the size, a very
// long name, calm motion and nothing to say.
//
//	scripts/port-look.sh tip --script notifications.mjs                          on GitHub
//	node tools/webpreview/pages/notifications.mjs <url> [folder for pictures]    on a preview that runs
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
// whole finds what large letters break: words torn apart without a hyphen, a chosen option outside of its
// strip, and headings, links and buttons that lie on each other.
const whole = async (page, inside = "main") => {
  const found = await page.locator(inside).first().evaluate((root) => {
    const out = [], seen = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true });
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const e = node.parentElement;
      if (!seen(e) || e.getBoundingClientRect().width < 2) continue;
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
    const things = [...root.querySelectorAll("h1, h2, h3, a[href], button")].filter(seen);
    for (const [i, a] of things.entries()) for (const b of things.slice(i + 1)) {
      if (a.contains(b) || b.contains(a)) continue;
      const p = a.getBoundingClientRect(), q = b.getBoundingClientRect();
      if (Math.min(p.right, q.right) - Math.max(p.left, q.left) > 4 && Math.min(p.bottom, q.bottom) - Math.max(p.top, q.top) > 4) {
        out.push(`"${a.textContent.trim().slice(0, 24)}" under "${(b.ariaLabel || b.textContent).trim().slice(0, 24)}"`);
      }
    }
    return out;
  });
  judge("broken by large letters", found);
};
const twice = (page) => page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
const undo = (page) => page.getByRole("button", { name: "Undo" }).last();
const rows = (page) => page.locator("[data-group] [data-row]");
const urgent = (page) => page.locator('[data-group="critical"]');
const first = (page) => rows(page).first();
const long = "Donaudampfschifffahrtsgesellschaftskapitaensmuetzenabzeichen and all the other papers that somebody has to find, sort and send to the insurance company before the year ends, twice";

// goes presses something that takes the first alert away, and checks that Undo brings it back.
const goes = async (page, message, press) => {
  const id = await first(page).getAttribute("data-row"), before = await answer(page);
  const there = () => page.locator(`[data-group] [data-row="${id}"]`).count();
  await press();
  await says(page, message);
  await until("the alert to go", async () => (await there()) === 0);
  await until("the answer to follow", async () => (await answer(page)) !== before);
  await undo(page).tap();
  await until("the alert to return", async () => (await there()) === 1);
  await until("the answer to return", async () => (await answer(page)) === before);
};

await step("answer and list", phone, "/notifications", async (page) => { await short(page); await fits(page); });
await step("a finger reaches everything", phone, "/notifications", (page) => reachable(page, "main"));
await step("what settles an alert is in sight", phone, "/notifications", async (page) => {
  const bare = await rows(page).evaluateAll((all) => all.filter((row) => !row.querySelector("a[href], button")).length);
  if (bare) throw new Error(`${bare} alerts cannot be opened or settled`);
  const cut = await page.locator("[data-row] [role=group] :is(a, button)").evaluateAll((all) => all.filter((e) => { const r = e.getBoundingClientRect(); return r.left < 0 || r.right > innerWidth; }).length);
  if (cut) throw new Error(`${cut} buttons are cut off`);
});
await step("dismiss and undo", phone, "/notifications", (page) => goes(page, "dismissed", async () => {
  await first(page).getByRole("button", { name: /^More for / }).tap();
  await page.getByRole("menuitem", { name: /^Dismiss/ }).tap();
}));
await step("hide and undo", phone, "/notifications", (page) => goes(page, "Hidden for a week", async () => {
  await first(page).getByRole("button", { name: /^More for / }).tap();
  await page.getByRole("menuitem", { name: "In a week" }).tap();
}));
await step("dismiss all and undo", phone, "/notifications", async (page) => {
  const before = await answer(page);
  await page.getByRole("button", { name: /^More/ }).first().tap();
  await page.getByRole("menuitem", { name: "Dismiss all" }).tap();
  await says(page, "Alerts appear here");
  await says(page, "Nothing needs you right now.");
  await undo(page).tap();
  await until("the answer to return", async () => (await answer(page)) === before);
});
await step("one alert in its drawer", phone, "/notifications", async (page) => {
  await first(page).getByRole("link").first().tap();
  await page.getByRole("dialog").waitFor();
  await page.waitForTimeout(800);
  await fits(page);
  await reachable(page, "[role=dialog]");
});
await step("a long group is shortened", phone, "/notifications", async (page) => {
  for (const group of await page.locator("[data-group]").all()) {
    const all = parseInt((await group.locator("h2").innerText()).match(/\d+/)?.[0] ?? "0", 10), shown = await group.locator("[data-row]").count();
    if (shown > 7) throw new Error(`${shown} of ${all} rows are shown at first`);
  }
});
await step("a very long name", phone, "/todo", async (page) => {
  await page.getByRole("textbox", { name: "Add a to-do" }).fill(`${long} today`);
  await page.keyboard.press("Enter");
  await says(page, "To-do added");
  // Inside the app, so that the new to-do is still there.
  await page.evaluate(() => { history.pushState({}, "", "/notifications"); dispatchEvent(new PopStateEvent("popstate", { state: {} })); });
  await urgent(page).waitFor({ timeout: 30000 });
  await page.waitForTimeout(1000);
  await short(page);
  await fits(page);
});
await step("history", phone, "/notifications?view=history", async (page) => {
  await fits(page);
  await reachable(page, "main");
  await page.getByRole("searchbox").fill("zebra");
  await says(page, "No past alert matches");
});
await step("only the keyboard", desk, "/notifications", async (page) => {
  const titles = rows(page).locator("a[data-walk], a").first();
  await titles.focus();
  await page.keyboard.press("Enter");
  await page.getByRole("dialog").waitFor();
  await page.waitForTimeout(500);
  await page.keyboard.press("Escape");
  await until("the drawer to close", async () => (await page.getByRole("dialog").count()) === 0);
  await until("the row to have the focus", () => titles.evaluate((e) => e === document.activeElement));
  await page.keyboard.press("ArrowDown");
  await until("another row", () => titles.evaluate((e) => e !== document.activeElement && !!document.activeElement.closest("[data-row]")));
});
for (const [name, address] of [["now", "/notifications"], ["history", "/notifications?view=history"]]) {
  await step(`letters of twice the size ${name}`, phone, address, async (page) => {
    await twice(page);
    await page.waitForTimeout(800);
    await fits(page);
    await whole(page);
  });
}
await step("calm motion", { ...phone, reducedMotion: "reduce" }, "/notifications", async (page) => {
  await first(page).getByRole("button", { name: /^More for / }).tap();
  await page.getByRole("menuitem", { name: /^Dismiss/ }).tap();
  await says(page, "dismissed");
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 100).length);
  if (moving) throw new Error(`${moving} things still move`);
  await undo(page).tap();
});
for (const [name, options] of [["phone", phone], ["desk", desk]]) {
  await step(`nothing to say ${name}`, options, "/notifications?start=empty", async (page) => {
    if (await rows(page).count()) return "skip";
    await says(page, "Alerts appear here");
    await short(page);
    await fits(page);
  });
}

await browser.close();
process.exit(failed ? 1 : 0);
