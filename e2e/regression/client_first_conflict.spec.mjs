import { readFile } from "node:fs/promises";
import { createDecipheriv, pbkdf2Sync } from "node:crypto";
import { test, expect, boot, nav, openVia } from "./fixtures.mjs";
import { startServer, createPasswordAccount, configureRemote, login, waitForSync, startWithAccount, addUniqueTransaction, accountSnapshots, accessToken, E2E_PASSCODE } from "./sv0_helpers.mjs";

let server;
test.beforeAll(async () => { server = await startServer(); });
test.afterAll(async () => { await server?.stop(); });

function openSnapshot(snapshot) {
  const raw = snapshot.envelope;
  if (!raw.startsWith("\0cf1\0")) throw new Error("test server snapshot is not protected");
  const envelope = JSON.parse(raw.slice(5));
  const encrypted = Buffer.from(envelope.cipher, "base64");
  const key = pbkdf2Sync(E2E_PASSCODE, Buffer.from(envelope.salt, "base64"), 600000, 32, "sha256");
  const cipher = createDecipheriv("aes-256-gcm", key, Buffer.from(envelope.iv, "base64"));
  cipher.setAuthTag(encrypted.subarray(-16));
  return Buffer.concat([cipher.update(encrypted.subarray(0, -16)), cipher.final()]).toString("utf8");
}

async function editPayee(page, id, value) {
  await nav(page, "/transactions");
  const row = page.getByTestId(`txn-row-${id}`);
  await expect(row).toBeVisible({ timeout: 30000 });
  const field = page.getByTestId("txn-edit-payee");
  await openVia(page, row.getByRole("button", { name: /^Edit / }), field);
  await expect(field).toBeVisible();
  await field.fill(value);
	const more = page.locator('[data-testid="txn-edit-form"] details.txn-form-details');
	if (!(await more.evaluate(el => el.open))) await more.locator("summary").first().click();
	await page.getByTestId("txn-edit-description").fill(value);
  await page.getByTestId("txn-edit-save").click();
  await expect(page.getByTestId("txn-edit-form")).toBeHidden({ timeout: 30000 });
  const renamePrompt = page.getByRole("dialog").filter({ hasText: "Always show" });
  await expect(renamePrompt).toBeVisible({ timeout: 30000 });
  await renamePrompt.getByRole("button", { name: "Cancel" }).click();
  await expect(row).toContainText(value, { timeout: 30000 });
}

