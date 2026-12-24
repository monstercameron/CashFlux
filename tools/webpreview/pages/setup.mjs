// SPDX-License-Identifier: MIT
//
// Sets a household up from the first question to the last, the way a new person does it: with a finger,
// with the keyboard only, in three languages of the browser, with motion and without, at 320 pixels and
// in a window of 640, which is 1280 at 200 % zoom. It looks at every step for what is wrong with it.
//
//	scripts/port-look.sh tip --script setup.mjs                          on GitHub
//	node tools/webpreview/pages/setup.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not work. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let bad = 0;
const fail = (where, what) => { bad++; console.log(`FAIL ${where}: ${what}`); };

const looks = [
  { width: 360, height: 740, scheme: "light", locale: "en-US", touch: true, sample: true },
  { width: 1280, height: 900, scheme: "dark", locale: "de-CH", sample: true },
  { width: 360, height: 740, scheme: "dark", locale: "en", touch: true, motion: true, yen: true },
  { width: 768, height: 900, scheme: "light", locale: "en-GB" },
  { width: 1280, height: 900, scheme: "light", locale: "en-US", keys: true },
  { width: 640, height: 450, scheme: "light", locale: "en-US", name: "zoom200" },
  { width: 320, height: 640, scheme: "light", locale: "de-CH", name: "w320", touch: true },
];

// day is a date some days from now, as a date field takes it.
const day = (days) => new Date(Date.now() + days * 864e5).toISOString().slice(0, 10);

async function walk(look) {
  const tag = look.name ?? `${look.width}-${look.scheme}`;
  const context = await browser.newContext({
    viewport: { width: look.width, height: look.height }, colorScheme: look.scheme, locale: look.locale,
    hasTouch: !!look.touch, isMobile: !!look.touch, reducedMotion: look.motion ? "no-preference" : "reduce",
  });
  const page = await context.newPage();
  page.setDefaultTimeout(30000);
  page.on("console", (m) => { if (["error", "warning"].includes(m.type())) fail(tag, m.text().slice(0, 300)); });
  page.on("pageerror", (e) => fail(tag, e.message.slice(0, 300)));

  let taken = 0;
  // check looks at the step that is on the page, and takes its picture.
  const check = async (name) => {
    const where = `${tag} ${name}`;
    await page.waitForTimeout(look.motion ? 1600 : 600);
    const seen = await page.evaluate(() => {
      const small = [];
      if (matchMedia("(pointer: coarse)").matches) {
        for (const e of document.querySelectorAll("main button, main a, main select, main input:not([type=radio]):not([type=checkbox])")) {
          const { width, height } = e.getBoundingClientRect();
          if (width && height < 43.5) small.push(`${e.textContent.trim().slice(0, 30) || e.tagName} ${Math.round(height)} px`);
        }
      }
      const root = document.documentElement;
      return { wide: root.scrollWidth - root.clientWidth, small, focus: document.activeElement?.closest("[data-answer]") ? "the answer" : document.activeElement?.tagName };
    });
    if (seen.wide > 0) fail(where, `${seen.wide} pixels wider than the screen`);
    if (seen.small.length) fail(where, `too small for a finger: ${seen.small.join("; ")}`);
    await page.evaluate(axe);
    const { violations } = await page.evaluate(() => window.axe.run(document, { rules: { "aria-allowed-role": { enabled: false } } }));
    for (const v of violations) fail(where, `${v.id}: ${v.help} ${v.nodes[0].html.slice(0, 160)}`);
    console.log(`     ${where}: the focus is on ${seen.focus}`);
    if (dir) await page.screenshot({ path: join(dir, `${tag}-${String(++taken).padStart(2, "0")}-${name}.png`), fullPage: true });
  };
  const press = async (name) => {
    const button = page.getByRole("button", { name, exact: true });
    if (look.touch) return button.tap();
    if (!look.keys) {
      await button.click();
      return page.mouse.move(0, 0); // a message stays while the pointer rests on it, over the next button (#887)
    }
    await button.waitFor();
    for (let i = 0; i < 80; i++) {
      await page.keyboard.press("Tab");
      if (await button.evaluate((e) => e === document.activeElement)) return page.keyboard.press("Enter");
    }
    fail(tag, `Tab does not reach "${name}"`);
    await button.click();
  };
  const says = (text) => page.getByText(text).first().waitFor();
  const fill = (label, value) => page.getByLabel(label).fill(value);

  try {
    // Some come from the example household, the others are new.
    await page.goto(`${url}/setup${look.sample ? "" : "?start=empty"}`);
    await page.getByText(look.sample ? "You are looking at a sample household" : "What is in the account you pay from?").first().waitFor({ timeout: 90000 });
    await page.evaluate(() => document.fonts.ready);
    if (await page.evaluate(() => !!document.activeElement?.closest("[data-answer]"))) fail(tag, "the answer takes the focus on arrival");
    if (look.sample) {
      await check("sample");
      await press("Start with your own");
      await says("What is in the account you pay from?");
    }
    await check("account");
    await press("Add account");
    await check("refused");
    if (look.yen) await page.getByLabel("Currency").selectOption("JPY");
    await fill("How much is in it now?", look.yen ? "243118" : "2431.18");
    await press("Add account");
    await says("Before your bills, you can spend");
    await check("first-answer");

    await press("Add another account");
    await page.getByLabel("Kind").selectOption("credit_card");
    await fill("Name", "Sapphire Preferred Card with a rather long name for a phone");
    await fill("How much do you owe now?", look.yen ? "61240" : "12,345,612.40");
    await check("card");
    await press("Add account");
    await says("on cards");
    await check("accounts");

    await press("Next: your bills");
    await says("Add your largest bills");
    await check("bill");
    await fill("What is it?", "Rent");
    await fill("How much is it?", "1400");
    await fill("When is it due next?", day(5));
    await press("Add bill");
    await says("You have added 1 bill");
    await check("really-left");
    if (!look.touch) {
      await page.evaluate(() => document.activeElement?.blur());
      await page.keyboard.press("n");
      await says("When is it due next?");
      await press("Cancel");
      await says("You have added 1 bill");
    }

    await press("Next: your pay");
    await says("Say when you are paid next");
    await check("pay");
    await fill("How much do you get?", "2150");
    await fill("When is the next one?", day(3));
    await press("Add pay");
    await says("arrives");
    await check("pay-known");

    await press("Next: your categories");
    await says("untick what you do not need");
    await check("categories");
    await page.getByRole("checkbox", { name: "Travel", exact: true }).uncheck();
    await press("Change the names");
    await page.getByRole("textbox", { name: "Groceries" }).fill("Food and everything else for the house");
    await check("categories-named");
    await press("Add 11 categories");
    await says("You have 11 categories");
    await check("categories-known");

    await press("Next: who shares it");
    await says("Start with your own name");
    await fill("Your name", "Maya");
    await press("Add person");
    await says("So far it is only Maya");
    await check("person");
    await press("It is just me");
    await page.waitForURL((at) => at.pathname === "/");
    await page.waitForTimeout(1500);
    await check("home");

    await page.goBack();
    await says("So far it is only Maya");
    await page.getByRole("button", { name: /^Step / }).click();
    await check("menu");
  } catch (e) {
    fail(tag, String(e).slice(0, 400));
    if (dir) await page.screenshot({ path: join(dir, `${tag}-stuck.png`), fullPage: true });
  }
  await context.close();
}

for (const look of looks) await walk(look);
await browser.close();
console.log(bad ? `${bad} problems` : "no problems");
process.exit(bad ? 1 : 0);
