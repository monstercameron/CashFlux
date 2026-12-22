// SPDX-License-Identifier: MIT

package i18n

// planningKernelKeys holds the wording for the codes internal/kernel/planning reports.
var planningKernelKeys = Catalog{
	"planning.problem.name":  "Give it a name.",
	"planning.problem.start": "Choose what the plan starts with. This account is not in use any more.",
	// %s = currency code.
	"planning.problem.rate":   "There is no exchange rate for %s. Add one in Settings first.",
	"planning.problem.amount": "Enter an amount. It cannot be below zero.",
	// %s = the household's currency.
	"planning.problem.currency": "The amount has to be in %s.",
	"planning.problem.month":    "Choose a month within the next fifty years.",
	"planning.problem.order":    "The last month is before the first one.",
	// %d = the most months a plan can have.
	"planning.problem.long":    "A plan can have at most %d months.",
	"planning.problem.outside": "Choose a day within the months of the plan.",
	"planning.problem.empty":   "Enter a monthly amount, or at least one single amount.",
	// %s = the lowest and the highest percentage.
	"planning.problem.percent": "Enter a percentage from %s to %s.",
	// %d = the first and the last year.
	"planning.problem.year":     "Enter a year from %d to %d.",
	"planning.problem.tooLarge": "These amounts are too large to work with.",
}

func init() {
	for key, text := range planningKernelKeys {
		english[key] = text
	}
}
