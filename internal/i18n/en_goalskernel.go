// SPDX-License-Identifier: MIT

package i18n

// goalsKernelKeys holds the wording for the codes internal/kernel/goals reports.
var goalsKernelKeys = Catalog{
	"goals.problem.empty": "Enter an amount above zero.",
	// %s = name of the goal.
	"goals.problem.kind":     "“%s” is not a goal you save money for.",
	"goals.problem.finished": "“%s” is finished. Bring it back first.",
	// %s = name of the account.
	"goals.problem.account":  "“%s” cannot hold money for goals. Choose a checking, savings or cash account that is in use.",
	"goals.problem.same":     "Choose two different accounts.",
	"goals.problem.currency": "The amount has to be in the currency of the account.",
	"goals.problem.future":   "Choose today or an earlier day.",
	// %s = name of the account, %s = amount.
	"goals.problem.tooMuch": "“%s” can give at most %s. The rest of its money is set aside already.",
	// %s = amount.
	"goals.problem.hasLess": "The goal only has %s there.",
	"goals.problem.used":    "Only %s of this is still set aside, so it cannot be taken back.",
	// %s = currency code.
	"goals.problem.rate": "There is no exchange rate for %s. Add one in Settings first.",

	// %s = name of the goal, %s = currency code.
	"goals.notice.spendingRate": "“%s” was not changed by this purchase, because there is no exchange rate for %s.",
	// %s = name of the goal.
	"goals.notice.spendingUnrecorded": "What this purchase took from “%s” was not kept at the time. Check what the goal has.",
}

func init() {
	for key, text := range goalsKernelKeys {
		english[key] = text
	}
}
