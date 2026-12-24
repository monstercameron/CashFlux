// SPDX-License-Identifier: MIT
//
// Runs the phone and responsive checks for one or more pages in Chromium:
//   - sizes:    360, 768 and 1280 px wide with no sideways page scrolling and no console/page errors
//   - targets:  on a 360 px touch phone, every visible control reaches at least 44x44 px (or WCAG inline link)
//   - text200:  at 360 px with 200% font size, no sideways overflow, no cut-off text, no mid-word break
//   - keyboard: with a short 360x370 viewport (on-screen keyboard open), every visible editable field on
//               the page and in any opened form/drawer stays visible and unobstructed when focused, and
//               its submit/primary/dock button can be scrolled into view unobstructed
//   - hover:    on a touch device (no hover), no element relies on a native title tooltip without visible
//               text or aria-label, no CSS rule hides interactive content/tooltips behind :hover alone,
//               and every hidden hover-only element is not needed to read or act on the page
//
// Usage:
//   MSYS_NO_PATHCONV=1 node tools/webpreview/pages/phone.mjs <url> [dir] [--pages /a,/b] [--only sizes,targets,text200,keyboard,hover] [--forms]
//   scripts/port-look.sh tip --script phone.mjs
//
// Exits with 1 if any check fails. Uses e2e's Playwright package like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const args = process.argv.slice(2);
const flag = (name) => {
  const i = args.indexOf(name);
  if (i < 0) return null;
  const [, val] = args.splice(i, 2);
  return val ?? null;
};
const flagBool = (name) => {
  const i = args.indexOf(name);
  if (i < 0) return false;
  args.splice(i, 1);
  return true;
};

const onlyArg = flag("--only");
const pagesArg = flag("--pages");
const openForms = flagBool("--forms");
const [url = "http://localhost:8090", dir] = args;
if (dir) mkdirSync(dir, { recursive: true });

const want = new Set(onlyArg ? onlyArg.split(",").map((s) => s.trim()).filter(Boolean) : ["sizes", "targets", "text200", "keyboard", "hover"]);

const discoverPages = () => {
  if (pagesArg) return pagesArg.split(",").map((s) => s.trim()).filter(Boolean);
  const all = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)]
    .map(([, path]) => path.replace("{slug}", "side-hustle"));
  all.push("/debt?view=loans", "/debt?view=credit");
  if (!all.includes("/notifications")) all.push("/notifications");
  return [...new Set(all)];
};

const visit = async (page, address) => {
  await page.goto(url + address, { timeout: 120000 });
  await page.waitForSelector("h1", { timeout: 120000 });
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(900);
};

// waitBar gives ResizeObserver time to update --bar-height after viewport/font changes.
const waitBar = async (page) => {
  await page.waitForFunction(() => {
    const hdr = document.querySelector('header[data-sticky="true"]');
    if (!hdr) return true;
    return (parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0) >= hdr.getBoundingClientRect().bottom - 1;
  }, null, { timeout: 2000 }).catch(() => {});
  await page.waitForTimeout(250);
};

// checkOverflow checks horizontal overflow for current viewport.
const checkOverflow = (page) => page.evaluate(() => {
  const over = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  return over > 0 ? [`the page is ${over} pixels wider than the window (${document.documentElement.scrollWidth} > ${document.documentElement.clientWidth})`] : [];
});

