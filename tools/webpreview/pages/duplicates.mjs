// SPDX-License-Identifier: MIT
//
// Decides pairs on Duplicates like a finger on a phone and like a keyboard: swipes to both sides, a
// swipe that is let go too early, Undo, the keys, the list, calm motion and letters of twice the size.
//
//	scripts/port-look.sh tip --script duplicates.mjs                          on GitHub
//	node tools/webpreview/pages/duplicates.mjs <url> [folder for pictures]    on a preview that runs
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
    await page.goto(url + "/duplicates", { timeout: 120000 });
    await page.waitForSelector("#pair h2", { timeout: 120000 });
    await page.waitForTimeout(500);
    await does(page, context);
    if (errors.length) throw new Error(`the console says ${errors[0]}`);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n")[0]);
  }
  await page.waitForTimeout(1000);
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`) });
  await context.close();
};

const title = (page) => page.locator("#pair h2").textContent();
// place is what stands in the corner of the card, such as "1 of 4", and count its second number.
const place = (page) => page.locator("#pair").evaluate((card) => [...card.querySelectorAll("*")].map((e) => e.textContent.trim()).find((text) => /^\d+ of \d+$/.test(text)));
const count = async (page) => Number((await place(page)).split(" of ")[1]);
// until waits for something to become what it should be.
const until = async (what, get, want) => {
  let got;
  for (const end = Date.now() + 15000; Date.now() < end;) {
    got = await get().catch(() => undefined);
    if (got === want) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw new Error(`${what} is "${got}" and not "${want}"`);
};
const focused = (page) => page.evaluate(() => document.activeElement?.id);
// inView checks that the name of the pair can be read: below the bar at the top, and in the window.
const inView = async (page) => {
  await page.waitForTimeout(600);
  const [top, bar, high] = await page.evaluate(() => [document.querySelector("#pair h2").getBoundingClientRect().top, document.querySelector("header").getBoundingClientRect().bottom, innerHeight]);
  if (top < bar || top > high / 2) throw new Error(`the name of the pair is at ${Math.round(top)} pixels, with the bar down to ${Math.round(bar)}`);
};
const undo = (page) => page.getByRole("button", { name: "Undo" });

// swipe draws a finger over the card, by as many pixels as said.
const swipe = async (page, context, by) => {
  const box = await page.locator("#pair").boundingBox();
  const finger = await context.newCDPSession(page);
  const x = by > 0 ? 60 : 300, y = Math.max(box.y, 0) + 150;
  const at = (type, far) => finger.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: x + far, y }] });
  await at("touchStart", 0);
  for (let i = 1; i <= 12; i++) {
    await at("touchMove", (by * i) / 12);
    await page.waitForTimeout(16);
  }
  if (dir) await page.screenshot({ path: join(dir, `held-${by}.png`) });
  await at("touchEnd", by);
};

// decided checks what one decision does, and that Undo takes it back.
const decided = async (page, before, press) => {
  await until("the number of pairs", () => count(page), before.count - 1);
  await until("the focus", () => focused(page), "pair");
  await inView(page);
  if ((await place(page)) !== `1 of ${before.count - 1}`) throw new Error(`the next card is ${await place(page)}`);
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document.querySelector("main")));
  if (violations.length) throw new Error(`after the decision: ${violations[0].id}, ${violations[0].nodes[0].html.slice(0, 160)}`);
  await press(undo(page));
  await until("the number of pairs after Undo", () => count(page), before.count);
  await until("the card after Undo", () => title(page), before.title);
};
const now = async (page) => ({ count: await count(page), title: await title(page) });
const tap = (button) => button.tap();
const click = (button) => button.click();

await step("swipe left and undo", phone, async (page, context) => {
  const before = await now(page);
  await swipe(page, context, -220);
  await decided(page, before, tap);
});
await step("swipe right and undo", phone, async (page, context) => {
  const before = await now(page);
  await swipe(page, context, 220);
  await decided(page, before, tap);
});
await step("swipe let go early", phone, async (page, context) => {
  const before = await now(page);
  await swipe(page, context, 40);
  await page.waitForTimeout(1500);
  if ((await count(page)) !== before.count || (await title(page)) !== before.title) throw new Error("it decided the pair");
});
await step("tap in the list", phone, async (page) => {
  const row = page.getByRole("link", { name: /^Fiberline/ }).first();
  await row.scrollIntoViewIfNeeded();
  await row.tap();
  await until("the card", async () => (await title(page)).startsWith("Fiberline"), true);
  await until("the focus", () => focused(page), "pair");
  await inView(page);
});
await step("key K and undo", desk, async (page) => {
  const before = await now(page);
  await page.keyboard.press("k");
  await decided(page, before, click);
});
await step("key M and undo", desk, async (page) => {
  const before = await now(page);
  await page.keyboard.press("m");
  await decided(page, before, click);
});
await step("key S", desk, async (page) => {
  const before = await now(page);
  await page.keyboard.press("s");
  await until("the card", () => place(page), `2 of ${before.count}`);
  await until("the focus", () => focused(page), "pair");
  await inView(page);
  if ((await count(page)) !== before.count) throw new Error("it decided the pair");
});
await step("calm motion", { ...desk, reducedMotion: "reduce" }, async (page) => {
  const before = await now(page);
  await page.keyboard.press("m");
  await decided(page, before, click);
});
// Keeping both of a pair can settle others with the same two names. The next card is always one that waits.
await step("all decided", desk, async (page) => {
  for (let left = await count(page), last = false; !last;) {
    await page.keyboard.press("k");
    await until("the next card or the end", async () => {
      last = await page.locator("#pair").count() === 0;
      return last || (await place(page))?.startsWith("1 of ") && (await count(page)) < left;
    }, true);
    if (!last) left = await count(page);
  }
  await page.getByText("Nothing looks entered twice.").first().waitFor({ timeout: 15000 });
});
await step("letters of twice the size", phone, async (page) => {
  await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
  await page.waitForTimeout(1000);
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  if (dir) await page.locator("#pair").screenshot({ path: join(dir, "large.png") });
  if (wide > 0) throw new Error(`the page is ${wide} pixels wider than the screen`);
});

await browser.close();
process.exit(failed ? 1 : 0);
