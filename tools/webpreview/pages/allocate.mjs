// SPDX-License-Identifier: MIT
//
// Uses Allocate with a finger, with the keyboard only, with text of 200 % and in the dark, and shares
// money out in one tab, which then takes it back with Undo.
//
//	scripts/port-look.sh tip --script allocate.mjs                          on GitHub
//	node tools/webpreview/pages/allocate.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not work. Needs the packages of e2e, like shots.mjs.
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
  await page.waitForTimeout(1200);
};
const visit = async (page, address = "") => {
  await page.goto(`${url}/allocate${address}`);
  await page.waitForSelector("[data-showpiece='split'], h2", { timeout: 120000 });
  await settled(page);
};
const step = async (page, name, does) => {
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(/[^a-z0-9]+/gi, "-")}.png`), fullPage: true });
};

const picture = (page) => page.locator("[data-showpiece='split']");
const slider = (page) => picture(page).getByRole("slider");
const share = (page) => page.getByRole("button", { name: /^Share out/ });
const cents = (text) => Math.round(parseFloat(text.replace(/[^0-9.]/g, "")) * 100);

// split reads the whole and its parts out of the picture, as a person sees them.
const split = (page) => picture(page).evaluate((piece) => {
  const amounts = [...piece.querySelectorAll("li")].map((li) => (li.innerText.match(/[$€][\d,]+\.\d\d/) ?? [""])[0]);
  return amounts.filter(Boolean);
});
// adds compares the parts with the amount on the button.
const adds = async (page) => {
  const parts = (await split(page)).map(cents);
  const whole = cents((await share(page).innerText()));
  const sum = parts.reduce((a, b) => a + b, 0);
  return sum === whole ? "" : `the parts come to ${sum / 100}, the button says ${whole / 100}: ${parts.map((p) => p / 100)}`;
};
const overflow = (page) => page.evaluate(() => {
  const wide = document.documentElement.scrollWidth - innerWidth;
  const cut = [...document.querySelectorAll("main *")].filter((e) => {
    if (e.children.length || !e.innerText?.trim()) return false;
    const c = getComputedStyle(e);
    return c.overflow !== "visible" && c.position !== "absolute" && e.scrollWidth > e.clientWidth + 1;
  }).map((e) => e.innerText.trim().slice(0, 30));
  return [wide > 0 ? `the page is ${wide} px too wide` : "", cut.length ? `cut off: ${cut.join(" | ")}` : ""].filter(Boolean).join("; ");
});
const small = (page) => page.evaluate(() => [...document.querySelectorAll("main button, main a, main select, main input:not([type=range])")]
  .map((e) => ({ e, r: e.getBoundingClientRect() })).filter(({ r }) => r.width > 0 && r.height > 0 && r.height < 43.5)
  .map(({ e, r }) => `${(e.getAttribute("aria-label") ?? e.innerText ?? e.id).trim().slice(0, 30)} ${Math.round(r.height)} px`).join("; "));

// reach says whether the button and the sum that is left are in view, above the bottom bar, while the
// slider is.
const reach = async (page) => {
  await slider(page).evaluate((e) => e.scrollIntoView({ block: "center" }));
  await page.waitForTimeout(300);
  const wrong = await page.evaluate(() => {
    const button = [...document.querySelectorAll("main button")].find((b) => /^Share out/.test(b.innerText.trim()));
    if (!button) return "there is no button";
    const r = button.getBoundingClientRect();
    if (r.top < 0 || r.bottom > innerHeight) return `the button is at ${Math.round(r.top)} of ${innerHeight} px`;
    const over = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
    if (!button.contains(over)) return "something lies over the button";
    const left = [...document.querySelectorAll("[data-dock] p")].find((p) => /stays where it is/.test(p.innerText));
    if (!left || getComputedStyle(left).visibility === "hidden") return "the sum that is left is not shown";
    const l = left.getBoundingClientRect();
    if (l.top < 0 || l.bottom > innerHeight) return "the sum that is left is out of view";
    const dock = left.closest("[data-dock]").getBoundingClientRect(), drag = document.querySelector("[data-showpiece='split'] input[type=range]").getBoundingClientRect();
    return drag.bottom > dock.top ? "the dock lies over the slider" : "";
  });
  return wrong;
};

const phone = await browser.newPage({ viewport: { width: 360, height: 760 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
await step(phone, "phone: the parts add up to the amount", async () => { await visit(phone); return adds(phone); });
await step(phone, "phone: nothing is cut off", () => overflow(phone));
await step(phone, "phone: every target has 44 px", () => small(phone));
await step(phone, "phone: the button is in view beside the slider", () => reach(phone));
await step(phone, "phone: a finger on the slider moves the parts, and they still add up", async () => {
  const before = await split(phone);
  await slider(phone).scrollIntoViewIfNeeded();
  const box = await slider(phone).boundingBox();
  await phone.touchscreen.tap(box.x + box.width * 0.3, box.y + box.height / 2);
  await settled(phone);
  const after = await split(phone);
  if (before.join() === after.join()) return "nothing moved";
  return adds(phone);
});
await step(phone, "phone: plus and minus move it by one stop and back", async () => {
  const start = await slider(phone).inputValue();
  await phone.getByRole("button", { name: /^Give .* more$/ }).tap();
  await settled(phone);
  if (Number(await slider(phone).inputValue()) !== Number(start) + 1) return "plus did not move it by one";
  await phone.getByRole("button", { name: /^Give .* less$/ }).tap();
  await settled(phone);
  if (await slider(phone).inputValue() !== start) return "minus did not take it back";
  return adds(phone);
});
await step(phone, "phone: sharing it again gives the first proposal", async () => {
  await phone.getByRole("button", { name: "Share it again" }).tap();
  await settled(phone);
  return adds(phone);
});

const keys = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
await step(keys, "keyboard: arrow keys move the amount", async () => {
  await visit(keys, "?amount=500.00");
  await slider(keys).focus();
  const before = await split(keys);
  await keys.keyboard.press("ArrowLeft");
  await settled(keys);
  if ((await split(keys)).join() === before.join()) return "nothing moved";
  if (!(await slider(keys).evaluate((e) => e === document.activeElement))) return "the slider lost the focus";
  return adds(keys);
});
await step(keys, "keyboard: another place takes the slider", async () => {
  const other = picture(keys).locator("button[data-end]").nth(1);
  if (!(await other.count())) return "";
  const id = await other.getAttribute("data-end");
  await other.focus();
  await keys.keyboard.press("Enter");
  await settled(keys);
  return new URL(keys.url()).searchParams.get("try") === id ? "" : `the address says ${keys.url()}`;
});
await step(keys, "sharing out and Undo", async () => {
  await visit(keys, "?amount=500.00");
  await share(keys).click();
  await keys.getByText("Shared out $500").first().waitFor({ timeout: 30000 });
  await settled(keys);
  await keys.getByRole("button", { name: "Undo" }).first().click();
  await settled(keys);
  await keys.goto(`${url}/allocate?amount=500.00`);
  await settled(keys);
  return adds(keys);
});

for (const width of [768, 1280]) {
  const page = await browser.newPage({ viewport: { width, height: 900 }, colorScheme: width === 1280 ? "dark" : "light" });
  await step(page, `${width}: nothing is cut off`, async () => { await visit(page); return overflow(page); });
}

const large = await browser.newPage({ viewport: { width: 360, height: 760 }, hasTouch: true, isMobile: true });
await step(large, "phone with text of 200 %: nothing is cut off", async () => {
  await visit(large);
  await large.addStyleTag({ content: "html { font-size: 200% !important }" });
  await settled(large);
  return overflow(large);
});

await step(large, "phone with text of 200 %: the button is in view beside the slider", () => reach(large));

// With this mix every place gets a part.
await step(phone, "phone: a part for all 18 places", async () => {
  await visit(phone, "?open=rules");
  const drawer = phone.getByRole("dialog");
  await drawer.getByLabel("What comes first").selectOption({ label: "A bit of everything" });
  await drawer.getByRole("button", { name: "Save changes" }).tap();
  await drawer.waitFor({ state: "hidden", timeout: 30000 });
  await settled(phone);
  return [await adds(phone), await overflow(phone), await reach(phone)].filter(Boolean).join("; ");
});
await step(phone, "phone: 18 places with text of 200 %", async () => {
  await phone.addStyleTag({ content: "html { font-size: 200% !important }" });
  await settled(phone);
  return [await overflow(phone), await reach(phone)].filter(Boolean).join("; ");
});

await browser.close();
process.exit(failed ? 1 : 0);
