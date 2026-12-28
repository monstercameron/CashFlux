// SPDX-License-Identifier: MIT

package kerneltext

// why says why an alert was raised. Those that no alert has any more are still in households that earlier
// versions saved.
var why = texts{
	"why.staleNever":   "Its balance was never confirmed.",
	"why.billLeadNone": "Alerts start on the day it is due.",
	"why.billLeadOne":  "Alerts start 1 day ahead.",
	"why.taskLeadNone": "Reminds you on the day it is due.",
	"why.taskLeadOne":  "Reminds you 1 day before it is due.",
	// %s = an amount of money.
	"why.unusualUsually": "Usually around %s.",
	"why.unusualCharge":  "This charge was %s.",
	"why.lowFloorAmount": "Your floor is %s.",
	"why.lowNowAmount":   "The balance is %s.",
	"why.billDue":        "A bill reached its due window.",
	"why.billLead":       "Alerts start %d days ahead.",
	"why.billDaysUntil":  "Due in %d days.",
	"why.budget":         "Spending crossed a budget's line.",
	"why.budgetLimit":    "Limit %s.",
	"why.budgetSpent":    "Spent %s, which is %d%% of the limit.",
	"why.stale":          "An account's balance needs confirming.",
	"why.staleDays":      "Last updated %d days ago.",
	"why.lowBalance":     "An account dropped below your floor.",
	"why.lowFloor":       "Floor %d.",
	"why.lowNow":         "Balance %d.",
	"why.short":          "What is known to leave an account comes to more than it will hold.",
	"why.shortCause":     "The largest payment of that day is %s.",
	"why.overLimit":      "A card owes more than its limit.",
	"why.payAbsent":      "Income that you expect was due, and nothing like it came in around that day.",
	"why.task":           "A to-do reached its reminder time.",
	"why.taskLead":       "Reminds you %d days before it is due.",
	"why.taskDays":       "Due in %d days.",
	"why.unusual":        "A charge was far above what this merchant normally bills.",
	"why.unusualTypical": "Normally %d.",
	"why.unusualNow":     "This charge %d.",
}
