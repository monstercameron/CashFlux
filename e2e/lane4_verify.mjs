// lane4_verify.mjs — e2e verification for the lane-4 remediation batch:
//   #48 reconciliation discrepancy-resolution toolkit (adjust / investigate /
//       force-complete / save-draft-resume / reopen-last)
//   (later sections appended per task: #77 #55 #57 #63 #58 #53)
// Usage: node e2e/lane4_verify.mjs [port]   (default 8114, lane-4's server)
import { chromium } from "playwright";

const PORT = process.argv[2] || "8114";
const BASE = `http://127.0.0.1:${PORT}`;
const SHOTS = process.env.LANE4_SHOTS || "";
let pass = 0, fail = 0;
const check = (name, ok, detail = "") => {
  console.log(`${ok ? "PASS" : "FAIL"}: ${name}${detail ? " — " + detail : ""}`);
  ok ? pass++ : fail++;
};
const shot = async (page, name) => { if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: false }); };

const browser = await chromium.launch();
const ctx = await browser.newContext({ viewport: { width: 1440, height: 950 }, reducedMotion: "reduce" });
const page = await ctx.newPage();
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));
const nav = async (p) => { await page.evaluate((x) => { history.pushState({}, "", x); dispatchEvent(new PopStateEvent("popstate")); }, p); await page.waitForTimeout(1400); };
const bodyText = async () => await page.locator("body").innerText();

await page.goto(BASE + "/", { waitUntil: "load" });
await page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", { timeout: 90000 });
await page.waitForTimeout(1800);

// ─────────────── #48: reconciliation discrepancy resolution ───────────────
await nav("/accounts");
await page.waitForTimeout(1200);

const startBtn = page.locator('[data-testid^="reconcile-start-btn-"]').first();
check("#48: a reconcile-eligible account row exists", (await startBtn.count()) > 0);
const acctID = (await startBtn.getAttribute("data-testid")).replace("reconcile-start-btn-", "");
const row = page.locator(`[data-testid="acct-row-${acctID}"]`);

const openRecon = async () => {
  await row.locator('button[aria-haspopup="menu"]').first().click();
  await page.waitForTimeout(400);
  await page.locator(`[data-testid="reconcile-start-btn-${acctID}"]`).click();
  await page.waitForTimeout(900); // FlipPanel flip
};
const modal = page.locator('[data-testid="reconcile-statement-mode"]');
const stmtInput = page.locator('[data-testid="reconcile-statement-input"]');

// 1) Mismatched statement → resolution row appears (the CF-02 dead-end is gone).
await openRecon();
check("#48: reconcile modal open", await modal.isVisible());
await stmtInput.fill("999999.99");
await page.waitForTimeout(600);
check("#48: resolve row offered on a difference", await page.locator('[data-testid="reconcile-resolve"]').isVisible());
check("#48: adjust action offered", await page.locator('[data-testid="reconcile-adjust"]').isVisible());
check("#48: investigate action offered", await page.locator('[data-testid="reconcile-investigate"]').isVisible());
check("#48: force-complete action offered", await page.locator('[data-testid="reconcile-force"]').isVisible());
check("#48: save-draft offered in the footer", await page.locator('[data-testid="reconcile-save-draft"]').isVisible());
check("#48: record button withheld while unbalanced", (await page.locator('[data-testid="reconcile-done"]').count()) === 0);
await shot(page, "48-resolve-row");

// 2) Save & finish later → closes; reopening resumes the draft.
await page.locator('[data-testid="reconcile-save-draft"]').click();
await page.waitForTimeout(900);
check("#48: save-draft closes the modal", !(await modal.isVisible().catch(() => false)));
check("#48: save-draft toast", /pick up where you left off/i.test(await bodyText()));
await openRecon();
check("#48: draft re-seeds the statement balance", (await stmtInput.inputValue()) === "999999.99", await stmtInput.inputValue());
check("#48: resumed-draft note shown", await page.locator('[data-testid="reconcile-draft-note"]').isVisible());

// 3) Investigate → jumps to this account's cleared ledger (draft is kept).
await page.locator('[data-testid="reconcile-investigate"]').click();
await page.waitForTimeout(1400);
check("#48: investigate navigates to /transactions", page.url().includes("/transactions"), page.url());
await nav("/accounts");

