// SPDX-License-Identifier: MIT

package i18n

// transactionsProblemKeys holds the wording of the problem and notice codes from
// internal/kernel/transactions.
var transactionsProblemKeys = Catalog{
	"transactions.problem.amount":           "Enter an amount of more than zero.",
	"transactions.problem.tooLarge":         "That amount is too large. Enter a smaller amount.",
	"transactions.problem.noAmount":         "There is no amount in this line. Start with one, such as “12.50 Coffee”.",
	"transactions.problem.amounts":          "More than one number here could be the amount. Write the currency with it, such as “%s 12.50”, and add one payment at a time.",
	"transactions.problem.dayOrAmount":      "“%s” could be a day or an amount. Write a day like “Mar 4” or “yesterday”.",
	"transactions.problem.sign":             "“%s” fits more than one of your currencies: %s. Write the code instead, such as “%s 20”.",
	"transactions.problem.noAccountIn":      "None of your accounts for payments is in “%s”. Choose an account under More details.",
	"transactions.problem.twoCurrencies":    "This line names two currencies, “%s”. Leave out one of them.",
	"transactions.problem.moves":            "This sounds like money moved between your own accounts. Add it as a transfer, or press Keep my words if it is a payment.",
	"transactions.problem.commas":           "This could be more than one amount. Leave out what is between the thousands, as in 1234.50.",
	"transactions.problem.decimals":         "Use at most %d digits after the point for %s.",
	"transactions.problem.whole":            "%s has no decimals. Use a whole number.",
	"transactions.problem.payee":            "Say who was paid, or choose a category.",
	"transactions.problem.account":          "Choose an account.",
	"transactions.problem.currency":         "This account keeps its money in %s. Enter the amount in that currency.",
	"transactions.problem.received":         "The two accounts have different currencies. Enter how much arrived.",
	"transactions.problem.category":         "Choose a category.",
	"transactions.problem.direction":        "That category is for money going the other way. Choose another one.",
	"transactions.problem.member":           "That person is no longer in the household. Choose again.",
	"transactions.problem.eventName":        "Give the event a name.",
	"transactions.problem.event":            "That event is gone. Choose another one, or none.",
	"transactions.problem.day":              "Choose a day.",
	"transactions.problem.custom":           "Check %s. This value cannot be used.",
	"transactions.problem.transferCategory": "Money moved between your own accounts has no category.",
	"transactions.problem.splitLines":       "A split needs at least two parts.",
	"transactions.problem.splitRest":        "Leave only one part empty. It gets the rest.",
	"transactions.problem.splitShort":       "The parts do not add up yet. %s is missing.",
	"transactions.problem.splitOver":        "The parts are %s more than the payment.",
	"transactions.problem.splitZero":        "Every part needs an amount of more than zero.",
	"transactions.problem.splitBalance":     "A transfer or a balance correction cannot be split.",
	"transactions.problem.pairSame":         "Both sides are in the same account. Choose another account.",
	"transactions.problem.pairTaken":        "One of these already belongs to another transfer.",
	"transactions.problem.pairWay":          "Both of these go the same way. A transfer leaves one account and arrives in another.",
	"transactions.problem.pairAmount":       "The two amounts are different, so this is not one transfer.",
	"transactions.problem.linkCurrency":     "The money came back in another currency than the purchase, so the two cannot be linked.",
	"transactions.problem.linkWay":          "These two do not belong together, because the money goes the wrong way for it.",
	"transactions.problem.linkTaken":        "This is linked to something else already. Unlink that first.",
	"transactions.problem.groupFew":         "Choose two or more transactions that make one purchase.",
	"transactions.problem.groupTransfer":    "Money moved between your own accounts cannot be part of a purchase.",
	"transactions.problem.grouped":          "One of these is part of another purchase already.",
	"transactions.problem.templateTransfer": "A transfer cannot be saved as a template.",
	"transactions.problem.viewName":         "Give the view a name.",
	"transactions.problem.nothingChosen":    "Choose at least one transaction.",
	// %s = the payment and its day.
	"transactions.rule.group": "The payment “%s” (%s) would be part of two purchases. Take it out of one of them first.",
	// %s = the payment, its day and the category.
	"transactions.rule.moneyBack":    "Money back from “%s” (%s) would be in “%s”, which is a category for income. Change the category of that payment, or what the category is for, first.",
	"transactions.notice.skipped":    "The category of %d did not change, because the new one does not fit.",
	"transactions.notice.moneyBack":  "Money back cannot be income, so one payment needs another category.",
	"transactions.notice.moneyBacks": "Money back cannot be income, so %d payments need another category.",
}

func init() {
	for k, v := range transactionsProblemKeys {
		english[k] = v
	}
}
