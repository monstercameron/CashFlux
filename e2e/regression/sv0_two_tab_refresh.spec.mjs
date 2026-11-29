import { test, expect, startEmpty } from "./fixtures.mjs";
import { startServer, createPasswordAccount, configureRemote, login, waitForSync, unlockAndWaitReady, reloadReady, accessToken, openCloudSettings } from "./sv0_helpers.mjs";

let server;
test.beforeAll(async () => { server = await startServer(); });
test.afterAll(async () => { await server?.stop(); });

test("two tabs refreshing the same expired access token retain a working session", async ({ app, request }) => {
  test.setTimeout(300_000);
  const username = `sv0-refresh-${crypto.randomUUID().slice(0, 8)}`;
  const password = `CashFlux-R-${crypto.randomUUID().slice(0, 8)}-Pass!`;
  await createPasswordAccount(request, server.origin, username, password);
  await startEmpty(app);
  await configureRemote(app, server.origin);
  await login(app, username, password);
  await waitForSync(app);
  const other = await app.context().newPage();
  await other.goto("/");
  await unlockAndWaitReady(other);

  // Access tokens live only in page memory, so a reload leaves a tab with no
  // usable access token. Reload both together: each has to spend the same stored
  // refresh token at the same moment.
  const refreshKey = "cashflux:auth:refresh-token";
  const refreshToken = (page) => page.evaluate((key) => window.cashfluxStoreGet?.(key) || "", refreshKey);
  const before = await refreshToken(app);
  expect(before).not.toBe("");
  await Promise.all([reloadReady(app), reloadReady(other)]);
  for (const page of [app, other]) {
    await expect.poll(() => accessToken(page), { timeout: 45_000 }).not.toBe("");
  }
  await expect.poll(() => refreshToken(app), { message: "the refresh token must have rotated" }).not.toBe(before);

  // A revoked token family only shows once the session is used again. Close the
  // second tab first so its saves cannot leave the first one read-only.
  await other.close();
  await reloadReady(app);
  await openCloudSettings(app);
  await expect(app.getByRole("button", { name: "Sign out", exact: true })).toBeVisible({ timeout: 30_000 });
  await expect.poll(() => accessToken(app), { timeout: 30_000 }).not.toBe("");
  expect(await refreshToken(app)).not.toBe("");
  await waitForSync(app);
});
