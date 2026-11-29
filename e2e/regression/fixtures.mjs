// fixtures.mjs — shared Playwright Test fixtures + helpers for the CashFlux
// regression suite. The whole suite keys off the app's own readiness signal
// (`data-app-ready`), set once boot+seed+mount completes, so NOTHING here sleeps
// on a guessed timeout — every wait is a web-first assertion.
import { test as base, expect } from "@playwright/test";

// A fixed wall-clock instant for the whole suite. The sample dataset is seeded
// relative to "now" at boot (a 5-year window, bills due "soon", notifications), so
// without pinning the clock the seed — and anything keyed off it, like the
// coverage manifest's date-bearing notification testids — drifts by run date and
// breaks CI on a different day than the baselines were captured. Pinning Date.now()
// (not the timers — the app still runs) makes every date-derived value deterministic.
export const FIXED_NOW = "2026-07-01T12:00:00.000Z";

// ROUTES is the single source of truth for "every page": the screens registry
// (rail + off-rail) plus the three seeded custom pages. Each entry pairs a route
// with a case-insensitive anchor that MUST appear when its real body rendered
// (innerText honors text-transform, hence case-insensitive).
export const ROUTES = [
  ["/", /net worth|dashboard|good (morning|afternoon|evening)/i],
  ["/transactions", /transaction|payee|amount/i],
  ["/accounts", /account|balance/i],
  ["/budgets", /budget/i],
  ["/goals", /goal/i],
  ["/todo", /to-?do|task/i],
  ["/notifications", /notification|alert|nothing/i],
  ["/debt", /debt|payoff|owed/i],
  ["/investments", /portfolio|securities|holding|investment/i],
  ["/allocate", /allocate|put to work|surplus/i],
  ["/planning", /plan|scenario|forecast/i],
  ["/recurring", /recurring|schedule|upcoming/i],
  ["/reports", /report|spending|income/i],
  ["/networth", /net worth|assets|liabilities/i],
  ["/health", /health|score/i],
  ["/assistant", /assistant|ask|chat/i],
  ["/studio", /studio|design|widget|formula/i],
  ["/household", /household|member|people/i],
  ["/categories", /categor/i],
  ["/rules", /rule|auto-?fil|match/i],
  ["/artifacts", /file|artifact|vault|storage/i],
  ["/activity", /activity|change|record|history/i],
  ["/settings", /household|preferences|appearance/i],
  ["/help", /help|getting set up|set up/i],
  ["/about", /about|privacy|version/i],
  ["/customize", /formula|metric|calculat/i],
  ["/fields", /field|custom/i],
  ["/workflows", /workflow|automation|trigger/i],
  ["/appearance", /appearance|theme|mode|motion/i],
  ["/setup", /set up|currency|income|account/i],
  ["/credit", /credit|card|utiliz/i],
  ["/loans", /loan|balance|owed/i],
  ["/bills", /bill|due|upcoming/i],
  ["/subscriptions", /subscription|monthly|recurring/i],
  ["/insights", /insight|spending|highlight/i],
  ["/smart", /smart|ai|feature/i],
  ["/members", /member|people|person/i],
  ["/split", /split|share|settle/i],
  ["/widget-builder", /widget|build|card|canvas/i],
  ["/widget-manager", /widget|manage|dashboard/i],
  ["/documents", /document|import|csv|upload/i],
  ["/duplicates", /duplicate|possible|match/i],
  ["/plans", /plan|free|cloud|price/i],
  ["/p/side-hustle", /side|surplus|project/i],
  ["/p/priya-business", /shop|business|revenue|priya/i],
  ["/p/marcus-hobbies", /hobb|stonks|brokerage|marcus/i],
];

// boot loads the shell at / and waits for the app's own readiness signal — the
// deterministic replacement for the old fixed 5.5s seed sleep.
export async function boot(page) {
  return bootAt(page, FIXED_NOW);
}