// 4) Post adjustment → difference hits zero → record → history entry.
await openRecon();
check("#48: draft survived the investigate detour", (await stmtInput.inputValue()) === "999999.99");
const histBefore = await page.locator('[data-testid="reconcile-history-row"]').count();
await page.locator('[data-testid="reconcile-adjust"]').click();
await page.waitForTimeout(900);
check("#48: adjustment posts and balances the difference", await page.locator('[data-testid="reconcile-confirmed"]').isVisible());
check("#48: adjustment toast (undoable)", /adjustment to match the statement/i.test(await bodyText()));
await shot(page, "48-adjusted-balanced");
await page.locator('[data-testid="reconcile-done"]').click();
await page.waitForTimeout(900);
check("#48: record closes the modal", !(await modal.isVisible().catch(() => false)));

// 5) Reopen last → the recorded event pops back out and re-seeds the form.
await openRecon();
const histAfter = await page.locator('[data-testid="reconcile-history-row"]').count();
check("#48: recording added a history row", histAfter === histBefore + 1, `${histBefore} → ${histAfter}`);
check("#48: reopen-last affordance by the history", await page.locator('[data-testid="reconcile-reopen"]').isVisible());
await page.locator('[data-testid="reconcile-reopen"]').click();
await page.waitForTimeout(700);
check("#48: reopen removes the newest history row", (await page.locator('[data-testid="reconcile-history-row"]').count()) === histAfter - 1);
check("#48: reopen re-seeds the statement figure", (await stmtInput.inputValue()).replace(/,/g, "") === "999999.99", await stmtInput.inputValue());
check("#48: reopen toast", /reopened the .* reconciliation/i.test(await bodyText()));

// 6) Force-complete with a fresh difference → confirmed via dialog → history
//    row carries the forced "off by" marker.
await stmtInput.fill("888888.88");
await page.waitForTimeout(600);
await page.locator('[data-testid="reconcile-force"]').click();
await page.waitForTimeout(600);
check("#48: force asks for explicit confirmation", await page.locator("#cf-dialog-confirm").isVisible());
await page.locator("#cf-dialog-confirm").click();
await page.waitForTimeout(1100);
check("#48: force closes the modal", !(await modal.isVisible().catch(() => false)));
check("#48: force toast names the unresolved difference", /unresolved difference/i.test(await bodyText()));
await openRecon();
check("#48: forced history row carries the off-by marker", (await page.locator('[data-testid="reconcile-history-forced"]').count()) > 0);
await shot(page, "48-forced-history");
// tidy: reopen (undo) the forced event so reruns start clean-ish
await page.locator('[data-testid="reconcile-reopen"]').click();
await page.waitForTimeout(500);
await page.keyboard.press("Escape");
await page.waitForTimeout(600);

// ─────────────── #77: Mark all updated — preview + undo ───────────────
await nav("/accounts");
await page.waitForTimeout(1200);
const markAllBtn = page.locator('[data-testid="acct-markall-btn"]');
check("#77: mark-all button present (stale accounts exist)", (await markAllBtn.count()) > 0);
if (await markAllBtn.count()) {
  // Preview: the confirm names the count and the accounts before writing.
  await markAllBtn.click();
  await page.waitForTimeout(500);
  const dlg = await bodyText();
  const previewM = dlg.match(/Mark (\d+) balances? as confirmed just now\? This updates: (.+?)\. You can undo/);
  check("#77: confirm previews the affected count + names", !!previewM, previewM ? `${previewM[1]}: ${previewM[2].slice(0, 60)}` : dlg.slice(0, 120));
  await shot(page, "77-markall-preview");
  // Cancel is a true no-op.
  await page.locator("#cf-dialog-cancel").click();
  await page.waitForTimeout(500);
  check("#77: cancel leaves the stale set untouched", (await markAllBtn.count()) > 0);
  // Confirm applies and the toast carries a live Undo.
  await markAllBtn.click();
  await page.waitForTimeout(500);
  await page.locator("#cf-dialog-confirm").click();
  await page.waitForTimeout(1200);
  check("#77: applied toast", /Marked .* as updated just now/i.test(await bodyText()));
  const undoBtn = page.locator(".toast-undo");
  check("#77: toast offers Undo", (await undoBtn.count()) > 0);
  check("#77: bulk action consumed the stale set", (await markAllBtn.count()) === 0);
  await shot(page, "77-markall-undo-toast");
  await undoBtn.click();
  // A whole-dataset restore + re-render can take a moment; poll up to ~6s.
  let undone = false;
  for (let i = 0; i < 12 && !undone; i++) {
    await page.waitForTimeout(500);
    undone = (await markAllBtn.count()) > 0;
  }
  check("#77: undo restores the stale balances (button returns)", undone);
}

