// SPDX-License-Identifier: MIT
//
// Takes a picture through Imports with fetch replaced so nothing leaves this computer, and watches the
// browser for anything that does not use fetch. Nothing is sent while AI is off, nothing before "Send
// this picture" is pressed, and nothing after AI is switched off again.
//
//	scripts/port-look.sh tip --script imports-ai.mjs                          on GitHub
//	node tools/webpreview/pages/imports-ai.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when a request leaves at the wrong time or the picture does not become a review. Needs the
// packages of e2e, like ai.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const service = "https://ai.example/v1", key = "sk-example-9f1c";
const today = new Date().toISOString().slice(0, 10);
const answer = JSON.stringify({
  kind: "receipt",
  shop: "Harbor Bakery",
  day: today,
  total: "7.45",
  currency: "USD",
  balance_at_start: "",
  balance_at_end: "",
  rows: [
    { day: "", text: "Sourdough loaf", amount: "5.20", category: "", currency: "" },
    { day: "", text: "Espresso", amount: "2.25", category: "", currency: "" },
  ],
});

// Two distinct valid 1x1 PNGs so the second file is not recognized as the first.
const firstPhoto = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");
const secondPhoto = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=", "base64");

// replaced takes the place of fetch. The files the app starts with come from its own address and go
// through. Everything else is written down and answered here.
const replaced = ([service, answer]) => {
  const real = window.fetch.bind(window);
  window.sent = [];
  window.started = false;
  window.fetch = async (asked, options) => {
    const request = new Request(asked, options);
    if (!window.started && request.method === "GET" && new URL(request.url).origin === location.origin) return real(asked, options);
    window.sent.push({ method: request.method, to: request.url, key: request.headers.get("Authorization"), body: await request.clone().text() });
    if (request.url === `${service}/models`) return Response.json({ data: [{ id: "gpt-4o-mini" }] });
    return Response.json({
      choices: [{ message: { role: "assistant", content: answer }, finish_reason: "stop" }],
      usage: { prompt_tokens: 1400, completion_tokens: 120, total_tokens: 1520 },
    });
  };
};

// walk opens an address in a fresh browser context and watches for any outside request.
const walk = async (name, address, does) => {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await context.addInitScript(replaced, [service, answer]);
  const outside = [];
  const watch = (what) => { if (!/^(data|blob):/.test(what) && new URL(what).origin !== new URL(url).origin) outside.push(what); };
  let page;
  try {
    page = await context.newPage();
    page.setDefaultTimeout(30000);
    page.on("request", (r) => watch(r.url()));
    page.on("websocket", (s) => watch(s.url()));
    page.on("pageerror", (e) => outside.push(`an error: ${e.message}`));
    await page.goto(url + address, { timeout: 120000 });
    await page.locator("h1").first().waitFor({ timeout: 120000 });
    await page.evaluate(() => { window.started = true; });
    await does(page);
    if (outside.length) throw new Error(`the browser went to ${outside[0]}`);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 4).join(" "));
  }
  if (dir && page) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true });
  await context.close();
};

const left = async (page, when, count) => {
  await page.waitForTimeout(2500);
  const sent = await page.evaluate(() => window.sent);
  if (sent.length !== count) throw new Error(`${when}: ${sent.length} requests instead of ${count}: ${sent.map((s) => `${s.method} ${s.to}`).join(", ")}`);
  return sent;
};
const go = async (page, path) => {
  await page.locator(`a[href="${path}"]`).first().click();
  await page.waitForURL((at) => at.pathname === path);
};
const same = (what, got, want) => { if (got !== want) throw new Error(`${what} is ${got}, not ${want}`); };
const calm = async (page) => {
  await page.waitForFunction(() => !document.querySelector('main [aria-busy="true"]'));
  await page.waitForTimeout(400);
};

const own = (page) => page.getByRole("radio", { name: /^A service, with our own key/ });
const off = (page) => page.getByRole("radio", { name: "Off", exact: true });
const openAI = async (page) => {
  await go(page, "/settings");
  await page.locator('a[href*="view=ai"]').first().click();
};
const switchOn = async (page) => {
  await page.getByRole("button", { name: "Add key" }).click();
  await page.getByRole("textbox", { name: "Key for the AI service" }).fill(key);
  await page.getByRole("textbox", { name: "Address of another service" }).fill(service);
  await page.getByRole("button", { name: "Save key" }).click();
  await page.getByText("Not tested yet", { exact: true }).waitFor();
  await left(page, "a key is saved and AI is off", 0);

  await own(page).check();
  const [test] = await left(page, "AI is switched on", 1);
  same("the test", `${test.method} ${test.to}`, `GET ${service}/models`);
  same("the key", test.key, `Bearer ${key}`);
};

const bringPicture = async (page, name, buffer) => {
  await calm(page);
  await page.getByRole("button", { name: "Import a file" }).first().click();
  const drawer = page.getByRole("dialog");
  await drawer.waitFor();
  await drawer.locator("select").first().selectOption({ index: 1 });
  await drawer.locator("input[type=file]").first().setInputFiles({ name, mimeType: "image/png", buffer });
  await page.waitForURL((at) => at.searchParams.has("send"));
  await calm(page);
};

await walk("a picture while AI is off", "/documents", async (page) => {
  await bringPicture(page, "receipt.png", firstPhoto);
  await page.getByText("AI is switched off in Settings. The file waits here.").waitFor();
  same("send button while AI is off", await page.locator("#send").count(), 0);
  same("add-key button while AI is off", await page.locator("#key").count(), 0);
  await left(page, "a picture chosen while AI is off", 0);
});

await walk("a picture through Imports, then AI off", "/settings?view=ai", async (page) => {
  await switchOn(page);
  await go(page, "/documents");
  await bringPicture(page, "receipt.png", firstPhoto);
  await page.locator("#send").waitFor();
  await left(page, "before Send this picture", 1);
  if (dir) await page.screenshot({ path: join(dir, "offer.png"), fullPage: true });

  await page.locator("#send").click();
  await page.waitForURL((at) => at.searchParams.has("review"));
  await calm(page);
  await page.getByText("Harbor Bakery").first().waitFor();
  if (dir) await page.screenshot({ path: join(dir, "review.png"), fullPage: true });

  const sent = await left(page, "after Send this picture", 2);
  const read = sent[1];
  same("the request", `${read.method} ${read.to}`, `POST ${service}/chat/completions`);
  same("the key of the request", read.key, `Bearer ${key}`);
  const body = JSON.parse(read.body);
  same("whether the service may keep the picture", body.store, false);
  if (!read.body.includes("data:image/png;base64,") || read.body.includes(key)) {
    throw new Error(`the request body looks wrong: ${read.body.slice(0, 300)}`);
  }

  await openAI(page);
  await off(page).check();
  await left(page, "AI is switched off", 2);

  await go(page, "/documents");
  await bringPicture(page, "second.png", secondPhoto);
  await page.getByText("AI is switched off in Settings. The file waits here.").waitFor();
  same("send button after AI is switched off", await page.locator("#send").count(), 0);
  await left(page, "a picture chosen after AI is switched off", 2);
});

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
