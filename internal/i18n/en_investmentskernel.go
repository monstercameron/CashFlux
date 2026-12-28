// SPDX-License-Identifier: MIT

package i18n

// investmentsKernelKeys holds the wording for the codes internal/kernel/investments reports, and for
// what the screen of today says with its figures.
var investmentsKernelKeys = Catalog{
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
	"investments.problem.older": "There is a newer price already, from %s.",
	// %s = what the purchases have, such as 12.5 or $1,200.00.
	"investments.problem.purchases": "The purchases of this holding come to %s. Correct them first.",
	// %s = name of the holding.
	"investments.problem.noPrice":    "“%s” has no price yet.",
	"investments.problem.lastShares": "These are the last shares. Delete the holding instead, or record a sale.",
	// %s = number of shares.
	"investments.problem.tooMany": "Only %s shares were held on that day.",
	"investments.problem.keeps":   "This sale can no longer be taken back, because its shares were changed or sold since.",
	"investments.problem.columns": "Say what the marked columns are first.",
	// %s = percent.
	"investments.problem.targets":        "The targets add up to %s%%. They have to make 100%%.",
	"investments.problem.index":          "Paste at least two lines with a date and a value.",
	"investments.problem.indexDuplicate": "Each date can only appear once.",
	"investments.problem.unclear":        "First say in which currency the amounts of this account were entered.",
	// %s = name of the holding.
	"investments.problem.wrong":           "The numbers of “%s” cannot be right. Delete it and add it again.",
	"investments.problem.unknownCurrency": "CashFlux does not know this currency.",
	// %s = currency code.
	"investments.notice.split": "The cost stayed the same, so this counts as a split of shares: every purchase keeps its day and its cost.",
	"investments.problem.then": "The amounts could mean two things in this currency. Choose the one with the right numbers.",
	// %s = currency code.
	"investments.problem.otherAccount": "Choose an account in %s. Moving a holding converts nothing.",
	"investments.problem.table":        "There is no table here, or it has more than 20,000 lines.",

	// The old screen.
	"investments.secOption": "Option",
	"investments.expiredOn": "expired on %s",
	// %d = number of holdings.
	"investments.gainUnknown": "%d not counted, because the cost or the price is missing",
	// %s = currency codes.
	"investments.noRate": "Without %s, which has no exchange rate.",
	// %s = account, %s = balance, %s = worth of the holdings.
	"investments.behindLine":   "%s has a balance of %s, but its holdings are worth %s. Update the balance.",
	"investments.costUnknown":  "cost not known",
	"investments.priceUnknown": "no price yet",
	"investments.valueUnknown": "Not known",
	"investments.unclearRow":   "currency not known",
	// %s = account.
	"investments.unclearAsk": "In which currency did you enter the holdings of %s? Until you say, they count in no gain, share or fee. No amount will change.",
	// %s = currency code.
	"investments.unclearDone":       "The holdings of %s are in %s.",
	"investments.priceSaved":        "Saved the price of %s.",
	"investments.added":             "Added %s.",
	"investments.removed":           "Removed %s.",
	"investments.costOptional":      "Leave this empty if you do not know it.",
	"investments.bought":            "Added the purchase.",
	"investments.unbought":          "Removed the purchase.",
	"investments.notInvested":       "Not invested",
	"investments.class":             "What it is invested in",
	"investments.class.stocks":      "Stocks",
	"investments.class.bonds":       "Bonds",
	"investments.class.mixed":       "Mixed funds",
	"investments.class.property":    "Real estate",
	"investments.class.commodities": "Commodities",
	"investments.class.crypto":      "Crypto",
	"investments.class.cash":        "Cash",
	"investments.class.other":       "Something else",
	"investments.class.":            "Not sorted",

	// %s = amount, %s = amount.
	"investments.growthPaid": "%s was paid in and %s taken out",
	// %s = amount.
	"investments.growthEarned": "%s from gains, dividends and fees",
	// %s = yearly fees.
	"investments.feeYearly": "Fund fees cost about %s a year at current value.",
	// %d = number of holdings.
	"investments.feeUnknown": "%d holdings have no fee entered.",

	// %.1f = percent, %d = days.
	"invret.periodYours": "Your own money returned %.1f%% over these %d days, counting when you paid in.",
	"invret.none":        "There is not enough history yet to work out a return.",

	// %d = days.
	"invret.overDays": "Worked out over %d days.",

	// %s = shares.
	"lots.undated": "%s of your shares have no purchase day. A sale counts them as the oldest.",
	// %s = shares, %s = shares.
	"lots.tooMany": "These purchases come to %s shares, but you hold %s. Correct one of them before you sell.",
	// %s = amount.
	"sell.gains":   "This sale realizes %s.",
	"sell.unknown": "Nobody has said what these shares cost, so the gain is not known.",
	"sell.undated": "%s of it is for shares without a purchase day.",
	// %s = name.
	"sell.saved": "Recorded the sale of %s.",

	// %s = amount.
	"income.lastYear": "Has paid you %s in the last 12 months.",
	// %s = amount, %s = percent.
	"income.lastYearShare": "Has paid you %s in the last 12 months, %s%% of what the shares cost.",
	"income.category":      "Category",

	// %d = numbers of holdings.
	"holdingImport.found":   "%d new, %d changed, %d the same, %d lines left out.",
	"holdingImport.saved":   "Imported: %d added, %d changed.",
	"holdingImport.same":    "Same",
	"holdingImport.left":    "Left out",
	"holdingImport.changed": "Changed",
	// %s = names.
	"holdingImport.missing": "Not in the table, so they stay as they are: %s. If you sold them, record the sale.",
	// %s = number of shares.
	"holdingImport.fewer": "%s shares fewer than before",
	"holdingImport.ask":   "Say what these columns are",
	// %s = title of the column, %s = its first value.
	"holdingImport.askColumn": "“%s”, such as %s",
	"holdingImport.choose":    "Choose…",

	"holdingImport.use.unused":       "Not used",
	"holdingImport.use.ticker":       "Ticker",
	"holdingImport.use.name":         "Name",
	"holdingImport.use.shares":       "Number of shares",
	"holdingImport.use.price":        "Price of one share",
	"holdingImport.use.cost":         "What all shares cost",
	"holdingImport.use.costPerShare": "What one share cost",
	"holdingImport.use.class":        "What it is invested in",
	"holdingImport.use.industry":     "Industry",
	"holdingImport.use.region":       "Region",
	"holdingImport.use.currency":     "Currency",

	"holdingImport.skip.choice":   "Left out by you",
	"holdingImport.skip.noShares": "No number of shares",
	"holdingImport.skip.noName":   "No name or ticker",
	// %s = the text of a cell.
	"holdingImport.skip.number": "“%s” is not a clear number",
	"holdingImport.skip.total":  "A line of totals",
	"holdingImport.skip.twice":  "It fits more than one holding, or is there twice",
	// %s = currency code.
	"holdingImport.skip.currency": "In another currency: %s",

	// %s = amount, %s = name of the index.
	"bench.more": "You have %s more than the same money in %s would have made.",
	"bench.less": "You have %s less than the same money in %s would have made.",
	"bench.same": "You have as much as the same money in %s would have made.",
	// %s = date.
	"bench.until": "The comparison ends on %s, the last day of the series.",
	// %d = lines.
	"bench.unread": "%d lines could not be read.",
}

func init() {
	for key, text := range investmentsKernelKeys {
		english[key] = text
	}
}
