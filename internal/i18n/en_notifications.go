// SPDX-License-Identifier: MIT

package i18n

// notificationsKeys holds the wording of what raises alerts and of the problems of
// internal/kernel/notifications.
var notificationsKeys = Catalog{
	// %d = the most days an alert can be snoozed.
	"notifications.problem.days": "Choose between 1 and %d days.",
	"notifications.problem.note": "This notification has no title, so it was not added.",
	"notifications.overdueByOne": "overdue by 1 day",
	// %d = how many alerts were dismissed.
	"notifications.dismissedMany": "%d notifications dismissed.",
	"notifHistory.cleared":        "History cleared.",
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
	"notify.overdrawnTitle":      "%s is overdrawn",
	"notify.overdrawnBody":       "Its balance is below zero",
	"notify.oldBalanceTitle":     "%s has an old balance",
	"notify.arrivedTitle":        "Your paycheck arrived",
	"notify.arrivedFrom":         "From %s",
	"notify.cameAndWent":         "%s came in, %s went out",
	"notify.missingRateBody":     "Without a rate for %s, some totals and alerts can't be worked out.",
	"notify.staleBodyNever":      "The balance hasn't been confirmed yet.",
	"why.staleNever":             "Its balance was never confirmed.",
	"why.billLeadNone":           "Alerts start on the day it is due.",
	"why.billLeadOne":            "Alerts start 1 day ahead.",
	"why.taskLeadNone":           "Reminds you on the day it is due.",
	"why.taskLeadOne":            "Reminds you 1 day before it is due.",
	// %s = an amount of money.
	"why.unusualUsually": "Usually around %s.",
	"why.unusualCharge":  "This charge was %s.",
	"why.lowFloorAmount": "Your floor is %s.",
	"why.lowNowAmount":   "The balance is %s.",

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
}

func init() {
	for k, v := range notificationsKeys {
		english[k] = v
	}
}
