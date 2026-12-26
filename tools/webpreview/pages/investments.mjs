// SPDX-License-Identifier: MIT
//
// Looks at Investments with letters of twice the size and with a holding of a very long name, reads a
// day of the picture, and enters a yearly fee. Tests in testkit cannot see where things lie.
//
//	scripts/port-look.sh tip --script investments.mjs                          on GitHub
//	node tools/webpreview/pages/investments.mjs <url> [folder for pictures]    on a preview that runs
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
const phone = { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true };
const desk = { viewport: { width: 1280, height: 900 } };
const long = "All-World UCITS ETF (accumulating) of a fund family with a very long name, share class for private investors";
let failed = 0;

const settle = (page) => page.waitForTimeout(900);
const twice = async (page) => {
  await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
  await settle(page);
};

// picture is one of all of the page, or of the screen while a drawer is open. The window grows for it,
// because fullPage leaves the bar of the app in the middle of the picture.
const picture = async (page, name) => {
  if (!dir) return;
  const size = page.viewportSize();
  if (!(await page.locator("[role=dialog]:visible").count())) {
    const height = await page.evaluate(() => { scrollTo(0, 0); return document.documentElement.scrollHeight; });
    await page.setViewportSize({ width: size.width, height });
    await page.waitForTimeout(300);
  }
  await page.screenshot({ path: join(dir, `${name.replace(/[^a-z0-9]+/gi, "-")}.png`) });
  await page.setViewportSize(size);
};

// step opens an address in a window of its own. It fails with what the step returns or throws, and with
// what the console says.
const step = async (name, look, address, does) => {
  const context = await browser.newContext({ reducedMotion: "reduce", ...look });
  const page = await context.newPage();
  const wrong = [];
  page.setDefaultTimeout(20000);
  page.on("pageerror", (e) => wrong.push(`error: ${e.message.slice(0, 200)}`));
  page.on("console", (m) => { if (m.type() === "error") wrong.push(`console: ${m.text().slice(0, 200)}`); });
  try {
    await page.goto(url + address, { timeout: 120000 });
    await page.waitForSelector("li[data-row]", { timeout: 120000 });
    await settle(page);
    wrong.push(...((await does(page)) ?? []));
  } catch (e) {
    wrong.push(String(e).split("\n").slice(0, 2).join(" "));
  }
  if (wrong.length) failed++;
  console.log(wrong.length ? "FAIL" : "ok  ", name, wrong.slice(0, 12).join("; "));
  await picture(page, name).catch(() => {});
  await context.close();
};

// layout finds what is cut off, broken into letters, off the screen, or on top of something else in a row.
const layout = (page) => page.evaluate(() => {
  const wrong = [];
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const wide = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  if (wide > 0) wrong.push(`the page is ${wide} px wider than the screen`);
  const texts = (within) => [...within.querySelectorAll("*")].filter((e) => {
    const r = e.getBoundingClientRect();
    return r.width > 1 && r.height > 1 && e.checkVisibility({ visibilityProperty: true }) && [...e.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.data.trim());
  });
  const name = (e) => `"${e.textContent.trim().slice(0, 50)}"`;
  const ink = (e) => { const range = document.createRange(); range.selectNodeContents(e); return range; };
  for (const e of texts(root)) {
    const look = getComputedStyle(e), box = e.getBoundingClientRect();
    if (e.scrollWidth > e.clientWidth + 1 && look.overflowX !== "visible" && look.display !== "inline") wrong.push(`cut off: ${name(e)}`);
    if (look.position !== "absolute" && !e.closest("svg") && (box.right > innerWidth + 1 || box.left < -1)) wrong.push(`off the screen: ${name(e)}`);
    const lines = new Set([...ink(e).getClientRects()].map((r) => Math.round(r.top))).size;
    if (lines > e.textContent.trim().split(/\s+/).length + 1) wrong.push(`broken into letters: ${name(e)}`);
  }
  for (const row of root.querySelectorAll("li[data-row]")) {
    const inks = texts(row).map((e) => [e, ink(e).getBoundingClientRect()]);
    inks.forEach(([e, a], i) => inks.slice(i + 1).forEach(([other, b]) => {
      if (e.contains(other) || other.contains(e)) return;
      const across = Math.min(a.right, b.right) - Math.max(a.left, b.left), down = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
      if (across > 2 && down > 4) wrong.push(`${name(e)} lies on ${name(other)}`);
    }));
  }
  return wrong;
});

const row = (page, name) => page.locator("li[data-row]", { hasText: name }).first();

// rename gives a holding another name with its form.
const rename = async (page, from, to) => {
  await row(page, from).locator("a").first().click();
  const drawer = page.locator("[role=dialog]");
  await drawer.getByRole("button", { name: /^More/ }).click();
  await page.getByRole("menuitem", { name: "Edit details" }).click();
  await drawer.getByLabel("Name", { exact: true }).fill(to);
  await drawer.getByRole("button", { name: "Save holding" }).click();
  await row(page, to).waitFor();
  await page.keyboard.press("Escape");
  await drawer.waitFor({ state: "hidden" }).catch(() => {});
  await settle(page);
};

for (const [size, look] of [["phone", phone], ["desk", desk]]) {
  await step(`letters of twice the size on a ${size}`, look, "/investments", async (page) => {
    await twice(page);
    return layout(page);
  });
  await step(`by gain on a ${size}`, look, "/investments?by=gain", layout);
  await step(`a long name on a ${size}`, look, "/investments", async (page) => {
    await rename(page, "NVDA calls", long);
    const wrong = await layout(page);
    await picture(page, `a long name on a ${size} at first`);
    await twice(page);
    return [...wrong, ...(await layout(page)).map((what) => `at twice the size, ${what}`)];
  });
}
for (const width of [1024, 1100, 1440]) {
  await step(`a window of ${width}`, { viewport: { width, height: 900 } }, "/investments", layout);
}

// In a wide list the numbers, prices and days stand under each other.
await step("columns under each other", desk, "/investments", async (page) => {
  const starts = await page.evaluate(() => [...document.querySelectorAll("li[data-row]")].map((r) => [...r.querySelectorAll("span")].filter((e) => /^at \D*[\d,.]+$/.test(e.textContent.trim())).map((e) => Math.round(e.getBoundingClientRect().left))).flat());
  if (starts.length < 6) return [`only ${starts.length} prices in columns`];
  return new Set(starts).size > 1 ? [`the prices begin at ${[...new Set(starts)].join(", ")} px`] : [];
});

await step("a day of the picture", desk, "/investments", async (page) => {
  const strip = page.locator('[data-showpiece="value"] [role=slider]');
  await strip.focus();
  await page.keyboard.press("ArrowLeft");
  await settle(page);
  const said = await strip.getAttribute("aria-valuetext");
  console.log("     it reads", said);
  return [...(/(Gained|Lost) \$[\d,]+\.\d\d/.test(said) ? [] : [`a day reads "${said}"`]), ...(await layout(page))];
});

await step("a fee, and who has none", desk, "/investments", async (page) => {
  await page.locator("#enter-fee").click();
  const drawer = page.locator("[role=dialog]");
  await drawer.getByLabel("Yearly fee (%)").fill("0.12");
  await drawer.getByRole("button", { name: "Save holding" }).click();
  const open = page.locator("#feeless summary, summary", { hasText: "no fee entered" }).first();
  await open.waitFor();
  await page.keyboard.press("Escape");
  await settle(page);
  await open.click();
  await settle(page);
  return layout(page);
});

await browser.close();
console.log(failed ? `${failed} steps FAILED` : "all good");
process.exit(failed ? 1 : 0);
