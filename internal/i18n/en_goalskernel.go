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
	"goals.problem.tooMuch":  "“%s” can give at most %s. The rest of its money is set aside already.",
	"goals.problem.tooLarge": "That amount is too large. Enter a smaller amount.",
	// %s = amount.
	"goals.problem.hasLess": "The goal only has %s there.",
	"goals.problem.used":    "Only %s of this is still set aside, so it cannot be taken back.",
	// %s = currency code.
	"goals.problem.rate": "There is no exchange rate for %s. Add one in Settings first.",

	"goals.problem.photo": "This picture can't be opened here. Try a JPEG or a PNG.",
	// %d = megabytes.
	"goals.problem.photoLarge":  "This picture is too large. Choose one of at most %d MB.",
	"goals.problem.photoNoRoom": "This device is full, so the picture could not be kept. Make some room and try again.",

	"goals.problem.name":     "Give the goal a name.",
	"goals.problem.target":   "Enter how much the goal is, above zero.",
	"goals.problem.monthly":  "Enter an amount above zero, or leave it empty.",
	"goals.problem.measure":  "Choose how the goal is measured. Once money is set aside, this cannot change.",
	"goals.problem.count":    "Enter a number of check-ins from 1 to 1000.",
	"goals.problem.rhythm":   "Choose how often you check in.",
	"goals.problem.past":     "Choose today or a later day.",
	"goals.problem.pause":    "Choose a day after today.",
	"goals.problem.owner":    "Choose a person of this household, or everyone.",
	"goals.problem.growth":   "Enter a growth from 0% to 30% a year.",
	"goals.problem.category": "Choose a category for spending.",
	// %s = name of the household's own field.
	"goals.problem.custom": "“%s” is not filled in correctly.",
	// %s = name of the goal.
	"goals.problem.bill": "“%s” saves for a bill. Change it on the bill.",
	// %s = name of the account.
	"goals.problem.noDebt": "“%s” is not a debt. Choose a loan, a card or another debt.",
	// %[1]s = name of the debt, %[2]s = name of the goal that pays it off.
	"goals.rule.onePayer":     "The goals “%s” and “%s” would both pay off “%s”.",
	"goals.rule.roundUpOnce":  "Rounding up would be on under Goals and under Workflows, and every purchase would be rounded up twice.",
	"goals.problem.debtTaken": "The goal “%[2]s” pays off “%[1]s” already.",
	// %[1]s = name of the goal, %[2]s = name of the debt.
	"goals.problem.paysDebt": "“%[1]s” grows when you pay “%[2]s”, so nothing is set aside for it.",
	// %s = name of the goal.
	"goals.problem.freeFirst":    "Money is set aside for “%s”. Take it out first, then the goal can pay off a debt.",
	"goals.problem.roundUpGoal":  "Choose a goal that you are saving for now.",
	"goals.problem.roundUpTwice": "Rounding up is already on under Workflows. Turn it off there first, so that nothing is rounded up twice.",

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