test("client-first conflict keeps the current local edit and saves both copies", async ({ app, browser, request }) => {
  test.setTimeout(600000);
  app.on("console", msg => { if (msg.type() === "error" && /quarantin|sync|conflict|checkpoint/i.test(msg.text())) console.error("client test browser:", msg.text()); });
  await app.clock.setFixedTime(new Date());
  const suffix = crypto.randomUUID().slice(0, 8);
  const username = `local-first-${suffix}`, password = `CashFlux-${suffix}-Pass!`;
  await createPasswordAccount(request, server.origin, username, password);
  await startWithAccount(app, `Account ${suffix}`);
  console.log("client-first: local account created");
  await configureRemote(app, server.origin);
  console.log("client-first: server configured");
  await login(app, username, password);
  console.log("client-first: first browser connected");
  await addUniqueTransaction(app, `Original ${suffix}`);
  await waitForSync(app);
  const row = app.locator('tr[data-testid^="txn-row-"]').filter({ hasText: `Original ${suffix}` }).first();
  const transactionID = (await row.getAttribute("data-testid")).slice("txn-row-".length);
  const token = await accessToken(app);
  let remoteSnapshots;

  const otherContext = await browser.newContext({ baseURL: new URL(app.url()).origin, reducedMotion: "reduce" });
  const other = await otherContext.newPage();
  other.on("console", msg => { if (msg.type() === "error" && /complete password sign-in failed/i.test(msg.text())) console.error("test browser:", msg.text()); });
  try {
    await boot(other);
    await other.clock.setFixedTime(new Date());
    await configureRemote(other, server.origin);
    await login(other, username, password);
    console.log("client-first: second browser connected");
    await nav(other, "/transactions");
    await expect(other.getByTestId(`txn-row-${transactionID}`)).toBeVisible({ timeout: 60000 });
    const before = await accountSnapshots(request, server.origin, await accessToken(other));

    await app.context().setOffline(true);
    await editPayee(app, transactionID, `Local ${suffix}`);
    console.log("client-first: offline edit saved");
    await editPayee(other, transactionID, `Remote ${suffix}`);
    await expect.poll(async () => {
      const after = await accountSnapshots(request, server.origin, await accessToken(other));
      return after.some(snapshot => !before.some(old => old.workspaceID === snapshot.workspaceID && old.envelope === snapshot.envelope));
    }, { timeout: 90000 }).toBe(true);
    remoteSnapshots = await accountSnapshots(request, server.origin, await accessToken(other));
    console.log("client-first: competing server edit saved");
  } finally {
    await otherContext.close();
  }
  await app.context().setOffline(false);
  console.log("client-first: browser reconnected");
  await expect.poll(async () => {
    const after = await accountSnapshots(request, server.origin, token);
    return after.some(snapshot => !remoteSnapshots.some(old => old.workspaceID === snapshot.workspaceID && old.envelope === snapshot.envelope));
  }, { timeout: 90000 }).toBe(true);
  console.log("client-first: client copy reached server");
  await new Promise(resolve => setTimeout(resolve, 5000));
  await expect(app.getByTestId(`txn-row-${transactionID}`)).toContainText(`Local ${suffix}`, { timeout: 30000 });
  console.log("client-first: local transaction remains visible");
  await nav(app, "/settings");
  console.log("client-first: settings navigation complete");
  const dataTab = app.locator(".settings-page .set-tab-strip button", { hasText: "Data" }).first();
  console.log("client-first: data tab count", await dataTab.count());
  try {
    await dataTab.click({ timeout: 15000 });
  } catch (error) {
    console.error("client-first: data tab click failed", String(error));
    throw error;
  }
  console.log("client-first: data settings opened");
  const archives = app.getByTestId("sync-conflict-archives");
  try {
    await expect(archives).toBeVisible({ timeout: 60000 });
  } catch (error) {
    console.error("client-first status:", await app.evaluate(() => window.cashfluxStoreGet?.("cashflux:sync-status") || "unavailable"));
    throw error;
  }
  console.log("client-first: recovery archive visible");
  await waitForSync(app);
  const latest = await accountSnapshots(request, server.origin, token);
  const serverCopies = latest.map(openSnapshot);
  expect(serverCopies.some(copy => copy.includes(`Local ${suffix}`))).toBe(true);
  expect(serverCopies.some(copy => copy.includes(`Remote ${suffix}`))).toBe(false);
  const [download] = await Promise.all([
    app.waitForEvent("download"),
    archives.getByRole("button", { name: "Download server preview" }).first().click(),
  ]);
  expect((await readFile(await download.path())).toString("utf8")).toContain(`Remote ${suffix}`);
  await nav(app, "/transactions");
  await expect(app.getByTestId(`txn-row-${transactionID}`)).toContainText(`Local ${suffix}`, { timeout: 60000 });
});

