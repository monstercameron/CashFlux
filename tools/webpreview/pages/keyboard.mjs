// SPDX-License-Identifier: MIT
//
// Goes through every page of internal/webui/pages.go with the keyboard alone, 1280 and 360 pixels wide,
// with text at 100 % and at 200 %, with Tab forwards and Shift+Tab backwards. It has to reach every
// button, link and field that can be seen, get past the last one, show a ring, and never hide the
// focused control under the sticky header or another sticky bar. Then it opens the first record with
// Enter: the focus goes into the drawer, stays there, and is back on the record after Escape.
// It saves nothing, and it does not hear a screen reader.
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

const [url = "http://localhost:8090", dir, onlyArg] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const modes = [
  { name: "1280-100", width: 1280, height: 900, scale: 1 },
  { name: "1280-200", width: 1280, height: 900, scale: 2 },
  { name: "360-100", width: 360, height: 740, scale: 1 },
  { name: "360-200", width: 360, height: 740, scale: 2 },
];

const visit = async (page, address) => {
  await page.goto(url + address, { timeout: 120000 });
  await page.waitForSelector("h1", { timeout: 120000 });
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(1000);
};

const applyMode = async (page, mode) => {
  await page.setViewportSize({ width: mode.width, height: mode.height });
  await page.evaluate((scale) => {
    let style = document.getElementById("keyboard-scale");
    if (scale === 2) {
      if (!style) {
        style = document.createElement("style");
        style.id = "keyboard-scale";
        style.textContent = "html { font-size: 200% !important }";
        document.head.appendChild(style);
      }
    } else {
      style?.remove();
    }
  }, mode.scale);
  // Give ResizeObserver time to update --bar-height after a viewport or font-size change.
  await page.waitForFunction(() => {
    const hdr = document.querySelector('header[data-sticky="true"]');
    if (!hdr) return true;
    return (parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0) >= hdr.getBoundingClientRect().bottom - 1;
  }, null, { timeout: 2000 }).catch(() => {});
  await page.waitForTimeout(300);
};

// chrome checks that the root keeps enough room for the sticky header and that a sticky side menu
// stays below it.
const chrome = (page) => page.evaluate(() => {
  const wrong = [];
  const hdr = document.querySelector('header[data-sticky="true"]');
  if (hdr) {
    const hr = hdr.getBoundingClientRect();
    const padTop = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
    if (padTop < hr.bottom - 1) {
      wrong.push(`scroll-padding-top (${Math.round(padTop)} px) is smaller than the sticky header (${Math.round(hr.bottom)} px)`);
    }
    const rail = document.querySelector('[data-rail][data-column="true"]');
    if (rail && rail.checkVisibility({ visibilityProperty: true })) {
      const rr = rail.getBoundingClientRect();
      if (rr.top < hr.bottom - 1) {
        wrong.push(`the side menu starts at ${Math.round(rr.top)} px, under the sticky header ending at ${Math.round(hr.bottom)} px`);
      }
    }
  }
  return wrong;
});

// mark gives every control that Tab has to reach a number. What arrow keys reach, such as the other
// choices of a group, has tabindex -1, and of radio buttons only the chosen one counts.
const mark = (page) => page.evaluate(() => {
  for (const old of document.querySelectorAll("[data-key]")) old.removeAttribute("data-key");
  let n = 0;
  for (const e of document.querySelectorAll("a[href], button, summary, input, select, textarea, [tabindex='0']")) {
    if (e.tabIndex < 0 || e.disabled || e.closest("[inert]") || e.matches("input[type=radio]:not(:checked), input[type=hidden]")) continue;
    const r = e.getBoundingClientRect();
    if (e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && r.width > 1 && r.height > 1) e.dataset.key = ++n;
  }
  return n;
});

