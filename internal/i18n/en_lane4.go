// SPDX-License-Identifier: MIT

package i18n

// lane4Keys holds English strings added by the 2026-07-17 lane-4 remediation
// batch (#48 reconciliation resolution toolkit, #77 mark-all preview/undo,
// #55 checkpoints, #57 import dependability, #63 transaction trust, #58
// receipt matching, #53 data health). Merged via init so the shared en.go is
// never touched by this concurrent lane.
var lane4Keys = Catalog{
	// #48 — reconciliation discrepancy resolution (QA R3 CF-02).
	// %s = the statement closing date the user typed.
	"accounts.reconAdjustDesc": "Reconciliation adjustment (statement %s)",
	// %s = the formatted adjustment amount.
	"accounts.reconAdjustPosted": "Posted a %s balance correction to match the statement.",
	"accounts.reconAdjustAction": "Post correction",
	// %s = the formatted unresolved difference.
	"accounts.reconForceConfirm":  "Finish reconciling with a %s difference still unresolved? The gap will be recorded in this account's history.",
	"accounts.reconForceRecorded": "Reconciliation recorded with a %s unresolved difference.",
	"accounts.reconForceAction":   "Finish with difference",
	"accounts.reconDraftSaved":    "Saved — this reconciliation will pick up where you left off.",
	"accounts.reconSaveDraft":     "Save & finish later",
	// %s = the reopened statement's date.
	"accounts.reconReopened":     "Reopened the %s reconciliation — its figures are back in the form.",
	"accounts.reconReopenAction": "Reopen last",
	"accounts.reconInvestigate":  "Investigate cleared",
	"accounts.reconResolveHint":  "Doesn't match yet? Post a balance correction for the difference, dig into the cleared transactions, or finish with the gap noted.",
	// %s = the formatted difference recorded on a forced reconciliation.
	"accounts.reconForcedTag": "off by %s",
	"accounts.reconDraftNote": "Resumed from your saved draft.",

	// #77 — Mark-all-updated preview. %s = the leading names, %d = how many more beyond them.
	"accounts.markAllMore": "%s and %d more",

	// #55 — pre-operation safety checkpoints (Settings → Data).
	"ckpt.section":     "Safety checkpoints",
	"ckpt.sectionHint": "Taken automatically before imports and bulk changes — restore one to roll everything back to just before that operation.",
	"ckpt.empty":       "No checkpoints yet. One is saved automatically before each import or bulk change.",
	// %d = blob size in KB.
	"ckpt.sizeKB":       "%d KB",
	"ckpt.restoreBtn":   "Restore",
	"ckpt.restoreTitle": "Replace the current data with this checkpoint",
	// %s = the checkpoint's label.
	"ckpt.restoreConfirm": "Restore \"%s\"? Everything changed since that checkpoint will be lost.",
	"ckpt.restored":       "Restored \"%s\" — your data is back to just before that operation.",
	"ckpt.restoreErr":     "Couldn't restore that checkpoint.",
	// %s = the checkpoint's label.
	"ckpt.deleteAria": "Delete checkpoint %s",
	// Labels stamped on the checkpoints themselves. %s = a "N things" phrase.
	"ckpt.beforeApplyRules":    "Before applying rules to %s",
	"ckpt.beforeBulkDelete":    "Before deleting %s",
	"ckpt.beforeBulkRecat":     "Before recategorizing %s",
	"ckpt.beforeCoverAll":      "Before covering overspending across %s",
	"ckpt.beforeAllocation":    "Before applying %s from the allocation",
	"ckpt.beforeCSVImport":     "Before a CSV import",
	"ckpt.beforeDocImport":     "Before importing %s from a document",
	"ckpt.beforeReceiptImport": "Before importing a receipt",
	"ckpt.beforeSync":          "Before syncing changes from another device",
	"ckpt.beforeReplaced":      "Before an older copy replaced entries",

	// #57 — import dependability: preflight preview, why-matched duplicates,
	// transfer-pair detection, richer summaries, per-run roll-back.
	// %s = "N new transactions", %d = duplicate count.
	"documents.preflightCounts":               "Ready to import %s. Possible duplicates: %d.",
	"documents.preflightCountsNoDuplicates":   "Ready to import %s.",
	"documents.preflightCountsWithDuplicates": "Ready to import %s. Skip duplicate rows (%d).",
	// %s ×4 = account name, balance before, balance after, signed net.
	"documents.preflightBalance":  "%s: %s → %s (%s).",
	"documents.preflightJumpWarn": "This is a big jump for this account — double-check the file (and its sign convention) before importing.",
	// %d = duplicate count.
	"documents.preflightWhyDups":   "Why are %d rows duplicates?",
	"documents.preflightDupLedger": "already in your ledger (same date, amount, and description)",
	"documents.preflightDupBatch":  "repeated within this file",
	// %d = how many more beyond the shown sample.
	"documents.preflightMoreDups": "…and %d more.",
	// %d = detected pair count.
	"documents.preflightPairs": "%d rows look like transfers you already recorded in another account — importing them may double-count the move:",
	// %s ×3 = incoming desc, amount, matching existing desc.
	"documents.preflightPairLine": "\"%s\" (%s) mirrors \"%s\"",
	// %d = new-row count.
	"documents.preflightImportNow": "Import rows (%d)",
	// %s ×2 = balance before, balance after.
	"documents.balanceMoved":   "Balance moved %s → %s.",
	"documents.historyHeading": "Recent imports",
	"documents.historyHint":    "Each run's full result — Roll back restores your data to just before that import.",
	"documents.historyKindCSV": "CSV import",
	"documents.historyKindDoc": "Document import",
	// %s = "N transactions".
	"documents.historyImported": "%s imported",
	// %d = skipped count.
	"documents.historySkipped":         "(%d skipped)",
	"documents.rollbackBtn":            "Roll back",
	"documents.rollbackAction":         "Roll back",
	"documents.rollbackTitle":          "Restore your data to just before this import",
	"documents.rollbackConfirm":        "Roll back this import? Your data returns to the moment before it ran — the imported rows and anything you changed since will be lost.",
	"documents.rolledBack":             "Import rolled back. Your data is back to just before it ran.",
	"documents.takeBackTitle":          "Remove only the transactions this import added",
	"documents.takeBackConfirm":        "Take back this import? Only the transactions it added are removed. Anything you added since stays.",
	"documents.takeBackChangedConfirm": "Take back this import? Only unchanged transactions it added are removed. Anything you changed by hand or added since stays.",
	"documents.takeBackDone":           "Import taken back. Anything you changed or added since stays.",

	// #63 — transaction trust details.
	// %s ×2 = account name, its new balance.
	"transactions.savedImpact":          "Saved. %s is now %s.",
	"transactions.reconciledBadgeTitle": "Reconciled — vouched for by a recorded statement reconciliation.",
	// %s ×3 = from-account, amount, to-account.
	"accounts.xferSemanticsAsset":     "Moves %s down by %s and %s up by the same — your total money doesn't change, and neither side counts as spending.",
	"accounts.xferSemanticsLiability": "Takes %s down by %s and reduces what you owe on %s by the same — a debt payment, not spending.",
	"txnhistory.title":                "Transaction history",
	"txnhistory.menuAction":           "Change history",
	"txnhistory.empty":                "No recorded changes for this transaction yet. Edits, rule applications, and imports made from now on are tracked here.",
	"txnhistory.scopeNote":            "Every change this device recorded for this transaction, newest first.",
	"txnhistory.actorYou":             "You",
	// %d = estimated minutes remaining at the session's pace.
	"review.paceEstimate": "≈ %d min left at this pace",

	// #58 — receipt-to-transaction matching.
	// %d = candidate count.
	"documents.receiptMatchLead":    "This receipt looks like %d charges already in your ledger — attach it instead of creating a duplicate:",
	"documents.receiptMatchHint":    "Attaching puts the receipt's category breakdown on the existing charge. \"Import\" below still creates a new transaction.",
	"documents.receiptMatchSameDay": "same day",
	// %d = days between receipt and charge.
	"documents.receiptMatchDaysApart": "%d days apart",
	"documents.receiptMatchMerchant":  "merchant matches",
	"documents.receiptAttachBtn":      "Attach to this charge",
	"documents.receiptAttachTitle":    "Put this receipt's breakdown on the existing transaction — no new row",
	// %s ×2 = the charge's description, "N categories".
	"documents.receiptAttached": "Attached the receipt to \"%s\" — split across %s, no new transaction created.",

	// #53 — data health (local integrity check), Settings → Data.
	"health.sectionTitle": "Data health",
	"health.sectionHint":  "Your data, cross-checked against itself — transfer pairs, split sums, currencies, reconciliations, budget and goal arithmetic. Everything runs on this device.",
	// %d = number of check families.
	"health.allClear": "No inconsistencies found across %d checks.",
	// %d = finding count.
	"health.findingCount": "%d things worth a look:",
	"health.sevWarning":   "warning",
	"health.sevInfo":      "info",
	"health.drillBtn":     "Go to it",
	"health.drillTitle":   "Open where this lives",
	// %s ×2 = txn description, amount.
	"health.transferOrphan": "\"%s\" (%s) is a transfer leg with no matching leg in the other account — one side may have been deleted or edited.",
	// %s ×3 = txn description, split sum, txn amount.
	"health.splitSum": "\"%s\": its category lines add up to %s but the transaction is %s.",
	// %s ×2 = txn description, its currency.
	"health.currencyMismatch": "\"%s\" is recorded in %s, but its account uses a different currency — totals can't add it correctly.",
	// %s = txn description.
	"health.orphanAccount": "\"%s\" belongs to an account that no longer exists.",
	// %s ×2 = account name, balance.
	"health.liabilitySign": "%s is a debt account but shows a positive balance (%s) — an overpayment, or a sign flipped somewhere.",
	// %s ×3 = account name, recorded statement balance, current cleared sum.
	"health.reconcileDrift": "%s was reconciled at %s, but its cleared history now sums to %s — something cleared before that date changed afterwards.",
	// %s = budget name.
	"health.budgetLimit": "The budget \"%s\" has no positive limit, so its math can't mean anything.",
	// %s = goal name.
	"health.goalArithmetic": "The goal \"%s\" has an impossible amount (no positive target, or negative progress).",
	// %s ×3 = goal name, current, target.
	"health.goalOverfunded": "The goal \"%s\" holds %s — past its %s target. Worth celebrating, or worth checking.",
}

func init() {
	for k, v := range lane4Keys {
		english[k] = v
	}
}
