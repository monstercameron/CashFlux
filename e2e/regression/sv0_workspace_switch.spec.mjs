import { test, expect } from "./fixtures.mjs";
import { startServer, createPasswordAccount, configureRemote, login, waitForSync, ledgerEntry, reloadReady, accountSnapshots, accessToken, unlockAndWaitReady, startWithAccount, openCloudSettings } from "./sv0_helpers.mjs";
import { nav } from "./fixtures.mjs";

let server;
test.beforeAll(async () => { server = await startServer(); });
test.afterAll(async () => { await server?.stop(); });

test("a stale W1 tab cannot send its edit into W2", async ({ app, browser, request }) => {
  test.setTimeout(180_000);
  const username = `sv0-ws-${crypto.randomUUID().slice(0, 8)}`;
  const password = `CashFlux-W-${crypto.randomUUID().slice(0, 8)}-Pass!`;
  await createPasswordAccount(request, server.origin, username, password);
  await startWithAccount(app, `Workspace one ${username}`);
  await configureRemote(app, server.origin);
  await login(app, username, password);
  await waitForSync(app);
  const w1ID = await app.evaluate(() => JSON.parse(window.cashfluxStoreGet?.("cashflux:workspaces") || "{}").activeId || "");

  // Leave a half-finished W1 edit open in the first tab before the other tab
  // switches workspace.
  const marker = `SV0-STALE-W1-${crypto.randomUUID().slice(0, 8)}`;
  await nav(app, "/transactions");
  await app.getByTestId("add-menu-btn").click();
  await app.getByTestId("add-transaction-btn").click();
  await expect(app.getByTestId("txn-add-amount")).toBeVisible({ timeout: 20_000 });
  await app.getByTestId("txn-add-amount").fill("17.43");
  await app.getByTestId("txn-add-payee").fill(marker);

  const secondTab = await app.context().newPage();
  await secondTab.goto("/");
  await unlockAndWaitReady(secondTab);
  await openCloudSettings(secondTab);
  await expect(secondTab.getByRole("button", { name: "Sign out", exact: true })).toBeVisible({ timeout: 30_000 });

  // Use the product's workspace command so the second page follows the same
  // create/switch path as a household member, then let its reload finish.
  await secondTab.keyboard.press("Control+k");
  const palette = secondTab.locator("#cf-cmd-palette");
  await expect(palette).toBeVisible();
  await secondTab.locator("#cf-cmd-input").fill("new workspace");
  await secondTab.getByText(/new workspace/i).last().click();
  const name = `SV0-W2-${crypto.randomUUID().slice(0, 6)}`;
  const prompt = secondTab.getByRole("dialog").getByRole("textbox", { name: "Name the new workspace" });
  await expect(prompt).toBeVisible();
  await prompt.fill(name);
  await Promise.all([secondTab.waitForEvent("load"), prompt.press("Enter")]);
  await unlockAndWaitReady(secondTab);
  const w2ID = await secondTab.evaluate(() => JSON.parse(window.cashfluxStoreGet?.("cashflux:workspaces") || "{}").activeId || "");
  expect(w1ID).not.toBe("");
  expect(w2ID).not.toBe("");
  expect(w2ID).not.toBe(w1ID);

  // The stale W1 tab turns read-only and keeps a recovery copy; trying to save
  // its open edit must not reach W2.
  await app.bringToFront();
  await expect(app.getByTestId("stale-dataset-banner")).toBeVisible({ timeout: 45_000 });
  await expect(app.getByTestId("download-stale-recovery")).toBeEnabled({ timeout: 30_000 });
  await app.keyboard.press("Enter");
  await app.getByRole("button", { name: /^save$/i }).last().dispatchEvent("click");
  await reloadReady(secondTab);
  await expect(await ledgerEntry(secondTab, marker), "W2 must not receive an edit authored in the still-open W1 tab").toHaveCount(0);
  const copies = await accountSnapshots(request, server.origin, await accessToken(app));
  expect(copies.some((snapshot) => snapshot.workspaceID === w1ID), "W1's encrypted server copy must remain present").toBe(true);
  expect(copies.some((snapshot) => snapshot.envelope.includes(marker)), "the server must not see the plaintext W1 edit").toBe(false);
  await reloadReady(secondTab);
  await expect(await ledgerEntry(secondTab, marker), "W2's local data must not receive W1's edit").toHaveCount(0);
  expect(await secondTab.evaluate(() => JSON.parse(window.cashfluxStoreGet?.("cashflux:workspaces") || "{}").activeId || "")).toBe(w2ID);
  await nav(secondTab, "/settings");
  await expect(secondTab.getByText(name, { exact: true })).toBeVisible();
  await secondTab.close();
});
