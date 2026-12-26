// SPDX-License-Identifier: MIT
//
// Imports with files of other kinds and with files that are not in order: OFX and Excel, each of them
// two times, two currencies, days that can be read both ways, files that end in the middle, and files
// that are dragged onto the page. All of them are made up here.
//
//	scripts/port-look.sh tip --script imports-files.mjs                          on GitHub
//	node tools/webpreview/pages/imports-files.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something is guessed, added twice or left out without a word. Needs the packages of e2e.
import { createRequire } from "node:module";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { crc32 } from "node:zlib";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const onDisk = mkdtempSync(join(tmpdir(), "imports-"));
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
page.setDefaultTimeout(15000);
let failed = 0;
const fail = (where, what) => { failed++; console.log("FAIL", where, what); };
page.on("pageerror", (e) => fail("the page", e.message));

const day = (ago) => new Date(Date.now() - ago * 86400000).toISOString().slice(0, 10);
const plain = (ago) => day(ago).replaceAll("-", "");
const csv = (...lines) => Buffer.from(lines.join("\n") + "\n");
const line = (id, ago, amount, name) => `<STMTTRN><TRNTYPE>OTHER<DTPOSTED>${plain(ago)}<TRNAMT>${amount}<FITID>${id}<NAME>${name}</STMTTRN>`;
const account = (number, code, ...lines) => `<STMTTRNRS><STMTRS><CURDEF>${code}<BANKACCTFROM><BANKID>1<ACCTID>${number}<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST><DTSTART>${plain(20)}<DTEND>${plain(1)}${lines.join("")}</BANKTRANLIST></STMTRS></STMTTRNRS>`;
const ofx = (...accounts) => Buffer.from(`OFXHEADER:100\n\n<OFX><BANKMSGSRSV1>${accounts.join("")}</BANKMSGSRSV1></OFX>`);

