// SPDX-License-Identifier: MIT
//
// Counts what leaves the app. A new household looks at Home, Assistant and Settings, and nothing goes
// out. Then somebody saves a key, switches AI on, asks, and switches it off again. The page's fetch is
// replaced, so that nothing is really sent, and the browser itself is watched as well, for whatever
// does not use fetch.
//
//	scripts/port-look.sh tip --script ai.mjs                          on GitHub
//	node tools/webpreview/pages/ai.mjs <url> [folder for pictures]    on a preview that runs
//
// KEEPS=yes says that the app was built with keepsHousehold. Then the settings stay when it is closed,
// and it is also opened again in the same browser: with AI switched off, and with AI left on.
//
// Ends with 1 when more or something else leaves the app. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
const keeps = process.env.KEEPS === "yes";
let failed = 0;

const service = "https://ai.example/v1", key = "sk-example-9f1c", answer = "Rain falls on the roof.";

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
    const line = (value) => `data: ${JSON.stringify(value)}\n\n`;
    const whole = { status: "completed", output: [{ type: "message", content: [{ type: "output_text", text: answer }] }], usage: { input_tokens: 900, output_tokens: 8 } };
    return new Response(line({ type: "response.output_text.delta", delta: answer }) + line({ type: "response.completed", response: whole }),
      { headers: { "Content-Type": "text/event-stream" } });
  };
};

// walk opens an address in a new browser. What it hands on closes the window and opens an address in
// another one of the same browser, which counts from zero.
const walk = async (name, address, does) => {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await context.addInitScript(replaced, [service, answer]);
  const outside = [];
  const watch = (what) => { if (!/^(data|blob):/.test(what) && new URL(what).origin !== new URL(url).origin) outside.push(what); };
  let page;
  const open = async (address) => {
    if (page) await page.close();
    page = await context.newPage();
    page.setDefaultTimeout(30000);
    page.on("request", (r) => watch(r.url()));
    page.on("websocket", (s) => watch(s.url()));
    page.on("pageerror", (e) => outside.push(`an error: ${e.message}`));
    await page.goto(url + address, { timeout: 120000 });
    await page.locator("h1").first().waitFor({ timeout: 120000 });
    await page.evaluate(() => { window.started = true; });
    return page;
  };
  try {
    await does(await open(address), open);
    if (outside.length) throw new Error(`the browser went to ${outside[0]}`);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 4).join(" "));
  }
  if (dir && page) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true });
  await context.close();
};

// left waits until the app is quiet, and checks how many requests there were until now.
const left = async (page, when, count) => {
  await page.waitForTimeout(2500);
  const sent = await page.evaluate(() => window.sent);
  if (sent.length !== count) throw new Error(`${when}: ${sent.length} requests instead of ${count}: ${sent.map((s) => `${s.method} ${s.to}`).join(", ")}`);
  return sent;
};
// go follows a link inside the app. Loading a page would begin with a new household.
const go = async (page, path) => {
  await page.locator(`a[href="${path}"]`).first().click();
  await page.waitForURL((at) => at.pathname === path);
};
const ask = async (page, text) => {
  const box = page.getByRole("textbox", { name: "Your question" });
  await box.fill(text);
  await box.press("Enter");
};
const same = (what, got, want) => { if (got !== want) throw new Error(`${what} is ${got}, not ${want}`); };

const own = (page) => page.getByRole("radio", { name: /^A service, with our own key/ });
const off = (page) => page.getByRole("radio", { name: "Off", exact: true });
const openAI = async (page) => {
  await go(page, "/settings");
  await page.locator('a[href*="view=ai"]').first().click();
};
// switchOn saves a key, which sends nothing, and switches AI on, which tests it with one request.
const switchOn = async (page) => {
  await page.getByRole("button", { name: "Add key" }).click();
  await page.getByRole("textbox", { name: "Key for the AI service" }).fill(key);
  same("whether it says that the key is forgotten", await page.getByText("CashFlux forgets the key").count() > 0, !keeps);
  await page.getByRole("textbox", { name: "Address of another service" }).fill(service);
  await page.getByRole("button", { name: "Save key" }).click();
  await page.getByText("Not tested yet", { exact: true }).waitFor();
  await page.getByText(`Choosing this sends your key to ${service} to test it.`).waitFor();
  await left(page, "a key is saved and AI is off", 0);

  await own(page).check();
  const [test] = await left(page, "AI is switched on", 1);
  same("the test", `${test.method} ${test.to}`, `GET ${service}/models`);
  same("the key", test.key, `Bearer ${key}`);
  same("what goes with it", test.body, "");
};

