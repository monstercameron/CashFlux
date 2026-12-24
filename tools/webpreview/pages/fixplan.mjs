// SPDX-License-Identifier: MIT
//
// Uses Fix my finances on phones, a tablet and a computer: answers the two questions of the example
// household, takes an answer back, opens the sheets by touch and by keyboard, and looks at what fits, what
// a finger can hit, text of 200 %, zoom of 200 %, and motion.
//
//	scripts/port-look.sh tip --script fixplan.mjs                          on GitHub
//	node tools/webpreview/pages/fixplan.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not hold. Needs the packages of e2e, like shots.mjs.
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
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(700);
};
// Every page is a browser of its own, because the answers are kept.
const open = async (width, height, more = {}) => {
  const touch = width < 1000 && !more.mouse;
  const context = await browser.newContext({ viewport: { width, height }, hasTouch: touch, isMobile: touch, colorScheme: more.scheme ?? "light", deviceScaleFactor: more.scale ?? 1, reducedMotion: more.motion ? "no-preference" : "reduce" });
  const page = await context.newPage();
  page.on("pageerror", (e) => { failed++; console.log("FAIL", e.message); });
  // An app that stops at start says why only there, and nothing after it can be checked.
  page.on("console", (m) => { if (m.text().startsWith("panic:")) { console.log("FAIL the app stopped:", m.text()); process.exit(1); } });
  await page.goto(`${url}/plan`);
  await page.waitForSelector("#step", { timeout: 120000 });
  await settled(page);
  return page;
};
const step = async (page, name, does) => {
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(/[^a-z0-9]+/gi, "-")}.png`) });
};
// tall is a picture of the whole page. It comes last on a page, because a new size of the window can
// switch off what makes it a phone.
const tall = async (page, name) => {
  if (!dir) return;
  const { width } = page.viewportSize();
  await page.setViewportSize({ width, height: await page.evaluate(() => Math.min(document.querySelector("main").scrollHeight + 160, 7000)) });
  await page.waitForTimeout(300);
  await page.screenshot({ path: join(dir, `${name}.png`) });
};
const dialog = (page) => page.getByRole("dialog");

// misfits are words that are cut off, leave the window or lie on other words, in the open sheet or on
// the page.
const misfits = (page) => page.evaluate(() => {
  const wrong = [], wide = document.documentElement.clientWidth;
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const seen = (e) => {
    if (!e.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, contentVisibilityAuto: true })) return false;
    for (let at = e; at && at !== document.body; at = at.parentElement) {
      const r = at.getBoundingClientRect();
      if ((r.width <= 2 && r.height <= 2) || getComputedStyle(at).clipPath !== "none") return false;
      if (at.tagName === "DETAILS" && !at.open && !e.closest("summary")) return false;
    }
    return true;
  };
  const words = [];
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const node = walk.currentNode, e = node.parentElement, says = node.data.trim().slice(0, 40);
    if (!says || !seen(e)) continue;
    const range = document.createRange();
    range.selectNodeContents(node);
    // A line box is higher than its letters.
    for (const r of range.getClientRects()) {
      if (r.width < 2 || r.height < 2) continue;
      if (r.right > wide + 1 || r.left < -1) wrong.push(`"${says}" leaves the window`);
      words.push({ node, says, left: r.left, right: r.right, top: r.top + r.height * 0.25, bottom: r.bottom - r.height * 0.2 });
    }
    if (getComputedStyle(e).overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`"${says}" is cut off`);
  }
  for (let i = 0; i < words.length; i++) {
    for (let j = i + 1; j < words.length; j++) {
      const a = words[i], b = words[j];
      if (a.node !== b.node && Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1) wrong.push(`"${a.says}" lies on "${b.says}"`);
    }
  }
  return [...new Set(wrong)].slice(0, 8).join("; ");
});

// tooSmall are the things a finger has less than 44 pixels for, on the page or in the open sheet.
const tooSmall = (page) => page.evaluate(() => {
  if (!matchMedia("(pointer: coarse)").matches) return "this is no touch screen";
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const wrong = [];
  for (const e of root.querySelectorAll("a[href], button, select, summary, input, [role=slider]")) {
    if (!e.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) || e.closest("[aria-hidden=true]")) continue;
    e.scrollIntoView({ block: "center" });
    const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    const cover = getComputedStyle(e, "::after"); // a link can lie over its whole row
    if (cover.position === "absolute" && cover.content !== "none" && parseFloat(cover.width) >= 43.5 && parseFloat(cover.height) >= 43.5) continue;
    const hit = (dx, dy) => { const at = document.elementFromPoint(x + dx, y + dy); return !!at && (e.contains(at) || [...(e.labels ?? [])].some((l) => l.contains(at))); };
    if ((r.width >= 43.5 || (hit(-21, 0) && hit(21, 0))) && (r.height >= 43.5 || (hit(0, -21) && hit(0, 21)))) continue;
    wrong.push(`"${(e.innerText || e.getAttribute("aria-label") || e.id).trim().replace(/\s+/g, " ").slice(0, 40)}" is ${Math.round(r.width)} x ${Math.round(r.height)}`);
  }
  scrollTo(0, 0);
  return wrong.join("; ");
});

const here = (page) => page.evaluate(() => document.querySelector('[data-here="true"]')?.textContent);
const answer = async (page, name) => {
  const button = page.locator("#step").getByRole("button", { name, exact: true });
  if (page.viewportSize().width < 1000 && await page.evaluate(() => matchMedia("(pointer: coarse)").matches)) await button.tap();
  else await button.click();
};
const first = "Cover your insurance deductibles", second = "Get all of your employer's money", third = "Pay off expensive debt";

// arrived says what is wrong after an answer or an Undo: the place on the path, the focus, and whether
// the path and the buttons to press next can be seen.
const arrived = async (page, where, buttons) => {
  const now = await here(page);
  if (now !== where) return `the path is at "${now}", not at "${where}"`;
  return page.evaluate((names) => {
    if (document.activeElement?.id !== "step") return `the focus is on "${document.activeElement?.id || document.activeElement?.tagName}"`;
    const marks = document.querySelector('[data-here="true"]').getBoundingClientRect();
    if (marks.top < 0 || marks.bottom > innerHeight) return "the path is out of view";
    for (const name of names) {
      const b = [...document.querySelectorAll("#step button")].find((e) => e.textContent.trim() === name);
      if (!b) return `there is no button ${name}`;
      const r = b.getBoundingClientRect();
      if (r.top >= innerHeight) continue; // below the fold, one scroll away
      const top = document.elementFromPoint(r.x + r.width / 2, Math.min(r.y + r.height / 2, innerHeight - 1));
      const bar = top?.closest("nav, header"); // the bars of the app stay where they are
      if (top && !b.contains(top) && !bar) return `something lies on ${name}: ${top.textContent.slice(0, 40)}`;
    }
  }, buttons);
};

for (const [width, height] of [[320, 568], [360, 740], [768, 1024], [1280, 900]]) {
  for (const scheme of ["light", "dark"]) {
    const page = await open(width, height, { scheme }), at = `${width} ${scheme}`, touch = width < 1000;
    const fits = async () => await misfits(page) || (touch && await tooSmall(page));
    await step(page, `${at} 1 the first question`, async () => (await here(page)) === first ? misfits(page) : `it begins at "${await here(page)}"`);
    if (touch) await step(page, `${at} 1 a finger can hit everything`, () => tooSmall(page));
    await step(page, `${at} 2 the second question`, async () => {
      await answer(page, "Yes");
      await settled(page);
      if (!(await page.locator("#step").getByText("Answered: Yes.").count())) return "the card does not say what was answered";
      if (await page.getByText("Answer saved").count()) return "a message floats over the page";
      return arrived(page, second, ["Yes", "No", "Not sure", "Does not apply"]);
    });
    await step(page, `${at} 2 it is read out`, () => page.evaluate(() => [...document.querySelectorAll('[aria-live], [role="status"]')].some((e) => e.textContent.includes("Answered: Yes.")) ? "" : "no live region has it"));
    await step(page, `${at} 2 the second question fits`, fits);
    await step(page, `${at} 3 Undo`, async () => {
      await answer(page, "Undo");
      await settled(page);
      if (await page.locator("#step").getByText("Answered:").count()) return "the answer is still named"; // what is read out stays
      return arrived(page, first, ["Yes", "No"]);
    });
    await step(page, `${at} 4 the debts`, async () => {
      await answer(page, "Yes");
      await settled(page);
      await answer(page, "Yes");
      await settled(page);
      return await arrived(page, third, []);
    });
    await step(page, `${at} 4 the debts fit`, fits);
    if (width === 360) {
      await step(page, `${at} 4 a debt has two lines`, () => page.evaluate(() => {
        const heights = [...document.querySelectorAll("#step ul > li")].map((e) => Math.round(e.getBoundingClientRect().height));
        if (heights.length < 5) return `there are ${heights.length} debts`;
        return heights.some((h) => h > 88) ? `they are ${heights.join(", ")} high` : "";
      }));
    }
    await tall(page, `page-${width}-${scheme}`);
    await page.context().close();
  }
}

// Every sheet, by touch and by keyboard.
for (const touch of [true, false]) {
  const page = await open(touch ? 360 : 1280, touch ? 740 : 900), who = touch ? "touch" : "keys";
  const path = page.locator('[data-path] [role="slider"]');
  const sheet = async (back) => {
    await dialog(page).waitFor({ timeout: 30000 });
    await settled(page);
    const wrong = await misfits(page) || (touch && await tooSmall(page));
    if (wrong) return wrong;
    if (!(await page.evaluate(() => !!document.activeElement.closest("[role=dialog]")))) return "the focus stays outside";
    if (touch) await dialog(page).getByRole("button", { name: "Close" }).first().tap();
    else await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "detached", timeout: 10000 });
    await page.waitForTimeout(400);
    if (!(await back.evaluate((e) => e === document.activeElement))) return "the focus does not go back";
  };
  for (let i = 1; i < 9; i++) {
    await step(page, `${who} the sheet of step ${i + 1}`, async () => {
      if (touch) {
        await path.scrollIntoViewIfNeeded();
        const box = await path.boundingBox();
        // A sheet that stayed open after a fault must not spoil the next step.
        if (await dialog(page).count()) { await page.keyboard.press("Escape"); await dialog(page).waitFor({ state: "detached" }); }
        // A finger points at a step, and the words under the path open it.
        await page.touchscreen.tap(box.x + box.width * (i + 0.5) / 9, box.y + box.height / 2);
        const link = page.getByRole("button", { name: "Open this step" });
        await link.tap();
        return sheet(link);
      } else {
        await path.focus();
        await page.keyboard.press("Home");
        for (let n = 0; n < i; n++) await page.keyboard.press("ArrowRight");
        await page.keyboard.press("Enter");
      }
      return sheet(path);
    });
  }
  await step(page, `${who} the sheet of the plans`, async () => {
    const more = page.locator("main").getByRole("button", { name: "More" }).first();
    const plans = page.getByRole("menuitem", { name: "Which plan" });
    if (touch) { await more.tap(); await plans.tap(); }
    else { await more.focus(); await page.keyboard.press("Enter"); await plans.waitFor(); await page.waitForTimeout(200); await plans.focus(); await page.keyboard.press("Enter"); }
    return sheet(more);
  });
  await page.context().close();
}

{
  const page = await open(360, 740);
  await page.addStyleTag({ content: "html{font-size:200% !important}" });
  for (const at of ["the first question", "the second question", "the debts"]) {
    await step(page, `text of 200 percent, ${at}`, async () => {
      if (at !== "the first question") await answer(page, "Yes");
      await settled(page);
      return misfits(page);
    });
  }
  await tall(page, "text-200");
  await page.context().close();
}
{
  const page = await open(640, 450, { scale: 2, mouse: true });
  await step(page, "zoom of 200 percent", () => misfits(page));
  await page.context().close();
}
for (const motion of [true, false]) {
  const page = await open(360, 740, { motion });
  await step(page, motion ? "the path moves, and for less than 400 ms" : "nothing moves with reduced motion", async () => {
    await answer(page, "Yes");
    let last = 0;
    const start = Date.now();
    await page.waitForFunction((where) => document.querySelector('[data-here="true"]')?.textContent === where, second, { polling: 10 });
    const began = Date.now();
    while (Date.now() - began < 1500) {
      if (await page.evaluate(() => document.getAnimations().some((a) => a.playState === "running" && a.effect?.target?.closest?.("[data-path]")))) last = Date.now() - began;
      await page.waitForTimeout(16);
    }
    console.log(`     ${began - start} ms until the next question, and ${last} ms of motion`);
    if (motion && !last) return "nothing moved";
    if (motion ? last > 500 : last) return `it moved for ${last} ms`; // 400, and what the camera takes
  });
  await page.context().close();
}

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
