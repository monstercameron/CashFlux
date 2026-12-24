// Helpers for SV0 incident regressions. Every spec owns a fresh full server and
// temporary database so password identities and remote snapshots cannot leak
// between cases.
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import net from "node:net";
import path from "node:path";
import { gunzipSync } from "node:zlib";
import { expect } from "@playwright/test";
import { nav, startEmpty, openAddAccount } from "./fixtures.mjs";
import { serverCommand, stopServer } from "../server-command.mjs";

export const APP_ORIGIN = process.env.E2E_BASE_URL || `http://127.0.0.1:${process.env.E2E_PORT || "8099"}`;
export const ADMIN_TOKEN = "sv0-e2e-admin-token";
export const E2E_PASSCODE = "CashFlux-SV0-Setup-7294";

async function freePort() {
  const server = net.createServer();
  await new Promise((resolve, reject) => server.listen(0, "127.0.0.1", resolve).once("error", reject));
  const { port } = server.address();
  await new Promise((resolve, reject) => server.close((err) => err ? reject(err) : resolve()));
  return port;
}

export async function startServer() {
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const dataDir = mkdtempSync(path.join(import.meta.dirname, ".sv0-server-"));
  const [command, args] = serverCommand();
  const child = spawn(command, args, {
    cwd: path.resolve(import.meta.dirname, "../.."),
    env: {
      ...process.env,
      CASHFLUX_SERVER_ADDR: `127.0.0.1:${port}`,
      CASHFLUX_SERVER_DATA_DIR: dataDir,
      CASHFLUX_SERVER_AUTH_MODE: "token",
      CASHFLUX_SERVER_TOKEN: ADMIN_TOKEN,
      CASHFLUX_SERVER_APP_ORIGIN: APP_ORIGIN,
      CASHFLUX_SERVER_LOG_LEVEL: "error",
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let exited;
  let serverOutput = "";
  child.stdout.on("data", (chunk) => { serverOutput += chunk.toString(); });
  child.stderr.on("data", (chunk) => { serverOutput += chunk.toString(); });
  child.once("exit", (code, signal) => { exited = { code, signal }; });
  const stop = async () => {
    if (process.platform === "win32") {
      // The `go run` fallback can launch a toolchain wrapper that exits before
      // the compiled server. Kill whatever still listens on this test's port.
      const listeners = execFileSync("netstat.exe", ["-ano", "-p", "TCP"], { encoding: "utf8" });
      const line = listeners.split(/\r?\n/).find((entry) => new RegExp(`^\\s*TCP\\s+127\\.0\\.0\\.1:${port}\\s+.*\\s+LISTENING\\s+\\d+\\s*$`, "i").test(entry));
      const listenerPID = line?.trim().split(/\s+/).at(-1);
      if (listenerPID) {
        try { execFileSync("taskkill.exe", ["/PID", listenerPID, "/F"], { stdio: "ignore" }); } catch {}
      }
      if (child.pid) {
        try { execFileSync("taskkill.exe", ["/PID", String(child.pid), "/T", "/F"], { stdio: "ignore" }); } catch {}
      }
    } else {
      stopServer(child);
    }
    await new Promise((resolve) => {
      if (exited) return resolve();
      child.once("exit", resolve);
      setTimeout(resolve, 3000).unref();
    });
    rmSync(dataDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  };

  try {
    await expect.poll(async () => {
      if (exited) throw new Error(`SV0 server exited (${exited.signal || exited.code}): ${serverOutput}`);
      try {
        const response = await fetch(`${origin}/readyz`);
        return response.status === 204;
      } catch {
        return false;
      }
    }, { timeout: 90_000, intervals: [100, 250, 500, 1000] }).toBe(true);
  } catch (err) {
    await stop();
    throw err;
  }
  return { origin, dataDir, stop };
}

export async function createPasswordAccount(request, origin, username, password) {
  const response = await request.post(`${origin}/v1/admin/users`, {
    headers: { Authorization: `Bearer ${ADMIN_TOKEN}` },
    data: { username, password, role: "member" },
  });
  expect(response.status(), `create password account ${username}`).toBe(200);
  return response.json();
}

// startWithAccount gives a spec its own records to sync. The seeded sample is
// never uploaded, so a spec that waits for "synced" has to leave it first.
export async function startWithAccount(page, name) {
  await startEmpty(page);
  await nav(page, "/accounts");
  await openAddAccount(page);
  const form = page.getByTestId("account-add-form");
  await expect(form).toBeVisible();
  await form.locator('input[type="text"]').first().fill(name);
  await form.locator('input[type="number"]').first().fill("10");
  await page.locator('button[form="account-add-form"]').click();
  await expect(form).toBeHidden({ timeout: 20_000 });
}

export async function openCloudSettings(page) {
  await nav(page, "/settings");
  await page.locator(".settings-page .set-tab-strip button", { hasText: "Cloud" }).first().click();
}

export async function configureRemote(page, origin) {
  await nav(page, "/settings");
  await page.locator(".settings-page .set-tab-strip button", { hasText: "Cloud" }).first().click();
  const start = page.getByTestId("cloud-setup-start");
  await expect.poll(async () => (await start.isVisible()) || (await page.getByTestId("cloud-setup-where").isVisible()), { timeout: 15_000 }).toBe(true);
  if (await start.isVisible()) await start.click();
  await expect(page.getByTestId("cloud-setup-where")).toBeVisible({ timeout: 15_000 });
  await page.getByTestId("cloud-server-options").click();
  await page.getByRole("radio", { name: "Your own server", exact: true }).click();
  await page.getByTestId("sync-server-url").fill(`${origin}/`);
  await page.getByTestId("sync-test").click();
  try {
    await expect(page.getByTestId("sync-discovery-ok")).toBeVisible({ timeout: 20_000 });
  } catch (firstError) {
    // Retry the user's Test connection action only when the local server is
    // healthy; a persistent CORS or configuration error still fails.
    const health = await fetch(`${origin}/readyz`).then((response) => response.status).catch(() => 0);
    if (health !== 204) throw new Error(`sync discovery failed and local server health is ${health}`, { cause: firstError });
    await page.getByTestId("sync-test").click();
    await expect(page.getByTestId("sync-discovery-ok")).toBeVisible({ timeout: 20_000 });
  }
  await page.getByTestId("cloud-where-continue").click();
  await expect(page.getByTestId("cloud-setup-signin")).toBeVisible();
}

export async function openPasswordForm(page) {
  await expect(page.getByTestId("sync-discovery-ok")).toBeVisible({ timeout: 20_000 });
  const expand = page.getByTestId("password-auth-expand");
  const card = page.getByTestId("password-auth-card");
  if (!(await expand.or(card).isVisible())) {
    await page.getByTestId("sync-advanced-token-toggle").click();
    await expect(expand.or(card)).toBeVisible({ timeout: 15_000 });
  }
  // A connection-state render can replace the disclosure just as it is clicked.
  // Wait for the actual form and retry only while the collapsed link remains.
  await expect.poll(async () => {
    if (await card.isVisible()) return true;
    if (await expand.isVisible()) await expand.click().catch(() => {});
    return card.isVisible();
  }, { timeout: 30_000, intervals: [500, 1000, 2000] }).toBe(true);
}

// settled is the sync state the first encrypted sync must end on. A device
// still holding the seeded sample ends on "sample-data": nothing is uploaded.
export async function login(page, username, password, expectForeignGate = false, settled = "synced") {
  await unlockIfNeeded(page);
  await openPasswordForm(page);
  const mode = page.getByRole("radio", { name: "Log in", exact: true });
  if ((await mode.getAttribute("aria-checked")) !== "true") await mode.click({ force: true });
  await page.getByTestId("password-auth-username").fill(username);
  await page.getByTestId("password-auth-password").fill(password);
  // Not forced: a forced click lands on whatever is on top, so a toast over the
  // button would silently swallow the sign-in.
  await page.getByTestId("password-auth-submit").click();
  const signedIn = page.getByRole("button", { name: "Sign out", exact: true });
  const error = page.locator(".toast-err").filter({ hasText: /sign.?in|log.?in|password|credentials|account/i });
  await expect.poll(async () => {
    await unlockIfNeeded(page);
    if (await error.isVisible().catch(() => false)) return "error";
    return await signedIn.isVisible().catch(() => false) ? "signed-in" : "pending";
  }, { timeout: 60_000, intervals: [500, 1000] }).not.toBe("pending");
  if (await error.isVisible().catch(() => false)) throw new Error(`password sign-in failed: ${await error.innerText()}`);
  await expect(signedIn).toBeVisible({ timeout: 20_000 });
  if (expectForeignGate) {
    await expect(page.getByTestId("foreign-dataset-gate")).toBeVisible({ timeout: 30_000 });
    return;
  }
  let previousGeneration = "";
  let stable = 0;
  await expect.poll(async () => {
    const generation = await page.evaluate(() => window.cashfluxStoreGet?.("cashflux:dataset:gen") || "");
    stable = generation && generation === previousGeneration ? stable + 1 : 0;
    previousGeneration = generation;
    return stable >= 4;
  }, { timeout: 30_000, intervals: [500] }).toBe(true);
  await protectAndStartEncryptedSync(page, settled);
}

export async function protectAndStartEncryptedSync(page, settled = "synced") {
  const protect = page.getByTestId("sync-enable-passcode");
  const startSync = page.getByTestId("cloud-start-encrypted-sync");
  const pulse = page.getByTestId("sync-pulse");
  await expect.poll(async () => (await protect.isVisible()) || (await startSync.isVisible()) || (await pulse.isVisible()), { timeout: 15_000 }).toBe(true);
  if (await protect.isVisible()) {
    await protect.click();
    await page.locator("#cf-al-pass").fill(E2E_PASSCODE);
    await page.locator("#cf-al-confirm").fill(E2E_PASSCODE);
    await page.locator("#cf-al-ok").click();
  }
  await expect.poll(async () => (await startSync.isVisible()) || (await pulse.isVisible()), { timeout: 15_000 }).toBe(true);
  if (!(await startSync.isVisible())) {
    await waitForSync(page, settled);
    await expect(page.getByTestId("sync-status-card")).toContainText(/encrypted/i);
    return;
  }
  await expect(page.getByTestId("cloud-setup-first")).toBeVisible({ timeout: 15_000 });
  await startSync.click();
  await waitForSync(page, settled);
}

export async function unlockIfNeeded(page) {
  const gate = page.locator("#cf-applock-gate");
  if (await gate.isVisible().catch(() => false)) {
    await page.locator("#cf-applock-input").fill(E2E_PASSCODE);
    await gate.getByRole("button", { name: "Unlock" }).click();
    await expect(gate).toBeHidden({ timeout: 45_000 });
  }
}

export async function signOut(page) {
  const button = page.getByRole("button", { name: "Sign out", exact: true });
  await button.click();
  await expect(page.locator("#cf-dialog-confirm")).toBeVisible();
  await page.locator("#cf-dialog-confirm").click();
  await expect(button).toHaveCount(0, { timeout: 20_000 });
}

export async function waitForSync(page, state = "synced") {
  await expect(page.getByTestId("sync-pulse")).toHaveAttribute("data-sync-state", state, { timeout: 45_000 });
}

export async function addUniqueTransaction(page, name) {
  await nav(page, "/transactions");
  const panel = page.getByTestId("txn-add-amount");
  await page.getByTestId("add-menu-btn").click();
  await page.getByTestId("add-transaction-btn").click();
  await expect(panel).toBeVisible({ timeout: 20_000 });
  await panel.fill("17.43");
  await page.getByTestId("txn-add-payee").fill(name);
  const description = page.getByTestId("txn-add-desc");
  if (await description.isVisible()) await description.fill(name);
  const save = page.getByRole("button", { name: /^save$/i }).last();
  await save.click();
  await expect(page.getByText(name, { exact: true })).toBeVisible({ timeout: 25_000 });
}

// The ledger is the readable record of what this device holds. The saved bytes
// cannot answer that: they are encrypted once App Lock is on, and recent edits
// sit in the record journal rather than the checkpoint.
export async function ledgerEntry(page, text) {
  await nav(page, "/transactions");
  return page.getByText(text, { exact: true });
}

export async function accountSnapshots(request, origin, accessToken) {
  const response = await request.get(`${origin}/v1/account/export`, {
    headers: { Authorization: `Bearer ${accessToken}` },
  });
  expect(response.status(), "account export should read this signed-in user's server copy").toBe(200);
  const body = await response.json();
  const snapshots = body.snapshots || body.Snapshots || [];
  return snapshots.map((snapshot) => {
    const encoded = snapshot.Dataset ?? snapshot.dataset ?? "";
    const bytes = Buffer.from(encoded, "base64");
    let envelope;
    try { envelope = gunzipSync(bytes).toString("utf8"); } catch { envelope = bytes.toString("utf8"); }
    return { workspaceID: snapshot.WorkspaceID ?? snapshot.workspaceId ?? "", envelope };
  });
}

export async function accessToken(page) {
  return page.evaluate(() => window.cashfluxStoreGet?.("cashflux:auth:access-token") || "");
}

export async function reloadReady(page) {
  await page.reload();
  await unlockAndWaitReady(page);
}

// A page opened under App Lock shows the unlock gate before the app can report
// ready, so unlock first and only then wait for the readiness signal.
export async function unlockAndWaitReady(page) {
  await expect.poll(async () => (await page.locator("#cf-applock-gate").isVisible()) || await page.evaluate(() => document.documentElement.getAttribute("data-app-ready") === "true"), { timeout: 20_000 }).toBe(true);
  await unlockIfNeeded(page);
  await page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 45_000 });
}
