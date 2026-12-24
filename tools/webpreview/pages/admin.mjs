// SPDX-License-Identifier: MIT
//
// Looks at Server admin with the made-up server of previews: all right, slow, silent, failing and
// refusing, with 200 users and with none, on a phone, a tablet and a desk, with letters of twice the
// size. That server answers inside the page; a request that leaves the page's own address is a failure.
//
//	scripts/port-look.sh tip --script admin.mjs                          on GitHub
//	node tools/webpreview/pages/admin.mjs <url> [folder for pictures]    on a preview that runs
//
// How the server is stands in the address, /admin?server=silent, and in data-server on the document.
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
const tablet = { viewport: { width: 768, height: 1024 }, hasTouch: true };
const desk = { viewport: { width: 1280, height: 900 } };
const dark = (options) => ({ ...options, colorScheme: "dark" });
let failed = 0;

// becomes changes how the server is, from its next answer on.
const becomes = (page, mood) => page.evaluate((now) => { document.documentElement.dataset.server = now; }, mood);

// step opens the page in a new window with a server that is so, or without one. It throws what is wrong.
const step = async (name, options, mood, does) => {
  const context = await browser.newContext(options);
  const page = await context.newPage();
  const errors = [];
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("request", (r) => {
    const at = new URL(r.url());
    if (at.protocol.startsWith("http") && at.origin !== new URL(url).origin || at.pathname.startsWith("/v1/")) errors.push(`a request to ${r.url()}`);
  });
  try {
    await page.goto(`${url}/admin${mood ? `?server=${mood}` : ""}`, { timeout: 120000 });
    await page.getByRole("heading", { level: 1 }).waitFor({ timeout: 120000 });
    if (mood) await shows(page, "This server and its users are made up.");
    else await absent(page, "Example data");
    await does(page);
    if (errors.length) throw new Error(errors[0]);
    console.log("ok  ", name);
  } catch (e) {
    failed++;
    console.log("FAIL", name, String(e.message).split("\n").slice(0, 3).join(" "));
  }
  if (dir) await page.screenshot({ path: join(dir, `${name.replaceAll(" ", "-")}.png`), fullPage: true });
  await context.close();
};

const shows = (page, text) => page.locator("main").getByText(text).first().waitFor({ timeout: 15000 });
const absent = async (page, ...texts) => {
  const said = await page.locator("main").innerText();
  for (const text of texts) if (said.includes(text)) throw new Error(`"${text}" is there`);
};
const again = (page) => page.getByRole("button", { name: "Check again" }).click();
const ready = async (page) => { await shows(page, "maya@example.com"); await page.waitForTimeout(800); };

// short is the answer as the design language wants it: at most three lines, with at most one figure.
const short = async (page) => {
  const { lines, figures } = await page.locator("[data-answer] p").first().evaluate((e) => ({
    lines: Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)), figures: e.querySelectorAll("strong").length,
  }));
  if (lines > 3 || figures > 1) throw new Error(`the answer has ${lines} lines and ${figures} figures`);
};

// fits checks that nothing is wider than the window or cut off, and that axe finds nothing.
const fits = async (page) => {
  const { wide, cut } = await page.evaluate(() => ({
    wide: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    cut: [...document.querySelectorAll("main *")].filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflowX !== "visible"
      && e.clientWidth > 1 && e.textContent.trim() && !e.matches("input")).map((e) => e.textContent.trim().slice(0, 40)),
  }));
  if (wide > 0) throw new Error(`the page is ${wide} pixels wider than the window`);
  if (cut.length) throw new Error(`cut off: ${cut[0]}`);
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document.querySelector("main")));
  if (violations.length) throw new Error(`axe: ${violations[0].id}, ${violations[0].nodes[0].html.slice(0, 200)}`);
};

