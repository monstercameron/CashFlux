// SPDX-License-Identifier: MIT
//
// Uses Financial health on phones, a tablet and a computer: what fits, what a finger can hit, the slider
// that tries a change, every sheet by touch and by keyboard, text of 200 %, zoom of 200 %, and motion. It
// adds up the parts of the dial and compares them with the score. It saves nothing.
//
//	scripts/port-look.sh tip --script health.mjs                          on GitHub
//	node tools/webpreview/pages/health.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not hold. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, writeFileSync } from "node:fs";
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
const open = async (width, height, more = {}) => {
  const touch = width < 1000 && !more.mouse;
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: touch, isMobile: touch, colorScheme: more.scheme ?? "light", deviceScaleFactor: more.scale ?? 1, reducedMotion: more.motion ? "no-preference" : "reduce" });
  await visit(page, more.address);
  return page;
};
const visit = async (page, address = "") => {
  await page.goto(`${url}/health${address}`);
  await page.waitForSelector("[data-dial]", { timeout: 120000 });
  await settled(page);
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

// alike tells whether two pictures look the same. A browser draws a round corner up to 2 of 255 lighter or
// darker from one time to the next. A letter that is cut off differs by more than 200.
const table = await browser.newPage();
const alike = (a, b) => table.evaluate(async (two) => {
  const [p, q] = await Promise.all(two.map(async (data) => {
    const image = new Image();
    image.src = `data:image/png;base64,${data}`;
    await image.decode();
    const canvas = document.createElement("canvas");
    [canvas.width, canvas.height] = [image.width, image.height];
    const pen = canvas.getContext("2d");
    pen.drawImage(image, 0, 0);
    return pen.getImageData(0, 0, image.width, image.height);
  }));
  return p.width === q.width && p.height === q.height && p.data.every((v, i) => Math.abs(v - q.data[i]) <= 8);
}, [a, b].map((picture) => picture.toString("base64")));

// cut finds names that are cut off in the choice of a part. They are not text on the page, so pictures tell:
// a name that looks the same with more room after it was whole. The last one is far too long and has to be
// found, or the check sees nothing.
const cut = async (page) => {
  const choice = page.locator("#change"), wrong = [];
  const long = "A name that is far too long for any choice on any window of this check, whatever its letters";
  const names = await choice.evaluate((e) => [...e.options].map((o) => o.text));
  if (names.length < 6) wrong.push(`only ${names.length} names in the choice`);
  const was = await choice.evaluate((e) => e.selectedOptions[0].text);
  await choice.evaluate((e) => e.scrollIntoView({ block: "center", behavior: "instant" }));
  // A picture counts when the next one is the same: then nothing on the page moves any more.
  const look = async (name, room) => {
    await choice.evaluate((e, [name, room]) => {
      e.selectedOptions[0].text = name;
      e.style.paddingRight = room;
    }, [name, room]);
    let last = await choice.screenshot({ animations: "disabled" });
    for (let i = 0; i < 10; i++) {
      const next = await choice.screenshot({ animations: "disabled" });
      if (await alike(next, last)) return next;
      last = next;
      await page.waitForTimeout(100);
    }
    throw new Error("the choice does not come to rest");
  };
  for (const name of [...names, long]) {
    const here = await look(name, ""), roomy = await look(name, "0px"), same = await alike(here, roomy);
    if (name !== long && !same) {
      wrong.push(`"${name}" is cut off in its choice`);
      const at = `cut-${page.viewportSize().width}-${name.replaceAll(" ", "-")}`;
      if (dir) for (const [kind, picture] of [["here", here], ["roomy", roomy]]) writeFileSync(join(dir, `${at}-${kind}.png`), picture);
    }
    if (name === long && same) wrong.push("a name that is too long was not noticed");
  }
  await look(was, "");
  return wrong.join("; ");
};
const whole = async (page) => [await misfits(page), await cut(page)].filter(Boolean).join("; ");

// misfits are words that are cut off, leave the window or lie on other words, in the open sheet or on
// the page. The dial is measured too: its words stay clear of the ring.
const misfits = (page) => page.evaluate(() => {
  const wrong = [], wide = document.documentElement.clientWidth;
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = [...document.querySelectorAll("[role=dialog]")].find((e) => e.checkVisibility({ checkVisibilityCSS: true }) && e.getBoundingClientRect().height > 2) ?? document.querySelector("main");
  const seen = (e) => {
    if (!e.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, contentVisibilityAuto: true })) return false;
    for (let at = e; at && at !== document.body; at = at.parentElement) {
      const r = at.getBoundingClientRect();
      if ((r.width <= 2 && r.height <= 2) || getComputedStyle(at).clipPath !== "none") return false;
      if (at.tagName === "DETAILS" && !at.open && !e.closest("summary")) return false;
    }
    return true;
  };
  // Words end inside the card or the box they stand in, which would cut them off or let them hang out.
  const leaves = (e, r) => {
    for (let at = e; at && at !== root; at = at.parentElement) {
      const style = getComputedStyle(at), box = at.getBoundingClientRect();
      if (/auto|scroll/.test(style.overflowX)) return false;
      if (!/hidden|clip/.test(style.overflowX) && !parseFloat(style.borderTopLeftRadius)) continue;
      if (r.right > box.right + 1 || r.left < box.left - 1) return true;
    }
    return false;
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
      if (leaves(e, r)) wrong.push(`"${says}" runs over the edge of its card`);
      words.push({ node, says, left: r.left, right: r.right, top: r.top + r.height * 0.25, bottom: r.bottom - r.height * 0.2 });
    }
    if (getComputedStyle(e).overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`"${says}" is cut off`);
  }
  // Without words the check would pass for the wrong reason.
  if (words.length < 5) wrong.push(`only ${words.length} words were found`);
  for (let i = 0; i < words.length; i++) {
    for (let j = i + 1; j < words.length; j++) {
      const a = words[i], b = words[j];
      if (a.node !== b.node && Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1) wrong.push(`"${a.says}" lies on "${b.says}"`);
    }
  }
  const dial = document.querySelector("[data-dial]");
  if (dial && root.contains(dial)) {
    const box = dial.getBoundingClientRect(), one = box.width / 400, x = box.x + 200 * one, y = box.y + 200 * one;
    for (const w of words.filter((w) => dial.contains(w.node))) {
      const near = Math.hypot(Math.max(w.left - x, 0, x - w.right), Math.max(w.top - y, 0, y - w.bottom));
      // What stands in the middle is nearer than the inner ring.
      if (near > 100 * one && near < 158 * one + 2) wrong.push(`"${w.says}" touches the ring`);
    }
  }
  return [...new Set(wrong)].slice(0, 8).join("; ");
});

