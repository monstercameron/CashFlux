// SPDX-License-Identifier: MIT
//
// Opens the three pages of the example household from the menu, on phones, a tablet and a computer:
// what they say first, what fits, what a finger can hit. Then it arranges tiles by touch and by
// keyboard, writes a sentence, empties a page, renames one, deletes one and takes all of it back, with
// letters of 200 % and with calm motion.
//
//	scripts/port-look.sh tip --script custom.mjs                          on GitHub
//	node tools/webpreview/pages/custom.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not hold. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const pages = [
  { name: "Side hustle", tiles: 4 },
  { name: "Priya's Business", tiles: 15 },
  { name: "Marcus's Hobbies", tiles: 7 },
];

const settled = async (page) => {
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(700);
};
const open = async (width, height, { scheme = "light", motion = false, address = "/about" } = {}) => {
  const touch = width < 1000;
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: touch, isMobile: touch, colorScheme: scheme, reducedMotion: motion ? "no-preference" : "reduce" });
  page.errors = [];
  page.on("console", (m) => { if (m.type() === "error") page.errors.push(m.text()); });
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.goto(url + address);
  await page.waitForSelector("h1", { timeout: 120000 });
  await settled(page);
  return page;
};
const press = (page, button) => (page.viewportSize().width < 1000 ? button.tap() : button.click());
// follow opens a page of the household as a person does: from the menu, behind a button on a phone.
const follow = async (page, name) => {
  const link = page.getByRole("link", { name, exact: true }).locator("visible=true").first();
  if (!(await link.count())) {
    const width = page.viewportSize().width;
    await press(page, width < 768 ? page.getByRole("navigation").getByRole("button", { name: "More" }).last() : page.getByRole("button", { name: "All pages" }));
  }
  await link.waitFor();
  await press(page, link);
  await page.getByRole("heading", { level: 1, name, exact: true }).waitFor();
  await settled(page);
};
const step = async (page, name, does) => {
  let wrong;
  try {
    wrong = await does();
    if (!wrong && page.errors.length) wrong = `the console says ${page.errors[0].slice(0, 200)}`;
  } catch (e) { wrong = String(e).split("\n")[0]; }
  page.errors.length = 0;
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  if (dir && wrong) await page.screenshot({ path: join(dir, `wrong-${name.replaceAll(/[^a-z0-9]+/gi, "-")}.png`) });
};
const snap = async (page, name) => { if (dir) await page.screenshot({ path: join(dir, `${name}.png`) }); };
// tall is a picture of the whole page, with the window as high as the page and back again.
const tall = async (page, name) => {
  if (!dir) return;
  const size = page.viewportSize();
  await page.setViewportSize({ width: size.width, height: await page.evaluate(() => Math.min(document.documentElement.scrollHeight, 9000)) });
  await page.waitForTimeout(600);
  await snap(page, name);
  await page.setViewportSize(size);
  await page.waitForTimeout(300);
};
const until = async (what, get, want) => {
  let got;
  for (const end = Date.now() + 15000; Date.now() < end;) {
    got = await get().catch(() => undefined);
    if (got === want) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw new Error(`${what} is "${got}" and not "${want}"`);
};
const dialog = (page) => page.getByRole("dialog");
const says = (page) => page.locator("[data-answer]").innerText();
const order = (page) => page.evaluate(() => [...document.querySelectorAll("main [data-tile]")].map((e) => e.dataset.tile).join(" "));
const more = async (page, entry) => {
  await press(page, page.locator('main header [aria-haspopup="menu"], main [aria-haspopup="menu"]').first());
  await press(page, page.getByRole("menuitem", { name: entry }));
  await dialog(page).waitFor();
  await settled(page);
};
// visit goes to an address as the back button does. The preview saves nothing, so loading it anew would
// bring back the household as it was, and its owner.
const visit = (page, address) => page.evaluate((to) => { history.pushState(null, "", to); dispatchEvent(new PopStateEvent("popstate", { state: null })); }, address);
const undo = (page) => press(page, page.getByRole("button", { name: "Undo" }));

// misfits are words that are cut off, break inside, leave the window or their chart, or lie on other
// words, in the open sheet or on the page. Words that scroll inside a box of their own may leave the
// window. A label that leaves its chart loses its first signs: "50%" reads "0%".
const misfits = async (page) => few(await page.evaluate(() => {
  const wrong = [], wide = document.documentElement.clientWidth;
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const seen = (e) => {
    if (!e.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, contentVisibilityAuto: true })) return false;
    for (let at = e; at && at !== document.body; at = at.parentElement) {
      const r = at.getBoundingClientRect();
      if ((r.width <= 2 && r.height <= 2) || getComputedStyle(at).clipPath !== "none") return false;
    }
    return true;
  };
  const scrolls = (e) => { for (let at = e; at && at !== root; at = at.parentElement) if (/auto|scroll/.test(getComputedStyle(at).overflowX) && at.scrollWidth > at.clientWidth + 1) return true; return false; };
  const words = [];
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const node = walk.currentNode, e = node.parentElement, text = node.data.trim().slice(0, 40);
    if (!text || !seen(e) || scrolls(e)) continue;
    const range = document.createRange();
    for (const { 0: word, index } of node.data.matchAll(/[\p{L}\p{N}]{2,}/gu)) {
      range.setStart(node, index);
      range.setEnd(node, index + word.length);
      const lines = [...range.getClientRects()].filter((r) => r.width > 1);
      if (lines.some((r) => r.top > lines[0].bottom - 2)) wrong.push(`"${word}" breaks inside`);
    }
    range.selectNodeContents(node);
    // A line box is higher than its letters.
    for (const r of range.getClientRects()) {
      if (r.width < 2 || r.height < 2) continue;
      if (r.right > wide + 1 || r.left < -1) wrong.push(`"${text}" leaves the window`);
      const chart = e.closest("svg");
      if (chart && getComputedStyle(chart).overflowX !== "visible") {
        // The box of a word has some empty space on both sides, which may leave the chart.
        const box = chart.getBoundingClientRect(), out = Math.max(box.left - r.left, r.right - box.right);
        if (out > parseFloat(getComputedStyle(e).fontSize) / 6) wrong.push(`"${text.replaceAll("\u2060", "")}" leaves its chart by ${out.toFixed(1)} pixels`);
      }
      words.push({ node, text, left: r.left, right: r.right, top: r.top + r.height * 0.25, bottom: r.bottom - r.height * 0.2 });
    }
    if (getComputedStyle(e).overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`"${text}" is cut off`);
  }
  for (let i = 0; i < words.length; i++) {
    for (let j = i + 1; j < words.length; j++) {
      const a = words[i], b = words[j];
      if (a.node !== b.node && Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1) wrong.push(`"${a.text}" lies on "${b.text}"`);
    }
  }
  return [...new Set(wrong)];
}));
const few = (all) => all.slice(0, 6).join("; ");

