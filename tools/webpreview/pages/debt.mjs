// SPDX-License-Identifier: MIT
//
// Uses the three views of Debt like a finger on a phone and like a keyboard: the slider that moves the
// picture, the list of the bands, one loan with its details, the cards, large letters and calm motion.
// It saves nothing.
//
//	scripts/port-look.sh tip --script debt.mjs                          on GitHub
//	node tools/webpreview/pages/debt.mjs <url> [folder for pictures]    on a preview that runs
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
const context = await browser.newContext({ viewport: { width: 360, height: 740 }, hasTouch: true });
const page = await context.newPage();
let failed = 0, errors = [];
page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
page.on("pageerror", (e) => errors.push(e.message));

// until waits for something to become true.
const until = async (what, is) => {
  for (const end = Date.now() + 15000; Date.now() < end;) {
    if (await is().catch(() => false)) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw new Error(`waited in vain for ${what}`);
};
// step opens an address at a width and tries something on it, which throws what is wrong.
const step = async (name, width, address, does) => {
  errors = [];
  try {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(url + address, { timeout: 180000 });
    await page.locator("[data-answer]").first().waitFor({ timeout: 180000 });
    await page.waitForTimeout(1500);
    await does();
    if (errors.length) throw new Error(`the console says ${errors[0]}`);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 3).join(" "));
  }
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true }).catch(() => {});
};
// fits checks that nothing is wider than the window, and that axe finds nothing.
const fits = async () => {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  if (wide > 0) throw new Error(`the page is ${wide} pixels wider than the window`);
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document.querySelector("[role=dialog]") ?? document.querySelector("main")));
  if (violations.length) throw new Error(`axe: ${violations[0].id}, ${violations[0].nodes[0].html.slice(0, 200)}`);
};
const slider = () => page.locator("main").getByRole("slider").first();
const query = (key) => new URL(page.url()).searchParams.get(key);
// farther moves the slider by keys, and wants the address and the text next to it to follow.
const farther = async () => {
  const before = await page.locator("main").innerText(), said = await slider().getAttribute("aria-valuetext");
  await slider().focus();
  for (let i = 0; i < 3; i++) await page.keyboard.press("ArrowRight");
  await until("another amount on the slider", async () => await slider().getAttribute("aria-valuetext") !== said);
  await until("the amount in the address", async () => query("extra"));
  await until("other sentences", async () => await page.locator("main").innerText() !== before);
};
// still moves the slider over all its places, and wants it to stay where it is on the page.
const still = async () => {
  const top = () => slider().evaluate((s) => Math.round(s.getBoundingClientRect().top + window.scrollY));
  const last = Number(await slider().getAttribute("aria-valuemax") ?? await slider().getAttribute("max"));
  if (!(last > 0)) throw new Error("the slider does not say how far it goes");
  await slider().focus();
  await page.keyboard.press("Home");
  await page.waitForTimeout(600);
  const start = await top(), moved = [];
  for (let i = 1; i <= last; i++) {
    await page.keyboard.press("ArrowRight");
    await page.waitForTimeout(400);
    const now = await top();
    if (Math.abs(now - start) > 1) moved.push(`${now - start} px at ${await slider().getAttribute("aria-valuetext")}`);
  }
  if (moved.length) throw new Error(`the slider moves away under the finger: ${moved.join(", ")}`);
};

await step("plan on a phone", 360, "/debt", async () => {
  await fits();
  const bands = page.locator("[data-bands] button");
  if (await bands.count() < 2) throw new Error("no list of the bands below the picture");
  await bands.first().click();
  await until("a marked band", async () => await bands.first().getAttribute("aria-pressed") === "true");
});
await step("tabs", 360, "/debt", async () => {
  await page.getByRole("tab", { name: "Loans", exact: true }).click();
  await until("Loans in the address", async () => query("view") === "loans");
  await page.locator("[data-answer]").first().waitFor();
  await page.keyboard.press("ArrowRight");
  await until("Cards by key", async () => query("view") === "credit");
  await page.goBack();
  await until("Loans again", async () => await page.getByRole("tab", { name: "Loans", exact: true }).getAttribute("aria-selected") === "true");
});
await step("plan with more a month", 360, "/debt", async () => { await farther(); await fits(); });
await step("plan with a slider that stays", 360, "/debt", still);
await step("plan on a desk", 1280, "/debt", async () => { await farther(); await fits(); });
await step("loans on a phone", 360, "/debt?view=loans", async () => {
  await fits();
  await page.locator("[data-way] button, button[data-way]").first().click();
  await until("a loan in the address", async () => query("account"));
});
await step("one loan with more a month", 360, "/debt?view=loans&account=acct-carloan-marcus", async () => { await farther(); await fits(); });
await step("details of a loan", 360, "/debt?view=loans&account=acct-carloan-marcus", async () => {
  await page.locator("main").getByRole("button", { name: "Details", exact: true }).click();
  await page.getByRole("dialog").waitFor();
  await page.waitForTimeout(600);
  await fits();
  await page.keyboard.press("Escape");
  await until("the sheet to close", async () => await page.getByRole("dialog").count() === 0);
});
await step("cards on a phone", 360, "/debt?view=credit", async () => {
  await fits();
  // What stands in a card must not reach over its edge.
  const over = await page.locator("main a[href], main button").evaluateAll((all) => all.filter((e) => {
    const card = e.closest("section"), a = e.getBoundingClientRect(), b = card?.getBoundingClientRect();
    return b && a.width > 0 && (a.bottom > b.bottom + 1 || a.right > b.right + 1);
  }).map((e) => e.textContent.trim()));
  if (over.length) throw new Error(`over the edge of its card: ${over.join(", ")}`);
});
for (const [name, address] of [["plan", "/debt"], ["loans", "/debt?view=loans"], ["cards", "/debt?view=credit"]]) {
  await step(`${name} with large letters`, 360, address, async () => {
    await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
    await page.waitForTimeout(800);
    await fits();
  });
}
await page.emulateMedia({ reducedMotion: "reduce" });
await step("calm motion", 360, "/debt", async () => {
  await slider().focus();
  await page.keyboard.press("End");
  await page.waitForTimeout(100);
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getTiming().duration > 1).length);
  if (moving) throw new Error(`${moving} movements with reduced motion`);
});
await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