// here says what has the focus, and whether that can be seen: a ring or a shadow on it or on what is
// around it, and nothing sticky (header, menu search/footer, table heading, dock, bottom bar) lying
// over it. For controls that fit in the window, top/middle/bottom points are sampled to catch even
// partial overlap under the header or another sticky bar.
const here = (page) => page.evaluate(() => {
  const e = document.activeElement;
  if (!e || e === document.body || e === document.documentElement) return null;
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
  const isMine = (hit) => !!hit && (e.contains(hit) || hit.contains(e) || hit.closest("label")?.control === e);
  // Of a panel that is taller than the window only the part in the window can be seen, and it has to be its beginning.
  const tall = r.height > innerHeight;
  const spots = tall ? [r.top > 0 ? document.elementFromPoint(r.x + r.width / 2, r.top + 4) : null]
    : [[0.5, 0.5], [0.1, 0.5], [0.9, 0.5], [0.5, 0.1], [0.5, 0.9]].map(([x, y]) => document.elementFromPoint(r.x + r.width * x, r.y + r.height * y));
  const seen = spots.some(isMine);

  const inHeader = !!e.closest('header[data-sticky="true"]') || (e.tagName === "H1" && getComputedStyle(e).position === "fixed");
  const dialog = !!e.closest("[role=dialog], [role=alertdialog], [data-toast-width]");
  const describe = (hit) => {
    const over = hit?.closest("header, thead, nav, [data-dock], [data-menu-top], [data-menu-foot], [role=status], [role=toolbar], div");
    return over ? `${over.tagName.toLowerCase()} "${(over.getAttribute("aria-label") ?? over.innerText?.trim().split("\n")[0].slice(0, 30) ?? "").trim()}"` : "nothing: outside of the window";
  };

  let covered = "";
  const hdr = document.querySelector('header[data-sticky="true"]');
  const hr = hdr?.getBoundingClientRect();
  // The bar with the pages at the bottom of a phone takes room as well: a picture that is taller than what is left
  // cannot be seen whole.
  const bars = [...document.querySelectorAll("nav")].filter((n) => getComputedStyle(n).position === "fixed" && n.getBoundingClientRect().bottom >= innerHeight - 1 && n.getBoundingClientRect().width > innerWidth / 2);
  const foot = Math.min(innerHeight, ...bars.map((n) => n.getBoundingClientRect().top));
  const fitsWindow = r.height < foot - (hr?.bottom ?? 0);
  if (!inHeader && !dialog && fitsWindow) {
    const ix = Math.min(2, r.width / 4);
    const iy = Math.min(2, r.height / 4);
    const checkPts = [
      [r.left + r.width * 0.5, r.top + iy],
      [r.left + r.width * 0.5, r.top + r.height * 0.5],
      [r.left + r.width * 0.5, r.bottom - iy],
      [r.left + ix, r.top + r.height * 0.5],
      [r.right - ix, r.top + r.height * 0.5],
    ];
    for (const [x, y] of checkPts) {
      if (x < 0 || x >= innerWidth || y < 0 || y >= innerHeight) continue;
      const hit = document.elementFromPoint(x, y);
      if (!hit || isMine(hit)) continue;
      let sticky = false;
      for (let el = hit; el && el !== document.body; el = el.parentElement) {
        if (el.contains(e)) { sticky = false; break; }
        const pos = getComputedStyle(el).position;
        if (pos === "sticky" || pos === "fixed") { sticky = true; break; }
      }
      if (sticky) {
        covered = `at ${Math.round(r.x)},${Math.round(r.y)}, ${Math.round(r.width)} by ${Math.round(r.height)}, under ${describe(hit)}`;
        break;
      }
    }
  }
  const lies = covered || `at ${Math.round(r.x)},${Math.round(r.y)}, ${Math.round(r.width)} by ${Math.round(r.height)}, under ${describe(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2))}`;
  return { key: e.dataset.key ?? "", says, ring, seen, covered: !!covered, lies, dialog };
});

// settled is here, asked again when something is wrong: the page may still be scrolling.
const settled = async (page) => {
  const at = await here(page);
  if (at === null || (at.ring && at.seen && !at.covered)) return at;
  await page.waitForTimeout(500);
  return here(page);
};

