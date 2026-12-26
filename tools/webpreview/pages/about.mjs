// SPDX-License-Identifier: MIT
//
// Reads About like a finger on a phone and like a keyboard: the links, the license, the old address of
// the privacy page, a phone on its side, letters of twice the size and calm motion.
//
//	scripts/port-look.sh tip --script about.mjs                          on GitHub
//	node tools/webpreview/pages/about.mjs <url> [folder for pictures]    on a preview that runs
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
    await page.locator("main h2").first().waitFor({ timeout: 60000 });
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
const answer = (page) => page.locator("[data-answer]").first().innerText();
const lead = (page) => page.locator("[data-answer] p").first();

// short is the answer as the design language wants it: at most three lines, with at most one figure.
const short = async (page) => {
  const { lines, figures } = await lead(page).evaluate((e) => ({
    lines: Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)), figures: e.querySelectorAll("strong").length,
  }));
  if (lines > 3 || figures > 1) throw new Error(`the answer has ${lines} lines and ${figures} figures`);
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
      const far = (dx, dy) => { let n = 0; while (n < 44 && mine(x + dx * (n + 1), y + dy * (n + 1))) n++; return n; };
      const width = far(-1, 0) + far(1, 0) + 1, height = far(0, -1) + far(0, 1) + 1;
      if (width < 43 || height < 43) out.push(`${/\p{L}/u.test(e.textContent) ? "" : "icon "}${(e.ariaLabel || e.textContent || e.name || e.type).trim().slice(0, 40)} ${width}x${height}`);
    }
    return out;
  });
  judge("smaller than 44 pixels", small);
};
// whole finds what large letters break: words torn apart where nothing divides them with a hyphen, a chosen option outside of its
// strip, and headings, links and buttons that lie on each other.
const whole = async (page, inside = "main") => {
  const found = await page.locator(inside).first().evaluate((root) => {
    const out = [], seen = (e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true });
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const e = node.parentElement;
      if (!seen(e) || e.getBoundingClientRect().width < 2 || getComputedStyle(e).hyphens === "auto") continue;
      for (const { 0: word, index } of node.data.matchAll(/(?<![\p{L}\p{N}])[\p{L}\p{N}]{2,14}(?![\p{L}\p{N}])/gu)) {
        const range = document.createRange();
        range.setStart(node, index);
        range.setEnd(node, index + word.length);
        const tops = [...range.getClientRects()].filter((r) => r.width > 1).map((r) => r.top);
        if (Math.max(...tops) - Math.min(...tops) > 8) out.push(`torn ${e.closest("[role=grid], table") ? "calendar " : ""}${word}`);
      }
    }
    for (const e of root.querySelectorAll("[aria-pressed=true], [aria-selected=true][role=tab]")) {
      let strip = e.parentElement;
      while (strip && strip !== root && strip.scrollWidth <= strip.clientWidth + 1) strip = strip.parentElement;
      if (!strip || strip === root) continue;
      const at = e.getBoundingClientRect(), box = strip.getBoundingClientRect();
      if (at.left < box.left - 4 || at.right > box.right + 4) out.push(`cut off ${(e.ariaLabel || e.textContent || e.labels?.[0]?.textContent || "").trim()}`);
    }
    // The lines of a text, because the last one often leaves room for a button beside it.
    const lines = (e) => {
      if (e.matches("button") || !e.textContent.trim()) return [e.getBoundingClientRect()];
      const range = document.createRange();
      range.selectNodeContents(e);
      return [...range.getClientRects()];
    };
    const things = [...root.querySelectorAll("h1, h2, h3, a[href], button")].filter(seen);
    for (const [i, a] of things.entries()) for (const b of things.slice(i + 1)) {
      if (a.contains(b) || b.contains(a)) continue;
      if (lines(a).some((p) => lines(b).some((q) => Math.min(p.right, q.right) - Math.max(p.left, q.left) > 4 && Math.min(p.bottom, q.bottom) - Math.max(p.top, q.top) > 4))) {
        out.push(`"${a.textContent.trim().slice(0, 24)}" under "${(b.ariaLabel || b.textContent).trim().slice(0, 24)}"`);
      }
    }
    return out;
  });
  judge("broken by large letters", found);
};
const twice = (page) => page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
const license = (page) => page.locator("summary", { hasText: "Read the license" });

await step("answer and text", phone, "/about", async (page) => {
  await short(page);
  await fits(page);
  if (!(await answer(page)).includes("this device")) throw new Error(`the answer is "${await answer(page)}"`);
  if ((await page.locator("main h2").first().innerText()) !== "Privacy and your data") throw new Error("privacy does not come first");
});
await step("a finger reaches everything", phone, "/about", (page) => reachable(page, "main"));
await step("the old address", phone, "/privacy", async (page) => {
  await page.getByRole("heading", { level: 1, name: "About" }).waitFor({ timeout: 5000 });
  if (new URL(page.url()).pathname !== "/about") console.log("     known: the address stays the old one (GoWebFrameWerks#225)");
});
await step("license with a finger", phone, "/about", async (page) => {
  await license(page).scrollIntoViewIfNeeded();
  await license(page).tap();
  await page.getByText("Permission is hereby granted").waitFor({ timeout: 5000 });
  await fits(page);
});
await step("license and links with the keyboard", desk, "/about", async (page) => {
  await page.locator("main h1").focus();
  const seen = [];
  for (let i = 0; i < 12 && !seen.at(-1)?.includes("license"); i++) {
    await page.keyboard.press("Tab");
    seen.push(await page.evaluate(() => document.activeElement.textContent.trim()));
  }
  for (const name of ["Back up your data", "Set up or turn off sync", "Add or remove your key", "See the full changelog", "Source on GitHub", "Read the license"]) {
    if (!seen.some((text) => text.includes(name))) throw new Error(`Tab does not lead to "${name}", only to ${seen.join(", ")}`);
  }
  await page.keyboard.press("Enter");
  await page.getByText("Permission is hereby granted").waitFor({ timeout: 5000 });
});
await step("a link leads to its settings", phone, "/about", async (page) => {
  await page.getByRole("link", { name: "Back up your data" }).tap();
  await until("the settings", async () => page.url().endsWith("/settings?view=data"));
});
await step("a phone on its side", { ...phone, viewport: { width: 740, height: 360 } }, "/about", fits);
for (const width of [320, 360]) {
  await step(`letters of twice the size ${width}`, { ...phone, viewport: { width, height: 740 } }, "/about", async (page) => {
    await license(page).tap();
    await twice(page);
    await page.waitForTimeout(800);
    await fits(page);
    await whole(page);
  });
}
await step("calm motion", { ...phone, reducedMotion: "reduce" }, "/about", async (page) => {
  await license(page).tap();
  const moving = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 100).length);
  if (moving) throw new Error(`${moving} things still move`);
});

await browser.close();
process.exit(failed ? 1 : 0);
