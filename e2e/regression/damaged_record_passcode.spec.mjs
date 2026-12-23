// damaged_record_passcode.spec.mjs — verifies that a household protected by an
// app-lock passcode still unlocks and recovers from its checkpoint backup when
// the live encrypted `cashflux:dataset` record in IndexedDB is damaged, keeps
// the damaged bytes in a recovery copy, and continues to reject a wrong passcode.
import { test, expect, nav } from "./fixtures.mjs";

async function openBudgetIncome(app) {
  await nav(app, "/budgets");
  const details = app.getByTestId("budgets-status-details");
  if (!(await details.getAttribute("open"))) {
    await details.locator("summary").click();
  }
  await expect(details).toHaveAttribute("open", "");
}

async function idbKeys(app) {
  return app.evaluate(
    () =>
      new Promise((resolve, reject) => {
        const req = indexedDB.open("cashflux-kv", 1);
        req.onerror = () => reject(req.error);
        req.onsuccess = () => {
          const db = req.result;
          const tx = db.transaction("kv", "readonly");
          const getAll = tx.objectStore("kv").getAllKeys();
          getAll.onerror = () => reject(getAll.error);
          getAll.onsuccess = () => {
            const keys = Array.from(getAll.result).map(String);
            db.close();
            resolve(keys);
          };
        };
      }),
  );
}

async function corruptDatasetRecord(app) {
  return app.evaluate(
    () =>
      new Promise((resolve, reject) => {
        const req = indexedDB.open("cashflux-kv", 1);
        req.onerror = () => reject(req.error);
        req.onsuccess = () => {
          const db = req.result;
          const tx = db.transaction("kv", "readwrite");
          const store = tx.objectStore("kv");
          const getReq = store.get("cashflux:dataset");
          getReq.onerror = () => reject(getReq.error);
          getReq.onsuccess = () => {
            const raw = String(getReq.result || "");
            if (!raw) {
              db.close();
              reject(new Error("cashflux:dataset missing before corruption"));
              return;
            }
            const damaged = raw.slice(0, Math.max(0, raw.length - 12)) + "XXXXXXXXXXXX";
            store.put(damaged, "cashflux:dataset");
            tx.oncomplete = () => {
              db.close();
              resolve(damaged);
            };
            tx.onerror = () => reject(tx.error);
          };
        };
      }),
  );
}

test.describe("storage: passcode-locked household recovers from a damaged dataset record", { tag: "@prod" }, () => {
  test("set passcode → save basis → damage cashflux:dataset → reload → unlock → household recovered", async ({ app }) => {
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

    // Wait until both the live checkpoint and its backup are present in IndexedDB.
    await expect
      .poll(async () => {
        const keys = await idbKeys(app);
        return keys.includes("cashflux:dataset") && keys.includes("cashflux:dataset:checkpoint-backup");
      }, { timeout: 15000 })
      .toBe(true);

    // Damage the encrypted live dataset record on disk while leaving the backup intact.
    await corruptDatasetRecord(app);

    // Reload from root: the passcode gate must still appear.
    await app.evaluate(() => history.pushState({}, "", "/"));
    await app.reload();
    const gateInput = app.locator("#cf-applock-gate input").first();
    await gateInput.waitFor({ state: "visible", timeout: 45000 });

    // A wrong passcode must still be refused.
    await gateInput.fill("wrongpass99");
    await gateInput.press("Enter");
    await app.waitForTimeout(1000);
    await expect(app.locator("#cf-applock-gate")).toBeVisible();

    // The right passcode must unlock and recover the household from its backup.
    await gateInput.fill(PIN);
    await gateInput.press("Enter");
    await app.locator("#cf-applock-gate").waitFor({ state: "hidden", timeout: 15000 });
    await app.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 45000 });
    await app.waitForTimeout(1000);

    await openBudgetIncome(app);
    await expect(app.locator("#main")).toContainText("$6,000.00");
    const reopenBtn = app.locator('[data-testid="budgets-basis-open"]').first();
    await reopenBtn.scrollIntoViewIfNeeded();
    await app.waitForTimeout(900);
    await reopenBtn.click();
    await expect(mode).toHaveValue("fixed");
    await expect(app.locator('[data-testid="budgets-zbb-fixed-amount"]')).toHaveValue("6000");

    // The damaged encrypted bytes must be kept in a journal recovery copy.
    const keysAfterRecovery = await idbKeys(app);
    expect(keysAfterRecovery.some((k) => k.startsWith("cashflux:journal-recovery:"))).toBe(true);

    // A second reload and unlock must open cleanly from the repaired checkpoint.
    await app.evaluate(() => history.pushState({}, "", "/"));
    await app.reload();
    const gateInput2 = app.locator("#cf-applock-gate input").first();
    await gateInput2.waitFor({ state: "visible", timeout: 45000 });
    await gateInput2.fill(PIN);
    await gateInput2.press("Enter");
    await app.locator("#cf-applock-gate").waitFor({ state: "hidden", timeout: 15000 });
    await app.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 45000 });
    await app.waitForTimeout(1000);
    await openBudgetIncome(app);
    await expect(app.locator("#main")).toContainText("$6,000.00");
  });
});