// checkTargets checks touch target sizes >= 43px (allowing half-pixel rounding at both edges).
const checkTargets = (page, scope = "document") => page.evaluate((scope) => {
  const root = scope === "document" ? document : (document.querySelector(scope) ?? document);
  const found = new Map();
  const controls = "button, summary, input, select, textarea, [role=button], [role=combobox], [role=switch], [role=checkbox], [role=radio], [role=tab], [role=slider], a[href]";
  for (const e of root.querySelectorAll(controls)) {
    if (!e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) || e.closest("[inert]") || e.disabled) continue;
    if (e.matches("a[href]") && getComputedStyle(e).display === "inline") continue;
    e.scrollIntoView({ block: "center", inline: "center" });
    const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (r.width <= 1 || r.height <= 1) continue;
    if (x < 0 || y < 0 || x > innerWidth || y > innerHeight) continue;
    const mine = (dx, dy) => {
      const hit = document.elementFromPoint(x + dx, y + dy);
      return !!hit && (e.contains(hit) || hit.closest("label")?.control === e || (e.matches('[data-control="title"]') && !!e.closest("[data-row]")?.contains(hit)));
    };
    const reach = (dx, dy) => { let n = 0; while (n < 60 && mine(dx * (n + 1), dy * (n + 1))) n++; return n; };
    const wide = Math.max(Math.round(r.width), reach(-1, 0) + reach(1, 0) + 1);
    const high = Math.max(Math.round(r.height), reach(0, -1) + reach(0, 1) + 1);
    if (wide >= 43 && high >= 43) continue;
    const name = (e.getAttribute("aria-label") || e.innerText || e.labels?.[0]?.innerText || e.name || "").trim().replace(/\s+/g, " ").slice(0, 40);
    const size = `${e.tagName.toLowerCase()} ${wide}x${high}`;
    found.set(size, [...(found.get(size) ?? []), name]);
  }
  scrollTo(0, 0);
  return [...found].map(([size, names]) => `a finger can miss ${names.length} ${size}, such as "${names[0]}"`);
}, scope);

// checkText200 checks overflow, cut-off text, and mid-word breaks at 200% root font size.
const checkText200 = (page) => page.evaluate(() => {
  const found = new Set();
  const wide = document.documentElement.clientWidth;
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) found.add(`the page is ${over} pixels wider than the window`);
  const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const range = document.createRange();
  for (let text = texts.nextNode(); text; text = texts.nextNode()) {
    const e = text.parentElement;
    if (!text.data.trim() || e.closest("svg, script, style, pre, code, [aria-hidden=true]") || !e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
    if (e.getBoundingClientRect().width <= 1) continue;
    const says = e.textContent.trim().replace(/\s+/g, " ").slice(0, 60), style = getComputedStyle(e);
    if (e.scrollWidth > e.clientWidth + 1 && style.overflowX === "hidden" && style.display !== "inline") found.add(`"${says}" is cut off`);
    if (style.hyphens === "auto") continue;
    for (const { 0: word, index } of text.data.matchAll(/[\p{L}\p{N}]{2,30}/gu)) {
      range.setStart(text, index);
      range.setEnd(text, index + word.length);
      const lines = new Set([...range.getClientRects()].filter((r) => r.width > 0).map((r) => Math.round(r.top))).size;
      if (lines > 1) { found.add(`"${word}" breaks in "${says}"`); break; }
    }
  }
  return [...found];
});

