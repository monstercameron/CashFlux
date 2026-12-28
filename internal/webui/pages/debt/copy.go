// SPDX-License-Identifier: MIT

package debt

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = merged(pageCopy, drawerCopy)

func merged(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

var pageCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.debt.title":    "Debt",
		"web.debt.pay":      "Pay",
		"web.debt.add":      "Add debt",
		"web.debt.combine":  "Compare one new loan",
		"web.debt.estimate": "Work out another debt",

		"web.debt.views":      "What to show",
		"web.debt.view.plan":  "Plan",
		"web.debt.view.loans": "Loans",
		"web.debt.view.cards": "Cards",

		"web.debt.answer.pay":                "Next, pay {amount} on {debt} by {day}, and the minimum on the others.",
		"web.debt.answer.pay.month":          "Next, pay {amount} on {debt} this month, and the minimum on the others.",
		"web.debt.answer.pay.today":          "Next, pay {amount} on {debt} today, and the minimum on the others.",
		"web.debt.answer.pay.passed":         "Next, pay {amount} on {debt}, due since {day}, and the minimum on the others.",
		"web.debt.answer.payOff":             "Next, pay {amount} on {debt} by {day}. That pays it off.",
		"web.debt.answer.payOff.month":       "Next, pay {amount} on {debt} this month. That pays it off.",
		"web.debt.answer.payOff.today":       "Next, pay {amount} on {debt} today. That pays it off.",
		"web.debt.answer.payOff.passed":      "Next, pay {amount} on {debt}, due since {day}. That pays it off.",
		"web.debt.answer.one":                "Next, pay {amount} by {day}.",
		"web.debt.answer.one.month":          "Next, pay {amount} this month.",
		"web.debt.answer.one.today":          "Next, pay {amount} today.",
		"web.debt.answer.one.passed":         "Next, pay {amount}, due since {day}.",
		"web.debt.answer.end.one":            "{debt} is paid off in {month}.",
		"web.debt.answer.keep":               "Keep paying {monthly} a month. When a debt is gone, its payment goes to the next one.",
		"web.debt.answer.keep.one":           "Keep paying {monthly} a month.",
		"web.debt.answer.minimums.never":     "With only the minimums they are {never}.",
		"web.debt.answer.minimums.never.one": "With only the minimum it is {never}.",
		"web.debt.answer.never":              "At {monthly} a month, your debts are {never}.",
		"web.debt.answer.never.one":          "At {monthly} a month, {debt} is {never}.",
		"web.debt.answer.never.word":         "never paid off",
		"web.debt.answer.needed":             "It takes more than {needed} a month.",
		"web.debt.answer.rate":               "Add the interest rate of {debt} to see when it is paid off.",
		"web.debt.answer.minimum":            "Add the minimum payment of {debt} to see when it is paid off.",
		"web.debt.answer.details":            "Add what is missing to see when your debts are paid off.",
		"web.debt.answer.none":               "You owe {amount}, and none of it is in your plan.",
		"web.debt.answer.nothing":            "You owe {nothing}.",
		"web.debt.answer.nothing.word":       "nothing",
		"web.debt.answer.unknown":            "The balance of {debt} cannot be worked out, so there is no plan.",

		"web.debt.need.grows":      "{debt} grows: its minimum is {minimum}, and the interest is {interest} a month.",
		"web.debt.need.grows.more": "{debt} grows: its minimum is {minimum}, and the interest is {interest} a month. {more}.",
		"web.debt.need.wrong":      "Payments on {debt} took off their interest too, about {amount}, so you owe more than it says here. Enter the balance your lender gives.",
		"web.debt.need.noRate":     "{debt} is outside your plan because its interest rate is missing.",
		"web.debt.need.noMinimum":  "{debt} is outside your plan because its minimum payment is missing.",
		"web.debt.need.noExchange": "{debt} is outside your plan because there is no exchange rate for {currency}.",
		"web.debt.act.change":      "Change minimum",
		"web.debt.act.balance":     "Update balance",
		"web.debt.act.rate":        "Add rate",
		"web.debt.act.minimum":     "Add minimum",
		"web.debt.act.both":        "Add details",
		"web.debt.act.exchange":    "Add exchange rate",
		"web.debt.act.for":         "{action} for {debt}",
		"web.debt.act.overdrawn":   "Move money",

		"web.debt.road.without":  "Without extra",
		"web.debt.road.all":      "All together",
		"web.debt.road.gone":     "{debt} gone",
		"web.debt.road.first":    "{debt} is gone first, in {month}",
		"web.debt.road.two":      "{debt} and {other} are gone in {month}",
		"web.debt.road.both":     "{debt} and {other} are gone first, in {month}",
		"web.debt.road.one":      "{debt} is gone in {month}",
		"web.debt.road.never":    "At this pace the debts are never all gone",
		"web.debt.more.start":    "Without anything extra you are done in {month}. Move the slider to see what more a month saves.",
		"web.debt.more.never":    "Without anything extra your debts are never paid off. Move the slider to see what more a month does.",
		"web.debt.more.sooner":   "With {extra} extra a month you are done in {month}: {span} sooner, with {saved} less interest.",
		"web.debt.more.free":     "With {extra} extra a month you are done in {month}: {span} sooner.",
		"web.debt.more.cheaper":  "With {extra} extra a month you are done in the same month, with {saved} less interest.",
		"web.debt.more.same":     "With {extra} extra a month nothing changes.",
		"web.debt.more.rescues":  "With {extra} extra a month you are done in {month}. Without it you never are.",
		"web.debt.more.still":    "Even with {extra} extra a month your debts are never paid off.",
		"web.debt.more.slider":   "Extra a month, on top of {minimums}",
		"web.debt.more.other":    "Another amount a month ({currency})",
		"web.debt.more.once":     "Only once? See Allocate",
		"web.debt.more.wrong":    "Enter an amount of zero or more, such as 75 or 51.67.",
		"web.debt.more.such":     "Such as 75",
		"web.debt.interest":      "{interest} of the next {monthly} is interest.",
		"web.debt.order":         "Where extra money goes first",
		"web.debt.order.legend":  "Which debt comes first",
		"web.debt.order.rate":    "Highest rate first",
		"web.debt.order.balance": "Smallest debt first",
		"web.debt.order.says":    "{month}, {interest} interest",
		"web.debt.order.never":   "Never paid off",
		"web.debt.keep":          "Keep this plan",
		"web.debt.kept":          "Plan saved",
		"web.debt.back":          "Back to your plan",

		"web.debt.list":           "Pay in this order",
		"web.debt.list.try":       "In this order, with {extra} extra",
		"web.debt.in":             "In your plan",
		"web.debt.out":            "Not in the plan",
		"web.debt.row.pay":        "Pay {amount} by {day}",
		"web.debt.row.pay.month":  "Pay {amount} this month",
		"web.debt.row.pay.today":  "Pay {amount} today",
		"web.debt.row.pay.passed": "Pay {amount}, due since {day}",
		"web.debt.row.done":       "Done in {month}",
		"web.debt.row.more":       "Gets more from {month}, when {debt} is gone",
		"web.debt.row.more.two":   "Gets more from {month}, when {debt} and {other} are gone",
		"web.debt.row.wrong":      "You owe about {amount} more than this",
		"web.debt.row.nextRate":   "{rate} starting {day}",
		"web.debt.row.rate":       "{rate} a year",
		"web.debt.row.free":       "No interest",
		"web.debt.why.mortgage":   "Mortgages start outside the plan",
		"web.debt.why.chosen":     "You left it out",
		"web.debt.why.rate":       "Interest rate missing",
		"web.debt.why.minimum":    "Minimum payment missing",
		"web.debt.why.both":       "Rate and minimum payment missing",
		"web.debt.why.exchange":   "No exchange rate for {currency}",
		"web.debt.why.overdrawn":  "Overdrawn",
		"web.debt.why.leftOut":    "Not in your totals",
		"web.debt.why.damaged":    "The balance cannot be worked out",
		"web.debt.put":            "Add to plan",
		"web.debt.put.done":       "{debt} is in your plan",

		"web.debt.take":      "Take out of plan",
		"web.debt.take.done": "{debt} is out of your plan",

		"web.debt.how":          "How this is worked out",
		"web.debt.how.same":     "The same amount goes to your debts every month: all minimums and the extra. When a debt is gone, its share goes to the next one.",
		"web.debt.how.now":      "Rates and minimums stay as they are today, and nothing new is bought on the cards. New purchases make it take longer.",
		"web.debt.how.order":    "Highest rate first costs the least interest, unless the two are so close that rounding to whole cents decides. Smallest debt first usually clears a debt sooner.",
		"web.debt.how.minimums": "\"Only the minimums\" means that each debt is paid by itself, with today's minimum until it is gone.",

		"web.debt.span.both": "{years} and {months}",

		"web.debt.empty.title": "No debts",
		"web.debt.empty.text":  "Add a card or a loan to see in what order to pay and when you are done.",
		"web.debt.empty.add":   "Add account",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.debt.answer.end":      {One: "Your debt is paid off in {month}.", Other: "Your {count} debts are paid off in {month}."},
		"web.debt.answer.end.some": {One: "The debt in your plan is paid off in {month}.", Other: "The {count} debts in your plan are paid off in {month}."},
		"web.debt.road.many":       {One: "{count} debt is gone first, in {month}", Other: "{count} debts are gone first, in {month}"},
		"web.debt.road.all.once":   {One: "Your debt is gone in {month}", Other: "All {count} debts are gone in {month}"},
		"web.debt.row.more.many":   {One: "Gets more from {month}, when {count} other debt is gone", Other: "Gets more from {month}, when {count} other debts are gone"},
		"web.debt.road.several":    {One: "{count} debt gone", Other: "{count} debts gone"},
		"web.debt.span.months":     {One: "{count} month", Other: "{count} months"},
		"web.debt.span.years":      {One: "{count} year", Other: "{count} years"},
	},
}
