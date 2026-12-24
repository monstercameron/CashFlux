// SPDX-License-Identifier: MIT
//
// Brings files into Imports like a person does: a bank file, a second one with a payment that is already
// here, its question, adding and taking back, a file dropped on the page itself, and a pasted receipt.
// It ends with 1 when a payment would come in twice, a line is lost, or Undo does not bring everything back.
//
//	scripts/port-look.sh tip --script imports.mjs                          on GitHub
//	node tools/webpreview/pages/imports.mjs <url> [folder for pictures]    on a preview that runs
//
// Every state is one picture at 360, 768 and 1280 pixels, light and dark. Needs the packages of e2e.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const wide = { width: 1280, height: 900 };
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: wide, reducedMotion: "reduce" });
page.setDefaultTimeout(15000);
let failed = 0;
const fail = (where, what) => { failed++; console.log("FAIL", where, what); };
page.on("pageerror", (e) => fail("the page", e.message));
page.on("console", (m) => { if (m.type() === "error") fail("the console", m.text().slice(0, 300)); });

// calm waits until nothing loads.
const calm = async () => {
  await page.waitForFunction(() => !document.querySelector('main [aria-busy="true"]'));
  await page.waitForTimeout(500);
};
// pictures takes the state as it is in every size and colour, and looks for what is wrong on it.
const pictures = async (name) => {
  if (!dir) return;
  for (const width of [360, 768, 1280]) for (const colorScheme of ["light", "dark"]) {
    const where = `${name}-${width}-${colorScheme}`;
    await page.setViewportSize({ width, height: width < 600 ? 740 : 900 });
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    await calm();
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    if (over > 0) fail(where, `is ${over} pixels too wide`);
    await page.evaluate(axe);
    const { violations } = await page.evaluate(() => window.axe.run(document, { rules: { "aria-allowed-role": { enabled: false } } }));
    for (const v of violations) fail(where, `${v.id}: ${v.help}: ${v.nodes[0].html.slice(0, 200)}`);
    await page.screenshot({ path: join(dir, `${where}.png`), fullPage: true });
  }
  await page.setViewportSize(wide);
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await calm();
};

const day = (ago) => new Date(Date.now() - ago * 86400000).toISOString().slice(0, 10);
const csv = (...lines) => Buffer.from(["Date,Description,Amount", ...lines].join("\n") + "\n");
const file = (name, buffer) => ({ name, mimeType: "text/csv", buffer });
const first = file("first.csv", csv(`${day(9)},Blue Bottle,-5.50`, `${day(8)},Bookshop on the Corner,-31.00`));
const second = file("second.csv", csv(`${day(9)},SQ *BLUE BOTTLE 123,-5.50`, `${day(6)},Corner Market,-42.10`, `${day(5)},Payroll Acme,2100.00`));
const receipt = `CORNER MARKET\n${day(4)}\nMilk 2.49\nBread 3.20\nApples 4.10\nTotal 9.79\n`;

const button = (name) => page.getByRole("button", { name }).first();
const drawer = page.getByRole("dialog");
const main = () => page.locator("main").innerText();
const has = (key) => new URL(page.url()).searchParams.has(key);
const reaches = (key) => page.waitForURL((at) => at.searchParams.has(key));
const openList = async () => {
  if (await drawer.count()) await page.keyboard.press("Escape");
  await page.waitForTimeout(500);
  if (has("review")) await page.getByRole("link", { name: "All imports" }).or(button("All imports")).first().click();
  await calm();
};
const bring = async (what) => {
  await button("Import a file").click();
  await drawer.locator("select").first().selectOption({ index: 1 });
  await drawer.locator("input[type=file]").first().setInputFiles(what);
  await reaches("review");
  await calm();
};
// add presses the button that adds the lines, and says when its number is not the expected one.
const add = async (count) => {
  const name = (await button(/^(Add \d|Finish)/).innerText()).trim();
  await button(/^(Add \d|Finish)/).click();
  await reaches("open");
  await calm();
  if (!name.includes(String(count))) return `the button says "${name}" and not ${count}`;
};
const undo = async () => {
  await button("Undo").click();
  await reaches("review");
  await calm();
  if ((await page.locator("body").innerText()).includes("no longer exists")) return "after Undo it says that it no longer exists";
};

