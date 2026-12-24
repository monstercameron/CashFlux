// SPDX-License-Identifier: MIT

package i18n

// creditSurfaceKeys is what the Credit screen says about the cards.
var creditSurfaceKeys = Catalog{
	"credit.pageTitle": "Credit habits",
	"credit.noScore":   "CashFlux no longer makes up a credit score. It shows how much of your limits you use and which due dates have a payment.",

	"credit.uses":        "Your cards use %d%% of their limits.",
	"credit.within":      "That is within the 30% many lenders like to see.",
	"credit.payOne":      "Paying %s on %s brings it to 30%%.",
	"credit.payAll":      "Paying %s in all brings every card to 30%%.",
	"credit.nothing":     "You owe nothing on your cards.",
	"credit.noLimits":    "You owe %s on your cards.",
	"credit.addLimits":   "Add their limits to see how much of them you use.",
	"credit.needsRate":   "Add an exchange rate for %s to see how much of your limits you use.",
	"credit.unknown":     "The balance of %s cannot be worked out. Check its entries.",
	"credit.leavesOut":   "That leaves out cards in %s, which have no exchange rate.",
	"credit.oneNoLimit":  "%s has no limit yet, so it is not counted.",
	"credit.someNoLimit": "%d cards have no limit yet, so they are not counted.",

	"credit.utilTitle":      "How much you use",
	"credit.used":           "%d%% used",
	"credit.balanceOfLimit": "%s of %s limit",
	"credit.payToReach":     "Pay %s to reach 30%%",
	"credit.overLimit":      "%s over the limit. Pay %s to reach 30%%",
	"credit.inFavor":        "%s paid too much",
	"credit.owesNoLimit":    "You owe %s. No limit yet",
	"credit.noRate":         "Needs an exchange rate for %s",
	"credit.noBalance":      "The balance cannot be worked out",
	"credit.closes":         "Statement closes %s",

	"credit.editLimit":        "Edit limit",
	"credit.limitLabel":       "Credit limit",
	"credit.limitPlaceholder": "Set limit",
	"credit.limitEditAria":    "Edit credit limit for %s",
	"credit.limitSaved":       "Saved",
	"credit.limitNotSaved":    "The limit could not be saved. Check the amount and reload if this account changed.",

	"credit.ontimeTitle":  "Payments found",
	"credit.paid":         "%d of %d due dates have a payment",
	"credit.paidOf":       "%d of %d",
	"credit.paidNone":     "No due dates to check yet",
	"credit.paidNothing":  "No due dates to check yet",
	"credit.paidNoDay":    "No payment day entered",
	"credit.missed":       "No payment found for %s",
	"credit.paidAfterOne": "Paid, booked %d day after the due date, %s",
	"credit.paidAfter":    "Paid, booked %d days after the due date, %s",
	"credit.unsure":       "%s: we can't tell. %s came in on %s. If it is a payment, make it a transfer.",
	"credit.paidWhy":      "This looks at the last twelve months. A payment you did not record shows as missing, and one booked up to five days after the due date counts.",

	"credit.pastTitle":   "What your cards owed together",
	"credit.pastLess":    "%s less than on %s",
	"credit.pastMore":    "%s more than on %s",
	"credit.pastSame":    "The same as on %s",
	"credit.pastEmpty":   "Nothing was owed on cards with a limit in the last twelve months.",
	"credit.pastLeftOut": "Cards that are not counted here: %d",

	"credit.aiTitle":      "The assistant on your cards",
	"credit.aiBtn":        "Ask the assistant",
	"credit.emptyBody":    "Add a credit card with its limit to see how much of it you use.",
	"credit.seeFullPanel": "See each card and its payments →",
}

func init() {
	for k, v := range creditSurfaceKeys {
		english[k] = v
	}
}