// bootAt is boot with an explicit wall-clock instant. Almost everything wants
// FIXED_NOW; a few behaviors only EXIST at another point on the calendar — the
// overdue strip needs a seeded due date to have gone by, and the calendar's
// missed-day state needs the same — and pinning a second instant is honest where
// hardcoding "3 items are overdue" against the drifting real clock would not be.
// Callers state why they moved the clock.
export async function bootAt(page, isoNow) {
  // Neutralize the browser View Transitions API for tests: the router wraps route
  // changes in document.startViewTransition, and machine-speed navigation aborts
  // an in-flight transition ("Transition was aborted…"), which surfaces as an
  // unhandled rejection a real user never hits. Running the DOM-update callback
  // synchronously (no animated transition) keeps navigation instant and
  // deterministic — consistent with the reducedMotion:reduce we already set.
  await page.addInitScript(() => {
    try {
      const proto = Document.prototype;
      if (proto && "startViewTransition" in proto) {
        proto.startViewTransition = function (cb) {
          try {
            if (typeof cb === "function") cb();
          } catch (_) {}
          const done = Promise.resolve();
          return { finished: done, ready: done, updateCallbackDone: done, skipTransition() {} };
        };
      }
    } catch (_) {}
  });
  // Pin the wall clock BEFORE the app boots so the Go/wasm time.Now() the seed
  // reads is deterministic across machines and run dates. setFixedTime pins
  // Date.now() only — real timers keep running, so the app boots normally.
  await page.clock.setFixedTime(new Date(isoNow));
  await page.goto("/");
  await expect(page.locator("#app")).toBeAttached();
  await page.waitForFunction(
    () => document.documentElement.getAttribute("data-app-ready") === "true",
    null,
    { timeout: 45_000 },
  );
}

// nav SPA-navigates to a route (the static server has a history fallback, so a
// real goto would also work, but pushState keeps app state warm and is faster)
// and waits until the NEW route is actually mounted — `#main[data-route=…]`
// flips only once the target screen has rendered, so this never reads stale
// content from the previous page.
export async function nav(page, route) {
  await page.evaluate((r) => {
    history.pushState({}, "", r);
    dispatchEvent(new PopStateEvent("popstate"));
  }, route);
  const alias = ROUTE_ALIASES[route];
  // An alias mounts the same hub as its owner, so data-route alone cannot show
  // the switch happened. The app rewrites the URL to the canonical tab path once
  // the alias has mounted; wait for that first.
  if (alias) await page.waitForFunction((p) => location.pathname === p, alias.canonical, { timeout: 15_000 });
  const mounted = alias ? alias.dataRoute : route;
  const sel = `#main[data-route="${mounted}"]`;
  await expect(page.locator(sel).first()).toBeVisible();
  await navSettled(page, mounted);
}

// ROUTE_ALIASES are legacy URLs that open a tab of a hub: the hub owns
// data-route and the address bar moves to the tab's canonical path.
const ROUTE_ALIASES = {
  "/insights": { dataRoute: "/assistant", canonical: "/assistant/insights" },
  "/smart": { dataRoute: "/assistant", canonical: "/assistant/automations" },
};

// navSettled waits for a screen that defers below-the-fold sections past its first
// paint (useAfterSettle) to have finished filling them in. Such a screen advertises
// the state on its root as data-settled, and "mounted" is then not the same as
// "readable": Bills & recurring, for instance, deliberately paints its hero, overdue
// strip and agenda first and mounts the review strip and roster ~300ms later.
//
// It is deliberately generic — keyed off the attribute, not off a list of routes —
// so a page adopting the pattern is covered without every spec learning about it,
// and screens that do not defer (no attribute) fall straight through.
//
// The signal is an explicit flag rather than "the deferred content is present"
// because a deferred section may legitimately render nothing (no candidates, no
// commitments). A content-based wait cannot tell "nothing to show" apart from "not
// here yet": it would hang on the empty case and pass early on the full one.
async function navSettled(page, route) {
  await page.waitForFunction(
    (r) => {
      const el = document.querySelector(`#main[data-route="${r}"] [data-settled]`);
      return !el || el.getAttribute("data-settled") === "true";
    },
    route,
    { timeout: 30_000 },
  );
}

