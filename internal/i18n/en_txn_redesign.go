// SPDX-License-Identifier: MIT

package i18n

// txnRedesignKeys holds plain-English copy for the redesigned Transactions
// surface: status hero eyebrow, tone pills, KPI labels/subtitles, and modal
// section headings. Merged into the English catalog in init.
var txnRedesignKeys = Catalog{
	"txnRedesign.eyebrow":            "Cash flow at a glance",
	"txnRedesign.pillPositive":       "Net positive",
	"txnRedesign.pillNegative":       "Spending ahead of income",
	"txnRedesign.pillAttention":      "Needs review",
	"txnRedesign.pillNeutral":        "Ledger overview",
	"txnRedesign.kpiSpent":           "Spent",
	"txnRedesign.kpiSpentHint":       "Click to filter spending",
	"txnRedesign.kpiSpentSplitFull":  "From %s across split transactions",
	"txnRedesign.kpiIncome":          "Income",
	"txnRedesign.kpiIncomeHint":      "Click to filter income",
	"txnRedesign.kpiNet":             "Net cash flow",
	"txnRedesign.kpiSavingsRate":     "%d%% of income kept",
	"txnRedesign.kpiOverIncome":      "Outflows exceeded income",
	"txnRedesign.kpiNetNeutral":      "Income minus spending",
	"txnRedesign.kpiMoved":           "Moved",
	"txnRedesign.kpiMovedSubOne":     "1 transfer between accounts",
	"txnRedesign.kpiMovedSubMany":    "%d transfers between accounts",
	"txnRedesign.kpiUnpairedNote":    "%d unpaired",
	"txnRedesign.kpiCountSubOne":     "1 transaction in view",
	"txnRedesign.kpiCountSubMany":    "%d transactions in view",
	"txnRedesign.viewModeLabel":      "Transactions view",
	"txnRedesign.modalCoreSection":   "Transaction details",
	"txnRedesign.modalClassSection":  "Category & organization",
	"txnRedesign.modalExtraSection":  "Notes, receipts & options",
	"txnRedesign.splitMeterBalanced": "Splits match the full amount",
	"txnRedesign.splitMeterLeft":     "%s remaining to assign",
	"txnRedesign.splitMeterOver":     "%s over the transaction total",
}

func init() {
	for k, v := range txnRedesignKeys {
		english[k] = v
	}
}