// tooSmall are the things a finger has less than 44 pixels for, on the page or in the open sheet.
const tooSmall = (page) => page.evaluate(() => {
  if (!matchMedia("(pointer: coarse)").matches) return "this is no touch screen";
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const wrong = [];
  for (const e of root.querySelectorAll("a[href], button, select, summary, input, textarea, [role=switch]")) {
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
  return [...new Set(wrong)].slice(0, 6).join("; ");
});

const rules = async (page) => {
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run());
  if (violations.length) return violations.map((v) => `${v.id}: ${v.nodes[0].html.slice(0, 160)}`).join("; ");
};

// finished says what is not as a page of the household should be when somebody comes to it.
const finished = async (page, { tiles }) => {
  const text = await page.locator("main").innerText();
  if (/being rebuilt|records are made up/.test(text)) return "this is not the page on real records";
  if (!/[$€£]\s?\d/.test(await says(page))) return `it says first "${await says(page)}", without a figure`;
  const count = (await order(page)).split(" ").length;
  if (count !== tiles) return `${count} tiles stand on it and not ${tiles}`;
  const broken = await page.evaluate(() => [...document.querySelectorAll("main [data-tile]")].filter((t) => /could not be worked out|is gone|has been deleted/.test(t.innerText)).map((t) => t.querySelector("h2")?.textContent).join(", "));
  if (broken) return `these tiles do not work: ${broken}`;
  // A tile about a file shows it: a picture, or rows.
  const blank = await page.evaluate(() => [...document.querySelectorAll("main [data-tile]")].filter((t) => t.innerText.replace(t.querySelector("h2")?.textContent ?? "", "").trim() === "" && !t.querySelector("img, svg, canvas")).map((t) => t.querySelector("h2")?.textContent).join(", "));
  if (blank) return `these tiles are blank: ${blank}`;
};