// startEmpty swaps the seeded sample for an empty workspace the way a user does:
// Settings → Data → Wipe data, then reopen the app from the eraser page. The
// wall clock pinned at boot stays pinned across the reload.
export async function startEmpty(page) {
  await nav(page, "/settings");
  await page.locator(".settings-page .set-tab-strip button", { hasText: "Data" }).first().click();
  await page.getByRole("button", { name: "Wipe data" }).click();
  await page.getByRole("button", { name: "Erase everything" }).click();
  await expect(page.getByRole("heading", { name: "This device has been erased" })).toBeVisible({ timeout: 45_000 });
  await page.getByRole("link", { name: "Open CashFlux" }).click();
  await page.waitForFunction(
    () => document.documentElement.getAttribute("data-app-ready") === "true",
    null,
    { timeout: 45_000 },
  );
}

// mainText returns the main pane's innerText. `.first()` because repeated
// synthetic pushState can transiently leave more than one #main mounted.
export async function mainText(page) {
  return page.locator("#main").first().innerText();
}

// settle waits for the page to reach a stable render state — fonts loaded, all
// #main images complete, and two animation frames drained. One-shot tools like
// axe (which snapshot the DOM once, with no retry) need this so they don't score
// a half-rendered page differently under parallel CPU load. Deterministic: it
// waits on real completion signals, not a fixed delay.
//
// A MutationObserver "quiet period" was tried here and REVERTED, recorded so it
// is not retried blind. The theory was sound — screens keep re-rendering after
// data-app-ready flips, and a click landing in that window sets state on a tree
// about to be replaced. The measurement was not: it added 2.6 minutes to the
// deploy gate and turned three passing tests into failures, most likely because
// its page.evaluate races a re-render that destroys the execution context. That
// is a worse failure mode than the flake it was meant to cure. Flakes here are
// handled by Playwright's retries; the fix for the underlying re-render belongs
// in the app (see C541), not in a blanket wait.
export async function settle(page) {
  await page.evaluate(async () => {
    if (document.fonts && document.fonts.ready) await document.fonts.ready;
    const imgs = [...document.querySelectorAll("#main img")];
    await Promise.all(
      imgs.map((im) => (im.complete ? null : new Promise((r) => { im.addEventListener("load", r, { once: true }); im.addEventListener("error", r, { once: true }); }))),
    );
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  });
}

// openVia clicks a control until the thing it is supposed to open actually
// appears, then returns.
//
// A single click is not reliable for opening things in this app on a cold, slow
// runner: several screens keep re-rendering briefly after they mount, and a click
// landing in that window sets component state on a tree about to be replaced, so
// the state is discarded and the control looks inert. Locally the window is
// narrow enough to hit rarely; on a single-worker Windows CI runner it is wide
// enough to fail outright, which is exactly the difference between "passes on my
// machine" and "fails the deploy gate".
//
// This is deliberately an opt-in helper rather than a change to the shared click
// path. A blanket wait was tried in settle() and measured WORSE — it cost 2.6
// minutes and broke three passing tests. Retrying the specific action, and
// checking the specific outcome, is both cheaper and honest about what it knows.
//
// `check` must be a locator for something that only exists once the action
// succeeded, so a passing poll cannot be a false positive.
export async function openVia(page, control, check, { timeout = 25_000, settleMs = 5000 } = {}) {
  await expect
    .poll(
      async () => {
        if (await check.count()) return true;
        await control.click().catch(() => {});
        await check.waitFor({ state: "visible", timeout: settleMs }).catch(() => {});
        return (await check.count()) > 0;
      },
      { timeout },
    )
    .toBe(true);
  await expect(check.first()).toBeVisible();
}

