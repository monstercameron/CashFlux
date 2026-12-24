// SPDX-License-Identifier: MIT
//
// Asks Help what a person asks, with a finger on a phone and with the keyboard at a desk: looks for
// a word, for a misspelled one and for one that is not there, reads every answer, follows every link of
// an answer and looks whether the page there has the buttons that the answer names, and presses the keys
// that Help lists. Also a phone on its side, letters of twice the size and calm motion.
//
//	scripts/port-look.sh tip --script help.mjs                          on GitHub
//	node tools/webpreview/pages/help.mjs <url> [folder for pictures]    on a preview that runs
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
const phone = { viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true };
const desk = { viewport: { width: 1280, height: 900 } };
let failed = 0;

// step opens an address in a new window. A step throws what is wrong.
const step = async (name, options, address, does) => {
  const context = await browser.newContext(options);
  const page = await context.newPage();
  const errors = [];
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  page.on("pageerror", (e) => errors.push(e.message));
  try {
    await page.goto(url + address, { timeout: 120000 });
    await page.locator("h1").first().waitFor({ timeout: 120000 });
    await page.waitForTimeout(1200);
    await does(page);
    if (errors.length) throw new Error(`the console says ${errors[0]}`);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 3).join(" "));
  }
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true });
  await context.close();
};

// until waits for something to become true.
const until = async (what, is) => {
  for (const end = Date.now() + 15000; Date.now() < end;) {
    if (await is().catch(() => false)) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw new Error(`waited in vain for ${what}`);
};

// fits checks that nothing is wider than the window, and that axe finds nothing.
const fits = async (page) => {
  const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  if (wide > 0) throw new Error(`the page is ${wide} pixels wider than the window`);
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document.querySelector("[role=dialog]") ?? document.querySelector("main")));
  if (violations.length) throw new Error(`axe: ${violations[0].id}, ${violations[0].nodes[0].html.slice(0, 200)}`);
};

// known are gaps of the shared parts that have an issue. They are printed, so that nobody forgets them,
// but they are not this page's to repair. Anything else that is wrong fails.
const known = [
  { what: /^icon .* 3[12]x4\d$/, issue: "GoWebFrameWidgets#265" },
  { what: /^icon Clear 32x32$/, issue: "GoWebFrameWidgets#286" },
];
const judge = (what, found) => {
  const news = found.filter((text) => !known.some((k) => k.what.test(text)));
  for (const k of known) {
    const n = found.filter((text) => k.what.test(text)).length;
    if (n) console.log(`     known: ${n} ${what} (${k.issue})`);
  }
  if (news.length) throw new Error(`${news.length} ${what}: ${news.slice(0, 6).join("; ")}`);
};

