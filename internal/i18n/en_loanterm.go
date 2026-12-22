// SPDX-License-Identifier: MIT

package i18n

var loanTermKeys = Catalog{
	// What is booked next to a payment. Name of the loan, then the amount.
	"loans.notice.interest": "Part of what you paid on %s is interest, about %s. It is booked as an entry of its own.",
	"loans.notice.included": "Part of what you paid on %s is for taxes and insurance, about %s. It is booked as an entry of its own.",

	"loans.problem.rate":     "Enter a rate from 0% to 100%.",
	"loans.problem.payment":  "Enter a payment above zero.",
	"loans.problem.includes": "Taxes and insurance have to be less than the payment.",
	"loans.problem.currency": "Enter this amount in %s, the currency of the loan.",
	"loans.problem.dueDay":   "Enter a day from 1 to 31.",
	"loans.problem.count":    "Enter from 1 to 1,200 payments.",

	"loans.leftOfTerm": "%d of %d payments are left, counted from the start in %s.",
	"loans.pastTerm":   "This loan started in %s, so its term is over, but a balance is still owed. Check the term.",
}

func init() {
	for key, value := range loanTermKeys {
		english[key] = value
	}
}
