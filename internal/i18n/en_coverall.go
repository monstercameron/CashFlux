// SPDX-License-Identifier: MIT

package i18n

// coverAllKeys holds the copy for the "Cover overages in one pass" Smart+ feature
// (SMART-B14): the over-banner button and the shared flip modal that clears every
// over-budget at once — each covered from another budget's slack or borrowed from
// next month's same budget. Kept in its own file, merged via init.
var coverAllKeys = Catalog{
	// Over-banner entry point.
	// Names its object. "Cover all" sits directly under an over-assignment figure
	// and beside "Resolve $X", so it read as the button that covers THAT — which it
	// cannot: moving slack between budgets is zero-sum and leaves To Assign
	// unchanged. It covers overSPENDING (Cam, 2026-08-31).
	"coverAll.button": "Cover overages",

	// Modal shell.
	"coverAll.title": "Cover overages from other budgets",
	// %d = number over, %s = total overage amount.
	"coverAll.intro":    "%d budgets are over by %s total. Choose how to cover each, then apply them together.",
	"coverAll.introOne": "1 budget is over by %s. Choose how to cover it.",
	"coverAll.none":     "No budgets are over this period — nothing to cover.",

	// One over-budget row.
	"coverAll.overBy":      "over by %s",
	"coverAll.sourceLabel": "Cover from",
	"coverAll.sourceFor":   "Cover %s from",

	// Coverage sources.
	"coverAll.sourceSkip":      "Leave uncovered",
	"coverAll.sourceNextMonth":          "Next month's budget",
	"coverAll.sourceNextMonthWindow":    "Next month's budget (%s)",
	"coverAll.sourceNextWeek":           "Next week's budget",
	"coverAll.sourceNextWeekWindow":     "Next week's budget (%s)",
	"coverAll.sourceNextQuarter":        "Next quarter's budget",
	"coverAll.sourceNextQuarterWindow":  "Next quarter's budget (%s)",
	"coverAll.sourceNextYear":           "Next year's budget",
	"coverAll.sourceNextYearWindow":     "Next year's budget (%s)",
	"coverAll.sourceNextPaycheck":       "Next paycheck's budget",
	"coverAll.sourceNextPaycheckWindow": "Next paycheck's budget (%s)",
	"coverAll.nextPeriodImpact":         "%s: %s → %s · %s: %s → %s",
	// %s = source budget name, %s = amount still available in it this period.
	"coverAll.sourceBudget":  "%s — %s left",
	"coverAll.nextMonthHint": "Borrows from next month's same budget: this month goes up, next month goes down by the same amount.",

	// Actions + results.
	"coverAll.apply":  "Cover all",
	"coverAll.cancel": "Cancel",
	// %d = how many overages were covered.
	"coverAll.doneOne":  "Covered 1 overage.",
	"coverAll.doneMany": "Covered %d overages.",
	"coverAll.doneNone": "Nothing selected to cover.",
	// %s = source budget name, %s = shortfall it couldn't cover.
	"coverAll.sourceShort": "%s doesn't have %s of slack left this period.",
	// %s = donor name, %s = needed, %s = available this period, %s = shortfall (#166).
	"coverAll.sourceShortDetail": "%s needs %s, but only has %s free this period (%s short).",
	// %s = needed, %s = donor name, %s = available, %s = shortfall (#166).
	"coverAll.donorShortPreview": "Needs %s; %s has %s free this period (%s short).",
	// %s = destination name, %s = old limit, %s = new limit, %s = donor name, %s = old limit, %s = new limit (#166).
	"coverAll.donorImpact": "%s: %s → %s · %s: %s → %s",
}

func init() {
	for k, v := range coverAllKeys {
		english[k] = v
	}
}
