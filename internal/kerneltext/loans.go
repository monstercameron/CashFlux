// SPDX-License-Identifier: MIT

package kerneltext

// loans is what internal/kernel/loans says.
var loans = texts{
	// What is recorded next to a payment. Name of the loan, then the amount.
	"loans.notice.interest": "Part of what you paid on %s is interest, about %s. It is recorded as an entry of its own.",
	"loans.notice.included": "Part of what you paid on %s is for taxes and insurance, about %s. It is recorded as an entry of its own.",

	"loans.problem.rate":     "Enter a rate from 0% to 100%.",
	"loans.problem.rateKind": "Choose whether the old rate was wrong or the rate changed.",
	"loans.problem.payment":  "Enter a payment above zero.",
	"loans.problem.includes": "Taxes and insurance have to be less than the payment.",
	"loans.problem.currency": "Enter this amount in %s, the currency of the loan.",
	"loans.problem.dueDay":   "Enter a day from 1 to 31.",
	"loans.problem.count":    "Enter from 1 to 1,200 payments.",
	"loans.problem.tooLarge": "That amount is too large. Enter a smaller amount.",
}
