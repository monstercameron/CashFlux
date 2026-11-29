import { test, expect, nav, startEmpty } from "./fixtures.mjs";

test("an erased device reopens empty and stays empty after reload", async ({ app }) => {
  test.setTimeout(120_000);
  const rows = app.locator('[data-testid^="acct-row-"]');
  await nav(app, "/accounts");
  await expect(rows.first()).toBeVisible();

  await startEmpty(app);
  await nav(app, "/accounts");
  await expect(rows).toHaveCount(0);

  // The sample must not come back on the next boot.
  await app.reload();
  await app.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 45_000 });
  await nav(app, "/accounts");
  await expect(rows).toHaveCount(0);
});
