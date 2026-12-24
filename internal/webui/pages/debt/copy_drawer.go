// SPDX-License-Identifier: MIT

package debt

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// drawerCopy is the wording of what opens beside the page: one debt, one new loan, another debt.
var drawerCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.debt.one.ends":      "{debt} is paid off in {month}.",
		"web.debt.one.costs":     "It costs {interest} in interest until then.",
		"web.debt.one.free":      "It costs no interest.",
		"web.debt.one.never":     "In this plan, {debt} is {never}.",
		"web.debt.one.out":       "{debt} is not in your plan.",
		"web.debt.one.done":      "{debt} is {done}.",
		"web.debt.one.done.word": "paid off",
		"web.debt.one.favor":     "{debt} is {done}, and {amount} was paid on top.",
		"web.debt.one.figures":   "The figures",
		"web.debt.one.owed":      "Owed today",
		"web.debt.one.why":       "Not in the plan",
		"web.debt.one.next":      "Next payment",
		"web.debt.one.by":        "{amount} by {day}",
		"web.debt.one.by.month":  "{amount} this month",
		"web.debt.one.by.today":  "{amount} today",
		"web.debt.one.interest":  "Interest in it",
		"web.debt.one.minimum":   "Minimum a month",
		"web.debt.one.rate":      "Interest rate a year",
		"web.debt.one.own":       "Ends by its own terms",
		"web.debt.one.years":     "Year by year",
		"web.debt.one.paid":      "{paid} paid, {interest} of it interest",
		"web.debt.one.account":   "See account",
		"web.debt.one.loan":      "See loan",
		"web.debt.one.card":      "See cards",

		"web.debt.new.which":   "Which debts",
		"web.debt.new.rate":    "Interest a year",
		"web.debt.new.count":   "Number of monthly payments",
		"web.debt.new.fee":     "Fee",
		"web.debt.new.start":   "Choose two debts or more and enter what the lender offers to see if it is worth it.",
		"web.debt.new.less":    "{amount} less",
		"web.debt.new.more":    "{amount} more",
		"web.debt.new.never":   "With this loan your debts are {never}.",
		"web.debt.new.rescues": "With this loan you are done in {month}. With your plan you never are.",
		"web.debt.new.sooner":  "You are done in {month}, {span} sooner.",
		"web.debt.new.later":   "You are done in {month}, {span} later.",
		"web.debt.new.when":    "You are done in {month}, as with your plan.",
		"web.debt.new.now":     "The minimums of these debts are {amount} a month now.",
		"web.debt.new.above":   "You would pay {amount} a month more than in your plan.",
		"web.debt.new.check":   "Check first: a fee for paying off early, a rate that can change, and whether you would use the emptied cards again.",

		"web.debt.other.owed":    "You owe",
		"web.debt.other.rate":    "Interest a year",
		"web.debt.other.payment": "You pay a month",
		"web.debt.other.start":   "Enter a debt that is not in the app to see when it would be paid off. Nothing is saved.",
		"web.debt.other.ends":    "At {payment} a month it is paid off in {month}.",
		"web.debt.other.never":   "At {payment} a month it is {never}.",

		"debt.problem.rate":    "Enter a rate between 0% and 1,000%.",
		"debt.problem.count":   "Enter between 1 and 600 payments.",
		"debt.problem.fee":     "Enter a fee of zero or more.",
		"debt.problem.owed":    "Enter a balance above zero.",
		"debt.problem.payment": "Enter a payment above zero.",
		"debt.problem.extra":   "Enter an extra payment of zero or more.",
		"debt.problem.notDebt": "Only a card or a loan can be in the plan.",
		"debt.problem.leftOut": "This account is left out of your totals, so it cannot be in the plan.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.debt.new.cost":    {One: "Replacing this debt costs {amount}, the fee included.", Other: "Combining these {count} debts costs {amount}, the fee included."},
		"web.debt.new.equal":   {One: "Replacing this debt costs the same, the fee included.", Other: "Combining these {count} debts costs the same, the fee included."},
		"web.debt.new.loan":    {One: "The new loan is {amount}, paid back at once.", Other: "The new loan is {amount}, in {count} payments of {payment}."},
		"web.debt.other.costs": {One: "That is one payment, with {interest} in interest.", Other: "That is {count} payments, with {interest} in interest."},
	},
}