// reachable finds what a finger cannot hit well. It asks the window what lies under each point, because
// a control may reach further than it looks. Links inside a sentence are as high as their line.
const reachable = async (page, inside) => {
  const small = await page.locator(inside).evaluateAll(async (roots) => {
    const out = [];
    for (const e of roots.flatMap((root) => [...root.querySelectorAll("a[href], button, input, select, textarea, summary")])) {
      if (e.closest("p, [inert]") || e.disabled || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      e.scrollIntoView({ block: "center" });
      await new Promise((done) => requestAnimationFrame(done));
      const box = e.getBoundingClientRect(), x = box.x + box.width / 2, y = box.y + box.height / 2;
      if (box.width < 2 || box.height < 2) continue;
      const mine = (px, py) => { const at = document.elementFromPoint(px, py); return !!at && (e.contains(at) || [...(e.labels ?? [])].some((label) => label.contains(at))); };
      if (!mine(x, y)) continue;
      const far = (dx, dy) => { let n = 0; while (n < 24 && mine(x + dx * (n + 1), y + dy * (n + 1))) n++; return n; };
      const width = far(-1, 0) + far(1, 0) + 1, height = far(0, -1) + far(0, 1) + 1;
      if (width < 43 || height < 43) out.push(`${/\p{L}/u.test(e.textContent) ? "" : "icon "}${(e.ariaLabel || e.textContent || e.name || e.type).trim().slice(0, 40)} ${width}x${height}`);
    }
    return out;
  });
  judge("smaller than 44 pixels", small);
};
// whole finds what large letters break: words torn apart without a hyphen, a chosen option outside of its
// strip, and headings, links and buttons that lie on each other.
const whole = async (page, inside = "main") => {
  const found = await page.locator(inside).first().evaluate((root) => {
    const out = [], seen = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true });
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const e = node.parentElement;
      if (!seen(e) || e.getBoundingClientRect().width < 2) continue;
      for (const { 0: word, index } of node.data.matchAll(/[\p{L}\p{N}]{2,14}/gu)) {
        const range = document.createRange();
        range.setStart(node, index);
        range.setEnd(node, index + word.length);
        const tops = [...range.getClientRects()].filter((r) => r.width > 1).map((r) => r.top);
        if (Math.max(...tops) - Math.min(...tops) > 8) out.push(`torn ${e.closest("[role=grid], table") ? "calendar " : ""}${word}`);
      }
    }
    for (const e of root.querySelectorAll("[aria-checked=true][role=radio], [aria-selected=true][role=tab], input[type=radio]:checked")) {
      let strip = e.parentElement;
      while (strip && strip !== root && strip.scrollWidth <= strip.clientWidth + 1) strip = strip.parentElement;
      if (!strip || strip === root) continue;
      const at = e.getBoundingClientRect(), box = strip.getBoundingClientRect();
      if (at.left < box.left - 4 || at.right > box.right + 4) out.push(`cut off ${(e.ariaLabel || e.textContent || e.labels?.[0]?.textContent || "").trim()}`);
    }
    const things = [...root.querySelectorAll("h1, h2, h3, a[href], button")].filter(seen);
    for (const [i, a] of things.entries()) for (const b of things.slice(i + 1)) {
      if (a.contains(b) || b.contains(a)) continue;
      const p = a.getBoundingClientRect(), q = b.getBoundingClientRect();
      if (Math.min(p.right, q.right) - Math.max(p.left, q.left) > 4 && Math.min(p.bottom, q.bottom) - Math.max(p.top, q.top) > 4) {
        out.push(`"${a.textContent.trim().slice(0, 24)}" under "${(b.ariaLabel || b.textContent).trim().slice(0, 24)}"`);
      }
    }
    return out;
  });
  judge("broken by large letters", found);
};
const twice = (page) => page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });

const field = (page) => page.getByRole("searchbox", { name: "Search help" });
const questions = (page) => page.locator('main button[id^="question-"]');
const heading = (page, name) => page.getByRole("heading", { level: 1, name, exact: true });
const words = (page) => page.locator("main").innerText();

// look types a line with the keyboard and waits for the heading of what was found.
const look = async (page, line, says) => {
  await field(page).fill(line);
  await page.getByRole("heading", { name: says }).waitFor({ timeout: 10000 });
};

const order = async (page, ...names) => {
  let last = -1;
  for (const name of names) {
    const box = await page.locator("main").getByText(name, { exact: true }).first().boundingBox();
    if (!box) throw new Error(`"${name}" is not there`);
    if (box.y <= last) throw new Error(`"${name}" is too far up`);
    last = box.y;
  }
};

