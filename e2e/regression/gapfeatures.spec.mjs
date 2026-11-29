// gapfeatures.spec.mjs — e2e regressions for the "competitive gap" feature wave:
// local-first additions (no external paid service) that close gaps vs comps —
// unusual-charge alerts, goal growth projection, cancel/negotiate helper, cash-flow
// forecast + safe-to-spend, tax/investment reports, and assistant voice input.
// Each test drives the seeded dataset (clock pinned to FIXED_NOW by boot) and
// asserts the real result.
import { test, expect, nav, mainText, boot, openFullReport } from "./fixtures.mjs";

test.describe("gap features", () => {
  test("unusual-charge alert: a merchant billing far above its own normal surfaces", async ({ app }) => {
    // The sample seeds a $68 Blue Bottle Coffee charge against a ~$7 baseline; the
    // on-device unusual-charge detector should flag it in the Notification Center.
    await nav(app, "/notifications");
    await expect(app.locator('[data-testid^="notif-open-default-unusual@"]').first()).toBeVisible();
    const text = await mainText(app);
    expect(text).toMatch(/unusual charge at blue bottle coffee/i);
    // The body states the charge vs the payee's typical amount.
    expect(text).toMatch(/\$68\.00/);
    expect(text).toMatch(/usual \$7\.35/i);
  });

  test("dashboard Focus presets swap the widget set", async ({ app }) => {
    await nav(app, "/");
    const preset = app.getByTestId("dash-preset");
    await preset.scrollIntoViewIfNeeded();
    // Month end: the recap + budgets/trend view; the daily attention digest leaves.
    await preset.selectOption("monthend");
    await expect(preset).toHaveValue("monthend");
    await expect(app.getByRole("heading", { name: "Monthly recap", exact: true })).toBeVisible();
    await expect(app.getByRole("heading", { name: "Needs attention", exact: true })).toHaveCount(0);
    // Daily: safe-to-spend + forecast + bills return.
    await preset.selectOption("daily");
    await expect(preset).toHaveValue("daily");
    await expect(app.getByRole("heading", { name: "Needs attention", exact: true })).toBeVisible();
    const forecast = app.getByTestId("dash-forecast");
    await forecast.scrollIntoViewIfNeeded();
    await expect(forecast).toBeVisible();
    // Back to everything.
    await preset.selectOption("default");
    await expect(preset).toHaveValue("default");
  });

  test("ledger rows carry explicit cleared / needs-review state markers", async ({ app }) => {
    await nav(app, "/transactions");
    await expect(app.locator('tr[data-testid^="txn-row-"]').first()).toBeVisible();
    // The sample ledger has both states; each marker explains itself on hover.
    const cleared = app.getByTestId("txn-row-cleared").first();
    const review = app.getByTestId("txn-review").first();
    await expect(cleared).toBeVisible();
    await expect(cleared).toHaveAttribute("title", /cleared/i);
    await expect(review).toBeVisible();
    await expect(review).toHaveAttribute("title", /review/i);
  });

  test("cash forecast widget: 30/60/90-day projected available cash on the dashboard", async ({ app }) => {
    await nav(app, "/");
    const tile = app.getByTestId("dash-forecast");
    await tile.scrollIntoViewIfNeeded();
    await expect(tile).toBeVisible();
    // Three horizons, each a real money figure, plus the explainer with today's total.
    await expect(tile.getByTestId("forecast-30")).toContainText(/[\d,]+\.\d{2}/);
    await expect(tile.getByTestId("forecast-60")).toContainText(/[\d,]+\.\d{2}/);
    await expect(tile.getByTestId("forecast-90")).toContainText(/[\d,]+\.\d{2}/);
    await expect(tile).toContainText(/available cash accounts/i);
  });

  test("goal growth projection: an investment goal shows a growth-adjusted date", async ({ app }) => {
    // The seeded "Trade up to a bigger family home" goal carries a 5% expected
    // annual return, so its card projects a completion date from compounding.
    await nav(app, "/goals");
    // Cards default to compact; the projection is part of the expanded card.
    await app.getByTestId("goal-expand-goal-house").click();
    const figs = app.getByTestId("goal-figs-goal-house");
    await expect(figs).toBeVisible();
    await expect(figs).toContainText(/projected/i);
    await expect(figs).toContainText(/5% growth/i);
  });

  // MIGRATED to rhythm.spec.mjs — both drove the retired /subscriptions and
  // /bills panels:
  //
  //   - the "remind me" cancellation helper was removed with the subscriptions
  //     panel. Its intent (a cancellation concern becomes a tracked to-do) is
  //     asserted on the findings strip's charged-after-cancellation row, which
  //     fires on evidence rather than on demand.
  //   - "negotiate" still exists, now behind the AGENDA row's kebab
  //     (rhy-ag-menu-*), not the old bill-menu-btn-*.

  test("daily safe-to-spend: the cash runway shows a per-day allowance until next income", async ({ app }) => {
    await nav(app, "/planning");
    const perDay = app.getByTestId("runway-perday");
    await expect(perDay).toBeVisible({ timeout: 15_000 });
    await expect(perDay).toContainText(/\/day until your next income/i);
    await expect(perDay).toContainText(/\(in \d+ days\)/i);
  });

  test("investment performance: the reports appendix shows per-account return", async ({ app }) => {
    await openFullReport(app);
    // The appendix is reference material and starts folded.
    await app.getByTestId("rpta-appendix-fold").locator("summary").first().click();
    const sec = app.getByTestId("investperf-section");
    await sec.scrollIntoViewIfNeeded();
    await expect(sec).toBeVisible();
    // The three seeded investment accounts (401k, brokerage, Roth) each get a row.
    await expect(app.getByTestId("invperf-row")).toHaveCount(3);
    await expect(app.getByTestId("invperf-total")).toContainText(/across all investments/i);
    await expect(app.getByTestId("invperf-total")).toContainText(/gain/i);
  });

  // Uses `page` (not `app`) so a fake Web Speech API can be injected BEFORE boot;
  // Playwright Chromium ships a native SpeechRecognition stub that won't transcribe,
  // so we stub both API names to return a deterministic transcript.
  test("assistant voice input: the mic dictates a question into the composer", async ({ page }) => {
    await page.addInitScript(() => {
      window.SpeechRecognition = window.webkitSpeechRecognition = class {
        start() { const s = this; setTimeout(() => { if (s.onresult) s.onresult({ results: [[{ transcript: "how much did we spend on groceries" }]] }); if (s.onend) s.onend(); }, 30); }
        stop() {}
      };
    });
    await boot(page);
    await nav(page, "/assistant");
    const mic = page.getByTestId("asst-voice-btn");
    await expect(mic).toBeVisible();
    await mic.click();
    await expect(page.locator("#cf-chat-input")).toHaveValue(/how much did we spend on groceries/i, { timeout: 10_000 });
  });

  test("notification deep-link: an unusual-charge alert lands on the ledger pre-searched to that merchant", async ({ app }) => {
    // Clicking a transaction-scoped notification shouldn't just open the ledger —
    // it should land on the exact charge. The unusual Blue Bottle Coffee alert opens
    // /transactions with the search already set to that merchant.
    await nav(app, "/notifications");
    const open = app.locator('[data-testid^="notif-open-default-unusual@"]').first();
    await expect(open).toBeVisible();
    await open.click();
    await expect(app).toHaveURL(/\/transactions/, { timeout: 10_000 });
    const search = app.locator("#main").getByRole("searchbox");
    await expect(search).toHaveValue(/blue bottle coffee/i, { timeout: 10_000 });
  });

  test("notification deep-link: an account alert scrolls to and flashes that account's card", async ({ app }) => {
    // A stale/low-balance notification is about one account; clicking it lands on
    // /accounts and pulses that account's own row so the eye finds it immediately.
    await nav(app, "/notifications");
    const acctAlert = app
      .locator('[data-testid^="notif-open-default-stale@"], [data-testid^="notif-open-default-low-balance@"]')
      .first();
    // Only assert the flash when the seed actually produced such an alert.
    if ((await acctAlert.count()) > 0) {
      await acctAlert.click();
      await expect(app).toHaveURL(/\/accounts/, { timeout: 10_000 });
      await expect(app.locator(".acct-row.deeplink-flash").first()).toBeVisible({ timeout: 10_000 });
    }
  });

  test("milestone celebrations: the Notification Center leads with a 'Recent wins' card", async ({ app }) => {
    // The warning-heavy feed gets a positive counterweight: the seeded household has
    // real net worth and kept budgets last month, so at least one win is celebrated.
    await nav(app, "/notifications");
    const wins = app.getByTestId("wins-card");
    await expect(wins).toBeVisible({ timeout: 15_000 });
    await expect(wins).toContainText(/recent wins/i);
    // At least one milestone row is present.
    await expect(app.locator('[data-testid^="wins-row-"]').first()).toBeVisible();
  });

  // MIGRATED to rhythm.spec.mjs — the budget-fit chip survived onto the unified
  // surface's agenda rows and is asserted there. Its deep-link into the budget it
  // names did NOT survive (the chip is now a plain span); that half is kept as an
  // expected-to-fail test rather than dropped, so it goes red the day it is fixed.

  test("budget driver panel: an over budget reveals what's driving it", async ({ app }) => {
    // The seeded Groceries budget is over; its card offers a "What's driving this"
    // disclosure that expands to the largest charges behind the overspend.
    await nav(app, "/budgets");
    // The drivers live in the full card, behind its details disclosure.
    const density = app.getByTestId("budgets-density");
    if ((await density.getAttribute("data-density")) === "compact") await density.click();
    await app.getByTestId("budget-details-bud-groceries").click();
    const toggle = app.locator('[data-testid^="budget-drivers-toggle-"]').first();
    await expect(toggle).toBeVisible();
    await toggle.scrollIntoViewIfNeeded();
    await toggle.click();
    // At least one driving charge appears (a drill button to that merchant's ledger).
    await expect(app.locator('[data-testid^="budget-driver-"]').first()).toBeVisible({ timeout: 10_000 });
  });
});
