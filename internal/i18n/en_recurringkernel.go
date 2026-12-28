// SPDX-License-Identifier: MIT

package i18n

// recurringKernelKeys holds the wording for the codes internal/kernel/recurring reports.
var recurringKernelKeys = Catalog{
	"recurring.unnamed.payment":  "Payment without a name",
	"recurring.unnamed.income":   "Income without a name",
	"recurring.problem.name":     "Give it a name.",
	"recurring.problem.amount":   "Enter an amount above zero.",
	"recurring.problem.tooLarge": "That amount is too large. Enter a smaller amount.",
	// %s = account name, %s = currency code.
	"recurring.problem.currency": "To post by itself, the amount has to be in the currency of “%s”: %s.",
	// %s = currency code.
	"recurring.problem.itemCurrency": "Enter the price in %s.",
	"recurring.cadenceFourWeeks":     "Every 4 weeks",
	"recurring.cadenceTwiceAYear":    "Twice a year",
	"recurring.problem.cadence":      "Choose how often it repeats.",
	"recurring.problem.monthDays":    "Choose two different days. The first one can be the 27th at the latest.",
	"recurring.problem.notThatDay":   "Choose a date that is on one of the two days.",
	"recurring.problem.account":      "Choose an account that still exists.",
	"recurring.problem.category":     "Choose a category that still exists.",
	"recurring.problem.direction":    "That category is for income. Choose one for spending.",
	"recurring.problem.debt":         "Choose a loan or card that you still use, and not the one this is paid from.",
	"recurring.problem.needsAccount": "Choose the account it is paid from first.",
	// %s = name.
	"recurring.problem.paused": "“%s” is paused. Resume it before you pay it.",
	// %s = name.
	"recurring.problem.noDate": "“%s” has no due date yet. Edit it and choose one.",
	// %s = name, %s = date.
	"recurring.problem.notDue": "“%s” is not due on %s.",
	// %s = name, %s = date.
	"recurring.problem.notNext": "Only the next payment of “%s” can be moved, the one due on %s.",
	// %s = name, %s = date, %s = date.
	"recurring.problem.moveDay": "“%s” can be moved to a day from %s to %s.",
	// %s = name.
	"recurring.problem.cannotMove": "“%s” is behind: the payment after this one is due already. Say first whether this one was paid.",
	// %s = currency code.
	"recurring.problem.rate":    "There is no exchange rate for %s. Add it in Settings and try again.",
	"recurring.problem.matched": "This payment is not matched to that bill.",
	"recurring.problem.budget":  "This item counts towards another budget now. Open the price change again.",
	"recurring.problem.range":   "Choose an end day after the first one and at most two years from now.",
	// The note on a payment that is booked on another day than it was due. %s = date.
	"recurring.paymentFor": "Payment for %s",
	// Read from the form before the kernel is asked.
	"recurring.problem.date": "Choose a date from the calendar.",
	// %s = name, %s = date.
	"recurring.rule.match": "“%s” would have two payments for the one due on %s. Unlink one of them first.",
	// %s = name, %s = date.
	"recurring.rule.paysTwo": "The payment “%s” (%s) would pay two due dates. Unlink it from one of them first.",
	// %s = name, %s = date.
	"recurring.notice.notPosted": "Could not post “%s”, due %s. It is still due.",
	// %d = how many, two or more.
	"recurring.notice.unmatched": "The payment was taken off %d due dates.",
	// %s = name.
	"recurring.notice.questionDone": "The price review for “%s” is done.",
}

func init() {
	for key, text := range recurringKernelKeys {
		english[key] = text
	}
}