const step = async (name, does) => {
  const start = Date.now();
  try {
    const wrong = await does();
    if (wrong) fail(name, wrong);
    else console.log("ok  ", name, `${Math.round((Date.now() - start) / 1000)} s`);
  } catch (e) {
    fail(name, `${String(e).split("\n").slice(0, 3).join(" ")} at ${page.url()}`);
    if (dir) await page.screenshot({ path: join(dir, `failed-${name.replaceAll(" ", "-")}.png`), fullPage: true }).catch(() => {});
  }
};

await page.goto(url + "/documents");
await page.waitForSelector("h1", { timeout: 120000 });
await calm();

await step("the list", () => pictures("1-list"));

await step("a bank file", async () => {
  await bring(first);
  await pictures("2-review");
  const wrong = await add(2);
  await pictures("3-added");
  if (/%!|web\.documents/.test(await page.locator("body").innerText())) return "a text is not a text";
  return wrong;
});

await step("undo and add again", async () => {
  const wrong = await undo();
  await pictures("4-undone");
  return wrong || add(2);
});

await step("a payment that is already here", async () => {
  await openList();
  await bring(second);
  if (await button(/^Add \d/).count()) return "it can be added without an answer";
  await button("Next question").click();
  await drawer.waitFor();
  await pictures("5-question");
  await drawer.getByRole("button", { name: "Same payment" }).first().click();
  await button(/^Add \d/).waitFor();
  await pictures("6-answered");
  const wrong = await add(2);
  await pictures("7-second-added");
  return wrong;
});

await step("the same file again", async () => {
  await openList();
  const before = (await main()).split("second.csv").length;
  await button("Import a file").click();
  await drawer.locator("select").first().selectOption({ index: 1 });
  await drawer.locator("input[type=file]").first().setInputFiles(second);
  await page.getByText("Nothing was added again").first().waitFor();
  await openList();
  const after = (await main()).split("second.csv").length;
  if (after !== before) return `the list named the file ${before - 1} times before and ${after - 1} times after`;
});

await step("a file dropped on the page", async () => {
  await page.locator("main input[type=file]").first().setInputFiles(file("dropped.csv", csv(`${day(3)},Garden Centre,-18.00`)));
  await reaches("review");
  await calm();
  await pictures("8-dropped");
  await page.goBack();
  await calm();
  if (has("review")) return `Back stays at ${page.url()}`;
  const text = await main();
  if (!text.includes("dropped.csv")) return "the list does not have the file that is not finished";
  if (text.includes("Ready to be added")) return "a file without an account is called ready";
});

await step("a pasted receipt", async () => {
  await button("Import a file").click();
  await drawer.getByRole("button", { name: "Paste text instead" }).or(drawer.getByText("Paste text instead")).first().click();
  await drawer.getByLabel("Lines from your bank, a receipt or an order").fill(receipt);
  await pictures("9-paste");
  await drawer.getByRole("button", { name: "Read this text" }).click();
  await reaches("review");
  await calm();
  await pictures("10-receipt");
  console.log("     the receipt says:", (await main()).replace(/\s+/g, " ").slice(0, 600));
  await openList();
  await pictures("11-list-after");
});

await step("only the receipts", async () => {
  await button("Filters").click();
  await drawer.waitFor();
  await pictures("12-filters");
  await page.getByLabel("Kind of file").first().selectOption({ label: "Receipt" });
  await page.waitForURL((at) => at.searchParams.get("kind") === "receipt");
  await page.keyboard.press("Escape");
  await calm();
  await pictures("13-receipts");
  const text = await main();
  if (text.includes("first.csv")) return "a statement is among the receipts";
  await page.goBack().catch(() => {});
});

await browser.close();
process.exit(failed ? 1 : 0);
