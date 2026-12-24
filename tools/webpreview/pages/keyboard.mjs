// SPDX-License-Identifier: MIT
//
// Goes through every page of internal/webui/pages.go with the keyboard alone, 1280 and 360 pixels wide. With Tab it
// has to reach every button, link and field that can be seen, get past the last one, and always show
// where it is. Then it opens the first record with Enter: the focus goes into the drawer, stays there,
// and is back on the record after Escape. It saves nothing, and it does not hear a screen reader.
//
//	scripts/port-look.sh tip --script keyboard.mjs                          on GitHub
//	node tools/webpreview/pages/keyboard.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when it lists something. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const visit = async (page, address) => {
  await page.goto(url + address, { timeout: 120000 });
  await page.waitForSelector("h1", { timeout: 120000 });
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(1200);
};

// mark gives every control that Tab has to reach a number. What arrow keys reach, such as the other
// choices of a group, has tabindex -1, and of radio buttons only the chosen one counts.
const mark = (page) => page.evaluate(() => {
  let n = 0;
  for (const e of document.querySelectorAll("a[href], button, summary, input, select, textarea, [tabindex='0']")) {
    if (e.tabIndex < 0 || e.disabled || e.closest("[inert]") || e.matches("input[type=radio]:not(:checked), input[type=hidden]")) continue;
    const r = e.getBoundingClientRect();
    if (e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && r.width > 1 && r.height > 1) e.dataset.key = ++n;
  }
  return n;
});

// here says what has the focus, and whether that can be seen: a ring or a shadow on it or on what is
// around it, and nothing that lies over all of it.
const here = (page) => page.evaluate(() => {
  const e = document.activeElement;
  if (!e || e === document.body) return null;
  const name = (e.getAttribute("aria-label") || e.innerText || e.labels?.[0]?.innerText || e.name || e.id || "").trim().replace(/\s+/g, " ").slice(0, 50);
  const says = `${e.tagName.toLowerCase()} "${name}"`;
  const marks = (at) => [null, "::before", "::after"].some((part) => {
    const s = getComputedStyle(at, part);
    return (s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0) || (part === null && s.boxShadow !== "none");
  });
  let ring = false;
  for (let at = e, i = 0; at && at !== document.body && i < 4 && !ring; at = at.parentElement, i++) ring = marks(at);
  // A date field has stops of its own, such as the button of its calendar, and the browser marks those
  // where no script can look. The field itself showed its ring at the stop before.
  if (!ring && document.querySelector("[data-ringed]") === e && /^(date|month|week|time|datetime-local)$/.test(e.type)) ring = true;
  document.querySelector("[data-ringed]")?.removeAttribute("data-ringed");
  if (ring) e.dataset.ringed = "";
  const r = e.getBoundingClientRect();
  const spots = [[0.5, 0.5], [0.1, 0.5], [0.9, 0.5], [0.5, 0.1], [0.5, 0.9]].map(([x, y]) => document.elementFromPoint(r.x + r.width * x, r.y + r.height * y));
  const seen = spots.some((hit) => hit && (e.contains(hit) || hit.contains(e) || hit.closest("label")?.control === e));
  const over = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.closest("header, nav, [data-dock], [role=status], [role=toolbar], div");
  const lies = `at ${Math.round(r.x)},${Math.round(r.y)}, ${Math.round(r.width)} by ${Math.round(r.height)}, under ${over ? over.tagName.toLowerCase() + " " + (over.getAttribute("aria-label") ?? over.innerText?.trim().split("\n")[0].slice(0, 30) ?? "") : "nothing: outside of the window"}`;
  return { key: e.dataset.key ?? "", says, ring, seen, lies, dialog: !!e.closest("[role=dialog], [role=alertdialog], [data-toast-width]") };
});

// settled is here, asked again when something is wrong: the page may still be scrolling.
const settled = async (page) => {
  const at = await here(page);
  if (at === null || (at.ring && at.seen)) return at;
  await page.waitForTimeout(500);
  return here(page);
};

const through = async (page, picture) => {
  const wrong = new Set(), reached = new Set(), count = await mark(page);
  let first = null, ended = false;
  for (let i = 0; i < 2 * count + 40 && !ended; i++) {
    await page.keyboard.press("Tab");
    const at = await settled(page);
    if (at === null || (first !== null && at.key !== "" && at.key === first)) { ended = reached.size > 0; continue; }
    first ??= at.key || null;
    reached.add(at.key);
    if ((!at.ring || !at.seen) && wrong.size === 0) await picture();
    if (!at.ring) wrong.add(`nothing shows that the focus is on ${at.says}`);
    if (!at.seen) wrong.add(`the focus is on ${at.says}, which cannot be seen: ${at.lies}`);
  }
  if (!ended) wrong.add(`Tab does not come to the end of the page: ${count} controls, ${reached.size} reached`);
  const missed = await page.evaluate((reached) => [...document.querySelectorAll("[data-key]")].filter((e) => !reached.includes(e.dataset.key) && e.checkVisibility({ visibilityProperty: true }))
    .map((e) => `${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") || e.innerText || e.labels?.[0]?.innerText || e.id).trim().replace(/\s+/g, " ").slice(0, 50)}"`), [...reached]);
  if (missed.length) wrong.add(`Tab passes over ${missed.length}, such as ${missed.slice(0, 3).join(", ")}`);
  return { wrong: [...wrong], count: reached.size };
};