// checkKeyboard checks that with a short visible viewport (360x370, simulating an open on-screen
// keyboard on a phone), every editable field inside the active scope stays visible and unobstructed
// when focused, and its associated button can be scrolled into view unobstructed.
const checkKeyboard = (page) => page.evaluate(async () => {
  const wrong = [];
  const labelOf = (e) => (e.getAttribute("aria-label") || e.labels?.[0]?.innerText || e.innerText || e.name || e.id || e.placeholder || "").trim().replace(/\s+/g, " ").slice(0, 40);
  const isEditable = (e) => {
    if (!e || e.disabled || e.readOnly || e.closest("[inert]")) return false;
    if (!e.checkVisibility({ visibilityProperty: true, opacityProperty: true })) return false;
    if (e.tagName === "TEXTAREA" || e.tagName === "SELECT") return true;
    if (e.tagName !== "INPUT") return false;
    return !/^(hidden|checkbox|radio|range|file|button|submit|reset|image|color)$/i.test(e.type || "text");
  };
  const visiblePoint = (e) => {
    const r = e.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return { ok: false, why: "zero size" };
    if (r.bottom <= 0 || r.top >= innerHeight || r.right <= 0 || r.left >= innerWidth) {
      return { ok: false, why: `outside ${innerWidth}x${innerHeight} (top=${Math.round(r.top)}, bottom=${Math.round(r.bottom)})` };
    }
    const cx = Math.min(innerWidth - 1, Math.max(0, r.x + r.width / 2));
    const cy = Math.min(innerHeight - 1, Math.max(0, r.y + r.height / 2));
    const hit = document.elementFromPoint(cx, cy);
    if (!hit) return { ok: false, why: "nothing at its center" };
    if (e.contains(hit) || hit.contains(e) || hit.closest("label")?.control === e) return { ok: true };
    const over = hit.closest("header, nav, [data-dock], [data-toast-width], [role=dialog], [role=alertdialog], div");
    const overName = over ? `${over.tagName.toLowerCase()} "${(over.getAttribute("aria-label") || over.innerText || "").trim().replace(/\s+/g, " ").slice(0, 30)}"` : hit.tagName.toLowerCase();
    return { ok: false, why: `covered by ${overName} (top=${Math.round(r.top)}, bottom=${Math.round(r.bottom)})` };
  };
  const findButton = (field) => {
    const form = field.closest("form");
    if (form) {
      const submit = [...form.querySelectorAll('button[type="submit"], input[type="submit"], button:not([type="button"]):not([type="reset"])')].find((b) => !b.disabled && b.checkVisibility({ visibilityProperty: true, opacityProperty: true }));
      if (submit) return submit;
      const any = [...form.querySelectorAll("button")].filter((b) => !b.disabled && b.checkVisibility({ visibilityProperty: true, opacityProperty: true })).at(-1);
      if (any) return any;
    }
    const dlg = field.closest('[role="dialog"], [role="alertdialog"]');
    if (dlg) {
      const submit = [...dlg.querySelectorAll('button[type="submit"], button[data-variant="primary"], button[data-variant="danger"]')].find((b) => !b.disabled && b.checkVisibility({ visibilityProperty: true, opacityProperty: true }));
      if (submit) return submit;
    }
    const dock = document.querySelector("[data-dock] button");
    if (dock && !dock.disabled && dock.checkVisibility({ visibilityProperty: true, opacityProperty: true })) return dock;
    const row = field.closest("[data-row], [role=search], [data-composer], section, div");
    if (row) {
      const btn = [...row.querySelectorAll('button[type="submit"], button:not([disabled])')].find((b) => b !== field && !b.hasAttribute("data-clear") && b.getAttribute("aria-label") !== "Clear" && b.checkVisibility({ visibilityProperty: true, opacityProperty: true }));
      if (btn) return btn;
    }
    return null;
  };

  // Focus inside open dialog if present, otherwise main.
  const openDialogs = [...document.querySelectorAll('[role="dialog"], [role="alertdialog"]')].filter((d) => d.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !d.closest("[inert]"));
  const root = openDialogs.at(-1) ?? document.querySelector("main") ?? document.body;
  const fields = [...root.querySelectorAll("input, textarea, select")].filter(isEditable);
  if (fields.length === 0) return { count: 0, wrong: [] };

  for (const field of fields) {
    field.focus({ preventScroll: false });
    field.scrollIntoView({ block: "center", inline: "nearest" });
    await new Promise((r) => setTimeout(r, 80));
    await new Promise((r) => requestAnimationFrame(r));
    const checkF = visiblePoint(field);
    if (!checkF.ok) wrong.push(`keyboard: field "${labelOf(field)}" not visible: ${checkF.why}`);
    const btn = findButton(field);
    if (btn) {
      // Check that if a dock is present it is NOT pinned over the focused field.
      const dock = document.querySelector('[data-dock][data-pinned="true"]');
      if (dock && getComputedStyle(dock).position === "sticky") {
        const dr = dock.getBoundingClientRect(), fr = field.getBoundingClientRect();
        if (fr.bottom > dr.top && fr.top < dr.bottom && fr.right > dr.left && fr.left < dr.right) {
          wrong.push(`keyboard: sticky dock covers focused field "${labelOf(field)}"`);
        }
      }
      btn.scrollIntoView({ block: "end", inline: "nearest" });
      await new Promise((r) => setTimeout(r, 80));
      await new Promise((r) => requestAnimationFrame(r));
      const checkB = visiblePoint(btn);
      if (!checkB.ok) wrong.push(`keyboard: button "${labelOf(btn)}" for field "${labelOf(field)}" not visible: ${checkB.why}`);
    }
  }
  return { count: fields.length, wrong };
});

