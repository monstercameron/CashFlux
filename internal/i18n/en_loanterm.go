// SPDX-License-Identifier: MIT

package i18n

// loanKeys are what the kernel area loans reports, and what the Loans screen says about it.
var loanKeys = Catalog{
	// What is booked next to a payment. Name of the loan, then the amount.
	"loans.notice.interest": "Part of what you paid on %s is interest, about %s. It is booked as an entry of its own.",
	"loans.notice.included": "Part of what you paid on %s is for taxes and insurance, about %s. It is booked as an entry of its own.",

	"loans.problem.rate":     "Enter a rate from 0% to 100%.",
	"loans.problem.rateKind": "Choose whether the old rate was wrong or the rate changed.",
	"loans.problem.payment":  "Enter a payment above zero.",
	"loans.problem.includes": "Taxes and insurance have to be less than the payment.",
	"loans.problem.currency": "Enter this amount in %s, the currency of the loan.",
	"loans.problem.dueDay":   "Enter a day from 1 to 31.",
	"loans.problem.count":    "Enter from 1 to 1,200 payments.",
	"loans.problem.tooLarge": "That amount is too large. Enter a smaller amount.",

	"loans.needsRate":        "Add the interest rate of this loan to see when it is paid off.",
	"loans.needsPayment":     "Add what you pay each month to see when this loan is paid off.",
	"loans.neverEnds":        "At %s a month this loan is never paid off. The interest alone is %s a month.",
	"loans.paidOff":          "This loan is paid off.",
	"loans.inFavor":          "This loan is paid off, with %s in your favor.",
	"loans.unknown":          "The balance of this loan cannot be worked out. Check its entries.",
	"loans.wrongBalance":     "This balance is about %s too low, because earlier payments took off their interest too. Enter the balance your lender gives on Accounts.",
	"loans.leftAtTerm":       "The term ends in %s, and %s is still owed then at this payment.",
	"loans.endsEarly":        "This ends %s before its term. If your payment includes taxes and insurance, the end comes later than it says here.",
	"loans.oldBalance":       "The balance was last checked on %s. The figures here are only as good as that.",
	"loans.neverChecked":     "The balance was never checked. The figures here are only as good as that.",
	"loans.workedOut":        "Worked out from the term",
	"loans.toGo":             "%d payments to go",
	"loans.extraStill":       "Even with that, the loan is never paid off.",
	"loans.extraEnds":        "Then the loan is paid off in %s and costs %s in interest. Without it, it never is.",
	"loans.extraSaves":       "That saves %s in interest. The loan is paid off in %s, as before.",
	"loans.extraSooner":      "That saves %s in interest. The loan is paid off in %s, %s sooner.",
	"accel.noLoans":          "None of your loans has an end that can be worked out, so there is nothing to compare.",
	"accel.biweeklyInterest": "Saves about %s in interest.",
}

func init() {
	for key, value := range loanKeys {
		english[key] = value
	}
}