for (const [width, height] of [[360, 740], [768, 1024], [1280, 900]]) {
  for (const scheme of ["light", "dark"]) {
    const page = await open(width, height, { scheme });
    for (const one of pages) {
      const at = `${width} ${scheme} ${one.name}:`;
      await step(page, `${at} opens from the menu`, () => follow(page, one.name));
      await step(page, `${at} is finished`, () => finished(page, one));
      await step(page, `${at} the words fit`, () => misfits(page));
      if (width < 1000) await step(page, `${at} a finger can hit everything`, () => tooSmall(page));
      await step(page, `${at} rules of accessibility`, () => rules(page));
      await tall(page, `${one.name.replaceAll(/[^a-z]+/gi, "-").toLowerCase()}-${width}-${scheme}`);
    }
    await page.close();
  }
}

// The smallest window, which is also a phone with 200 % zoom, and letters of twice the size.
for (const [name, width, size] of [["320 wide", 320, "100%"], ["letters of 200 %", 360, "200%"]]) {
  const page = await open(width, 640);
  await page.evaluate((s) => { document.documentElement.style.fontSize = s; }, size);
  for (const one of pages) {
    await step(page, `${name}: ${one.name} fits`, async () => { await follow(page, one.name); return misfits(page); });
    await tall(page, `${one.name.replaceAll(/[^a-z]+/gi, "-").toLowerCase()}-${width}-${size.replace("%", "")}`);
  }
  await step(page, `${name}: the tiles in the drawer fit`, async () => { await more(page, "Arrange tiles"); return misfits(page); });
  await snap(page, `drawer-${width}-${size.replace("%", "")}`);
  await page.close();
}

// Arranging with a finger.
{
  const page = await open(360, 740);
  await follow(page, "Side hustle");
  const before = await order(page), [first, second, ...rest] = before.split(" ");
  await step(page, "touch: move a tile and take it back", async () => {
    await more(page, "Arrange tiles");
    const small = await tooSmall(page);
    if (small) return small;
    await snap(page, "drawer-360");
    await press(page, dialog(page).getByRole("button", { name: /^Move .* down$/ }).first());
    await until("the order", () => order(page), [second, first, ...rest].join(" "));
    await undo(page);
    await until("the order after Undo", () => order(page), before);
  });
  await step(page, "touch: take a tile off and put it back", async () => {
    await press(page, dialog(page).getByRole("button", { name: /^More for/ }).first());
    await press(page, page.getByRole("menuitem", { name: "Take off" }));
    await until("the order", () => order(page), [second, ...rest].join(" "));
    await undo(page);
    await until("the order after Undo", () => order(page), before);
  });
  await page.close();
}

// Arranging with the keyboard.
{
  const page = await open(1280, 900);
  await follow(page, "Side hustle");
  const before = await order(page), [first, second, ...rest] = before.split(" ");
  await step(page, "keyboard: open the drawer, move a tile, close it", async () => {
    const menu = page.locator('main [aria-haspopup="menu"]').first();
    await menu.focus();
    await page.keyboard.press("Enter");
    await page.getByRole("menuitem", { name: "Arrange tiles" }).waitFor();
    await page.keyboard.press("Enter");
    await dialog(page).waitFor();
    await settled(page);
    const down = dialog(page).getByRole("button", { name: /^Move .* down$/ }).first();
    const name = await down.getAttribute("aria-label") ?? await down.innerText();
    await down.focus();
    await page.keyboard.press("Enter");
    await until("the order", () => order(page), [second, first, ...rest].join(" "));
    await until("the focus", () => page.evaluate(() => document.activeElement.getAttribute("aria-label") ?? document.activeElement.innerText), name);
    await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "hidden" });
    await until("the focus after Escape", () => menu.evaluate((e) => e === document.activeElement), true);
    await undo(page);
    await until("the order after Undo", () => order(page), before);
  });
  await page.close();
}