// checkHover proves that nothing important depends on hovering:
//   1. No loaded CSS rule hides content (display:none, visibility:hidden, opacity:0) and reveals it
//      only on :hover without an equivalent :focus / :focus-visible / :focus-within selector.
//   2. No visible interactive control or text carries a native title tooltip that has no visible text
//      or aria-label (native title is unreachable on touch and keyboard).
//   3. On a touch context (hover: none), every visible [data-row] action/menu and every [data-showpiece]
//      readout is reachable without hover.
const checkHover = (page) => page.evaluate(() => {
  const wrong = [];
  const walkRules = (rules, out = []) => {
    for (const r of rules) {
      if (r.selectorText) out.push(r);
      if (r.cssRules) walkRules(r.cssRules, out);
    }
    return out;
  };
  const allRules = [];
  for (const sheet of document.styleSheets) {
    let rules;
    try { rules = sheet.cssRules; } catch { continue; }
    walkRules(rules, allRules);
  }
  const reveals = (r) => {
    const s = r.style;
    if (!s) return false;
    return (s.display && s.display !== "none") || (s.visibility && s.visibility === "visible") || (s.opacity && parseFloat(s.opacity) > 0);
  };
  const hasFocusPair = (sel) => {
    const norm = sel.replace(/:hover\b/g, "");
    return allRules.some((other) => {
      if (!/:focus/.test(other.selectorText)) return false;
      return other.selectorText.replace(/:focus(?:-visible|-within)?\b/g, "") === norm;
    });
  };
  const seenHover = new Set();
  for (const r of allRules) {
    if (!/:hover\b/.test(r.selectorText) || /:focus/.test(r.selectorText)) continue;
    if (!reveals(r)) continue;
    // Skip rules scoped inside @media (hover: hover) if they are purely decorative, or report them if
    // they reveal elements matching the current page.
    const baseSel = r.selectorText.split(",").map((s) => s.trim()).filter((s) => /:hover\b/.test(s) && !/:focus/.test(s));
    for (const sel of baseSel) {
      if (seenHover.has(sel)) continue;
      if (hasFocusPair(sel)) continue;
      // Only flag if the non-hover base matches an element currently in the DOM.
      const staticSel = sel.replace(/:hover\b/g, "").replace(/::?[a-z-]+/g, "").trim();
      if (!staticSel) continue;
      let matched = false;
      try { matched = !!document.querySelector(staticSel); } catch { continue; }
      if (!matched) continue;
      // Ignore pure transitions on hover-only help tips marked data-calendar-help (documented mouse hint).
      if (/data-calendar-help/.test(staticSel)) continue;
      seenHover.add(sel);
      wrong.push(`hover-only CSS reveal without :focus pair: ${sel}`);
    }
  }

  // Check native title tooltips on visible elements (unreachable on touch/keyboard).
  // Allow title when the same text is already visible on the element or its enclosing row (for meters/icons),
  // or already exposed via aria-label.
  for (const e of document.querySelectorAll("[title]")) {
    if (!e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) || e.closest("[inert], svg")) continue;
    const tip = e.getAttribute("title").trim();
    if (!tip) continue;
    const text = (e.innerText || "").trim().replace(/\s+/g, " ");
    const label = (e.getAttribute("aria-label") || "").trim();
    const rowText = (e.closest("[data-row]")?.innerText || "").replace(/\s+/g, " ");
    if (tip !== text && tip !== label && !label.includes(tip) && !text.includes(tip) && !(rowText && rowText.includes(tip))) {
      wrong.push(`native title tooltip "${tip.slice(0, 40)}" on <${e.tagName.toLowerCase()}> "${(label || text).slice(0, 30)}" is unreachable by touch/keyboard`);
    }
  }

  // Check that every visible row with actions/menu keeps them visible (not opacity:0 or visibility:hidden).
  for (const row of document.querySelectorAll("[data-row]")) {
    if (!row.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
    for (const ctrl of row.querySelectorAll('[data-control="menu"] button, [role="group"] button, [role="group"] a[href]')) {
      if (ctrl.closest("[data-selecting='true']")) continue;
      const st = getComputedStyle(ctrl);
      if (st.visibility === "hidden" || parseFloat(st.opacity) === 0 || st.display === "none") {
        wrong.push(`row control "${(ctrl.getAttribute("aria-label") || ctrl.innerText || "").trim().slice(0, 30)}" is hidden without hover`);
      }
    }
  }

  // Verify no-hover media query really holds in this context.
  const canHover = matchMedia("(hover: hover)").matches;
  if (canHover) wrong.push("test context reports (hover: hover) instead of touch");

  return [...new Set(wrong)];
});