// ─────────────── #55: pre-operation safety checkpoints ───────────────
await nav("/transactions");
await page.waitForTimeout(1500);
const ledgerRow = page.locator('tr[data-testid^="txn-row-"]').first();
await ledgerRow.waitFor({ timeout: 20000 });
const firstRowDesc = (await ledgerRow.locator(".row-desc-text").innerText()).trim();
const descCountBefore = await page.locator(".row-desc-text", { hasText: firstRowDesc }).count();
await ledgerRow.locator('input[type="checkbox"]').click();
await page.waitForTimeout(600);
check("#55: bulk bar appears on selection", (await page.locator('[data-testid="bulk-delete"]').count()) > 0);
await page.locator('[data-testid="bulk-delete"]').click();
await page.waitForTimeout(500);
await page.locator("#cf-dialog-confirm").click();
await page.waitForTimeout(1200);
check("#55: bulk delete applied", /deleted/i.test(await bodyText()));
// The checkpoint ring in Settings → Data now holds a pre-delete snapshot.
await nav("/settings");
await page.waitForTimeout(1200);
await page.locator('.set-tab-strip button', { hasText: "Data" }).first().click();
await page.waitForTimeout(900);
const ckptSection = page.locator('[data-testid="checkpoints-section"]');
check("#55: checkpoints section on the Data tab", await ckptSection.isVisible());
const ckptRow = page.locator('[data-testid="checkpoint-row"]').first();
check("#55: pre-delete checkpoint listed with a plain label",
  (await ckptRow.count()) > 0 && /Before deleting 1 transaction/.test(await ckptRow.innerText()),
  (await ckptRow.count()) ? (await ckptRow.innerText()).split("\n")[0] : "(none)");
await shot(page, "55-checkpoints-list");
// One-click restore brings the deleted transaction back.
await ckptRow.locator('[data-testid="checkpoint-restore"]').click();
await page.waitForTimeout(500);
check("#55: restore confirms first", await page.locator("#cf-dialog-confirm").isVisible());
await page.locator("#cf-dialog-confirm").click();
await page.waitForTimeout(2000);
check("#55: restore toast", /back to just before that operation/i.test(await bodyText()));
await nav("/transactions");
await page.waitForTimeout(1500);
await page.locator('tr[data-testid^="txn-row-"]').first().waitFor({ timeout: 20000 });
const descCountAfter = await page.locator(".row-desc-text", { hasText: firstRowDesc }).count();
check("#55: restored dataset has the deleted transaction back", descCountAfter === descCountBefore, `${descCountBefore} → ${descCountAfter} ("${firstRowDesc}")`);

// ─────────────── #57: import dependability ───────────────
await nav("/documents");
await page.waitForTimeout(1200);
await page.locator('[data-testid="import-type-csv"]').click();
await page.waitForTimeout(800);
const csvArea = page.locator(".doc-form-body textarea").first();
const importBtn = page.locator('.doc-form-body button[type="submit"]').first();
const preflight = page.locator('[data-testid="csv-preflight"]');

// A) Preflight: counts, balance impact, jump warning, in-file duplicate reason.
await csvArea.fill("date,payee,amount\n2026-07-12,Huge Deposit,999999.00\n2026-07-12,Huge Deposit,999999.00\n2026-07-13,Small Coffee,-4.50");
await importBtn.click();
await page.waitForTimeout(900);
check("#57: preflight card appears before any write", await preflight.isVisible());
const counts = await page.locator('[data-testid="csv-preflight-counts"]').innerText().catch(() => "");
check("#57: preflight counts rows + duplicates", /Ready to import 2 new transactions\. 1 duplicate/.test(counts), counts);
check("#57: preflight shows the balance impact", await page.locator('[data-testid="csv-preflight-balance"]').isVisible());
check("#57: implausible jump warned", await page.locator('[data-testid="csv-preflight-jump"]').isVisible());
await page.locator('[data-testid="csv-preflight-dups"] summary').click();
await page.waitForTimeout(400);
check("#57: duplicate row explains WHY it matched", /repeated within this file/.test(await page.locator('[data-testid="csv-preflight-why"]').first().innerText().catch(() => "")));
await shot(page, "57-preflight");
// B) Cancel is a true no-op.
await page.locator('[data-testid="csv-preflight-cancel"]').click();
await page.waitForTimeout(500);
check("#57: cancel drops the staged import", !(await preflight.isVisible().catch(() => false)));

