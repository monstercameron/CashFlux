// SPDX-License-Identifier: MIT

package budgets

import "github.com/monstercameron/GoWebFrameWerks/i18n"

var answerCopy = i18n.Catalog{
	Plurals: map[string]i18n.PluralForms{
		"web.budgets.answer.overMany":   {One: "{count} budget is {amount} over.", Other: "{count} budgets are {amount} over together."},
		"web.budgets.answer.incomeGone": {One: "{count} income category you chose is no longer there. Choose your income categories again.", Other: "{count} income categories you chose are no longer there. Choose your income categories again."},
		"web.budgets.alert.over":        {One: "{budget} is {amount} over, with {count} day left.", Other: "{budget} is {amount} over, with {count} days left."},
		"web.budgets.alert.many":        {One: "{count} budget is {amount} over.", Other: "{count} budgets are {amount} over together."},
		"web.budgets.alert.rate": {
			One:   "{count} budget cannot be worked out without an exchange rate for {currencies}.",
			Other: "{count} budgets cannot be worked out without an exchange rate for {currencies}.",
		},
	},
	Messages: map[string]string{
		"web.budgets.answer.fine":              "Your budgets are on track, with {amount} left until {day}.",
		"web.budgets.answer.over":              "{budget} is {amount} over.",
		"web.budgets.answer.rest":              "The other budgets have {left} left until {day}.",
		"web.budgets.answer.spent":             "Your budgets are used up until {day}.",
		"web.budgets.answer.saving":            "You have put aside {amount} of {of}.",
		"web.budgets.answer.whole.left":        "You have {amount} left to spend until {day}.",
		"web.budgets.answer.whole.envelopes":   "Your envelopes hold {amount} until {day}.",
		"web.budgets.answer.whole.last":        "You have {amount} left to spend today, the last day.",
		"web.budgets.answer.whole.over":        "All in all you are {amount} over your budgets for {month}.",
		"web.budgets.answer.whole.day":         "That is {each} a day.",
		"web.budgets.answer.whole.billsAndDay": "After {bills} for bills still to come, that is {each} a day.",
		"web.budgets.answer.whole.bills":       "Bills still to come need {bills}.",
		"web.budgets.answer.whole.lasts":       "At this pace it lasts, with about {amount} to spare.",
		"web.budgets.answer.whole.just":        "At this pace it just lasts.",
		"web.budgets.answer.whole.runsOut":     "At this pace the money is gone by {day}.",
		"web.budgets.answer.whole.aside":       "With what has to be set aside for later bills, it is about {amount} short.",
		"web.budgets.answer.past.fine":         "In {month} you stayed {amount} inside your budgets.",
		"web.budgets.answer.past.over":         "{month} ended {amount} over.",
		"web.budgets.answer.next.fits":         "The plan for {month} uses {amount} of the {of} you expect.",
		"web.budgets.answer.next.over":         "The plan for {month} is {amount} more than you expect to come in.",
		"web.budgets.answer.next.plain":        "The plan for {month} comes to {amount}.",
		"web.budgets.answer.toPlan":            "{amount} of your income is not planned yet.",
		"web.budgets.answer.toPlan.month":      "You still have {amount} to plan for {month}.",
		"web.budgets.answer.noIncome":          "Say what you earn, to see what is left to plan.",
		"web.budgets.answer.allPlanned":        "All your income is planned.",
		"web.budgets.answer.flex.left":         "You have {amount} left for everyday spending until {day}.",
		"web.budgets.answer.flex.over":         "Everyday spending is {amount} over.",
		"web.budgets.answer.flex.noRate":       "The amount for everyday spending is in {currency}, which has no exchange rate.",
		"web.budgets.answer.flex.none":         "Set an amount for everyday spending to see what is left.",
		"web.budgets.answer.partial":           "That leaves out amounts in {currencies}, which have no exchange rate.",
		"web.budgets.answer.unknown":           "Add an exchange rate for {currencies} to see what is left.",

		"web.budgets.alert.over.future": "{budget} is already {amount} over.",
		"web.budgets.alert.over.last":   "{budget} is {amount} over. Its last day is today.",
		"web.budgets.alert.over.past":   "{budget} ended {amount} over.",
		"web.budgets.alert.pace":        "{budget} will be about {amount} over by {day}.",
		"web.budgets.alert.bills":       "{budget} needs {amount} more for bills due by {day}.",
		"web.budgets.alert.funds":       "Saving for yearly bills needs {amount} more a month than is left.",
		"web.budgets.alert.see":         "See why",
		"web.budgets.alert.seeFor":      "See why for {budget}",
		"web.budgets.alert.moveFor":     "Move money to {budget}",
		"web.budgets.alert.moveAll":     "Move money to overspent budgets",
		"web.budgets.alert.goals":       "See goals",
		"web.budgets.alert.rate.add":    "Add rate",
	},
}
