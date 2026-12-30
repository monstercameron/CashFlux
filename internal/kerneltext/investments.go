// SPDX-License-Identifier: MIT

package kerneltext

// investments is what internal/kernel/investments says.
var investments = texts{
	"investments.problem.view": "This view does not exist. Go back to all investments.",
	// %s = account name.
	"investments.problem.balance":  "The balance of “%s” is too large to work out. Check its transactions.",
	"investments.problem.missing":  "Fill this in first.",
	"investments.problem.name":     "Enter a name or a ticker.",
	"investments.problem.negative": "Enter an amount of zero or more.",
	"investments.problem.positive": "Enter a number above zero.",
	"investments.problem.range":    "This is outside of what is possible here. Check the number and the day.",
	// %s = currency code.
	"investments.problem.currency": "Enter this amount in %s.",
	"investments.problem.category": "Choose a category.",
	"investments.problem.future":   "Choose today or an earlier day.",
	// %s = date.
	"investments.problem.older": "There is a newer price already, from %s. Choose that day or a later one.",
	// %s = what the purchases have, such as 12.5 or $1,200.00.
	"investments.problem.purchases": "The purchases of this holding come to %s. Correct them first.",
	// %s = name of the holding.
	"investments.problem.noPrice":    "“%s” has no price yet. Enter its price first.",
	"investments.problem.lastShares": "These are the last shares. Delete the holding instead, or record a sale.",
	// %s = number of shares.
	"investments.problem.tooMany": "Only %s shares were held on that day. Enter that many or fewer.",
	"investments.problem.keeps":   "This sale can no longer be taken back, because its shares were changed or sold since.",
	"investments.problem.columns": "Say what the marked columns are first.",
	// %s = percent.
	"investments.problem.targets":        "The targets add up to %s%%. They have to make 100%%.",
	"investments.problem.index":          "Paste at least two lines with a date and a value.",
	"investments.problem.indexDuplicate": "Each date can only appear once. Take out the lines that repeat one.",
	"investments.problem.unclear":        "First say in which currency the amounts of this account were entered.",
	// %s = name of the holding.
	"investments.problem.wrong":           "The numbers of “%s” cannot be right. Delete it and add it again.",
	"investments.problem.unknownCurrency": "CashFlux does not know this currency. Enter its three letters, such as EUR.",
	// %s = currency code.
	"investments.notice.split": "The cost stayed the same, so this counts as a split of shares: every purchase keeps its day and its cost.",
	"investments.problem.then": "The amounts could mean two things in this currency. Choose the one with the right numbers.",
	// %s = currency code.
	"investments.problem.otherAccount": "Choose an account in %s. Moving a holding converts nothing.",
	"investments.problem.table":        "There is no table here, or it has more than 20,000 lines. Paste a shorter one, with one holding on each line.",
}