// C) A real import: confirm → richer summary with the balance move.
await csvArea.fill("date,payee,amount\n2026-07-12,Lane4 Import A,-12.34");
await importBtn.click();
await page.waitForTimeout(900);
await page.locator('[data-testid="csv-preflight-confirm"]').click();
await page.waitForTimeout(1200);
const csvMsg = await page.locator('[data-testid="csv-import-msg"]').innerText().catch(() => "");
check("#57: summary states the balance move", /Balance moved .* → /.test(csvMsg), csvMsg.slice(0, 120));

// D) Import history lists the run with counts + a per-run roll-back.
const histRow = page.locator('[data-testid="import-history-row"]').first();
check("#57: import history section renders", await page.locator('[data-testid="import-history"]').isVisible());
check("#57: newest run shows kind + result", /CSV import/.test(await histRow.innerText().catch(() => "")) && /1 transaction imported/.test(await histRow.innerText().catch(() => "")), (await histRow.innerText().catch(() => "")).replace(/\n/g, " · "));
check("#57: run offers roll-back while its checkpoint lives", (await histRow.locator('[data-testid="import-rollback"]').count()) > 0);
await shot(page, "57-import-history");

// E) Transfer-pair detection: an incoming mirror of the row just imported.
await csvArea.fill("date,payee,amount,account\n2026-07-13,Pair Echo,12.34,Rewards Credit Card");
await importBtn.click();
await page.waitForTimeout(900);
check("#57: incoming transfer leg detected against the ledger", (await page.locator('[data-testid="csv-preflight-pair"]').count()) > 0 && /Lane4 Import A/.test(await page.locator('[data-testid="csv-preflight-pair"]').first().innerText().catch(() => "")));
await page.locator('[data-testid="csv-preflight-cancel"]').click();
await page.waitForTimeout(400);

// F) Roll back the import from its history row.
await histRow.locator('[data-testid="import-rollback"]').click();
await page.waitForTimeout(500);
await page.locator("#cf-dialog-confirm").click();
await page.waitForTimeout(2000);
check("#57: roll-back restores pre-import data", /Rolled back/.test(await bodyText()));

// ─────────────── #63: transaction trust details ───────────────
// (a) Record a real reconciliation so the ✓✓ reconciled chip has data: open the
// reconcile modal, post an adjustment to zero the difference, record it.
await nav("/accounts");
await page.waitForTimeout(1200);
await openRecon();
await stmtInput.fill("777777.77");
await page.waitForTimeout(600);
await page.locator('[data-testid="reconcile-adjust"]').click();
await page.waitForTimeout(900);
await page.locator('[data-testid="reconcile-done"]').click();
await page.waitForTimeout(1000);
await nav("/transactions");
await page.waitForTimeout(1500);
await page.locator('tr[data-testid^="txn-row-"]').first().waitFor({ timeout: 20000 });
check("#63: reconciled rows wear the ✓✓ chip (distinct from cleared)", (await page.locator('[data-testid="txn-reconciled-badge"]').count()) > 0);

// (b) Edit a transaction → durable saved confirmation names the balance impact.
const editRow = page.locator('tr[data-testid^="txn-row-"]').first();
const editRowID = (await editRow.getAttribute("data-testid")).replace("txn-row-", "");
await editRow.click();
await page.waitForTimeout(1000);
check("#63: edit modal open", await page.locator('[data-testid="txn-edit-form"]').isVisible());
const descInput = page.locator('[data-testid="txn-edit-form"] input[type="text"]').first();
await descInput.fill("Lane4 trust edit");
await page.locator('[data-testid="txn-edit-save"]').click();
await page.waitForTimeout(1000);
check("#63: saved confirmation states the account's new balance", /Saved — .* is now .*\d/.test(await bodyText()), (await bodyText()).match(/Saved[^\n]*/)?.[0]);
await shot(page, "63-saved-impact");

