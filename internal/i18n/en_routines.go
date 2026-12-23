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
	// %s = name of the workflow. The text is the reason that the workflow gives, or this one.
	"routines.workflow":      "“%s” did not run",
	"routines.workflow.text": "Look at its last runs under Workflows to see what went wrong.",
	"routines.failed":        "Some of today’s work was not done",
	"routines.failed.text":   "CashFlux could not do everything that is due today. It tries again when you open it the next time. Until then, check on Bills & recurring what is still due.",
}

func init() {
	for key, text := range routinesKeys {
		english[key] = text
	}
}