// through presses Tab (dir="fwd") or Shift+Tab (dir="bwd") across the whole page.
const through = async (page, dir, picture) => {
  const key = dir === "fwd" ? "Tab" : "Shift+Tab";
  const label = dir === "fwd" ? "Tab" : "Shift+Tab";
  const wrong = new Set(), reached = new Set(), count = await mark(page);
  if (dir === "fwd") {
    await page.evaluate(() => {
      window.scrollTo(0, 0);
      document.querySelector("[data-key]")?.focus();
    });
  } else {
    await page.evaluate(() => {
      window.scrollTo(0, document.documentElement.scrollHeight);
      const all = [...document.querySelectorAll("[data-key]")];
      all[all.length - 1]?.focus();
    });
  }
  const start = await settled(page);
  let first = null, ended = false;
  if (start) {
    first = start.key || null;
    reached.add(start.key);
  }
  for (let i = 0; i < 2 * count + 40 && !ended; i++) {
    await page.keyboard.press(key);
    const at = await settled(page);
    if (at === null || (first !== null && at.key !== "" && at.key === first)) {
      if (at) {
        if (!at.ring) wrong.add(`${label}: nothing shows that the focus is on ${at.says}`);
        if (!at.seen || at.covered) wrong.add(`${label}: the focus is on ${at.says}, which cannot be seen: ${at.lies}`);
      }
      ended = reached.size > 0;
      continue;
    }
    first ??= at.key || null;
    reached.add(at.key);
    if ((!at.ring || !at.seen || at.covered) && wrong.size === 0) await picture();
    if (!at.ring) wrong.add(`${label}: nothing shows that the focus is on ${at.says}`);
    if (!at.seen || at.covered) wrong.add(`${label}: the focus is on ${at.says}, which cannot be seen: ${at.lies}`);
  }
  if (!ended) wrong.add(`${label} does not come to the end of the page: ${count} controls, ${reached.size} reached`);
  if (dir === "fwd") {
    const missed = await page.evaluate((reached) => [...document.querySelectorAll("[data-key]")].filter((e) => !reached.includes(e.dataset.key) && e.checkVisibility({ visibilityProperty: true }))
      .map((e) => `${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") || e.innerText || e.labels?.[0]?.innerText || e.id).trim().replace(/\s+/g, " ").slice(0, 50)}"`), [...reached]);
    if (missed.length) wrong.add(`Tab passes over ${missed.length}, such as ${missed.slice(0, 3).join(", ")}`);
  }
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
  const after = new URL(page.url()), left = elsewhere || after.pathname !== new URL(before).pathname;
  const back = await page.evaluate(() => {
    const e = document.activeElement;
    const key = new URLSearchParams(location.search).get("open");
    return {
      same: e?.dataset.opener === "1",
      tag: e?.tagName ?? "",
      says: e === document.body ? "nothing" : (e?.innerText || e?.id || "").trim().slice(0, 50),
      key,
    };
  });
  if (left) { // the drawer is of another page: focus must land on the record if it is on the page, never on nothing
    const hasMatch = await page.evaluate((op) => [...document.querySelectorAll('[data-control="title"]')].some((e) => e.innerText.trim().slice(0, 50) === op), opener);
    if (back.says === "nothing") wrong.push(`after Escape the focus is on nothing, on ${after.pathname}`);
    else if (hasMatch && back.tag === "MAIN") wrong.push(`after Escape the focus is on MAIN instead of "${opener}", on ${after.pathname}`);
  } else if (!back.same && back.says !== opener) wrong.push(`after Escape the focus is on "${back.says}" and not on "${opener}"`);
  return { wrong, what: `the drawer of "${opener}"${left ? ` on ${after.pathname}` : ""}` };
};

// Every address, also those that the menu does not have. A page of the household's own needs one.
let pages = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)].map(([, path]) => path.replace("{slug}", "side-hustle"));
pages.push("/debt?view=loans", "/debt?view=credit"); // pages of their own once, and as much work as one
if (pages.length < 32) { failed++; console.log("FAIL", `only ${pages.length - 2} addresses in internal/webui/pages.go`); }
if (onlyArg) {
  const want = new Set(onlyArg.split(",").map((p) => p.trim()).filter(Boolean));
  pages = pages.filter((p) => want.has(p));
}

