// SPDX-License-Identifier: MIT

package i18n

// routinesKeys holds what internal/routines says about work that the app could not do by itself.
var routinesKeys = Catalog{
	"routines.bill": "A payment was not booked",
	// %s = name, %s = date.
	"routines.bill.text": "“%s”, due %s, could not be booked by itself. Check its account and its amount on Bills & recurring.",
	"routines.cover":     "A repeating cover was not done",
	// %s = name of the budget.
	"routines.cover.text": "The repeating cover for “%s” could not be done. Check on Budgets whether the budgets it takes from have enough left.",
	"routines.transfer":   "A monthly transfer did not run",
	"routines.leftOut":    "Some round-ups were left out",
	// %s = a month, such as "January 2026"; in the second text the first and the last one.
	"routines.leftOut.one":  "The change of your payments in %s was not moved to savings, because a round-up only moves the change of last month. You can still move it yourself with a transfer.",
	"routines.leftOut.many": "The change of your payments from %s to %s was not moved to savings, because a round-up only moves the change of last month. You can still move it yourself with a transfer.",
	// %s = name of the workflow. The text is the reason that the workflow gives, or this one.
	"routines.workflow":      "“%s” did not run",
	"routines.workflow.text": "Look at its last runs under Workflows to see what went wrong.",
	// %s = name of the workflow, %d = how often it ran, 2 at least.
	"routines.often":      "“%s” ran %d times",
	"routines.often.text": "It runs once for every bill that comes due, also for those that came while CashFlux was closed. Its last runs are under Workflows.",
	"routines.debts":      "Some debts were not corrected",
	"routines.debts.text": "A copy of your data could not be saved first, so nothing was changed, and the balances of these debts can still be wrong. Free up some space on this device. CashFlux tries again later.",
	// %s = name of the debt.
	"routines.debt":      "“%s” was not corrected",
	"routines.debt.text": "Its balance can still be wrong. CashFlux tries again when you open it the next time.",
	"routines.debt.done": "“%s” was corrected",
	// %s = its balance now and before, for example "$720.00 owed".
	"routines.debt.raised":         "It shows %s now instead of %s, because purchases had lowered it. Settings has a copy of your data from before.",
	"routines.debt.raised.months":  "It shows %s now instead of %s, because purchases had lowered it. The spending or income of some months counts differently as well. Settings has a copy of your data from before.",
	"routines.debt.lowered":        "It shows %s now instead of %s, because payments had raised it. Settings has a copy of your data from before.",
	"routines.debt.lowered.months": "It shows %s now instead of %s, because payments had raised it. The spending or income of some months counts differently as well. Settings has a copy of your data from before.",
	"routines.debt.months":         "Its balance stays the same, but the spending or income of some months counts differently now. Settings has a copy of your data from before.",
	"routines.old":                 "Old payments got a category",
	// %d = how many got one, %d = how many still have none.
	"routines.old.text":      "Filed by CashFlux: %d. Your rules or your earlier choices made that certain. You can undo it in one step in Activity. Still without a category: %d.",
	"routines.failed":        "Some of today’s work was not done",
	"routines.failed.text":   "CashFlux could not do everything that is due today. It tries again when you open it the next time. Until then, check on Bills & recurring what is still due.",
	"routines.outside.title": "CashFlux",
	"routines.outside.one":   "You have a new alert in CashFlux",
	// %d = number of new alerts.
	"routines.outside.many": "You have %d new alerts in CashFlux",
}

func init() {
	for key, text := range routinesKeys {
		english[key] = text
	}
}
