// unlock_prefs_710.spec.mjs — verifies #710 in a real browser with a
// passcode-protected household: saved preferences (fixed income basis + light
// theme) apply immediately after unlocking without waiting out the 250ms cache
// window, and changing another setting right after unlock does not overwrite
// the saved income basis with pre-unlock defaults.
import { test, expect, nav, setTheme } from "./fixtures.mjs";

async function openBudgetIncome(app) {
  await nav(app, "/budgets");
  const details = app.getByTestId("budgets-status-details");
  if (!(await details.getAttribute("open"))) {
    await details.locator("summary").click();
  }
  await expect(details).toHaveAttribute("open", "");
}

test.describe("settings: preferences survive passcode unlock and immediate edit (#710)", { tag: "@prod" }, () => {
  test("set passcode → save basis + light theme → reload → unlock → change theme right away → reload → both intact", async ({ app }) => {
    const PIN = "cashflux77";
    await nav(app, "/settings");
    await app.locator(".set-tab-strip").getByText("Advanced", { exact: true }).click();
    await app.waitForTimeout(500);
    await app.getByText(/Set passcode lock/i).first().click();
    await app.locator("#cf-al-pass").fill(PIN);
    await app.locator("#cf-al-confirm").fill(PIN);
    await app.locator("#cf-al-ok").click();
    await app.locator("#cf-applock-setup").waitFor({ state: "hidden", timeout: 15000 }).catch(async () => {
      const msg = await app.locator("#cf-al-err").innerText().catch(() => "");
      throw new Error("passcode setup did not close: " + (msg || "no error text shown"));
    });
    await app.waitForTimeout(500);
    const gate0 = app.locator("#cf-applock-gate input").first();
    if (await gate0.count()) {
      await gate0.fill(PIN);
      await gate0.press("Enter");
      await app.waitForTimeout(1500);
    }

    // Save two distinct preferences: light theme and $6,000 fixed income basis.
    await setTheme(app, "light");
    await openBudgetIncome(app);
    const openBtn = app.locator('[data-testid="budgets-basis-open"]').first();
    await openBtn.scrollIntoViewIfNeeded();
    await app.waitForTimeout(900);
    await openBtn.click();
    const mode = app.locator('[data-testid="budgets-zbb-income-mode"]');
    await mode.selectOption("fixed");
    await app.locator('[data-testid="budgets-zbb-fixed-amount"]').fill("6000");
    await app.getByRole("button", { name: /^save$/i }).last().click();
    await app.waitForTimeout(3000);

    // Reload from root and unlock with the passcode.
    await app.evaluate(() => history.pushState({}, "", "/"));
    await app.reload();
    const gi = app.locator("#cf-applock-gate input").first();
    await gi.waitFor({ state: "visible", timeout: 45000 });
    await gi.fill(PIN);
    await gi.press("Enter");
    await app.locator("#cf-applock-gate").waitFor({ state: "hidden", timeout: 15000 });
    await app.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 45000 });

    // Immediately after unlock, the saved light theme must already be applied.
    await expect
      .poll(() => app.evaluate(() => document.documentElement.getAttribute("data-theme")))
      .toBe("light");

    // Flip theme to dark right away (persists prefs); this must keep the saved
    // $6,000 fixed income basis rather than writing pre-unlock defaults over it.
    await setTheme(app, "dark");
    await app.waitForTimeout(3000);

    // Second reload + unlock: both the new dark theme and the $6,000 fixed basis must persist.
    await app.evaluate(() => history.pushState({}, "", "/"));
    await app.reload();
    const gi2 = app.locator("#cf-applock-gate input").first();
    await gi2.waitFor({ state: "visible", timeout: 45000 });
    await gi2.fill(PIN);
    await gi2.press("Enter");
    await app.locator("#cf-applock-gate").waitFor({ state: "hidden", timeout: 15000 });
    await app.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 45000 });

    await expect
      .poll(() => app.evaluate(() => document.documentElement.getAttribute("data-theme")))
      .toBe("dark");
    await openBudgetIncome(app);
    await expect(app.locator("#main")).toContainText("$6,000.00");
    const reopenBtn = app.locator('[data-testid="budgets-basis-open"]').first();
    await reopenBtn.scrollIntoViewIfNeeded();
    await app.waitForTimeout(900);
    await reopenBtn.click();
    await expect(mode).toHaveValue("fixed");
    await expect(app.locator('[data-testid="budgets-zbb-fixed-amount"]')).toHaveValue("6000");
  });
});