await step("start on a phone", phone, "/help", async (page) => {
  await fits(page);
  await reachable(page, "main");
  const { y, height } = await field(page).boundingBox();
  if (y + height > 740 / 2) throw new Error(`the search field ends at ${y + height} of 740 pixels`);
  const text = await words(page);
  if (text.includes("Keyboard")) throw new Error("a phone is told about keys");
  if (!text.includes("What do you need help with?")) throw new Error("the answer is missing");
});
await step("a new person on a phone", phone, "/help?start=empty", async (page) => {
  await until("the first steps", async () => (await words(page)).includes("First steps"));
  await order(page, "First steps", "Add an account", "Set a goal", "Accounts and transactions");
  await fits(page);
  await reachable(page, "main");
  await page.getByRole("link", { name: "Add an account" }).tap();
  await until("the form for an account", async () => page.url().includes("/accounts?open=new"));
});
await step("a new person at a desk", desk, "/help?start=empty", async (page) => {
  await until("the first steps", async () => (await words(page)).includes("First steps"));
  await fits(page);
});
await step("a topic and back with a finger", phone, "/help", async (page) => {
  await page.getByRole("link", { name: "Accounts and transactions" }).tap();
  await heading(page, "Accounts and transactions").waitFor();
  await reachable(page, "main");
  await page.getByRole("button", { name: "Why does a total leave something out?" }).tap();
  await page.getByText("needs an exchange rate").waitFor();
  await page.getByRole("button", { name: "The same payment is there twice." }).tap();
  await page.getByText("Open it under Duplicates.").waitFor();
  if (!(await words(page)).includes("needs an exchange rate")) throw new Error("the second answer closed the first");
  await fits(page);
  await reachable(page, "main");
  await page.getByRole("link", { name: "Back to Help" }).tap();
  await heading(page, "Help").waitFor();
});
for (const [name, options] of [["phone", phone], ["desk", desk]]) {
  await step(`a word ${name}`, options, "/help", async (page) => {
    await look(page, "backup", /answers? for "backup"/);
    await fits(page);
    if (name === "phone") await reachable(page, "main");
  });
  await step(`a misspelled word ${name}`, options, "/help", async (page) => {
    await look(page, "bugdet", /Showing results for "budget"/);
    if (!(await words(page)).includes("How do I set a budget?")) throw new Error("it does not lead to the budget");
  });
  await step(`nothing found ${name}`, options, "/help", async (page) => {
    await look(page, "giraffe", /Nothing here about "giraffe"/);
    await fits(page);
    await page.getByRole("button", { name: "Clear search" }).click();
    await page.getByRole("link", { name: "Household and devices" }).waitFor();
    if (!(await field(page).evaluate((e) => e === document.activeElement))) throw new Error("the field does not have the focus");
  });
}
await step("a link to one question", phone, "/help?open=currency", async (page) => {
  await page.getByText("needs an exchange rate").waitFor();
  const { y } = await page.getByRole("button", { name: "Why does a total leave something out?" }).boundingBox();
  if (y < 0 || y > 740) throw new Error(`the question is at ${y}`);
});