// Two workers sharing one context so WebAssembly compiles once.
const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
const said = pages.map(() => null);
let next = 0;
const worker = async () => {
  const page = await context.newPage();
  for (let i = next++; i < pages.length; i = next++) {
    const address = pages[i], wrong = [], did = [];
    const picture = async (part) => { if (dir) await page.screenshot({ path: join(dir, `${address.replace(/[^a-z0-9]+/gi, "") || "home"}-${part}.png`) }); };
    try {
      await visit(page, address);
      for (const mode of modes) {
        await applyMode(page, mode);
        for (const msg of await chrome(page)) wrong.push(`[${mode.name}] ${msg}`);
        const fwd = await through(page, "fwd", () => picture(`${mode.name}-tab`));
        const bwd = await through(page, "bwd", () => picture(`${mode.name}-shifttab`));
        for (const msg of fwd.wrong) wrong.push(`[${mode.name}] ${msg}`);
        for (const msg of bwd.wrong) wrong.push(`[${mode.name}] ${msg}`);
        did.push(`${mode.name}:${fwd.count}/${bwd.count}`);
      }
      await applyMode(page, modes[0]);
      await visit(page, address);
      const opened = await record(page, () => picture("record"));
      if (opened) wrong.push(...opened.wrong);
      if (opened?.what) did.push(opened.what);
    } catch (e) { wrong.push(String(e).split("\n")[0]); }
    failed += wrong.length;
    said[i] = [`${wrong.length ? "FAIL" : "ok  "} ${address} (${did.filter(Boolean).join(", ")})`, ...wrong.map((each) => `       ${each.replace(/\s+/g, " ")}`)].join("\n");
  }
  await page.close();
};
await Promise.all([1, 2].map(worker));
console.log(said.join("\n"));

// A drawer reached directly via ?open=<id> (as from another page) must return focus to that row on Escape (R7-specialist-6-4).
if (!onlyArg || pages.includes("/accounts")) {
  const page = await context.newPage();
  const wrong = [];
  try {
    await visit(page, "/accounts");
    const first = await page.evaluate(() => {
      const title = document.querySelector('main [data-row] [data-control="title"]');
      const row = title?.closest("[data-row]"); // the parts of the page have a data-row too, which says "false"
      return row && title ? { id: row.dataset.row, title: title.innerText.trim().slice(0, 50) } : null;
    });
    if (first) {
      await visit(page, `/accounts?open=${encodeURIComponent(first.id)}`);
      await page.keyboard.press("Escape");
      await page.waitForFunction((id) => document.activeElement?.closest("[data-row]")?.dataset.row === id, first.id, { timeout: 5000 }).catch(() => {});
      const back = await page.evaluate(() => {
        const e = document.activeElement;
        return {
          row: e?.closest("[data-row]")?.dataset.row ?? "",
          says: e === document.body ? "nothing" : (e?.innerText || e?.id || "").trim().slice(0, 50),
        };
      });
      if (back.row !== first.id) {
        wrong.push(`after Escape on /accounts?open=${first.id}, focus landed on "${back.says}" (row "${back.row}"), want "${first.title}" (row "${first.id}")`);
      }
    }
  } catch (e) { wrong.push(String(e).split("\n")[0]); }
  failed += wrong.length;
  console.log(`${wrong.length ? "FAIL" : "ok  "} /accounts?open=<id> returns focus to row on Escape`);
  for (const msg of wrong) console.log(`       ${msg}`);
  await page.close();
}

// A press that takes its own button along leaves the focus on something, and in the drawer when that was open.
for (const [address, name, inDrawer] of [["/recurring", /^Mark as paid/, false], ["/accounts?open=confirm", /is still right$/, true], ["/debt?view=loans", /^See the first one/, false]]) {
  if (onlyArg && !pages.includes(address.split("?open")[0])) continue;
  const page = await context.newPage();
  let wrong = "";
  try {
    await visit(page, address);
    const button = page.locator(inDrawer ? "[role=dialog]" : "main").getByRole("button", { name }).first();
    await button.focus();
    await button.evaluate((e) => { window.pressed = e; });
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => !window.pressed.isConnected, null, { timeout: 20000 });
    await page.waitForFunction((inDrawer) => {
      const e = document.activeElement;
      return e && e !== document.body && (!inDrawer || e.closest("[role=dialog]"));
    }, inDrawer, { timeout: 5000 }).catch(() => { wrong = "the focus is on nothing after the button was pressed and went"; });
  } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(`${wrong ? "FAIL" : "ok  "} ${address}, ${name.source}${wrong ? `: ${wrong}` : ""}`);
  await page.close();
}

await context.close();
await browser.close();
process.exit(failed ? 1 : 0);
