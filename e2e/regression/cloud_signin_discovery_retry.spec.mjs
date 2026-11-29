import { test, expect, nav } from "./fixtures.mjs";
import { startServer, createPasswordAccount, configureRemote, login, accountSnapshots, accessToken } from "./sv0_helpers.mjs";

let server;
test.beforeAll(async () => { server = await startServer(); });
test.afterAll(async () => { await server?.stop(); });

test("Cloud sign-in recovers discovery and logs into a closed-registration server without clearing local data", async ({ app, request }) => {
  test.setTimeout(180_000);
  const username = `retry-${Date.now()}`;
  const password = "CashFlux-Retry-2026!";
  await createPasswordAccount(request, server.origin, username, password);
  await configureRemote(app, server.origin);
  await expect(app.getByTestId("password-auth-username")).toBeVisible();
  await expect(app.getByTestId("password-auth-password")).toBeVisible();
  await expect(app.getByTestId("pending-device-expand")).toBeVisible();
  const savedDataset = () => app.evaluate(() => {
    const raw = window.cashfluxStoreGet?.("cashflux:dataset") || "";
    if (!raw) return null;
    const stored = JSON.parse(raw);
    return stored.dataset || stored;
  });
  const before = await savedDataset();
  expect(before).not.toBeNull();

  const versionURL = `${server.origin}/v1/version`;
  await app.route(versionURL, (route) => route.abort());
  await app.reload();
  await expect(app.getByTestId("cloud-setup-signin")).toBeVisible({ timeout: 45_000 });
  await expect(app.getByTestId("sync-discovery-error")).toBeVisible({ timeout: 20_000 });
  const retry = app.getByTestId("cloud-signin-test-connection");
  await expect(retry).toBeEnabled();
  await app.unroute(versionURL);
  await retry.click();
  await expect(app.getByTestId("sync-discovery-ok")).toBeVisible({ timeout: 20_000 });
  await expect(app.getByTestId("password-auth-card")).toBeVisible({ timeout: 20_000 });
  const after = await savedDataset();
  for (const key of ["accounts", "transactions", "budgets", "goals", "artifacts", "documents"]) {
    expect(after[key], `${key} changed during a public connection retry`).toEqual(before[key]);
  }
  // This device still holds the seeded sample, so signing in must settle on
  // that explanation (never a spinner or a "synced" claim), keep the local
  // records, and send nothing to the server.
  await login(app, username, password, false, "sample-data");
  await expect(app.getByTestId("settings-clear-invalid-token")).toHaveCount(0);
  await expect(app.getByTestId("sync-status-card")).toContainText(/sample household is never uploaded/i);
  expect(await accountSnapshots(request, server.origin, await accessToken(app)), "sample data must never reach the server").toHaveLength(0);
  // The saved copy is encrypted once App Lock is on, so read the records back
  // through the screen that shows them.
  await nav(app, "/accounts");
  const kept = before.accounts.filter((account) => !account.archived).slice(0, 3);
  expect(kept.length).toBeGreaterThan(0);
  for (const account of kept) await expect(app.locator("#main")).toContainText(account.name);
});
