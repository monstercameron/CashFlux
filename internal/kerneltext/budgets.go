// SPDX-License-Identifier: MIT

package kerneltext

// budgets is what internal/kernel/budgets says.
var budgets = texts{
	"budgets.problem.name":           "Give the budget a name.",
	"budgets.problem.owner":          "Choose who the budget belongs to.",
	"budgets.problem.counts":         "Choose at least one category or tag for the budget to count.",
	"budgets.problem.category":       "Choose a spending category that still exists.",
	"budgets.problem.incomeCategory": "Choose at least one income category that still exists.",
	"budgets.problem.duplicate":      "There is already a budget for this category with the same owner and period. Change that one, or choose another category.",
	// %[1]s = budget name, %[2]s = start date.
	"budgets.problem.startsLater": "“%s” already has a budget starting %s. Open it or start your budgets now.",
	// %[1]s = budget name, %[2]s = start date.
	"budgets.problem.notBegun": "“%s” only begins on %s, so it can get no money before that.",
	// %s = the name of the other budget.
	"budgets.problem.formulaName":  "Formulas already use this name for “%s”. Choose another formula name.",
	"budgets.problem.period":       "Choose how often the budget starts again.",
	"budgets.problem.method":       "Choose a budgeting method from the list.",
	"budgets.problem.class":        "Choose flexible, fixed or non-monthly for every category.",
	"budgets.problem.amount":       "Enter an amount above zero.",
	"budgets.problem.amountOrZero": "Enter zero or more.",
	"budgets.problem.tooLarge":     "That amount is too large. Enter a smaller amount.",
	"budgets.problem.tooSmall":     "That amount is too small to add anything in the account's currency. Enter a larger amount.",
	// %s = currency code.
	"budgets.problem.currency":     "Enter the amount in %s.",
	"budgets.problem.carryPeriods": "Enter 1 or more, or leave it empty for no limit.",
	"budgets.problem.rolloverMode": "Choose a rollover mode from the list.",
	// %s = available pool amount.
	"budgets.problem.poolShort":     "The shared overflow pool only has %s available.",
	"budgets.problem.poolPermanent": "Money from the shared overflow pool can only cover this period, not change a budget permanently.",
	// %s = currency code.
	"budgets.problem.poolIncomplete": "The %s shared overflow pool cannot be used until all exchange rates are set.",
	"budgets.problem.poolUsed":       "This budget already contributed money that was drawn from the shared overflow pool, so its history cannot be removed.",
	"budgets.problem.target":         "Choose a kind of target from the list.",
	"budgets.problem.targetAmount":   "Enter a target amount above zero.",
	"budgets.problem.targetDate":     "Choose the date by which the target should be reached.",
	"budgets.problem.goal":           "Choose a savings goal that is still open.",
	// %s = what the household's own fields need, already in words.
	"budgets.problem.custom":      "%s",
	"budgets.problem.percent":     "Enter a percentage other than zero, between -90 and 500.",
	"budgets.problem.nothingLeft": "There is nothing left to change here.",
	"budgets.problem.source":      "Choose another spending budget to take the money from.",
	// %s = budget name, %s = the amount it can still give.
	"budgets.problem.sourceShort": "“%s” can only give %s without touching money it still needs.",
	// %s = budget name.
	"budgets.problem.nextShort":   "“%s” does not have that much next period. Enter a smaller amount.",
	"budgets.problem.fromNext":    "“%s” carries money over, so it cannot borrow from its next period. Take the money from another budget.",
	"budgets.problem.unavailable": "“%s” cannot be calculated right now, usually because an exchange rate is missing. Check your exchange rates in Settings.",
	// %s = currency code.
	"budgets.problem.rate":             "Add an exchange rate for %s first.",
	"budgets.problem.noRoom":           "The goal's account holds no money that is not already set aside. Review your goals first.",
	"budgets.problem.leftoverRate":     "The leftover cannot be added up because an exchange rate is missing. Add it in Settings.",
	"budgets.problem.income":           "Choose what income your budgets count on.",
	"budgets.problem.months":           "Choose between 1 and 12 months.",
	"budgets.problem.futureDay":        "Choose today or an earlier day.",
	"budgets.rule.formulaName":         "Formulas would use one name for the budgets “%s” and “%s”.",
	"budgets.rule.duplicate":           "The budgets “%s” and “%s” would count the same spending.",
	"budgets.notice.leftoverSaving":    "This budget is for saving, so it has no leftover.",
	"budgets.notice.leftoverCarryOver": "This budget already carries what is left into the next month.",
	"budgets.notice.leftoverPeriod":    "Only monthly budgets can give their leftover.",
	"budgets.notice.leftoverEnvelope":  "Envelope budgets already keep what is left.",
	"budgets.notice.leftoverPool":      "This budget sends what is left to the shared overflow pool.",
	// %s = budget name.
	"budgets.notice.standingCover": "The repeating cover for “%s” could not be done. It will be tried again.",
	// %s = account name, %s = currency code.
	"budgets.notice.leftOut": "%s got nothing because there is no exchange rate for %s.",
	// %s = account name, %s = currency code.
	"budgets.notice.tooSmall": "%s got nothing because its share is less than the smallest unit of %s.",
	"budgets.add":             "Add budget",
	"budgets.adjustAll":       "Adjust all",
}
