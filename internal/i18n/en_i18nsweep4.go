// SPDX-License-Identifier: MIT

package i18n

import "maps"

// i18nSweep4Keys holds English UI strings routed through the catalog so every
// screen and shared control obeys the active language setting. Every value is
// byte-identical to the literal it replaced.
var i18nSweep4Keys = Catalog{
	// ── Accounts & transfers ────────────────────────────────────────────────
	"accounts.transferBackToDraft": "Back to draft",

	// ── Budgets: plan next month ────────────────────────────────────────────
	"budgetsGlance.planNextFixInvalid":          "Fix the invalid amount(s) below before applying this plan.",
	"budgetsGlance.planNextProjected":           "Projected plan",
	"budgetsGlance.planNextProjectedSub":        "Projected %s monthly plan: %s",
	"budgetsGlance.planNextUncoveredNote":       "Still unbudgeted from last month: %s — include any below to allocate under your ceiling.",
	"budgetsGlance.planNextCategoryAllocations": "Category allocations",
	"budgetsGlance.planNextLockHint":            "Lock a row to keep its limit fixed when fitting",
	"budgetsGlance.planNextUnbudgetedSection":   "Unbudgeted last month",
	"budgetsGlance.planNextFixInvalidShort":     "Fix invalid amounts to apply.",
	"budgetsGlance.planNextPlanTotal":           "Plan %s",
	"budgetsGlance.planNextAllowExceed":         "Allow exceeding ceiling",
	"budgetsGlance.planNextLockTitle":           "Lock this category to preserve its amount when fitting to ceiling",
	"budgetsGlance.planNextLockAria":            "Lock %s",
	"budgetsGlance.planNextCurrentLimit":        "Current %s/mo",
	"budgetsGlance.planNextLastActual":          "Last actual %s",
	"budgetsGlance.planNextUnbInclude":          "Include in plan",
	"budgetsGlance.planNextUnbLeave":            "Leave unbudgeted",
	"budgetsGlance.planNextUnbSkip":             "Skip once",

	// ── Category picker ─────────────────────────────────────────────────────
	"catpick.contextLabel":       "Categorizing transaction",
	"catpick.showIncome":         "Show income categories",
	"catpick.creditSpending":     "Credit a spending category (refund)",
	"catpick.creditSpendingHint": "Crediting a spending category offsets that category's net spending instead of counting as income.",

	// ── Documents & statement import ────────────────────────────────────────
	"documents.repaymentCardExcluded":       "Card payment — excluded from income (other side unresolved)",
	"documents.repaymentTransferFrom":       "Transfer from %s",
	"documents.repaymentMerchantRefund":     "Merchant refund / credit (keep in reports)",
	"documents.repaymentHandlingAria":       "Credit-card payment handling",
	"documents.preflightExpectedColumns":    "Expected columns: Date (or Posted), Payee/Merchant/Description, and either Amount (with optional Debit/Credit Type) or separate Debit/Money Out and Credit/Money In columns.",
	"documents.preflightRowPreview":         "Row preview",
	"documents.resumeStatementReview":       "Resume statement review",
	"importux.chooseAccountPrompt":          "Choose an account for these %d extracted transactions before importing.",
	"importux.stmtCheckMatched":             "Statement check: extracted activity reconciles to opening and closing balances.",
	"importux.stmtCheckAddInterest":         "+ Add interest row",
	"importux.stmtCheckAddMissing":          "+ Add missing row",
	"importux.stmtCheckUnavailable":         "Statement opening/closing balance check could not be performed (balances were not extracted from the PDF).",
	"importux.stmtReviewPeriod":             "Statement period: %s – %s",
	"importux.stmtReviewImportedRange":      "Imported transactions: %s – %s",
	"statementimport.addOpenAIKey":          "Add OpenAI key",
	"statementimport.openAIKeyAria":         "OpenAI API key",
	"statementimport.rememberKeyDevice":     "Remember key on this device",
	"statementimport.checkingKey":           "Checking key…",
	"statementimport.saveAndVerifyKey":      "Save & verify key",

	// ── Duplicates ──────────────────────────────────────────────────────────
	"duplicates.stmtEmptyTitle":  "No possible duplicates found in this statement.",
	"duplicates.stmtEmptyBody":   "Every row imported by this statement is distinct from existing ledger entries in its account.",
	"duplicates.stmtShowAll":     "Review %d duplicate group(s) across all accounts",

	// ── Empty states, recurring, reports, transactions, table UI ────────────
	"empty.addAccountFirst":          "Add an account first, then record your first transaction.",
	"recurring.markedPaidNotice":     "Marked %s (%s) paid.",
	"reports.drillFirstAccountOnly":  "Ledger filters one account at a time — showing the first account from your report scope.",
	"transactions.visualFiltersAria": "Visual filters",
	"transactions.hideAdjustments":   "Hide adjustments",
	"transactions.hideTransfers":     "Hide transfers",
	"transactions.hideExcludedTitle": "Hide transactions left out of budgets and reports",
	"transactions.hideExcluded":      "Hide excluded",
	"transactions.bulkCatNoMatchDir": "None of the selected transactions match this category's direction (income vs. expense).",
	"ui.table.resizeTitle":           "Drag to resize · Double-click to reset",
}

func init() {
	maps.Copy(english, i18nSweep4Keys)
}
