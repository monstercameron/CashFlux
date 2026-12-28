// SPDX-License-Identifier: MIT

package i18n

// dashboardKeys holds the wording of the dashboard's notes and of the problems its commands report.
var dashboardKeys = Catalog{
	"dashboard.withoutRate":        "Without amounts in %s: no exchange rate.",
	"dashboard.unavailable":        "Your dashboard could not be calculated. Check the balances and currencies of your accounts.",
	"dashboard.budgetsUnavailable": "Couldn't be calculated: %s.",
	"dashboard.savingsNoIncome":    "No money came in during this time, so there is no savings rate.",
}

func init() {
	for k, v := range dashboardKeys {
		english[k] = v
	}
}
