// SPDX-License-Identifier: MIT
//
// Counts what leaves the app while somebody decides on the Assistant page: looks at what would be sent,
// changes their mind, sends, changes what the service may see, allows a helper, and switches AI off.
// ai.mjs goes the straight way; this one goes the ways around it. The service and the key are made up,
// and nothing is really sent. Ends with 1 when anything leaves the app without "Send" or after "Off".
//
//	scripts/port-look.sh tip --script asking.mjs
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const [url = "http://localhost:8090", dir = "."] = process.argv.slice(2);
mkdirSync(dir, { recursive: true });

const service = "https://ai.example/v1", key = "sk-example-9f1c", answer = "Rain falls on the roof.";
const shops = ["Northside Goods", "Sushi Hana", "Greenfield Market"];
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
    return new Response(line({ type: "response.output_text.delta", delta: answer }) + line({ type: "response.completed", response: whole }), { headers: { "Content-Type": "text/event-stream" } });
  };
};

const browser = await chromium.launch();
const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
await context.addInitScript(replaced, [service, answer]);
const page = await context.newPage();
page.setDefaultTimeout(20000);

// What does not use fetch: another address, a beacon, a form, a socket. The app loads its own fonts late.
const around = [];
let watching = false;
context.on("request", (r) => {
  if (/^(data|blob):/.test(r.url())) return;
  const own = new URL(r.url()).origin === new URL(url).origin;
  if (!own || watching && !(r.method() === "GET" && ["font", "image", "stylesheet", "script"].includes(r.resourceType()))) around.push(`${r.method()} ${r.resourceType()} ${new URL(r.url()).origin}`);
});
page.on("websocket", (s) => around.push(`a socket to ${new URL(s.url()).origin}`));
page.on("pageerror", (e) => around.push(`an error: ${e.message}`));

const same = (what, got, want) => { if (got !== want) throw new Error(`${what} is ${got}, not ${want}`); };
// left waits until the app is quiet and checks how many requests there were until now.
const left = async (when, count) => {
  await page.waitForTimeout(2500);
  const sent = await page.evaluate(() => window.sent);
  if (sent.length !== count) throw new Error(`${when}: ${sent.length} requests instead of ${count}: ${sent.map((s) => `${s.method} ${s.to}`).join(", ")}`);
  if (around.length) throw new Error(`${when}: beside fetch: ${around[0]}`);
  console.log("ok  ", when, `(${count})`);
  return sent;
};
const go = async (path) => {
  await page.locator(`a[href="${path}"]`).first().click();
  await page.waitForURL((at) => at.pathname === path);
};
const button = (name) => page.getByRole("button", { name, exact: typeof name === "string" });
const ask = async (text) => {
  const box = page.getByRole("textbox", { name: "Your question" });
  await box.fill(text);
  await box.press("Enter");
};
const drawer = page.getByRole("dialog");
const closed = () => drawer.waitFor({ state: "hidden" });
const says = (text) => page.getByText(text).first().waitFor();
const question = (sent, words, share) => {
  same("the request", `${sent.method} ${sent.to}`, `POST ${service}/responses`);
  if (!sent.body.includes(words)) throw new Error("the request does not hold the question");
  if (sent.body.includes(key)) throw new Error("the text of the request holds the key");
  if (share === "totals" && shops.some((shop) => sent.body.includes(shop))) throw new Error("totals only was chosen, and the request names a shop");
};

let failed = 0;
try {
  await page.goto(url + "/settings?view=ai", { timeout: 120000 });
  await button("Add key").waitFor({ timeout: 120000 });
  await page.evaluate(() => { window.started = true; });
  watching = true;
  await button("Add key").click();
  await page.getByRole("textbox", { name: "Key for the AI service" }).fill(key);
  await page.getByRole("textbox", { name: "Address of another service" }).fill(service);
  await button("Save key").click();
  await page.getByText("Not tested yet", { exact: true }).waitFor();
  await left("a key is saved and AI is off", 0);
  await page.getByRole("radio", { name: /^A service, with our own key/ }).check();
  const [test] = await left("AI is switched on, which tests the key", 1);
  same("the test", `${test.method} ${test.to} ${test.body}`, `GET ${service}/models `);

  await go("/assistant");
  await button("What can we spend?").click();
  await says("Worked out on this device");
  await left("a question the device answers", 1);

  await button("New conversation").click();
  await ask("Write a poem about rain");
  await page.locator("#send").waitFor();
  await left("what would be sent is shown", 1);
  await drawer.getByRole("radio", { name: "Payments and shops too" }).check();
  await left("payments and shops are chosen", 1);
  await drawer.getByRole("radio", { name: "Totals only" }).check();
  await left("totals are chosen again", 1);
  await button("Not now").click();
  await closed();
  await left("\"Not now\"", 1);
  await says("Stays on this device");
  await button(/^Ask (?!again)./).first().click();
  await page.locator("#send").waitFor();
  await page.keyboard.press("Escape");
  await closed();
  await left("opened again and closed with Escape", 1);

  await button(/^Ask (?!again)./).first().click();
  await page.locator("#send").click();
  await says(answer);
  question((await left("\"Send\"", 2))[1], "poem about rain", "totals");
  await says(/^Sends totals to /);

  await button("Change what it may see").last().click();
  await button("Keep everything here").click();
  await closed();
  await says("Stays on this device");
  await left("the consent is taken back", 2);
  await ask("Write a poem about snow");
  await page.locator("#send").waitFor();
  await left("asked after the consent was taken back", 2);
  await page.locator("#send").click();
  await closed();
  question((await left("\"Send\" once more", 3))[2], "poem about snow", "totals");

  await go("/assistant");
  await page.getByRole("tab", { name: "Automations" }).click();
  await page.getByRole("switch", { name: "Look back at the week" }).click();
  await button("Allow and switch on").waitFor();
  await left("what a helper would send is shown", 3);
  await button("Allow and switch on").click();
  await closed();
  await page.waitForFunction(() => document.querySelectorAll('[role="switch"][aria-checked="true"], [role="switch"]:checked').length > 0);
  await left("a helper is allowed and switched on", 3);

  await go("/settings");
  await page.locator('a[href*="view=ai"]').first().click();
  await page.getByRole("radio", { name: "Off", exact: true }).check();
  await left("AI is switched off", 3);
  await go("/assistant");
  await page.getByRole("link", { name: "Write a poem about rain" }).first().click();
  await says(answer);
  await says("Stays on this device");
  same("the buttons that offer the service", await button(/^(Ask (?!again).|Change what it may see)/).count(), 0);
  await ask("Write a poem about wind");
  await page.getByRole("link", { name: "Set up an AI service" }).first().waitFor();
  same("the button that sends", await page.locator("#send").count(), 0);
  await left("asked in a conversation that had agreed, with AI off", 3);
  await page.waitForTimeout(8000);
  await left("a while after AI was switched off", 3);
} catch (e) {
  failed = 1;
  console.log("FAIL", String(e.message).split("\n").slice(0, 4).join(" "));
  await page.screenshot({ path: join(dir, "failed.png"), fullPage: true }).catch(() => {});
}
await browser.close();
console.log(failed ? "FAILED" : "all good");
process.exit(failed);