// Its name, its sentence, and what becomes of a page without tiles and of one that is deleted.
for (const [device, width, height] of [["phone", 360, 740], ["computer", 1280, 900]]) {
  const page = await open(width, height);
  await follow(page, "Side hustle");
  const sentence = dialog(page).getByLabel("Sentence at the top"), save = dialog(page).getByRole("button", { name: "Save changes" });
  await step(page, `${device}: a sentence with an unknown figure is explained`, async () => {
    await more(page, "Page settings");
    const wrong = await misfits(page) || (width < 1000 && await tooSmall(page));
    if (wrong) return wrong;
    await snap(page, `settings-${width}`);
    await sentence.fill("We kept {{nothing_like_it}}.");
    await press(page, save);
    await dialog(page).getByText("can't be worked out").first().waitFor();
    await snap(page, `settings-wrong-${width}`);
  });
  await step(page, `${device}: the sentence and the name are saved, and the address and the menu follow`, async () => {
    await sentence.fill("This month {{income}} came in.");
    await dialog(page).getByLabel("Name").fill("Candle shop");
    await dialog(page).getByText("Its address becomes /p/candle-shop.").waitFor();
    await press(page, save);
    await dialog(page).waitFor({ state: "hidden" });
    await page.getByRole("heading", { level: 1, name: "Candle shop" }).waitFor();
    await until("the address", async () => new URL(page.url()).pathname, "/p/candle-shop");
    if (!/^This month \$[\d,.]+ came in\.$/.test((await says(page)).trim())) return `it says "${await says(page)}"`;
    await follow(page, "Priya's Business");
    await follow(page, "Candle shop");
  });
  await step(page, `${device}: Undo takes back a new name and leads to the address before`, async () => {
    await more(page, "Page settings");
    await dialog(page).getByLabel("Name").fill("Soap shop");
    await press(page, save);
    await dialog(page).waitFor({ state: "hidden" });
    await until("the new address", async () => new URL(page.url()).pathname, "/p/soap-shop");
    await undo(page);
    await until("the address before", async () => new URL(page.url()).pathname, "/p/candle-shop");
    await page.getByRole("heading", { level: 1, name: "Candle shop" }).waitFor();
  });
  await step(page, `${device}: without a sentence it leads to writing one`, async () => {
    await more(page, "Page settings");
    await sentence.fill("");
    await press(page, save);
    await dialog(page).waitFor({ state: "hidden" });
    await press(page, page.getByRole("button", { name: "Write a sentence for the top" }));
    await sentence.waitFor();
    await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "hidden" });
  });
  await step(page, `${device}: a page without tiles says so and leads to them`, async () => {
    await more(page, "Arrange tiles");
    for (let left = (await order(page)).split(" ").length; left > 0; left--) {
      await press(page, dialog(page).getByRole("button", { name: /^More for/ }).first());
      await press(page, page.getByRole("menuitem", { name: "Take off" }));
      await until("the number of tiles", () => page.locator("main [data-tile]").count(), left - 1);
    }
    await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "hidden" });
    await page.getByText("There are no tiles on this page").waitFor();
    await settled(page);
    await snap(page, `empty-${width}`);
    const wrong = await misfits(page) || await rules(page);
    if (wrong) return wrong;
    await press(page, page.getByRole("button", { name: "Add tiles" }));
    await press(page, dialog(page).getByRole("button", { name: /^Add / }).first());
    await until("the number of tiles", () => page.locator("main [data-tile]").count(), 1);
    await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "hidden" });
  });
  await step(page, `${device}: a deleted page says so, and Undo brings it back`, async () => {
    await more(page, "Page settings");
    await press(page, dialog(page).getByRole("button", { name: "Delete page" }));
    await page.getByRole("heading", { level: 1, name: "This page does not exist" }).waitFor();
    await settled(page);
    await snap(page, `deleted-${width}`);
    const wrong = await misfits(page) || (width < 1000 && await tooSmall(page));
    if (wrong) return wrong;
    if (await page.getByRole("link", { name: "Candle shop", exact: true }).count()) return "the menu still has it";
    await undo(page);
    await page.getByRole("heading", { level: 1, name: "Candle shop" }).waitFor();
  });
  await page.close();
}