// zip packs files without making them smaller, which is all an Excel file needs.
const zip = (files) => {
  const parts = [], list = [];
  let at = 0;
  for (const [name, content] of Object.entries(files)) {
    const data = Buffer.from(content), title = Buffer.from(name), about = Buffer.alloc(26);
    about.writeUInt16LE(20, 0);
    about.writeUInt16LE(0x21, 8);
    about.writeUInt32LE(crc32(data), 10);
    about.writeUInt32LE(data.length, 14);
    about.writeUInt32LE(data.length, 18);
    about.writeUInt16LE(title.length, 22);
    const place = Buffer.alloc(14);
    place.writeUInt32LE(at, 10);
    parts.push(Buffer.from("PK\x03\x04"), about, title, data);
    list.push(Buffer.from("PK\x01\x02\x14\x00", "latin1"), about, place, title);
    at += 30 + title.length + data.length;
  }
  const names = Buffer.concat(list), end = Buffer.alloc(18), count = Object.keys(files).length;
  end.writeUInt16LE(count, 4);
  end.writeUInt16LE(count, 6);
  end.writeUInt32LE(names.length, 8);
  end.writeUInt32LE(at, 12);
  return Buffer.concat([...parts, names, Buffer.from("PK\x05\x06"), end]);
};
const workbook = (...rows) => zip({
  "[Content_Types].xml": '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>',
  "xl/worksheets/sheet1.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>${rows.map((cells, r) =>
    `<row r="${r + 1}">${cells.map((cell, c) => { const where = String.fromCharCode(65 + c) + (r + 1); return typeof cell === "number" ? `<c r="${where}"><v>${cell}</v></c>` : `<c r="${where}" t="inlineStr"><is><t>${cell}</t></is></c>`; }).join("")}</row>`).join("")}</sheetData></worksheet>`,
});

const button = (name) => page.getByRole("button", { name }).first();
const drawer = page.getByRole("dialog");
const all = () => page.locator("body").innerText();
const calm = async () => {
  await page.waitForFunction(() => !document.querySelector('main [aria-busy="true"]'));
  await page.waitForTimeout(500);
};
const picture = async (name) => { if (dir) await page.screenshot({ path: join(dir, `${name}.png`), fullPage: true }); };
const has = (key) => page.waitForURL((at) => at.searchParams.has(key));
// start goes back to the list, as a person does.
const start = async () => {
  for (let i = 0; i < 3 && (await drawer.count()); i++) {
    await page.keyboard.press("Escape");
    await page.waitForTimeout(400);
  }
  if (new URL(page.url()).searchParams.has("review")) await page.getByRole("link", { name: "All imports" }).first().click();
  await calm();
};
// give chooses files in the drawer. which is the account, 0 when the file has to say it.
const give = async (name, buffer, which = 1) => {
  await start();
  await button("Import a file").click();
  await drawer.locator("select").first().selectOption({ index: which });
  await drawer.locator("input[type=file]").first().setInputFiles({ name, mimeType: "application/octet-stream", buffer });
};
const review = async () => { await has("review"); await calm(); };
const add = async (count) => {
  await button(new RegExp(`^Add ${count} transaction`)).click();
  await has("open");
  await calm();
};
const refused = async (name, buffer, says) => {
  await give(name, buffer);
  await Promise.race([drawer.getByRole("alert").filter({ hasText: name }).first().waitFor(), has("review")]);
  await picture(`refused-${name}`);
  if (new URL(page.url()).searchParams.has("review")) return `${name} is read: "${(await page.locator("main").innerText()).replace(/\s+/g, " ").slice(0, 300)}"`;
  if (!(await drawer.innerText()).includes(says)) return `${name}: "${(await drawer.innerText()).replace(/\s+/g, " ").slice(0, 300)}"`;
};
const step = async (name, does) => {
  try {
    const wrong = await does();
    if (wrong) fail(name, wrong);
    else console.log("ok  ", name);
  } catch (e) {
    fail(name, `${String(e).split("\n").slice(0, 3).join(" ")} at ${page.url()}`);
    await picture(`failed-${name.replaceAll(" ", "-")}`).catch(() => {});
  }
};

await page.goto(url + "/documents");
await page.waitForSelector("h1", { timeout: 120000 });
await calm();

const twice = async (name, buffer) => {
  await give(name, buffer);
  await review();
  await picture(`review-${name}`);
  await add(2);
  await give(name, buffer);
  await page.getByText("Nothing was added again").first().waitFor();
};
await step("an OFX file, two times", () => twice("bank.ofx", ofx(account("111", "USD", line("a1", 9, "-5.50", "HARBOR CAFE"), line("a2", 8, "-31.00", "HARBOR BOOKS")))));
await step("the next OFX file with one line of the first", async () => {
  await give("next.ofx", ofx(account("111", "USD", line("a2", 8, "-31.00", "HARBOR BOOKS"), line("a3", 5, "-12.00", "HARBOR BAKERY"))));
  await review();
  await add(1);
});
const book = workbook(["Date", "Description", "Amount"], [day(7), "Garden Centre", -18.25], [day(6), "Paint Shop", -44.1]);
await step("an Excel file, two times", () => twice("book.xlsx", book));

await step("a table with two currencies", async () => {
  await give("mixed.csv", csv("Date,Description,Amount,Currency", `${day(4)},Ferry Tickets,-20.00,EUR`, `${day(4)},Ferry Lunch,-9.00,USD`));
  await review();
  await picture("two-currencies");
  if (await button(/^Add \d/).count()) return "it can be added without a word about the euros";
  await button("Next question").click();
  await drawer.waitFor();
  await picture("two-currencies-question");
  if (!(await drawer.innerText()).includes("EUR")) return `the question does not name the currency: "${await drawer.innerText()}"`;
  await drawer.getByRole("button", { name: "Leave it out" }).first().click();
  await add(1);
});
await step("an OFX file with an account in dollars and one in euros", async () => {
  await give("both.ofx", ofx(account("222", "USD", line("b1", 3, "-7.00", "TRAM STOP")), account("333", "EUR", line("b2", 3, "-8.00", "TRAM PARIS"))), 0);
  await review();
  await picture("two-accounts");
  await start();
  await picture("two-accounts-list");
  const rows = await page.locator("main").getByText("both.ofx", { exact: true }).count();
  if (rows !== 2) return `the list has ${rows} imports of the file and not 2`;
});

await step("days that can be read both ways", async () => {
  await give("days.csv", csv("Date,Description,Amount", "03/04/2026,Kite Shop,-15.00", "05/06/2026,Kite Repair,-6.00"));
  await review();
  await picture("both-ways");
  if (await button(/^Add \d/).count()) return "it guessed the order of day and month";
  if (!(await page.locator("main").innerText()).includes("03/04/2026")) return "it does not show the day it asks about";
  await page.getByText("Apr 3", { exact: true }).first().click();
  await button(/^Add 2/).waitFor();
  await calm();
  await picture("both-ways-answered");
  const text = await page.locator("main").innerText();
  if (!text.includes("Jun 5") || text.includes("May 6")) return "the other line is read the other way";
});

const good = ofx(account("444", "USD", line("c1", 3, "-5.00", "CUT ONE"), line("c2", 2, "-6.00", "CUT TWO"))).toString();
const until = (words, extra = 0) => Buffer.from(good.slice(0, good.indexOf(words) + extra));
// early gives a file that stops before its end. It says so, and adds what is there only after a yes.
const early = async (name, buffer) => {
  await give(name, buffer);
  await review();
  await picture(name);
  const says = await page.locator("main").innerText();
  if (!/ends too early\. It says nothing after .+, so newer payments may be missing/.test(says)) return `no word that it ends too early: "${says.replace(/\s+/g, " ").slice(0, 300)}"`;
  if (await button(/^Add \d/).count()) return "it can be added without an answer";
  await button("Go on with what is there").click();
  if (name.endsWith(".csv")) {
    await button("Next question").click();
    await drawer.getByRole("button", { name: "Leave it out" }).first().click();
  }
  await add(1);
};
await step("an OFX file that ends in a transaction", () => early("cut-in.ofx", until("CUT TWO", 3)));
await step("an OFX file that ends between two transactions", () => early("cut-between.ofx", Buffer.from(until("</STMTTRN>", 11).toString().replace("CUT ONE", "CUT THREE").replace(">c1<", ">c3<").replace("-5.00", "-5.25"))));
await step("half an Excel file", () => refused("cut.xlsx", book.subarray(0, book.length / 2), "cut.xlsx is"));
await step("a table that ends in a line", () => early("cut.csv", Buffer.from(`Date,Description,Amount\n${day(3)},Whole Line,-5.75\n${day(2)},Half Li`)));

// A real drag, as the browser gets it from the system.
const cdp = await page.context().newCDPSession(page);
const drag = async (data, x, y) => {
  for (const type of ["dragEnter", "dragOver", "drop"]) await cdp.send("Input.dispatchDragEvent", { type, x, y, data: { items: [], dragOperationsMask: 1, ...data } });
  await page.waitForTimeout(1500);
};
const field = async () => {
  await start();
  await page.evaluate(() => scrollTo(0, 0));
  const box = await page.getByText("Choose or drop a file").first().boundingBox();
  return [box.x + box.width / 2, box.y + box.height / 2];
};
const dragged = join(onDisk, "dragged.csv");
writeFileSync(dragged, csv("Date,Description,Amount", `${day(2)},Dragged Line,-3.00`));
await step("a text dragged onto the field", async () => {
  await drag({ items: [{ mimeType: "text/plain", data: "only words" }] }, ...(await field()));
  await picture("dragged-text");
  if (new URL(page.url()).pathname !== "/documents" || new URL(page.url()).search) return `it leads to ${page.url()}`;
  if (!(await page.getByText("Choose or drop a file").count())) return "the field is gone";
});
await step("a file dragged onto the field", async () => {
  await drag({ files: [dragged] }, ...(await field()));
  await review();
  await picture("dragged-file");
  if (!(await all()).includes("Dragged Line")) return "the line of the file is not there";
});
await step("a file dropped beside the field", async () => {
  const [x, y] = await field();
  await drag({ files: [dragged] }, x, y + 250);
  if (!page.url().startsWith(url)) return `the browser left the app for ${page.url()}`;
  if (!(await page.locator("h1").count())) return "the app is gone";
});

await browser.close();
rmSync(onDisk, { recursive: true, force: true });
process.exit(failed ? 1 : 0);