// tooSmall are the things a finger has less than 44 pixels for, on the page or in the open sheet.
const tooSmall = (page) => page.evaluate(() => {
  if (!matchMedia("(pointer: coarse)").matches) return "this is no touch screen";
  const root = [...document.querySelectorAll("[role=dialog]")].find((e) => e.checkVisibility({ checkVisibilityCSS: true }) && e.getBoundingClientRect().height > 2) ?? document.querySelector("main");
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

// sums compares the parts on the dial, less what is taken off, with the score in its middle.
const sums = (page) => page.evaluate(() => {
  const dial = document.querySelector("[data-dial]"), says = [...dial.querySelectorAll("span")].map((s) => s.textContent.trim());
  const parts = says.filter((s) => /^\d+\/\d+$/.test(s)).map((s) => s.split("/").map(Number));
  const points = parts.reduce((sum, p) => sum + p[0], 0), of = parts.reduce((sum, p) => sum + p[1], 0);
  const score = Number(says.find((s) => /^\d+$/.test(s)));
  if (of !== 100) return `the parts are worth ${of} points together`;
  if (points < score || points - score > 15) return `the parts make ${points}, the score is ${score}`;
});

// Each part has a window of its own, so they do not disturb each other. Three at once is what a small
// computer bears without the waits becoming too short.
const jobs = [];
for (const [width, height] of [[320, 568], [360, 740], [768, 1024], [1280, 900]]) jobs.push(async () => {
  for (const scheme of ["light", "dark"]) {
    const page = await open(width, height, { scheme });
    const at = `${width} ${scheme}`;
    // This comes first: the others scroll.
    await step(page, `${at} the score and what to do first come before scrolling`, async () => {
      const first = await page.getByRole("link", { name: "See what to do first" }).boundingBox();
      if (first.y + first.height > height - (width < 1000 ? 60 : 0)) return `the link ends at ${Math.round(first.y + first.height)} of ${height}`;
    });
    await step(page, `${at} the words fit`, () => whole(page));
    if (width < 1000) await step(page, `${at} a finger can hit everything`, () => tooSmall(page));
    await step(page, `${at} the parts make the score`, () => sums(page));
    await tall(page, `page-${width}-${scheme}`);
    await page.close();
  }
});

// Trying a change, for every part that has a slider.
for (const [width, height] of [[360, 740], [768, 1024], [1280, 900]]) jobs.push(async () => {
  const page = await open(width, height);
  const slider = page.locator("#try"), choice = page.locator("#change");
  for (const kind of await choice.locator("option").evaluateAll((all) => all.map((o) => o.value))) {
    await step(page, `${width} trying ${kind}`, async () => {
      await choice.selectOption(kind);
      await settled(page);
      if (!(await slider.count())) return (await page.getByText(/nothing to try|No amount alone/).count()) ? "" : "nothing says why there is no slider";
      const score = () => page.locator("[data-dial]").evaluate((d) => [...d.querySelectorAll("span")].map((s) => s.textContent.trim()).find((s) => /^\d+$/.test(s)));
      const today = await score(), begin = await slider.inputValue(), last = await slider.getAttribute("max");
      let best = 0;
      for (let i = 0; i <= Number(last); i++) {
        await slider.focus();
        await page.keyboard.press(begin === "0" ? (i ? "ArrowRight" : "Home") : (i ? "ArrowLeft" : "End"));
        await page.waitForTimeout(250);
        const wrong = await sums(page) || await misfits(page);
        if (wrong) return `stop ${i}: ${wrong}`;
        const now = await score();
        if (Number(now) < best) return `stop ${i}: a change for the better takes the score from ${best} to ${now}`;
        best = Number(now);
        if (i && !(await page.getByText(new RegExp(`Your score would be ${now},`)).count())) return `stop ${i}: no sentence says ${now}`;
        if (!i && now !== today) return `it does not begin at today's ${today}, but at ${now}`;
      }
      await slider.scrollIntoViewIfNeeded();
    });
  }
  if (width < 1000) {
    await step(page, `${width} a finger moves the slider`, async () => {
      await choice.selectOption({ index: 0 });
      await settled(page);
      await slider.scrollIntoViewIfNeeded();
      const box = await slider.boundingBox();
      await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
      await page.waitForTimeout(400);
      if (!(await page.getByText(/Your score would be/).count())) return "nothing changed";
    });
    await step(page, `${width} a finger chooses a part on the dial`, async () => {
      const dial = page.locator("[data-dial]"), before = await choice.inputValue();
      await dial.evaluate((e) => e.scrollIntoView({ block: "center" }));
      // The last part ends at the lower right of the ring, which is 142 of 400 wide.
      const box = await dial.boundingBox(), angle = 35 * Math.PI / 180;
      await page.touchscreen.tap(box.x + box.width * (200 + 142 * Math.cos(angle)) / 400, box.y + box.width * (200 + 142 * Math.sin(angle)) / 400);
      await page.waitForTimeout(500);
      const now = await choice.inputValue(), last = await choice.locator("option").last().getAttribute("value");
      if (now !== last) return `the choice was ${before} and is ${now}, not ${last}`;
    });
  }
  if (width > 1000) {
    await step(page, "a row and its part light each other up", async () => {
      const lit = () => page.locator('[data-segment][data-on="true"]').evaluateAll((all) => all.map((e) => e.dataset.segment).join(" "));
      for (const kind of await page.locator("[data-segment]").evaluateAll((all) => all.map((e) => e.dataset.segment))) {
        await page.locator(`[data-row="${kind}"]`).hover();
        await page.waitForTimeout(150);
        if (await lit() !== kind) return `the row of ${kind} lights up "${await lit()}"`;
      }
      const dial = page.locator("[data-dial]");
      await dial.scrollIntoViewIfNeeded();
      const box = await dial.boundingBox(), angle = 35 * Math.PI / 180;
      await page.mouse.move(box.x + box.width * (200 + 142 * Math.cos(angle)) / 400, box.y + box.width * (200 + 142 * Math.sin(angle)) / 400);
      await page.waitForTimeout(150);
      const row = await page.locator('[data-row][data-pointed="true"]').evaluateAll((all) => all.map((e) => e.dataset.row).join(" "));
      if (!row || row !== await lit()) return `the part ${await lit()} lights up the row "${row}"`;
      await page.mouse.move(2, 2);
    });
    await step(page, "the slider has the whole width", async () => {
      await choice.selectOption({ index: 0 });
      await settled(page);
      const all = await page.locator('[data-showpiece="score"]').boundingBox(), box = await slider.boundingBox();
      if (box.width < all.width * 0.9) return `it is ${Math.round(box.width)} of ${Math.round(all.width)} wide`;
    });
  }
  await tall(page, `try-${width}`);
  await page.close();
});

// Every sheet, by touch and by keyboard.
for (const [width, height, touch, scheme] of [[360, 740, true, "light"], [360, 740, false, "dark"], [768, 1024, true, "dark"], [768, 1024, false, "light"], [1280, 900, false, "light"]]) jobs.push(async () => {
  const page = await open(width, height, { scheme });
  const all = page.locator('main a[href*="open="]');
  if (await all.count() < 10) await step(page, `${width} the sheets`, async () => `only ${await all.count()} ways to a sheet`);
  for (let i = 0; i < await all.count(); i++) {
    // A sheet that did not pass is still open, and lies over the next link.
    if (await dialog(page).count()) {
      await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached", timeout: 10000 }).catch(() => {});
    }
    const name = (await all.nth(i).innerText()).trim();
    await step(page, `${width} ${touch ? "touch" : "keys"} the sheet ${name}`, async () => {
      if (touch) await all.nth(i).tap();
      else { await all.nth(i).focus(); await page.keyboard.press("Enter"); }
      await dialog(page).waitFor({ timeout: 30000 });
      await settled(page);
      const wrong = await misfits(page) || (touch && await tooSmall(page));
      if (wrong) return wrong;
      if (dir) await page.screenshot({ path: join(dir, `sheet-${width}-${touch ? "touch" : "keys"}-${i}.png`) });
      if (!(await page.evaluate(() => !!document.activeElement.closest("[role=dialog]")))) return "the focus stays outside";
      if (touch) await dialog(page).getByRole("button", { name: "Close" }).first().tap();
      else await page.keyboard.press("Escape");
      await dialog(page).waitFor({ state: "detached", timeout: 10000 });
      await page.waitForTimeout(400);
      const back = await page.evaluate(() => (document.activeElement.innerText ?? "").trim());
      if (back !== name) return `the focus went to "${back.slice(0, 40)}"`;
    });
  }
  await page.close();
});

jobs.push(async () => {
  const page = await open(360, 740);
  await step(page, "text of 200 percent", async () => {
    await page.addStyleTag({ content: "html{font-size:200% !important}" });
    await page.waitForTimeout(700);
    return whole(page);
  });
  await tall(page, "text-200");
  await page.close();
});
jobs.push(async () => {
  const page = await open(640, 450, { scale: 2, mouse: true });
  await step(page, "zoom of 200 percent", () => whole(page));
  await page.close();
});
jobs.push(async () => {
  const page = await open(360, 740);
  await step(page, "nothing moves with reduced motion", async () => {
    await page.locator("#change").selectOption({ index: 1 });
    const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running").length);
    if (moving) return `${moving} things move`;
  });
  await page.close();
});
jobs.push(async () => {
  const page = await open(1280, 900, { motion: true });
  await step(page, "the dial is full after it has moved", () => sums(page));
  await page.close();
});

await Promise.all([1, 2, 3].map(async () => { for (let job = jobs.shift(); job; job = jobs.shift()) await job(); }))
  .catch((e) => { failed++; console.log("FAIL", String(e).split("\n")[0]); });
await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