await walk("a new household", "/?start=empty", async (page) => {
  await left(page, "on Home", 0);
  await go(page, "/assistant");
  await left(page, "on Assistant", 0);
  await go(page, "/settings");
  await left(page, "in Settings", 0);
  await page.locator('a[href*="view=ai"]').first().click();
  await page.getByRole("radio", { name: "Off", exact: true }).waitFor();
  await left(page, "where AI is switched on", 0);
});

await walk("AI on and off", "/settings?view=ai", async (page) => {
  await switchOn(page);
  if (dir) await page.screenshot({ path: join(dir, "on.png"), fullPage: true });

  await go(page, "/assistant");
  await ask(page, "Write a poem about rain");
  await page.locator("#send").waitFor();
  await left(page, "before somebody agreed", 1);
  if (dir) await page.screenshot({ path: join(dir, "agree.png"), fullPage: true });
  await page.locator("#send").click();
  await page.getByText(answer).first().waitFor();
  const question = (await left(page, "after somebody agreed", 2))[1];
  same("the question", `${question.method} ${question.to}`, `POST ${service}/responses`);
  same("the key of the question", question.key, `Bearer ${key}`);
  same("whether the service may keep the question", JSON.parse(question.body).store, false);
  // "Totals only" was chosen, so the shops of the example's payments stay here.
  for (const shop of ["Northside Goods", "Sushi Hana", "Greenfield Market"]) if (question.body.includes(shop)) throw new Error(`the question names ${shop}`);
  if (!question.body.includes("poem about rain") || question.body.includes(key)) throw new Error(`the question holds ${question.body.slice(0, 300)}`);

  // The conversation may ask from now on without a question to the person, so only the switch holds it.
  await openAI(page);
  await off(page).check();
  await left(page, "AI is switched off", 2);
  await go(page, "/assistant");
  await page.getByRole("link", { name: "Write a poem about rain" }).first().click();
  await page.getByText(answer).first().waitFor();
  await ask(page, "Write a poem about snow");
  await page.getByRole("link", { name: "Set up an AI service" }).first().waitFor();
  await left(page, "asked while AI is off", 2);
});

if (keeps) {
  await walk("AI switched off and opened again", "/settings?view=ai", async (page, again) => {
    await switchOn(page);
    await off(page).check();
    await left(page, "AI is switched off", 1);
    page = await again("/assistant");
    await left(page, "opened again", 0);
    await ask(page, "Write a poem about rain");
    await page.getByRole("link", { name: "Set up an AI service" }).first().waitFor();
    await left(page, "asked after opening it again", 0);
    await openAI(page);
    await off(page).waitFor();
    same("whether AI is still off", await off(page).isChecked(), true);
    await left(page, "in Settings after opening it again", 0);
  });

  await walk("AI left on and opened again", "/settings?view=ai", async (page, again) => {
    await switchOn(page);
    page = await again("/");
    await left(page, "opened again, on Home", 0);
    await openAI(page);
    await own(page).waitFor();
    same("whether AI is still on", await own(page).isChecked(), true);
    await left(page, "in Settings after opening it again", 0);
    await go(page, "/assistant");
    await ask(page, "Write a poem about rain");
    await page.locator("#send").waitFor();
    await left(page, "before somebody agreed, after opening it again", 0);
    await page.locator("#send").click();
    await page.getByText(answer).first().waitFor();
    const [question] = await left(page, "after somebody agreed, after opening it again", 1);
    same("the question", `${question.method} ${question.to}`, `POST ${service}/responses`);
  });
}

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
