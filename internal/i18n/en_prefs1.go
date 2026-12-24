// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"prefs1.title":                 "Preferences",
		"prefs1.subtitle":              "Set your calendar week, date formatting, pay cycle, planning assumptions, and Quick-Add behavior.",
		"prefs1.heroTitle":             "%s week · %s dates",
		"prefs1.heroSubtitle":          "Dates, biweekly pay periods, budgeting baselines, and Quick-Add suggestions across CashFlux follow these defaults.",
		"prefs1.pipelineCalendar":      "Calendar",
		"prefs1.pipelineWeekVal":       "Starts %s",
		"prefs1.pipelineDateSub":       "Dates: %s",
		"prefs1.pipelinePay":           "Pay & income",
		"prefs1.pipelineIncomeAuto":    "Estimated from income",
		"prefs1.pipelineIncomeFixed":   "%s / month",
		"prefs1.pipelineAnchorDefault": "Pay anchor: default",
		"prefs1.pipelineAnchorSet":     "Anchor: %s",
		"prefs1.pipelineAssumptions":   "Assumptions",
		"prefs1.pipelineBenchOff":      "Idle-cash benchmark off",
		"prefs1.pipelineLearnSub":      "Quick-Add suggests after %d",
		"prefs1.calendarCardTitle":     "Calendar & dates",
		"prefs1.weekStartDesc":         "First day of the week in weekly budgets, calendars, and summaries.",
		"prefs1.dateFormatDesc":        "How dates appear across tables, reports, and transaction rows.",
		"prefs1.planningCardTitle":     "Budgeting & assumptions",
		"prefs1.transactionsCardTitle": "Transactions & Quick-Add",
		"prefs1.learnUnit":             "times",
		"prefs1.percentUnit":           "%",
		"prefs1.incomeInvalid":         "Enter a number using your currency's decimals.",
		"prefs1.incomeZero":            "Enter an amount above zero, or leave blank to estimate from income.",
	} {
		english[key] = value
	}
}
