// SPDX-License-Identifier: MIT

package kerneltext

// notify are the titles and the words of alerts. Those that no alert has any more are still in households that
// earlier versions saved.
var notify = texts{
	"notify.staleTitle":        "%s needs an update",
	"notify.staleBody":         "It's been %d days since the balance was confirmed.",
	"notify.billTitle":         "%s is due soon",
	"notify.billBody":          "Due in %d days.",
	"notify.budgetOverTitle":   "%s is over budget",
	"notify.everyday":          "Everyday spending",
	"notify.everydayOverTitle": "Everyday spending is over its amount",
	"notify.everydayNearTitle": "Everyday spending is near its limit",
	"notify.budgetOverBody":    "You've spent more than this budget's limit.",
	"notify.budgetNearTitle":   "%s is near its limit",
	"notify.budgetNearBody":    "You're close to this budget's limit.",
	"notify.digestTitle":       "Your week in review",
	"notify.digestBody":        "Last week: %s in, %s out.",
	"notify.largeTitle":        "Large charge: %s",
	"notify.largeBody":         "%s — a bigger-than-usual transaction.",
	"notify.unusualTitle":      "Unusual charge at %s",
	"notify.unusualBody":       "%s — well above the usual %s here. Worth a look.",
	"notify.backupTitle":       "Back up your data",
	"notify.backupBody":        "It's been %d days since your last export. A quick backup keeps your data safe.",
	"notify.backupBodyNever":   "You haven't exported a backup yet. A quick export keeps your data safe.",
	"notify.lowBalTitle":       "%s balance is low",
	"notify.lowBalBody":        "Current balance is %s — below your alert floor.",
	"notify.paycheckTitle":     "Your paycheck landed — %s",
	"notify.paycheckBody":      "%s just arrived in your account.",

	// #75 — notifications polish: human due-dates, a guarded Clear all, and the
	// labeled mobile action overflow.
	"notify.billBodyToday":    "Due today.",
	"notify.billBodyTomorrow": "Due tomorrow.",
	// %s = a currency code.
	"notify.missingRateTitle": "Add an exchange rate for %s",

	"notify.payTitle":            "Pay %s",
	"notify.collectedTitle":      "%s will be collected",
	"notify.spentOf":             "%s of %s spent",
	"notify.paymentTitle":        "Large payment to %s",
	"notify.paymentTitleUnnamed": "Large payment",
	"notify.paymentBody":         "More than the %s you set",
	"notify.usually":             "Usually around %s",
	"notify.lowTitle":            "%s is running low",
	"notify.lowBody":             "Below the %s you set",
	"notify.overdrawnBy":         "%s is overdrawn by %s",
	"notify.overdrawnBody":       "Its balance is below zero",
	"notify.oldBalanceTitle":     "%s has an old balance",
	"notify.arrivedTitle":        "Your paycheck arrived",
	"notify.arrivedFrom":         "From %s",
	"notify.cameAndWent":         "%s came in, %s went out",
	"notify.missingRateBody":     "Without a rate for %s, some totals and alerts can't be worked out.",
	"notify.staleBodyNever":      "The balance hasn't been confirmed yet.",

	// %s = an account and what it lacks; then in how many days.
	"notify.shortTitle":    "%s may be short by %s",
	"notify.shortBody":     "Not enough for what has to be paid in %d days",
	"notify.shortToday":    "Not enough for what has to be paid today",
	"notify.shortTomorrow": "Not enough for what has to be paid tomorrow",
	// %s = a card and by how much; then its limit.
	"notify.overLimitTitle": "%s is %s over its limit",
	"notify.overLimitBody":  "The limit is %s",

	// %s = the name of an income; then its amount and how many days ago it was due.
	"notify.payAbsentTitle": "%s has not come in yet",
	"notify.payAbsentBody":  "You expected %s %d days ago.",
	// %d = how many payments; then what they come to.
	"notify.payAbsentSeveralTitle": "%d payments to you have not come in yet",
	"notify.payAbsentSeveralBody":  "%s together.",
	"notify.payAbsentAsk":          "Say in Bills whether they came.",

	// #7 (C416) — the monthly-cadence digest copy (weekly copy already exists as
	// notify.digestTitle / notify.digestBody).
	"notify.digestTitleMonthly": "Your month in review",
	"notify.digestBodyMonthly":  "Last month: %s in, %s out.",
	"notify.taskTitle":          "To-do: %s",
	"notify.taskBody":           "Due in %d days.",
	"notify.taskBodyToday":      "Due today.",
	"notify.taskBodyOverdue":    "Overdue by %d days.",
}
