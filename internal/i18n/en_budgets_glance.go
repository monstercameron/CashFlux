// SPDX-License-Identifier: MIT

package i18n

// budgetsGlanceKeys holds plain-English copy for the glanceable Budgets redesign:
// status hero KPIs, proportional health pulse labels, and quick health filters.
// Merged into the default English catalog via init.
var budgetsGlanceKeys = Catalog{
	"budgetsGlance.eyebrow":           "Budgets at a glance",
	"budgetsGlance.pillOnTrack":       "On track",
	"budgetsGlance.pillAttention":     "Needs attention",
	"budgetsGlance.pillOver":          "Over budget",
	"budgetsGlance.pillNeutral":       "Getting started",
	"budgetsGlance.pulseAria":               "Budget health breakdown: %d on track, %d near limit, %d over budget",
	"budgetsGlance.pulseAriaWithSaving":     "Budget health breakdown: %d on track, %d near limit, %d needs funding, %d over budget",
	"budgetsGlance.legendOnTrack":           "%d on track",
	"budgetsGlance.legendNear":              "%d near limit",
	"budgetsGlance.legendNeedsFunding":      "%d needs funding",
	"budgetsGlance.legendOver":              "%d over budget",
	"budgetsGlance.elapsed":           "%d%% through period",
	"budgetsGlance.kpiLeft":           "Left to spend",
	"budgetsGlance.kpiOverPlan":       "Over monthly plan",
	"budgetsGlance.kpiLeftSub":        "of %s planned",
	"budgetsGlance.kpiOverSub":        "above %s plan",
	"budgetsGlance.kpiSpent":          "Spent so far",
	"budgetsGlance.kpiSpentPast":      "Total spent",
	"budgetsGlance.kpiUsedSub":               "%d%% of monthly plan",
	"budgetsGlance.kpiUsedSubWithUnbudgeted": "%d%% of plan · %s tracked + %s unbudgeted",
	"budgetsGlance.kpiPlan":           "Monthly plan",
	"budgetsGlance.kpiPlanSub":        "across %d budgets",
	"budgetsGlance.kpiPlanSubOne":     "across 1 budget",
	"budgetsGlance.kpiAttention":      "Needs attention",
	"budgetsGlance.kpiAttentionAllOk": "Every budget is within limit",
	"budgetsGlance.kpiAttentionBreak":       "%d over · %d near limit",
	"budgetsGlance.kpiAttentionBreakSaving": "%d over · %d needs funding · %d near limit",
	"budgetsGlance.filterLabel":       "Show",
	"budgetsGlance.filterAria":        "Filter budgets by health",
	"budgetsGlance.filterAll":         "All",
	"budgetsGlance.filterAttention":   "Needs attention",
	"budgetsGlance.filterOver":        "Over budget",
	"budgetsGlance.filterOnTrack":     "On track",
	"budgetsGlance.filterEmpty":       "No budgets match this filter.",
	"budgetsGlance.filterReset":       "Show all budgets",

	// Compressed adherence glance view.
	"budgetsGlance.glanceToggle":      "Adherence view",
	"budgetsGlance.glanceToggleTitle": "Switch to a single-line adherence table to scan every budget at once",
	"budgetsGlance.glanceColBudget":   "Budget",
	"budgetsGlance.glanceColSpend":    "Spent / Limit",
	"budgetsGlance.glanceColBar":      "Adherence",
	"budgetsGlance.glanceColDelta":    "Left / Over",
	"budgetsGlance.glanceColStatus":   "Status",
	"budgetsGlance.statusOver":        "Over",
	"budgetsGlance.statusNear":        "Near limit",
	"budgetsGlance.statusRisk":        "Fast pace",
	"budgetsGlance.statusOnTrack":     "On track",
	"budgetsGlance.deltaLeft":         "%s left",
	"budgetsGlance.deltaOver":         "%s over",
	"budgetsGlance.actionEdit":        "Edit",
	"budgetsGlance.actionEditTitle":   "Edit %s budget",
	"budgetsGlance.actionTxnsTitle":   "View transactions for %s",

	// Recurring bills coverage redesign.
	"budgetsGlance.recKpiTotal":          "Monthly recurring",
	"budgetsGlance.recKpiCovered":        "Covered by budgets",
	"budgetsGlance.recKpiUnbudgeted":     "Not yet budgeted",
	"budgetsGlance.recCoveredSubOne":     "%d%% of recurring · 1 bill",
	"budgetsGlance.recCoveredSubMany":    "%d%% of recurring · %d bills",
	"budgetsGlance.recUnbudgetedSubOne":  "1 category not in a budget",
	"budgetsGlance.recUnbudgetedSubMany": "%d categories not in a budget",
	"budgetsGlance.recAllCovered":        "All recurring bills are budgeted",
	"budgetsGlance.recCoverageBarAria":   "Recurring bill coverage: %d%% covered by budgets, %d%% not yet budgeted",

	// Plan the year summary KPIs.
	"budgetsGlance.annKpiPlan":        "%d year plan",
	"budgetsGlance.annKpiPlanOne":     "across 1 budget",
	"budgetsGlance.annKpiPlanMany":    "across %d budgets",
	"budgetsGlance.annKpiSpent":       "Spent so far",
	"budgetsGlance.annKpiSpentSub":    "%d%% of annual plan",
	"budgetsGlance.annKpiOver":        "Over-budget months",
	"budgetsGlance.annKpiOverNone":    "Every month within plan",
	"budgetsGlance.annKpiOverSubOne":  "in 1 budget so far",
	"budgetsGlance.annKpiOverSubMany": "across %d budgets so far",
	"budgetsGlance.annClickTip":       "Click any month cell to inspect its transactions.",
}

func init() {
	for k, v := range budgetsGlanceKeys {
		english[k] = v
	}
}
