// SPDX-License-Identifier: MIT

package i18n

// reportsRedesignKeys holds plain-English copy for the redesigned Reports hub:
// URL-routed tab navigation, job captions, hero pills, and executive summary
// framing. Merged into the default English catalog via init.
var reportsRedesignKeys = Catalog{
	"reportsRedesign.tabListAria":     "Report views",
	"reportsRedesign.tabSummaryJob":   "Get the executive verdict at a glance — strengths, risks, core trends, and your highest-leverage next steps.",
	"reportsRedesign.tabFullJob":      "Inspect every chapter of evidence: cash flow, monthly trends, categories, goals, budgets, tax, and exports.",
	"reportsRedesign.trendsSub":       "Monthly trajectory across your selected window.",
	"reportsRedesign.provTip":         "Click any figure to see what was counted",
	"reportsRedesign.summaryAction":   "Open full report",
	"reportsRedesign.rhythmHead":      "Spending rhythm",
	"reportsRedesign.rhythmSeason":    "Monthly swing",
	"reportsRedesign.rhythmCadence":   "Purchase cadence",
	"reportsRedesign.cardsChartTitle": "Owed on credit cards",
	"reportsRedesign.cardsChartNote":  "All your cards together at the end of each month",
	"reportsRedesign.cardsChartLeft":  ". Not counted, because the exchange rate is missing: %s",
	"reportsRedesign.cashChartNote":   "Net cash kept across the window",
	"reportsRedesign.srChartNote":     "Share of income kept across the window",
	"reportsRedesign.nwChartNote":     "Month-end net worth trajectory",
	"reportsRedesign.catsHead":        "Spending by category",
	"reportsRedesign.strengthsHead":   "Health factors above the line",
	"reportsRedesign.winsHead":        "Highlights from the year",
}

func init() {
	for k, v := range reportsRedesignKeys {
		english[k] = v
	}
}
