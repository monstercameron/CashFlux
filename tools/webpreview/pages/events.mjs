// SPDX-License-Identifier: MIT
//
// Uses Events with a finger, with the keys, at 200 % and without motion, and takes a picture of each
// state. Tests in testkit cannot see where things lie, what has the focus or what moves.
//
//	scripts/port-look.sh tip --script events.mjs                            on GitHub
//	node tools/webpreview/pages/events.mjs <url> [folder for pictures]    on a preview that runs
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
const nursery = "/events?choose=example-nursery";
const drawer = (page) => page.getByRole("dialog");
const cost = (page) => drawer(page).locator("[data-answer]").textContent();
const boxes = (page) => drawer(page).getByRole("checkbox");
const opened = async (page) => {
  await drawer(page).waitFor({ timeout: 120000 });
  await boxes(page).first().waitFor({ timeout: 120000 });
  await page.waitForTimeout(700);
};
// unticked is the box of the first payment that is not ticked.
const unticked = async (page) => {
  for (const box of await boxes(page).all()) if (!(await box.isChecked())) return box;
};
const wide = (page) => page.evaluate(() => {
  const sheet = document.querySelector("[role=dialog]");
  return Math.max(document.documentElement.scrollWidth - document.documentElement.clientWidth, sheet ? sheet.scrollWidth - sheet.clientWidth : 0);
});

await step("a finger chooses payments", phone, "/events", async (page) => {
  await tap(page, page.getByRole("button", { name: /payments on its days: choose/ }).first());
  await opened(page);
  const before = await cost(page);
  const box = await unticked(page);
  const name = await box.getAttribute("aria-label");
  await tap(page, box);
  if (!(await drawer(page).getByRole("checkbox", { name, exact: true }).first().isChecked())) return `a tap does not tick "${name}"`;
  if ((await cost(page)) === before) return `the cost stays "${before}"`;
  await page.screenshot({ path: join(dir ?? ".", "choosing-on-a-phone.png") });
  await tap(page, drawer(page).getByRole("button", { name: /^Save with/ }));
  await drawer(page).waitFor({ state: "detached", timeout: 10000 });
  await page.waitForTimeout(700);
  if (await page.getByRole("button", { name: /payments on its days: choose/ }).count()) return "the question is still asked after an answer";
  if (!(await page.getByRole("button", { name: "Undo" }).count())) return "there is no way to take it back";
});

await step("fingers find the ticks", phone, nursery, async (page) => {
  await opened(page);
  const small = [];
  for (const control of await drawer(page).locator("input[type=checkbox], button, a").all()) {
    const box = await middle(page, control);
    if (!box) continue;
    const name = (await control.getAttribute("aria-label")) || (await control.textContent());
    const hits = await control.evaluate((e) => {
      const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2;
      const own = e.closest("label") ?? e;
      return [-21, 21].every((d) => { const hit = document.elementFromPoint(x, y + d); return hit && (own.contains(hit) || hit.contains(e) && hit.closest("label")); });
    });
    if (box.height < 44 && !hits) small.push(name.trim().slice(0, 40));
  }
  if (small.length) return `too small for a finger: ${[...new Set(small)].slice(0, 5).join(", ")}`;
});

await step("the keys choose payments", desk, "/events", async (page) => {
  const ask = page.getByRole("button", { name: /payments on its days: choose/ }).first();
  await ask.focus();
  await page.keyboard.press("Enter");
  await opened(page);
  if (!(await drawer(page).evaluate((e) => e.contains(document.activeElement)))) return "the focus is outside of the drawer";
  const before = await cost(page), box = await unticked(page), name = await box.getAttribute("aria-label");
  await box.focus();
  await page.keyboard.press("Space");
  await page.waitForTimeout(700);
  if ((await cost(page)) === before) return "Space does not change the cost";
  const at = await page.evaluate(() => document.activeElement?.getAttribute("aria-label"));
  if (at !== name) return `after Space the focus is at "${at}"`;
  await page.keyboard.press("Escape");
  await page.waitForTimeout(700);
  if (await drawer(page).count()) return "Escape does not close it";
  const back = await page.evaluate(() => document.activeElement?.textContent?.trim());
  if (!/choose$/.test(back ?? "")) return `afterwards the focus is at "${back}"`;
});

const line = (page) => page.getByRole("slider").first();
const spoken = (page) => line(page).getAttribute("aria-valuetext");

await step("the keys walk along the time line", desk, "/events", async (page) => {
  await line(page).focus();
  await page.keyboard.press("Home");
  const first = await spoken(page);
  await page.keyboard.press("End");
  const last = await spoken(page);
  if (first === last) return `the first and the last day read the same: "${first}"`;
  await page.keyboard.press("ArrowLeft");
  if ((await spoken(page)) === last) return "an arrow key does not go to the day before";
});

await step("a finger reads the time line", phone, "/events", async (page) => {
  const box = await middle(page, line(page));
  await page.touchscreen.tap(box.x + box.width * 0.2, box.y + box.height / 2);
  await page.waitForTimeout(400);
  const early = await spoken(page);
  await page.touchscreen.tap(box.x + box.width * 0.8, box.y + box.height / 2);
  await page.waitForTimeout(400);
  if ((await spoken(page)) === early) return `both ends read "${early}"`;
});

await step("another event comes into the picture", desk, "/events?show=example-weekend", async (page) => {
  const title = await page.locator("[data-showpiece=course] h2").textContent();
  if (!title.includes("Weekend away")) return `the picture is about "${title}"`;
});

for (const [name, address] of [["page", "/events"], ["choosing", nursery], ["form", "/events?open=new"]]) {
  await step(`200 percent ${name}`, doubled, address, async (page) => {
    if (address !== "/events") await drawer(page).waitFor({ timeout: 120000 });
    await page.waitForTimeout(700);
    const over = await wide(page);
    if (over > 0) return `it is ${over} pixels wider than its room`;
  });
}

await step("nothing moves for who asked for that", { ...desk, reducedMotion: "reduce" }, "/events", async (page) => {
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
  await page.getByRole("button", { name: /payments on its days: choose/ }).first().click();
  await opened(page);
  await (await unticked(page)).click();
  await page.waitForTimeout(600);
  const moved = await page.evaluate(() => [...window.moved]);
  if (moved.length) return `still moves: ${moved.slice(0, 5).join("; ")}`;
});

await browser.close();
process.exit(failed ? 1 : 0);