// (c) Per-transaction history panel from the row kebab.
await page.locator(`[data-testid="txn-kebab-${editRowID}"]`).click();
await page.waitForTimeout(500);
await page.locator(`[data-testid="txn-row-${editRowID}"] [data-testid="txn-history-open"]`).click();
await page.waitForTimeout(1000);
check("#63: history panel opens", await page.locator('[data-testid="txn-history-panel"]').isVisible());
const histText = await page.locator('[data-testid="txn-history-panel"]').innerText().catch(() => "");
check("#63: the edit is recorded with before → after detail", /Lane4 trust edit/.test(histText) || /→/.test(histText), histText.slice(0, 140).replace(/\n/g, " · "));
await shot(page, "63-history-panel");
await page.keyboard.press("Escape");
await page.waitForTimeout(700);

// (d) Percentage splits verified from the live surface (recently-landed mode).
await page.locator(`[data-testid="txn-kebab-${editRowID}"]`).click();
await page.waitForTimeout(500);
const splitItem = page.locator(`[data-testid="txn-row-${editRowID}"] [data-testid="txn-split-open"]`);
if (await splitItem.count()) {
  await splitItem.click();
  await page.waitForTimeout(1000);
  await page.locator('[data-testid="split-mode-percent"]').click();
  await page.waitForTimeout(500);
  check("#63: percent split mode engages", (await page.locator('[data-testid="split-mode-percent"]').getAttribute("aria-pressed")) === "true");
  const remText = await page.locator('[data-testid="split-remainder"]').innerText().catch(() => "");
  check("#63: percent mode balances against 100%", /Balanced|% left to assign/.test(remText), remText);
  await page.keyboard.press("Escape");
  await page.waitForTimeout(700);
} else {
  check("#63: percent split mode engages", false, "split menu entry missing");
}

