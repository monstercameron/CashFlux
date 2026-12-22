// SPDX-License-Identifier: MIT

package i18n

// dashboardKeys holds the wording of the dashboard's notes and of the problems its commands report.
var dashboardKeys = Catalog{
	"dashboard.withoutRate":        "Without amounts in %s: no exchange rate.",
	"dashboard.unavailable":        "Your dashboard could not be calculated. Check the balances and currencies of your accounts.",
	"dashboard.budgetsUnavailable": "Couldn't be calculated: %s.",
	"dashboard.savingsNoIncome":    "No money came in during this time, so there is no savings rate.",
	"dashboard.problem.tile":       "That tile isn't on the dashboard.",
	"dashboard.problem.order":      "Choose one of the listed ways to order the tiles.",
	"dashboard.problem.focus":      "Choose one of the listed views.",
	"dashboard.problem.reminder":   "Give the reminder a title.",
	"dashboard.problem.period":     "The period must end after it starts.",
}

func init() {
	for k, v := range dashboardKeys {
		english[k] = v
	}
}