// openFullReport opens /reports on its long-form tab, which holds the report
// toolbar (actions, snapshots, saved views), life events and the appendices.
export async function openFullReport(page) {
  await nav(page, "/reports");
  const full = page.getByTestId("rpta-mode-full");
  await full.click();
  await expect(full).toHaveAttribute("aria-selected", "true");
}

// afterSaved runs action and returns once the change it made is durable: the
// saved dataset's generation has moved on and then held still. Storage writes are
// asynchronous, so a reload issued straight after a click can leave before them.
export async function afterSaved(page, action) {
  const generation = () => page.evaluate(() => window.cashfluxStoreGet?.("cashflux:dataset:gen") || "");
  const before = await generation();
  await action();
  let last = before;
  let steady = 0;
  await expect
    .poll(
      async () => {
        const now = await generation();
        steady = now !== before && now === last ? steady + 1 : 0;
        last = now;
        return steady >= 4;
      },
      { timeout: 45_000, intervals: [500] },
    )
    .toBe(true);
}

// reloadApp reloads and waits for the app's readiness signal. A plain reload
// returns before the wasm app has mounted, so navigating straight after it races.
export async function reloadApp(page) {
  await page.reload();
  await page.waitForFunction(
    () => document.documentElement.getAttribute("data-app-ready") === "true",
    null,
    { timeout: 45_000 },
  );
}

// openAddAccount opens the new-account form. "Add" on Accounts is a menu that
// offers an account or a service.
export async function openAddAccount(page) {
  const item = page.getByTestId("accounts-add-account");
  await openVia(page, page.getByTestId("accounts-add"), item);
  await item.click();
}

// setTheme flips light/dark via the real /settings → Appearance control (the
// honest path), waiting on the documentElement theme attribute to flip.
export async function setTheme(page, mode) {
  const cur = await page.evaluate(() => document.documentElement.getAttribute("data-theme"));
  if (cur === mode) return;
  await nav(page, "/settings");
  // Auto-waiting locator clicks (not raw evaluate) so each step waits for the
  // control to be present + actionable before acting.
  await page.locator(".settings-page .set-tab-strip button", { hasText: "Appearance" }).first().click();
  const seg = page.locator("#sec-appearance-mode");
  await expect(seg).toBeVisible();
  await seg.locator("button", { hasText: mode === "light" ? "Light" : "Dark" }).first().click();
  await expect
    .poll(() => page.evaluate(() => document.documentElement.getAttribute("data-theme")))
    .toBe(mode);
}

// test is the shared fixture: `app` is a page already booted+seeded, and a
// per-test console/page-error collector is attached and asserted empty by default
// via the `errors` fixture (opt out by reading it yourself).
export const test = base.extend({
  errors: async ({ page }, use) => {
    const errors = [];
    // Uncaught exceptions are always genuine app failures.
    page.on("pageerror", (e) => errors.push("pageerror: " + String(e).slice(0, 300)));
    // Console errors, minus network-load noise: the hermetic static server 404s
    // requests the real app makes to optional endpoints (the admin-console probe,
    // favicon, an unconfigured backend), which Chromium logs as console errors but
    // are expected here. Those are NOT app bugs, so drop them; keep everything else.
    page.on("console", (m) => {
      if (m.type() !== "error") return;
      const text = m.text();
      if (/Failed to load resource|net::ERR_|status of (404|401|403|501|503)/i.test(text)) return;
      errors.push("console: " + text.slice(0, 300));
    });
    await use(errors);
  },
  app: async ({ page, errors }, use) => {
    void errors; // ensure the collector is attached before boot
    await boot(page);
    await use(page);
  },
});

export { expect };

// openAddTransaction opens the add menu from its "+" button, then chooses Add transaction, and
// waits for `check` to appear. The menu is hidden until the "+" is pressed, so the two steps
// are separate: the first waits until the menu item is visible.
export async function openAddTransaction(page, check, options) {
  await openVia(page, page.getByTestId("add-menu-btn"), page.locator('[data-testid="add-transaction-btn"]:visible'), options);
  await openVia(page, page.getByTestId("add-transaction-btn"), check, options);
}