// reachable finds what a finger cannot hit well. It asks the window what lies under each point, because
// a control may reach further than it looks.
const reachable = async (page) => {
  const small = await page.locator("main").evaluate(async (root) => {
    const out = [];
    for (const e of root.querySelectorAll("a[href], button, input, summary")) {
      if (e.closest("[inert]") || e.disabled || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      e.scrollIntoView({ block: "center" });
      await new Promise((done) => requestAnimationFrame(done));
      const box = e.getBoundingClientRect(), x = box.x + box.width / 2, y = box.y + box.height / 2;
      if (box.width < 2 || box.height < 2) continue;
      const mine = (px, py) => { const at = document.elementFromPoint(px, py); return !!at && (e.contains(at) || [...(e.labels ?? [])].some((label) => label.contains(at))); };
      if (!mine(x, y)) continue;
      const far = (dx, dy) => { let n = 0; while (n < 24 && mine(x + dx * (n + 1), y + dy * (n + 1))) n++; return n; };
      const width = far(-1, 0) + far(1, 0) + 1, height = far(0, -1) + far(0, 1) + 1;
      if (width < 43 || height < 43) out.push(`${(e.ariaLabel || e.textContent || e.name || e.type).trim().slice(0, 40)} ${width}x${height}`);
    }
    return out;
  });
  if (small.length) throw new Error(`${small.length} smaller than 44 pixels: ${small.slice(0, 6).join("; ")}`);
};

const whole = async (page) => {
  await shows(page, "2 devices are waiting for access.");
  await shows(page, "Your server is running and has 64 users.");
  await shows(page, "Device without a name");
  await ready(page);
  await short(page);
  await fits(page);
};
for (const [size, options] of Object.entries({ phone, tablet, desk })) {
  await step(`all right ${size}`, options, "example", whole);
  await step(`all right ${size} dark`, dark(options), "example", whole);
}
await step("a finger reaches everything", phone, "example", async (page) => { await ready(page); await reachable(page); });
await step("a finger reaches everything on a tablet", tablet, "example", async (page) => { await ready(page); await reachable(page); });
for (const width of [320, 360]) {
  await step(`letters of twice the size ${width}`, { ...phone, viewport: { width, height: 740 } }, "example", async (page) => {
    await ready(page);
    await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
    await page.waitForTimeout(800);
    await fits(page);
  });
}
await step("a phone on its side", { ...phone, viewport: { width: 740, height: 360 } }, "example", async (page) => { await ready(page); await fits(page); });

await step("slow", phone, "slow", async (page) => {
  await page.waitForTimeout(1500);
  await absent(page, "Your server", "waiting for access", "Search users");
  if (dir) await page.screenshot({ path: join(dir, "slow-first.png"), fullPage: true });
  await ready(page);
  await again(page);
  await shows(page, "Checking");
  await shows(page, "maya@example.com");
  await becomes(page, "example");
  await page.getByRole("button", { name: "Check again" }).waitFor({ timeout: 15000 });
});
await step("silent from the start", phone, "silent", async (page) => {
  await shows(page, "Your server does not answer.");
  await shows(page, "Check that it is running and that you are online.");
  await absent(page, "Last answer", "Stored files", "Search users");
  await short(page);
  await fits(page);
  await reachable(page);
  if (dir) await page.screenshot({ path: join(dir, "silent.png"), fullPage: true });
  await becomes(page, "example");
  await page.getByRole("button", { name: "Try again" }).click();
  await ready(page);
});
for (const [size, options] of Object.entries({ phone, desk, dark: dark(phone) })) {
  await step(`silent later ${size}`, options, "example", async (page) => {
    await ready(page);
    await becomes(page, "silent");
    await again(page);
    await shows(page, "Your server does not answer.");
    await shows(page, "Last answer:");
    await shows(page, "maya@example.com");
    await page.waitForTimeout(800);
    await fits(page);
  });
}
await step("an error of the server", phone, "error", async (page) => {
  await shows(page, "Something is wrong with your server.");
  await shows(page, "(500)");
  await fits(page);
});
for (const [mood, title] of [["signedout", "Sign in to see your server"], ["refused", "Only for the owner of the server"], ["unsupported", "This server has no admin page"]]) {
  await step(`refused ${mood}`, phone, mood, async (page) => {
    await shows(page, title);
    await absent(page, "Stored files", "Open the console", "Search users");
    await fits(page);
    await reachable(page);
  });
}
await step("access is taken away", phone, "example", async (page) => {
  await ready(page);
  await becomes(page, "refused");
  await again(page);
  await shows(page, "Only for the owner of the server");
  await absent(page, "maya@example.com", "Stored files", "2 devices");
});
await step("no server", phone, null, async (page) => {
  await shows(page, "This app has no server");
  await fits(page);
  await reachable(page);
  await page.locator("main").getByRole("link", { name: "Connect a server" }).tap();
  await page.waitForURL((at) => at.pathname === "/settings" && at.searchParams.get("view") === "cloud", { timeout: 15000 });
});

await step("200 users", phone, "many", async (page) => {
  await shows(page, "Your server is running, and nobody is waiting for access.");
  await ready(page);
  for (const last of ["user99", "user149", "user199"]) {
    await page.getByRole("button", { name: "Show more users" }).click();
    await page.locator("main").getByText(last, { exact: true }).waitFor({ timeout: 15000 });
  }
  if (await page.getByRole("button", { name: "Show more users" }).count()) throw new Error("the button stays although all are there");
  await fits(page);
});
await step("search with the keyboard", desk, "many", async (page) => {
  await ready(page);
  await page.keyboard.press("/");
  await page.keyboard.type("user199");
  await page.locator("main").getByText("maya@example.com").waitFor({ state: "detached", timeout: 15000 });
  await shows(page, "user199");
  if (new URL(page.url()).searchParams.get("q") !== "user199") throw new Error(`the address is ${page.url()}`);
  await page.keyboard.type("x");
  await shows(page, "No user matches");
  await page.getByRole("button", { name: "Clear search" }).last().click();
  await ready(page);
});
await step("no users", phone, "empty", async (page) => {
  await shows(page, "It has no users yet.");
  await absent(page, "Stored files", "AI requests", "Subscriptions", "Search users");
  await fits(page);
});
await step("calm motion", { ...phone, reducedMotion: "reduce" }, "example", async (page) => {
  await ready(page);
  await again(page);
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 100).length);
  if (moving) throw new Error(`${moving} things still move`);
});

await browser.close();
process.exit(failed ? 1 : 0);