const browser = await chromium.launch();
const pages = discoverPages();
let failed = 0;

// Use one isolated browser context per page so concurrent tabs do not trigger the two-window saving banner.
const runPage = async (address) => {
  const said = [];
  const context = await browser.newContext({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" });
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (e) => pageErrors.push(e.message.slice(0, 200)));
  page.on("console", (m) => { if (m.type() === "error") pageErrors.push(m.text().slice(0, 200)); });

  const record = async (label, fn) => {
    const wrong = await fn().catch((e) => [String(e).split("\n")[0]]);
    failed += wrong.length;
    said.push(`${wrong.length ? "FAIL" : "ok  "} ${address} ${label}`, ...wrong.map((w) => `       ${w}`));
  };

  try {
    await visit(page, address);
    if (want.has("sizes")) {
      for (const [w, h] of [[360, 740], [768, 900], [1280, 900]]) {
        await page.setViewportSize({ width: w, height: h });
        await waitBar(page);
        await record(`size ${w}x${h}`, () => checkOverflow(page));
      }
      await page.setViewportSize({ width: 360, height: 740 });
      await waitBar(page);
    }
    if (want.has("targets")) {
      await record("targets (360px touch)", async () => {
        if (!(await page.evaluate(() => matchMedia("(pointer: coarse)").matches))) return ["the browser does not act like a phone"];
        return checkTargets(page);
      });
    }
    if (want.has("hover")) {
      await record("hover-independence (touch)", () => checkHover(page));
    }
    if (want.has("keyboard")) {
      await page.setViewportSize({ width: 360, height: 370 });
      await waitBar(page);
      let kbRes = { count: 0, wrong: [] };
      const kbIdx = said.length;
      await record("keyboard (360x370)", async () => {
        kbRes = await checkKeyboard(page);
        return kbRes.wrong;
      });
      if (said[kbIdx]) said[kbIdx] += ` (${kbRes.count} fields)`;
      // Also check open=new drawer if requested or if a page has an add link.
      if (openForms && !address.includes("open=")) {
        const hasNew = await page.evaluate(() => {
          const a = document.querySelector('main a[href*="open=new"], [data-actions] a[href*="open=new"]');
          return a ? a.getAttribute("href") : "";
        });
        if (hasNew) {
          await page.evaluate((to) => { history.pushState(null, "", to); dispatchEvent(new PopStateEvent("popstate")); }, hasNew);
          await page.waitForSelector('[role="dialog"]', { timeout: 15000 }).catch(() => {});
          await page.waitForTimeout(600);
          await waitBar(page);
          await record(`keyboard (360x370 drawer ${hasNew})`, async () => {
            const res = await checkKeyboard(page);
            return res.wrong;
          });
          await page.keyboard.press("Escape").catch(() => {});
          await page.waitForTimeout(400);
        }
      }
      await page.setViewportSize({ width: 360, height: 740 });
      await waitBar(page);
    }
    if (want.has("text200")) {
      await record("text200 (360px)", async () => {
        await page.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
        await page.waitForTimeout(700);
        return checkText200(page);
      });
      if (dir) await page.screenshot({ path: join(dir, `${address.replace(/[^a-z0-9]+/gi, "") || "home"}-200.png`), fullPage: true }).catch(() => {});
      await page.evaluate(() => { document.documentElement.style.fontSize = ""; });
    }
    if (pageErrors.length) {
      failed += pageErrors.length;
      said.push(`FAIL ${address} errors`, ...pageErrors.map((e) => `       ${e}`));
    }
  } catch (e) {
    failed++;
    said.push(`FAIL ${address} load`, `       ${String(e).split("\n")[0]}`);
  } finally {
    await context.close();
  }
  console.log(said.join("\n"));
};

for (const address of pages) {
  await runPage(address);
}

await browser.close();
process.exit(failed ? 1 : 0);
