// SPDX-License-Identifier: MIT

package i18n

// planningKernelKeys holds the wording for the codes internal/kernel/planning reports.
var planningKernelKeys = Catalog{
	"planning.problem.name":  "Give it a name.",
	"planning.problem.start": "Choose what the plan starts with. This account is not in use any more.",
	// %s = currency code.
	"planning.problem.rate":   "There is no exchange rate for %s. Add one in Settings first.",
	"planning.problem.amount":     "Enter an amount. It cannot be below zero.",
	"planning.problem.amountZero": "Enter an amount above zero.",
	// %s = the household's currency.
	"planning.problem.currency": "The amount has to be in %s.",
	"planning.problem.month":    "Choose a month within the next fifty years.",
	"planning.problem.order":    "The last month is before the first one.",
	// %d = the most months a plan can have.
	"planning.problem.long":    "A plan can have at most %d months.",
	"planning.problem.outside": "Choose a day within the months of the plan.",
	"planning.problem.empty":   "Enter a monthly amount, or at least one single amount.",
	// %s = the lowest and the highest percentage.
	"planning.problem.percent": "Enter a percentage from %s to %s.",
	// %d = the first and the last year.
	"planning.problem.year":     "Enter a year from %d to %d.",
	"planning.problem.tooLarge": "These amounts are too large to work with.",
}

// planningScreenKeys holds the wording the page in internal/screens needs for what the kernel answers.
var planningScreenKeys = Catalog{
	// %s = a list of currency codes.
	"planning.leftOut": "Left out, because there is no exchange rate for it: %s.",
	// %s = currency code.
	"planning.keepLabel":     "Always keep at least (%s)",
	"planning.noCashAccount": "Add a checking, savings or cash account to see this.",
	// %s = a day, then an amount.
	"planning.cashRunsOut":   "The cash runs out on %s. Then %s is missing.",
	"planning.cashBelowKeep": "On %s only %s is left. That is less than you want to keep.",
	"planning.affordMonth":   "When?",
	"planning.affordNow":     "Now",
	"planning.affordLeft":    "Left afterwards",
	// %s = a month.
	"planning.affordBy":    "At your usual pace it fits in %s.",
	"planning.affordGoals": "It would fit in time if your goals did not need a part of what you keep.",
	// %s = a day.
	"planning.affordNoPace":      "From %s on there is a whole month of records to say when it will fit.",
	"planning.forecastNoAccount": "Add an account to see where your net worth is heading.",
	"planning.forecastNoPace":    "From %s on there is a whole month of records to go by.",
	// %s = what a usual month keeps, then net worth in a year.
	"planning.forecastPace":      "A usual month leaves %s. At that pace you reach %s in twelve months.",
	"planning.percentUnreadable": "Enter percentages as numbers, such as 2.5.",
	"plans.startsWith":           "Starts with",
	"plans.startsHousehold":      "What the household has",
	"plans.startsAmount":         "An amount",
	// %s = a month.
	"plans.runsOut": "Runs out in %s",
	// %s = an amount.
	"plans.moreThanUsual": "%s more than at your usual pace",
	"plans.lessThanUsual": "%s less than at your usual pace",
	// %s = the name of the plan.
	"plans.deleted": "Deleted %s.",
	// %s = an amount.
	"retire.now":       "Your retirement accounts hold %s today.",
	"retire.enoughNow": "You would need about %s to stop working. You have that already.",
	// %d = in how many of 100 futures, then years.
	"retire.futures": "In %d of 100 simulated futures the money lasts %d years.",
	// %d = year, %s = lower amount, %s = upper amount.
	"retire.likelyRange": "Likely range in %d: %s to %s in today's money — not a promise (10 of 100 simulated futures end below, 10 above).",
	// %d = how many were worked out.
	"retire.futuresMethod": "%d futures were worked out, with good and bad years around the return you expect. Real markets can have worse years than these.",
}

func init() {
	for _, keys := range []Catalog{planningKernelKeys, planningScreenKeys} {
		for key, text := range keys {
			english[key] = text
		}
	}
}
