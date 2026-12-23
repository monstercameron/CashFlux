// Proof-only browser check for sync conflict resolution on main:
// reproduces a real two-device competing conflict against the real test server,
// observes what the user sees when pressing "Merge both copies", and verifies
// whether "Replace with saved device copy" (keep this device) and "Use server copy"
// still resolve the conflict without losing data.
import { test, expect, boot, nav, openVia } from "./fixtures.mjs";
import {
  startServer,
  createPasswordAccount,
  configureRemote,
  login,
  waitForSync,
  startWithAccount,
  addUniqueTransaction,
} from "./sv0_helpers.mjs";

let server;
test.beforeAll(async () => { server = await startServer(); });
test.afterAll(async () => { await server?.stop(); });

async function readConflictState(page) {
  return page.evaluate(() => {
    const status = JSON.parse(window.cashfluxStoreGet?.("cashflux:sync-status") || "{}");
    const owner = JSON.parse(window.cashfluxStoreGet?.("cashflux:dataset-owner") || "{}");
    const reg = JSON.parse(window.cashfluxStoreGet?.("cashflux:workspaces") || "{}");
    const wsId = reg.activeId || "default";
    const v2Key = owner.serverId && owner.userId
      ? `cashflux:v2:conflict:${owner.serverId}:${owner.userId}:${wsId}`
      : "";
    const v2Raw = v2Key ? (window.cashfluxStoreGet?.(v2Key) || "") : "";
    let v2 = null;
    try { if (v2Raw) v2 = JSON.parse(v2Raw); } catch {}
    const pulseEl = document.querySelector('[data-testid="sync-pulse"]');
    return {
      status,
      owner,
      wsId,
      v2Key,
      hasV2Conflict: !!v2,
      v2RequiresReview: Boolean(v2?.requiresReview),
      pulseState: pulseEl?.getAttribute("data-sync-state") || "",
    };
  });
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

async function createCompetingConflict(app, browser, request, tag) {
  app.on("pageerror", err => console.error(`MERGE_CHECK_${tag} app pageerror:`, String(err)));
  app.on("console", msg => {
    const t = msg.text();
    if (msg.type() === "error" || /sync|conflict|resolve|merge|keep|server|notice/i.test(t)) {
      if (!/ERR_CONNECTION_REFUSED|404 \(Not Found\)|403 \(Forbidden\)/.test(t)) {
        console.log(`MERGE_CHECK_${tag} app console.${msg.type()}:`, t);
      }
    }
  });
  await app.clock.setFixedTime(new Date());
  const suffix = `${tag}-${crypto.randomUUID().slice(0, 6)}`;
  const username = `merge-chk-${suffix}`;
  const password = `CashFlux-${suffix}-Pass!`;
  await createPasswordAccount(request, server.origin, username, password);
  await startWithAccount(app, `Account ${suffix}`);
  await configureRemote(app, server.origin);
  await login(app, username, password);
  console.log(`MERGE_CHECK_${tag} app logged in, adding original txn`);
  await addUniqueTransaction(app, `Original ${suffix}`);
  await waitForSync(app);
  console.log(`MERGE_CHECK_${tag} app original synced`);

  const row = app.locator('tr[data-testid^="txn-row-"]').filter({ hasText: `Original ${suffix}` }).first();
  const transactionID = (await row.getAttribute("data-testid")).slice("txn-row-".length);

  const otherContext = await browser.newContext({ baseURL: new URL(app.url()).origin, reducedMotion: "reduce" });
  const other = await otherContext.newPage();
  other.on("pageerror", err => console.error(`MERGE_CHECK_${tag} other pageerror:`, String(err)));
  other.on("console", msg => {
    const t = msg.text();
    if (msg.type() === "error" || /sync|conflict|resolve|merge|keep|server|notice/i.test(t)) {
      if (!/ERR_CONNECTION_REFUSED|404 \(Not Found\)|403 \(Forbidden\)/.test(t)) {
        console.log(`MERGE_CHECK_${tag} other console.${msg.type()}:`, t);
      }
    }
  });
  await boot(other);
  await other.clock.setFixedTime(new Date());
  await configureRemote(other, server.origin);
  await login(other, username, password);
  console.log(`MERGE_CHECK_${tag} other logged in`);
  await nav(other, "/transactions");
  await expect(other.getByTestId(`txn-row-${transactionID}`)).toBeVisible({ timeout: 60000 });

  await app.context().setOffline(true);
  await otherContext.setOffline(true);

  await editPayee(app, transactionID, `First ${suffix}`);
  await addUniqueTransaction(app, `OnlyA ${suffix}`);

  await editPayee(other, transactionID, `Second ${suffix}`);
  await addUniqueTransaction(other, `OnlyB ${suffix}`);

  await app.context().setOffline(false);
  await otherContext.setOffline(false);
  console.log(`MERGE_CHECK_${tag} both online, waiting for conflict`);

  let conflictWho = "";
  let lastSnapshot = null;
  try {
    await expect.poll(async () => {
      const [sA, sB] = await Promise.all([readConflictState(app), readConflictState(other)]);
      lastSnapshot = { A: sA, B: sB };
      if (sA.hasV2Conflict && sA.v2RequiresReview) {
        conflictWho = "A";
        return true;
      }
      if (sB.hasV2Conflict && sB.v2RequiresReview) {
        conflictWho = "B";
        return true;
      }
      return false;
    }, { timeout: 90000, intervals: [500, 1000, 2000] }).toBe(true);
  } catch (err) {
    console.error(`MERGE_CHECK_${tag.toUpperCase()} poll timed out, last state:`, JSON.stringify(lastSnapshot));
    throw err;
  }

  console.log(`MERGE_CHECK_${tag.toUpperCase()} v2 conflict reached on ${conflictWho}:`, JSON.stringify(lastSnapshot[conflictWho]));

  // Close/stop the non-conflicting device so it does not keep mutating or hold
  // an offline keepalive while we verify conflict actions on conflictPage.
  const conflictPage = conflictWho === "A" ? app : other;
  const localEdited = conflictWho === "A" ? `First ${suffix}` : `Second ${suffix}`;
  const localUnique = conflictWho === "A" ? `OnlyA ${suffix}` : `OnlyB ${suffix}`;
  const remoteEdited = conflictWho === "A" ? `Second ${suffix}` : `First ${suffix}`;
  const remoteUnique = conflictWho === "A" ? `OnlyB ${suffix}` : `OnlyA ${suffix}`;

  let otherClosed = false;
  if (conflictWho === "A") {
    await otherContext.close();
    otherClosed = true;
  } else {
    await app.context().setOffline(true);
  }

  return {
    suffix,
    username,
    password,
    transactionID,
    otherContext: otherClosed ? null : otherContext,
    conflictWho,
    conflictPage,
    localEdited,
    localUnique,
    remoteEdited,
    remoteUnique,
  };
}

async function openConflictModal(page, label) {
  await nav(page, "/settings");
  await page.locator(".settings-page .set-tab-strip button", { hasText: "Cloud" }).first().click();
  await expect(page.getByTestId("sync-status-card")).toBeVisible({ timeout: 20000 });

  const reviewBtn = page.getByTestId("cloud-review-conflicts").first();
  const entryBtn = page.getByTestId("cloud-conflicts-entry").first();
  const syncNowBtn = page.getByTestId("sync-now").first();

  await expect.poll(async () => {
    if (await reviewBtn.isVisible().catch(() => false)) return "review";
    if (await entryBtn.isVisible().catch(() => false)) return "entry";
    // If legacy sync briefly overwrote sync-status to "synced" while the v2
    // conflict checkpoint is still saved, clicking Sync now asks v2 to re-check
    // its stored conflict and immediately restores state="conflict".
    if (await syncNowBtn.isVisible().catch(() => false) && await syncNowBtn.isEnabled().catch(() => false)) {
      await syncNowBtn.click().catch(() => {});
    }
    return "waiting";
  }, { timeout: 30000, intervals: [500, 1000, 1500] }).not.toBe("waiting");

  const st = await readConflictState(page);
  console.log(`MERGE_CHECK_${label} before opening modal:`, JSON.stringify(st));

  if (await reviewBtn.isVisible().catch(() => false)) {
    await reviewBtn.click();
  } else {
    await entryBtn.click();
  }
  await expect(page.getByTestId("cloud-conflict-review")).toBeVisible({ timeout: 20000 });
}

test("merge is refused in real browser; Replace with saved device copy (keep this device) still works", async ({ app, browser, request }) => {
  test.setTimeout(180000);
  app.setDefaultTimeout(30000);
  const ctx = await createCompetingConflict(app, browser, request, "keep");
  try {
    const page = ctx.conflictPage;
    await openConflictModal(page, "KEEP");
    await expect(page.getByTestId("sync-conflict-diff")).toBeVisible({ timeout: 15000 });
    const diffText = await page.getByTestId("sync-conflict-diff").innerText();
    console.log("MERGE_CHECK_KEEP diff:", JSON.stringify(diffText));

    const mergeBtn = page.getByTestId("sync-conflict-merge");
    await expect(mergeBtn).toBeVisible();
    await mergeBtn.click();

    const notice = page.getByTestId("app-notice");
    await expect(notice).toBeVisible({ timeout: 20000 });
    const mergeNoticeText = (await notice.locator(".toast-msg").innerText()).trim();
    const isErrToast = await notice.evaluate(el => el.classList.contains("toast-err"));
    console.log("MERGE_CHECK_KEEP after clicking Merge:", JSON.stringify({ isErrToast, mergeNoticeText }));

    expect(isErrToast).toBe(true);
    expect(mergeNoticeText).toContain("Couldn't merge copies:");
    expect(mergeNoticeText).toContain("client data changed since the conflict was saved; merge is paused to protect your changes");

    // Conflict checkpoint must still be present (not cleared by failed merge).
    const afterFailedMerge = await readConflictState(page);
    console.log("MERGE_CHECK_KEEP state after failed merge:", JSON.stringify(afterFailedMerge));
    expect(afterFailedMerge.hasV2Conflict).toBe(true);

    // Now resolve via "Replace with saved device copy" (keep this device).
    await openConflictModal(page, "KEEP_RETRY");
    await page.getByTestId("cloud-conflict-other-choices").click();
    const keepBtn = page.getByTestId("sync-conflict-keep-local");
    await expect(keepBtn).toBeVisible({ timeout: 10000 });
    await keepBtn.click();
    console.log("MERGE_CHECK_KEEP clicked keep-local; immediate state:", JSON.stringify({
      conflict: await readConflictState(page),
      modalVisible: await page.getByTestId("cloud-conflict-review").isVisible().catch(() => false),
      confirmVisible: await page.locator("#cf-dialog-confirm").isVisible().catch(() => false),
      noticeText: await page.getByTestId("app-notice").locator(".toast-msg").innerText().catch(() => ""),
    }));

    // Wait for either the success toast or conflict clearing, logging state if it stalls.
    try {
      await expect.poll(async () => {
        const st = await readConflictState(page);
        const txt = (await page.getByTestId("app-notice").locator(".toast-msg").innerText().catch(() => "")).trim();
        return { hasV2Conflict: st.hasV2Conflict, txt };
      }, { timeout: 45000, intervals: [500, 1000, 2000] }).toMatchObject({ hasV2Conflict: false });
    } catch (err) {
      console.log("MERGE_CHECK_KEEP after 45s wait, state:", JSON.stringify({
        conflict: await readConflictState(page),
        modalVisible: await page.getByTestId("cloud-conflict-review").isVisible().catch(() => false),
        confirmVisible: await page.locator("#cf-dialog-confirm").isVisible().catch(() => false),
        noticeText: await page.getByTestId("app-notice").locator(".toast-msg").innerText().catch(() => ""),
      }));
      throw err;
    }
    const keepNoticeText = (await page.getByTestId("app-notice").locator(".toast-msg").innerText().catch(() => "")).trim();
    console.log("MERGE_CHECK_KEEP after Keep Local:", JSON.stringify(keepNoticeText));
    console.log("MERGE_CHECK_KEEP state after Keep Local:", JSON.stringify(await readConflictState(page)));

    await nav(page, "/transactions");
    await expect(page.getByTestId(`txn-row-${ctx.transactionID}`)).toContainText(ctx.localEdited, { timeout: 30000 });
    await expect(page.getByText(ctx.localUnique, { exact: true })).toBeVisible({ timeout: 30000 });

    // Verify a fresh device signing in receives the kept local copy from the server with nothing lost.
    const verifyContext = await browser.newContext({ baseURL: new URL(app.url()).origin, reducedMotion: "reduce" });
    try {
      const verifyPage = await verifyContext.newPage();
      await boot(verifyPage);
      await verifyPage.clock.setFixedTime(new Date());
      await configureRemote(verifyPage, server.origin);
      await login(verifyPage, ctx.username, ctx.password);
      await nav(verifyPage, "/transactions");
      await expect(verifyPage.getByTestId(`txn-row-${ctx.transactionID}`)).toContainText(ctx.localEdited, { timeout: 60000 });
      await expect(verifyPage.getByText(ctx.localUnique, { exact: true })).toBeVisible({ timeout: 30000 });
      console.log("MERGE_CHECK_KEEP fresh third device verified: keep-local synced cleanly with zero local loss");
    } finally {
      await verifyContext.close();
    }
  } finally {
    await ctx.otherContext?.close();
  }
});

test("merge is refused in real browser; Use server copy still works", async ({ app, browser, request }) => {
  test.setTimeout(180000);
  app.setDefaultTimeout(30000);
  const ctx = await createCompetingConflict(app, browser, request, "srv");
  try {
    const page = ctx.conflictPage;
    await openConflictModal(page, "SRV");
    await expect(page.getByTestId("sync-conflict-diff")).toBeVisible({ timeout: 15000 });

    await page.getByTestId("sync-conflict-merge").click();
    const notice = page.getByTestId("app-notice");
    await expect(notice).toBeVisible({ timeout: 20000 });
    const mergeNoticeText = (await notice.locator(".toast-msg").innerText()).trim();
    const isErrToast = await notice.evaluate(el => el.classList.contains("toast-err"));
    console.log("MERGE_CHECK_SRV after clicking Merge:", JSON.stringify({ isErrToast, mergeNoticeText }));

    expect(isErrToast).toBe(true);
    expect(mergeNoticeText).toContain("Couldn't merge copies:");
    expect(mergeNoticeText).toContain("client data changed since the conflict was saved; merge is paused to protect your changes");

    const afterFailedMerge = await readConflictState(page);
    expect(afterFailedMerge.hasV2Conflict).toBe(true);

    // Record the server copy's transactions from the conflict checkpoint so we
    // can assert "Use server copy" applies the exact server dataset cleanly.
    const serverPayees = await page.evaluate(() => {
      const owner = JSON.parse(window.cashfluxStoreGet?.("cashflux:dataset-owner") || "{}");
      const reg = JSON.parse(window.cashfluxStoreGet?.("cashflux:workspaces") || "{}");
      const key = `cashflux:v2:conflict:${owner.serverId}:${owner.userId}:${reg.activeId || "default"}`;
      const raw = window.cashfluxStoreGet?.(key) || "";
      const c = raw ? JSON.parse(raw) : null;
      const srv = c?.serverJson || {};
      return (srv.transactions || []).map(t => t.payee).filter(Boolean);
    });
    console.log("MERGE_CHECK_SRV expected server payees:", JSON.stringify(serverPayees));

    // Reopen and resolve via "Use server copy".
    await openConflictModal(page, "SRV_RETRY");
    await page.getByTestId("cloud-conflict-other-choices").click();
    const useServerBtn = page.getByTestId("sync-conflict-use-server");
    await expect(useServerBtn).toBeVisible({ timeout: 10000 });
    await useServerBtn.click();

    await expect(page.locator("#cf-dialog-confirm")).toBeVisible({ timeout: 15000 });
    // Check whether the conflict modal covers #cf-dialog-confirm (real browser stacking check).
    const hitCheck = await page.evaluate(() => {
      const btn = document.getElementById("cf-dialog-confirm");
      if (!btn) return { found: false };
      const r = btn.getBoundingClientRect();
      const topEl = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return {
        found: true,
        coveredByModal: topEl !== btn && !btn.contains(topEl),
        topTag: topEl?.tagName || "",
        topClass: topEl?.className || "",
        topTestID: topEl?.getAttribute?.("data-testid") || "",
        topText: (topEl?.textContent || "").trim().slice(0, 80),
      };
    });
    console.log("MERGE_CHECK_SRV confirm dialog hit-test:", JSON.stringify(hitCheck));
    if (hitCheck.coveredByModal) {
      // Close the covering conflict-review modal to see if the confirm dialog
      // underneath becomes clickable and succeeds.
      await page.getByTestId("cloud-conflict-close").click();
      await expect(page.getByTestId("cloud-conflict-review")).toBeHidden({ timeout: 10000 });
    }
    await page.locator("#cf-dialog-confirm").click();

    await expect.poll(async () => (await readConflictState(page)).hasV2Conflict, { timeout: 30000 }).toBe(false);
    const serverNoticeText = (await page.getByTestId("app-notice").locator(".toast-msg").innerText().catch(() => "")).trim();
    console.log("MERGE_CHECK_SRV after Use Server:", JSON.stringify(serverNoticeText));
    console.log("MERGE_CHECK_SRV state after Use Server:", JSON.stringify(await readConflictState(page)));

    await nav(page, "/transactions");
    expect(serverPayees.length).toBeGreaterThan(0);
    for (const payee of serverPayees) {
      await expect(page.getByText(payee, { exact: true }).first()).toBeVisible({ timeout: 30000 });
    }
    console.log("MERGE_CHECK_SRV local verified: use-server succeeded with all server records intact");
  } finally {
    await ctx.otherContext?.close();
  }
});
