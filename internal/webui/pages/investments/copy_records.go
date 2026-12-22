// SPDX-License-Identifier: MIT

package investments

// recordWords are those of the drawers.
var recordWords = map[string]string{
	"web.investments.one":              "Investment",
	"web.investments.one.up":           "It is worth {amount}, {gain} more than you paid.",
	"web.investments.one.down":         "It is worth {amount}, {gain} less than you paid.",
	"web.investments.one.same":         "It is worth {amount}, which is what you paid.",
	"web.investments.one.noCost":       "It is worth {amount}.",
	"web.investments.one.noPrice":      "It has no price yet, so nobody knows what it is worth.",
	"web.investments.one.differ":       "You hold {held}, but the purchases add up to {bought}.",
	"web.investments.one.income":       "Record dividend",
	"web.investments.one.transactions": "Transactions",
	"web.investments.one.remove":       "Delete holding",
	"web.investments.one.removed":      "{name} deleted",

	"web.investments.facts":         "Details",
	"web.investments.fact.shares":   "How many",
	"web.investments.fact.price":    "Price",
	"web.investments.fact.paid":     "You paid",
	"web.investments.fact.unknown":  "Not known",
	"web.investments.fact.each":     "You paid for one",
	"web.investments.fact.account":  "Account",
	"web.investments.fact.ticker":   "Ticker",
	"web.investments.fact.kind":     "Kind",
	"web.investments.fact.fee":      "Yearly fee",
	"web.investments.fact.industry": "Industry",
	"web.investments.fact.region":   "Region",

	"web.investments.bought":         "Bought",
	"web.investments.bought.count":   "{shares} bought",
	"web.investments.bought.undated": "Without a date",
	"web.investments.bought.long":    "Held for more than a year",
	"web.investments.bought.short":   "Held for a year or less",
	"web.investments.bought.remove":  "Remove",
	"web.investments.bought.removed": "Purchase removed",

	"web.investments.paid":       "Paid out",
	"web.investments.paid.none":  "Nothing paid out yet.",
	"web.investments.paid.year":  "{amount} in the last 12 months.",
	"web.investments.paid.yield": "{amount} in the last 12 months, {percent}% of what you paid.",

	"web.investments.sale.up":       "You sold {shares} for {amount}, {gain} more than they cost.",
	"web.investments.sale.down":     "You sold {shares} for {amount}, {gain} less than they cost.",
	"web.investments.sale.same":     "You sold {shares} for {amount}, which is what they cost.",
	"web.investments.sale.noCost":   "You sold {shares} for {amount}. What they cost is not known.",
	"web.investments.sale.day":      "Day",
	"web.investments.sale.long":     "Held for more than a year",
	"web.investments.sale.short":    "Held for a year or less",
	"web.investments.sale.undated":  "Bought on an unknown day",
	"web.investments.sale.used":     "Bought and sold",
	"web.investments.sale.count":    "{shares} sold",
	"web.investments.sale.boughtOn": "Bought {day}",
	"web.investments.sale.notKept":  "Nobody wrote down which ones these were.",
	"web.investments.sale.undo":     "Take back this sale",
	"web.investments.sale.undone":   "Sale taken back. You hold {shares} of {name} again.",

	"web.investments.form.amount": "Amount",
	"web.investments.form.day":    "Day",
	"web.investments.form.note":   "Note",

	"web.investments.income.says":  "This adds a transaction and raises the balance of {account}.",
	"web.investments.income.entry": "Dividend from {name}",
	"web.investments.income.save":  "Record dividend",
	"web.investments.income.saved": "Dividend recorded",

	"web.investments.targets.says":    "Say how you want your money divided, in percent. CashFlux buys and sells nothing. It only shows the difference.",
	"web.investments.targets.save":    "Save targets",
	"web.investments.targets.saved":   "Targets saved",
	"web.investments.targets.remove":  "Remove targets",
	"web.investments.targets.removed": "Targets removed",
}