// (e) Transfer semantics sentence in the transfer form.
await nav("/accounts");
await page.waitForTimeout(1200);
const xferBtn = page.locator('[data-testid^="transfer-start-btn-"]').first();
const xferAcctID = (await xferBtn.getAttribute("data-testid")).replace("transfer-start-btn-", "");
const xferRow = page.locator(`[data-testid="acct-row-${xferAcctID}"]`);
await xferRow.locator('button[aria-haspopup="menu"]').first().click();
await page.waitForTimeout(400);
await xferBtn.click();
await page.waitForTimeout(900);
const xferForm = page.locator(`#acct-transfer-form-${xferAcctID}`);
check("#63: transfer form open", await xferForm.isVisible());
// Pick the first real destination, then type an amount.
// The destination is an account picker; its open list is portalled to <body>.
const toSelect = xferForm.locator('[data-testid="acct-xfer-to-select"]');
await toSelect.click();
const toPickerID = await toSelect.getAttribute("id");
await page.locator(`#${toPickerID}-listbox [role="option"]`).filter({ hasNotText: /^Choose/ }).first().click();
await page.waitForTimeout(400);
await xferForm.locator('input[type="number"]').fill("50");
await page.waitForTimeout(600);
check("#63: transfer semantics sentence present", await page.locator('[data-testid="xfer-semantics"]').isVisible());
check("#63: semantics say it isn't spending", /not spending|doesn't count as spending|neither side counts as spending|debt payment/.test(await page.locator('[data-testid="xfer-semantics"]').innerText().catch(() => "")));
await shot(page, "63-transfer-semantics");
await page.keyboard.press("Escape");
await page.waitForTimeout(600);

// ─────────────── #58: receipt-to-transaction matching ───────────────
// Seed an existing card charge via CSV, then review a matching "receipt"
// (statement-parsed, so no AI key is needed) and attach instead of creating.
await nav("/documents");
await page.waitForTimeout(1200);
await page.locator('[data-testid="import-type-csv"]').click();
await page.waitForTimeout(800);
await page.locator(".doc-form-body textarea").first().fill("date,payee,amount\n2026-07-15,COSTCO WHOLESALE,-87.42");
await page.locator('.doc-form-body button[type="submit"]').first().click();
await page.waitForTimeout(900);
await page.locator('[data-testid="csv-preflight-confirm"]').click();
await page.waitForTimeout(1200);
// Parse the receipt's lines through the statement path into the review draft.
await page.locator('[data-testid="import-back-types"]').click().catch(() => {});
await page.waitForTimeout(500);
await page.locator('[data-testid="import-type-stmt"]').click();
await page.waitForTimeout(800);
await page.locator(".doc-form-body textarea").first().fill("date,description,amount\n2026-07-15,Milk,-50.00\n2026-07-15,Paper Towels,-37.42");
await page.locator('.doc-form-body button[type="submit"]').first().click();
await page.waitForTimeout(1500);
// Receipt mode: total auto-sums (87.42); name the merchant so the match scores.
await page.locator('[aria-label="Import as one receipt (split across categories)"]').click();
await page.waitForTimeout(600);
await page.locator('input[aria-label="Store name (optional)"]').fill("Costco");
await page.waitForTimeout(800);
const matchOffer = page.locator('[data-testid="receipt-match-offer"]');
check("#58: attach-to-existing offer appears on an amount+date match", await matchOffer.isVisible());
const matchRow = page.locator('[data-testid="receipt-match-row"]').first();
const matchTxt = await matchRow.innerText().catch(() => "");
check("#58: candidate names the existing charge + why", /COSTCO WHOLESALE/.test(matchTxt) && /same day/.test(matchTxt) && /merchant matches/.test(matchTxt), matchTxt.replace(/\n/g, " · "));
await shot(page, "58-match-offer");
await matchRow.locator('[data-testid="receipt-match-attach"]').click();
await page.waitForTimeout(1200);
check("#58: attach confirms without creating a row", /Attached the receipt to "COSTCO WHOLESALE"/.test(await bodyText()));
// The ledger still has exactly ONE Costco charge — now carrying the split.
// (#48's investigate step persisted an account+cleared filter; clear it first.)
await nav("/transactions");
await page.waitForTimeout(1500);
const clearBtn = page.locator("button", { hasText: "Clear filters" }).first();
if (await clearBtn.count()) { await clearBtn.click(); await page.waitForTimeout(1000); }
await page.locator('tr[data-testid^="txn-row-"]').first().waitFor({ timeout: 20000 });
const costcoRows = await page.locator(".row-desc-text", { hasText: "COSTCO WHOLESALE" }).count();
check("#58: no duplicate created — one Costco charge in the ledger", costcoRows === 1, `count=${costcoRows}`);

// ─────────────── #53: data health — local integrity check ───────────────
// Baseline: the section renders on Settings → Data.
await nav("/settings");
await page.waitForTimeout(1200);
await page.locator('.set-tab-strip button', { hasText: "Data" }).first().click();
await page.waitForTimeout(900);
check("#53: data-health section on the Data tab", await page.locator('[data-testid="data-health-section"]').isVisible());
const baselineRows = await page.locator('[data-testid="data-health-row"]').count();

// Seed a real inconsistency: un-clear the reconciled adjustment row (#63
// renamed it "Lane4 trust edit"), so the cleared history drifts from the
// recorded statement balance.
await nav("/transactions");
await page.waitForTimeout(1500);
const driftRow = page.locator('tr[data-testid^="txn-row-"]', { hasText: "Lane4 trust edit" }).first();
await driftRow.waitFor({ timeout: 20000 });
await driftRow.locator('input[type="checkbox"]').click();
await page.waitForTimeout(600);
await page.locator('[data-testid="bulk-mark-uncleared"]').click();
await page.waitForTimeout(1200);

await nav("/settings");
await page.waitForTimeout(1200);
await page.locator('.set-tab-strip button', { hasText: "Data" }).first().click();
await page.waitForTimeout(900);
const healthRows = page.locator('[data-testid="data-health-row"]');
check("#53: the drift is detected", (await healthRows.count()) > baselineRows, `${baselineRows} → ${await healthRows.count()}`);
const driftFinding = page.locator('[data-testid="data-health-row"]', { hasText: "was reconciled at" }).first();
check("#53: finding explains the reconciliation drift in plain English", (await driftFinding.count()) > 0, (await driftFinding.innerText().catch(() => "")).replace(/\n/g, " · ").slice(0, 140));
await shot(page, "53-data-health");
// Drill-through lands where the problem lives.
await driftFinding.locator('[data-testid="data-health-drill"]').click();
await page.waitForTimeout(1200);
check("#53: drill-through navigates to the entity's page", page.url().includes("/accounts"), page.url());

console.log(`\npageerrors: ${errors.length} ${errors.slice(0, 3).join(" | ")}`);
console.log(`RESULT: ${pass} passed, ${fail} failed`);
await browser.close();
process.exit(fail === 0 ? 0 : 1);