// Every answer: its links lead to a page of the app, and that page has the buttons the answer names.
const topics = ["start", "money", "plan", "household", "data", "report"];
const read = [];
await step("every answer", desk, "/help", async (page) => {
  for (const topic of topics) {
    await page.goto(`${url}/help?view=${topic}`);
    await questions(page).first().waitFor({ timeout: 120000 });
    for (const question of await questions(page).all()) {
      if ((await question.getAttribute("aria-expanded")) !== "true") await question.click();
      const panel = page.locator(`#${await question.getAttribute("id")}-panel`);
      await panel.locator("p").first().waitFor();
      const text = await panel.locator("p").first().innerText();
      const links = await panel.locator("a").evaluateAll((all) => all.map((a) => a.getAttribute("href")));
      read.push({ question: (await question.innerText()).split("\n")[0], links, names: [...text.matchAll(/"([^"]+)"/g)].map((m) => m[1]) });
    }
    await fits(page);
    if (dir) await page.screenshot({ path: join(dir, `answers-${topic}.png`), fullPage: true });
  }
});
// These are on the website of a bank.
const elsewhere = ["Export"];
await step("every link", { viewport: { width: 1280, height: 1600 } }, "/help", async (page) => {
  const wrong = [];
  for (const { question, links, names } of read) {
    let seen = "";
    for (const link of links.filter((to) => to.startsWith("/"))) {
      await page.goto(url + link);
      // An open drawer takes the heading of the page away from screen readers.
      await page.locator("main h1").first().waitFor({ state: "attached", timeout: 120000 });
      await page.waitForTimeout(1500);
      const more = page.locator("main header").getByRole("button", { name: "More" });
      if (names.includes("Download") && await more.count()) await more.first().click();
      seen += await page.evaluate(() => document.body.innerText + [...document.querySelectorAll("[aria-label]")].map((e) => e.ariaLabel).join("\n"));
      if (/not been rebuilt|made-up/i.test(seen)) wrong.push(`${link} is not there yet`);
    }
    for (const name of names) {
      if (links.length && !elsewhere.includes(name) && !seen.includes(name)) wrong.push(`"${name}" of "${question}" is not on ${links.join(", ")}`);
    }
  }
  if (wrong.length) throw new Error(wrong.join("; "));
});

const at = (page) => new URL(page.url());
await step("the keys", desk, "/transactions", async (page) => {
  const focused = () => page.evaluate(() => `${document.activeElement.tagName} ${document.activeElement.type ?? ""}`);
  await page.keyboard.press("/");
  await until("the search field of Transactions", async () => (await focused()).startsWith("INPUT"));
  await page.keyboard.press("Escape");
  await page.locator("main h1").focus();
  const month = page.url();
  await page.keyboard.press("[");
  await until("the month before", async () => page.url() !== month);
  await page.keyboard.press("]");
  await until("the month after", async () => page.url() === month);
  await page.goto(`${url}/accounts`);
  await page.locator("main h1").first().waitFor({ timeout: 120000 });
  await page.waitForTimeout(1200);
  await page.keyboard.press("n");
  await until("the form for an account", async () => page.url().includes("open=new"));
  await page.keyboard.press("Escape");
  await until("the form to close", async () => !page.url().includes("open="));
  await page.keyboard.press("?");
  await until("the list of keys", async () => at(page).pathname + at(page).search === "/help?view=keys");
  await page.getByText("On a page with a month").waitFor();
  await fits(page);
  await page.keyboard.press("/");
  await until("the search field of Help", () => field(page).evaluate((e) => e === document.activeElement));
});
await step("only the keyboard", desk, "/help", async (page) => {
  await field(page).focus();
  const seen = [];
  for (let i = 0; i < 12; i++) {
    await page.keyboard.press("Tab");
    seen.push(await page.evaluate(() => document.activeElement.textContent.trim()));
  }
  for (const name of ["Getting started", "Report a problem", "Where do I begin?"]) {
    if (!seen.some((text) => text.includes(name))) throw new Error(`Tab does not lead to "${name}", only to ${seen.join(", ")}`);
  }
});

await step("a phone on its side", { ...phone, viewport: { width: 740, height: 360 } }, "/help", fits);
for (const width of [320, 360]) {
  for (const [name, address] of [["start", "/help"], ["answers", "/help?view=money&open=balance"], ["found", "/help?q=balance"]]) {
    await step(`letters of twice the size ${width} ${name}`, { ...phone, viewport: { width, height: 740 } }, address, async (page) => {
      await twice(page);
      await page.waitForTimeout(800);
      await fits(page);
      const cut = await page.locator("main").evaluate((main) => [...main.querySelectorAll("a, button, p, h1, h2, h3, span")]
        .filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflowX !== "visible" && e.clientWidth > 1).map((e) => e.textContent.slice(0, 40)));
      if (cut.length) throw new Error(`cut off: ${cut.join("; ")}`);
      await whole(page);
    });
  }
}
await step("calm motion", { ...phone, reducedMotion: "reduce" }, "/help?view=money", async (page) => {
  await questions(page).first().tap();
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 100).length);
  if (moving) throw new Error(`${moving} things still move`);
});

await browser.close();
process.exit(failed ? 1 : 0);