test("established client keeps its copy when only the server changes", async ({ app, browser, request }) => {
  test.setTimeout(600000);
  await app.clock.setFixedTime(new Date());
  const suffix = crypto.randomUUID().slice(0, 8);
  const username = `client-master-${suffix}`, password = `CashFlux-${suffix}-Pass!`;
  await createPasswordAccount(request, server.origin, username, password);
  await startWithAccount(app, `Account ${suffix}`);
  console.log("client-master: local account created");
  await configureRemote(app, server.origin);
  console.log("client-master: server configured");
  await login(app, username, password);
  console.log("client-master: first client connected");
  await addUniqueTransaction(app, `Original ${suffix}`);
  await waitForSync(app);
  const row = app.locator('tr[data-testid^="txn-row-"]').filter({ hasText: `Original ${suffix}` }).first();
  const transactionID = (await row.getAttribute("data-testid")).slice("txn-row-".length);
  const token = await accessToken(app);
  const otherContext = await browser.newContext({ baseURL: new URL(app.url()).origin, reducedMotion: "reduce" });
  const other = await otherContext.newPage();
  let remoteSnapshots;
  try {
    await boot(other);
    await other.clock.setFixedTime(new Date());
    await configureRemote(other, server.origin);
    await login(other, username, password);
    console.log("client-master: second client connected");
    await nav(other, "/transactions");
    await expect(other.getByTestId(`txn-row-${transactionID}`)).toBeVisible({ timeout: 60000 });
    const before = await accountSnapshots(request, server.origin, await accessToken(other));
    await app.context().setOffline(true);
    await editPayee(other, transactionID, `Server ${suffix}`);
    console.log("client-master: server-only edit saved");
    await expect.poll(async () => {
      const after = await accountSnapshots(request, server.origin, await accessToken(other));
      return after.some(snapshot => !before.some(old => old.workspaceID === snapshot.workspaceID && old.envelope === snapshot.envelope));
    }, { timeout: 90000 }).toBe(true);
    remoteSnapshots = await accountSnapshots(request, server.origin, await accessToken(other));
  } finally { await otherContext.close(); }
  await app.context().setOffline(false);
  console.log("client-master: first client reconnected");
  await expect.poll(async () => {
    const after = await accountSnapshots(request, server.origin, token);
    return after.some(snapshot => !remoteSnapshots.some(old => old.workspaceID === snapshot.workspaceID && old.envelope === snapshot.envelope));
  }, { timeout: 90000 }).toBe(true);
  await expect(app.getByTestId(`txn-row-${transactionID}`)).toContainText(`Original ${suffix}`, { timeout: 30000 });
  await nav(app, "/settings");
  await app.locator(".settings-page .set-tab-strip button", { hasText: "Data" }).first().click();
  const archives = app.getByTestId("sync-conflict-archives");
  await expect(archives).toBeVisible({ timeout: 60000 });
  await waitForSync(app);
  const copies = (await accountSnapshots(request, server.origin, token)).map(openSnapshot);
  expect(copies.some(copy => copy.includes(`Original ${suffix}`))).toBe(true);
  expect(copies.some(copy => copy.includes(`Server ${suffix}`))).toBe(false);
  const [download] = await Promise.all([
    app.waitForEvent("download"),
    archives.getByRole("button", { name: "Download server preview" }).first().click(),
  ]);
  expect((await readFile(await download.path())).toString("utf8")).toContain(`Server ${suffix}`);
});

test("competing clients stop republishing and retain both edits", async ({ app, browser, request }) => {
  test.setTimeout(600000);
  await app.clock.setFixedTime(new Date());
  const suffix = crypto.randomUUID().slice(0, 8), username = `compete-${suffix}`, password = `CashFlux-${suffix}-Pass!`;
  await createPasswordAccount(request, server.origin, username, password);
  await startWithAccount(app, `Account ${suffix}`);
  await configureRemote(app, server.origin);
  await login(app, username, password);
  await addUniqueTransaction(app, `Original ${suffix}`);
  await waitForSync(app);
  const row = app.locator('tr[data-testid^="txn-row-"]').filter({ hasText: `Original ${suffix}` }).first();
  const transactionID = (await row.getAttribute("data-testid")).slice("txn-row-".length);
  const token = await accessToken(app);
  const otherContext = await browser.newContext({ baseURL: new URL(app.url()).origin, reducedMotion: "reduce" });
  const other = await otherContext.newPage();
  try {
    await boot(other);
    await other.clock.setFixedTime(new Date());
    await configureRemote(other, server.origin);
    await login(other, username, password);
    await nav(other, "/transactions");
    await expect(other.getByTestId(`txn-row-${transactionID}`)).toBeVisible({ timeout: 60000 });
    await app.context().setOffline(true);
    await otherContext.setOffline(true);
    await editPayee(app, transactionID, `First ${suffix}`);
    await editPayee(other, transactionID, `Second ${suffix}`);
    await app.context().setOffline(false);
    await otherContext.setOffline(false);
    console.log("client-master: competing clients reconnected");
    const getState = page => page.evaluate(() => JSON.parse(window.cashfluxStoreGet?.("cashflux:sync-status") || "{}"));
    await expect.poll(async () => {
      const states = await Promise.all([getState(app), getState(other)]);
      return states.some(state => state.state === "conflict" && /another device keeps changing/i.test(state.message || ""));
    }, { timeout: 90000, intervals: [500, 1000, 2000] }).toBe(true);
    let previous = "", stable = 0;
    await expect.poll(async () => {
      const copies = await accountSnapshots(request, server.origin, token);
      const current = JSON.stringify(copies);
      stable = current === previous ? stable + 1 : 0;
      previous = current;
      return stable >= 5;
    }, { timeout: 45000, intervals: [2000] }).toBe(true);
    await expect(app.getByTestId(`txn-row-${transactionID}`)).toContainText(`First ${suffix}`);
    await expect(other.getByTestId(`txn-row-${transactionID}`)).toContainText(`Second ${suffix}`);
  } finally { await otherContext.close(); }
});