// record opens the first record in a drawer and leaves it again.
const record = async (page, picture) => {
  const link = page.locator('main [data-row] [data-control="title"]:visible').first();
  if (!(await link.count())) return null;
  const before = page.url(), wrong = [];
  await link.focus();
  const opener = await link.evaluate((e) => { e.dataset.opener = "1"; return e.innerText.trim().slice(0, 50); });
  await page.keyboard.press("Enter");
  await page.waitForTimeout(1200);
  const drawer = page.locator("[role=dialog][data-side]:visible");
  const now = new URL(page.url()), elsewhere = now.pathname !== new URL(before).pathname;
  if (!(await drawer.count())) {
    if (page.url() !== before) return { wrong, what: `"${opener}" leads to ${now.pathname}${now.search}` };
    await picture();
    return { wrong: [`Enter on "${opener}" does nothing`] };
  }
  if (!(await here(page))?.dialog) wrong.push(`the focus does not go into the drawer of "${opener}"`);
  for (let i = 0; i < 40; i++) {
    await page.keyboard.press("Tab");
    const at = await settled(page);
    if (at && (!at.dialog || !at.ring)) await picture();
    if (at && !at.dialog) { wrong.push(`Tab leaves the open drawer for ${at.says}`); break; }
    if (at && !at.ring) { wrong.push(`in the drawer nothing shows that the focus is on ${at.says}`); break; }
  }
  await page.keyboard.press("Escape");
  await page.waitForTimeout(900);
  if (await drawer.count()) wrong.push(`Escape leaves the drawer of "${opener}" open`);
  const back = await page.evaluate(() => { const e = document.activeElement; return { same: e?.dataset.opener === "1", says: e === document.body ? "nothing" : (e?.innerText || e?.id || "").trim().slice(0, 50) }; });
  if (elsewhere) { // the drawer is of another page, which has no such link
    if (back.says === "nothing") wrong.push(`after Escape the focus is on nothing, on ${now.pathname}`);
  } else if (!back.same && back.says !== opener) wrong.push(`after Escape the focus is on "${back.says}" and not on "${opener}"`);
  return { wrong, what: `the drawer of "${opener}"${elsewhere ? ` on ${now.pathname}` : ""}` };
};

// Every address, also those that the menu does not have. A page of the household's own needs one.
const pages = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)].map(([, path]) => path.replace("{slug}", "side-hustle"));
pages.push("/debt?view=loans", "/debt?view=credit"); // pages of their own once, and as much work as one
if (pages.length < 32) { failed++; console.log("FAIL", `only ${pages.length - 2} addresses in internal/webui/pages.go`); }

// Four pages at a time, and what they found in the order of the addresses.
const work = [1280, 360].flatMap((width) => pages.map((address) => ({ width, address }))), said = work.map(() => null);
let next = 0;
const worker = async () => {
  for (let i = next++; i < work.length; i = next++) {
    const { width, address } = work[i], wrong = [], did = [];
    const page = await browser.newPage({ viewport: { width, height: width < 600 ? 740 : 900 }, reducedMotion: "reduce" });
    const picture = async (part) => { if (dir) await page.screenshot({ path: join(dir, `${address.replace(/[^a-z0-9]+/gi, "") || "home"}-${width}-${part}.png`) }); };
    try {
      await visit(page, address);
      const tabs = await through(page, () => picture("tab"));
      wrong.push(...tabs.wrong);
      did.push(`${tabs.count} stops`);
      await visit(page, address);
      const opened = await record(page, () => picture("record"));
      if (opened) wrong.push(...opened.wrong);
      did.push(opened ? opened.what ?? "" : "no record to open");
    } catch (e) { wrong.push(String(e).split("\n")[0]); }
    failed += wrong.length;
    said[i] = [`${wrong.length ? "FAIL" : "ok  "} ${address} at ${width} (${did.filter(Boolean).join(", ")})`, ...wrong.map((each) => `       ${each.replace(/\s+/g, " ")}`)].join("\n");
    await page.close();
  }
};
await Promise.all([1, 2, 3, 4].map(worker));
console.log(said.join("\n"));
await browser.close();
process.exit(failed ? 1 : 0);