// Pages belong to the household: somebody who may only look sees the same ones, and nothing to change.
for (const [device, width, height] of [["phone", 360, 740], ["computer", 1280, 900]]) {
  const page = await open(width, height, { address: "/p/side-hustle" });
  const seen = {};
  for (const { name } of pages) {
    await follow(page, name);
    seen[name] = [await says(page), await order(page)].join(" | ");
  }
  await step(page, `${device}: the address of a form shows the form to somebody who may change the page`, async () => {
    await visit(page, "/p/side-hustle?open=settings");
    await dialog(page).getByRole("button", { name: "Save changes" }).waitFor();
  });
  await page.goto(`${url}/household?edit=m-priya`);
  await step(page, `${device}: somebody who may only look can be told so and say who they are`, async () => {
    await dialog(page).waitFor({ timeout: 120000 });
    await settled(page);
    await dialog(page).getByRole("radio", { name: "Can look" }).check({ force: true });
    await press(page, dialog(page).getByRole("button", { name: "Save changes" }));
    await dialog(page).waitFor({ state: "hidden" });
    await press(page, page.getByRole("banner").getByRole("button", { name: /using CashFlux/ }));
    await dialog(page).waitFor();
    await settled(page);
    await press(page, dialog(page).getByRole("listitem").filter({ hasText: "Priya Hartley" }).getByRole("button", { name: "This is me" }));
    await page.getByRole("banner").getByRole("button", { name: /Priya Hartley is using CashFlux/ }).waitFor();
    if (await dialog(page).count()) await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "hidden" });
  });
  for (const { name } of pages) {
    await step(page, `${device}: ${name} for somebody who may only look`, async () => {
      await follow(page, name);
      await page.getByText("You can look at this page, but not change it.").waitFor();
      const now = [await says(page), await order(page)].join(" | ");
      if (now !== seen[name]) return `it shows ${now} and not ${seen[name]}`;
      if (await page.locator('main [aria-haspopup="menu"]').count()) return "it offers to change something";
      return misfits(page);
    });
  }
  await step(page, `${device}: the address of a form shows no form to somebody who may only look`, async () => {
    await visit(page, "/p/side-hustle?open=settings");
    await page.getByRole("heading", { level: 1, name: "Side hustle" }).waitFor();
    await page.getByText("You can look at this page, but not change it.").waitFor();
    await settled(page);
    if (await page.getByRole("button", { name: /^(Save changes|Delete page)$/ }).count()) return "the form is there";
  });
  await snap(page, `only-looking-${width}`);
  await page.close();
}

// With motion the figures count to where calm motion has them at once.
{
  const calm = await open(1280, 900, { address: "/p/side-hustle" }), lively = await open(1280, 900, { address: "/p/side-hustle", motion: true });
  await step(calm, "calm motion: nothing moves", async () => {
    const moving = await calm.evaluate(() => document.getAnimations().filter((a) => a.playState === "running").length);
    if (moving) return `${moving} animations run`;
  });
  await step(lively, "motion ends at the same sentence", async () => {
    await lively.waitForTimeout(1500);
    await until("the sentence", () => says(lively), await says(calm));
    const moving = await lively.evaluate(() => document.getAnimations().filter((a) => a.playState === "running").length);
    if (moving) return `${moving} animations still run`;
  });
  await calm.close();
  await lively.close();
}
{
  const page = await open(360, 740, { address: "/p/no-such-page" });
  await step(page, "an address without a page says so and leads on", async () => {
    await page.getByRole("heading", { level: 1, name: "This page does not exist" }).waitFor();
    await press(page, page.getByRole("link", { name: "Go to Home" }));
    await page.getByRole("heading", { level: 1, name: "Home" }).waitFor();
  });
  await page.close();
}

await browser.close();
console.log(failed ? `${failed} FAILED` : "nothing is wrong");
process.exit(failed ? 1 : 0);
