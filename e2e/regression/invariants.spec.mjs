// invariants.spec.mjs — cross-cutting guarantees that must hold on EVERY route,
// so one test kills a whole class of regressions rather than one bug:
//   1. The theme engine emits every core design token (non-empty) in BOTH themes.
//      A regression that stops emitting --text/--accent/etc. would silently fall
//      back to an undefined value (the "var(--fg) landmine" class of bug).
//   2. The page body never scrolls horizontally. Wide content (tables, charts)
//      must scroll inside its own overflow-x container; the document must not.
import { test, expect, ROUTES, nav, setTheme } from "./fixtures.mjs";

// Core tokens the GoWebFrameWerks ledger theme defines on documentElement.
const CORE_TOKENS = [
  "--fw-bg", "--fw-surface", "--fw-surface-alt", "--fw-surface-elev",
  "--fw-fg", "--fw-fg-soft", "--fw-muted", "--fw-border",
  "--fw-emerald", "--fw-rose", "--fw-amber",
  "--fw-font-body", "--fw-font-display",
];

test("core theme tokens are defined and non-empty in both themes", { tag: "@prod" }, async ({ app }) => {
  for (const mode of ["dark", "light"]) {
    await setTheme(app, mode);
    const missing = await app.evaluate((tokens) => {
      const cs = getComputedStyle(document.documentElement);
      return tokens.filter((t) => !cs.getPropertyValue(t).trim());
    }, CORE_TOKENS);
    expect(missing, `${mode}: undefined/empty theme tokens`).toEqual([]);
  }
  await setTheme(app, "dark");
});

test("no route scrolls the page body horizontally", { tag: "@prod" }, async ({ app }) => {
  test.setTimeout(300_000);
  const overflow = [];
  for (const [route] of ROUTES) {
    await nav(app, route);
    const bad = await app.evaluate(() => {
      const de = document.documentElement;
      // A few px tolerance for sub-pixel rounding / scrollbar gutters.
      return de.scrollWidth - de.clientWidth > 3 ? de.scrollWidth - de.clientWidth : 0;
    });
    if (bad) overflow.push(`${route}: body overflows by ${bad}px`);
  }
  expect(overflow, `horizontal overflow:\n${overflow.join("\n")}`).toEqual([]);
});

test("closing the command palette leaves the page scrollable", { tag: "@prod" }, async ({ app }) => {
  await nav(app, "/transactions");
  const palette = app.locator("#find-window, [role='dialog']").first();
  const scroll = async () => {
    const canScroll = await app.evaluate(() => {
      const el = document.scrollingElement || document.documentElement;
      el.scrollTop = 0;
      return el.scrollHeight > el.clientHeight + 20;
    });
    if (!canScroll) return;
    const size = app.viewportSize();
    await app.mouse.move(size.width / 2, size.height / 2);
    await app.mouse.wheel(0, 600);
    await expect.poll(() => app.evaluate(() => (document.scrollingElement || document.documentElement).scrollTop)).toBeGreaterThan(0);
  };
  await scroll();
  // Twice: reopening after closing must not leave body scroll-locked.
  for (let round = 0; round < 2; round++) {
    await app.keyboard.press("Control+k");
    await expect(palette).toBeVisible();
    await app.keyboard.press("Escape");
    await expect(palette).toBeHidden();
    await scroll();
  }
});
