// Types into a field that offers choices and into a plain one, and compares what is there with what was
// typed. Tests in testkit cannot see a letter that a browser loses: a field that was drawn anew when its
// choices changed kept only the first one (monstercameron/GoWebFrameWidgets#250).
//
//	node tools/webpreview/typing.mjs http://localhost:8090      on a preview that runs
//
// Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090"] = process.argv.slice(2);
// The first letters fit some of the choices and the last ones none, so the list changes on the way.
const text = "Emergency trip";
const fields = [["/goals?open=new", "combobox", "What is it for?"], ["/accounts?open=new", "textbox", "Name"]];

const browser = await chromium.launch();
const page = await browser.newPage();
let lost = 0;
for (const [address, role, name] of fields) {
  for (const delay of [0, 100]) {
    await page.goto(url + address);
    const field = page.getByRole("dialog").getByRole(role, { name });
    await field.click({ timeout: 120000 });
    await page.keyboard.type(text, { delay });
    await page.waitForTimeout(500); // answers that come late must not take letters away either
    const there = await field.inputValue();
    if (there !== text) lost++;
    console.log(`${address} ${name} ${delay} ms between letters: ${there === text ? "all there" : `typed "${text}", got "${there}"`}`);
  }
}
await browser.close();
process.exit(lost ? 1 : 0);
