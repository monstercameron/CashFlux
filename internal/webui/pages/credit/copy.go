// SPDX-License-Identifier: MIT

package credit

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the view. Keys that end in .member are about the cards of one member.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.credit.answer.use":              "Your cards use {percent} of their limits.",
		"web.credit.answer.use.member":       "The cards of {member} use {percent} of their limits.",
		"web.credit.answer.low":              "That is within the 30% many lenders like to see.",
		"web.credit.answer.payOne":           "Paying {amount} on {card} brings that card to 30%.",
		"web.credit.answer.payAll":           "Paying {amount} in all brings every card to 30%.",
		"web.credit.answer.nothing":          "You owe nothing on your cards.",
		"web.credit.answer.nothing.member":   "{member} owes nothing on their cards.",
		"web.credit.answer.noLimits":         "You owe {amount} on your cards.",
		"web.credit.answer.noLimits.member":  "{member} owes {amount} on their cards.",
		"web.credit.answer.addLimits":        "Add their limits to see how much of them you use.",
		"web.credit.answer.addLimits.member": "Add their limits to see how much of them is used.",
		"web.credit.answer.partial":          "That leaves out cards in {currencies}, which have no exchange rate.",
		"web.credit.answer.needsRate":        "Add an exchange rate for {currencies} to see how much of your limits you use.",
		"web.credit.answer.needsRate.member": "Add an exchange rate for {currencies} to see how much of their limits {member} uses.",
		"web.credit.answer.unknown":          "The balance of {card} cannot be worked out.",

		"web.credit.note": "This is not a credit score. Lenders and credit bureaus look at more than CashFlux knows, and each in its own way.",
		"web.credit.ask":  "Ask the assistant",

		"web.credit.need":        "Needs attention",
		"web.credit.need.over":   "{card} is {amount} over its limit of {limit}.",
		"web.credit.need.unpaid": "No payment for {card} was found for {day}.",

		"web.credit.course":             "What you owe on your cards",
		"web.credit.course.less":        "You owe {amount} less than on {day}",
		"web.credit.course.less.member": "{member} owes {amount} less than on {day}",
		"web.credit.course.more":        "You owe {amount} more than on {day}",
		"web.credit.course.more.member": "{member} owes {amount} more than on {day}",
		"web.credit.course.same":        "You owe as much as on {day}",
		"web.credit.course.same.member": "{member} owes as much as on {day}",
		"web.credit.course.owed":        "Owed",
		"web.credit.course.target":      "30% of the limits",
		"web.credit.course.none":        "No months to compare yet",
		"web.credit.course.none.text":   "This fills in once something was owed on a card with a limit.",

		"web.credit.cards":        "How much you use",
		"web.credit.cards.member": "How much {member} uses",
		"web.credit.used":         "{percent} used",
		"web.credit.of":           "{owed} of {limit}",
		"web.credit.marker":       "{percent} of the limit",
		"web.credit.due":          "Next payment due {day}",
		"web.credit.due.least":    "At least {amount} due {day}",
		"web.credit.due.paid":     "Payment found for {day}",
		"web.credit.closes":       "Statement closes {day}",
		"web.credit.toPay":        "Pay {amount} to reach 30%",
		"web.credit.over":         "{excess} over the limit. Pay {amount} to reach 30%",
		"web.credit.favor":        "{amount} paid too much",
		"web.credit.owes":         "You owe {amount}",
		"web.credit.owes.member":  "{member} owes {amount}",
		"web.credit.noLimit":      "No limit yet",
		"web.credit.noRate":       "Needs an exchange rate for {currencies}",
		"web.credit.unbalanced":   "The balance cannot be worked out",
		"web.credit.pay":          "Pay",
		"web.credit.addLimit":     "Add limit",
		"web.credit.addRate":      "Add rate",

		"web.credit.paid.none":    "Payments on time",
		"web.credit.paid.card":    "{paid} of {count}",
		"web.credit.paid.missing": "No payment found for {day}",
		"web.credit.paid.look":    "See transactions",
		"web.credit.paid.noDay":   "No payment day entered",
		"web.credit.paid.addDay":  "Add payment day",
		"web.credit.paid.empty":   "No due dates to check yet",

		"web.credit.about":        "What lenders look at",
		"web.credit.about.paid":   "Whether you pay on time usually matters most. CashFlux counts a due date as paid when it finds a payment for it, so a payment you did not record shows as missing.",
		"web.credit.about.used":   "How much of your limits you use often comes next. 30% is a rule of thumb, not a limit, and lower is better. Many card companies report the balance on the statement, so a payment before it closes counts sooner.",
		"web.credit.about.other":  "They also look at how long you have had credit, new applications and other loans. This page does not include those.",
		"web.credit.about.person": "A credit file belongs to one person, so the cards of a whole household never add up to one. For your real score, ask your bank or a credit bureau.",

		"web.credit.empty.title":    "No credit cards yet",
		"web.credit.empty.text":     "Add a card to see how much of its limit you use.",
		"web.credit.empty.add":      "Add account",
		"web.credit.empty.member":   "{member} has no credit cards",
		"web.credit.empty.everyone": "Show everyone",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.credit.course.leftOut": {
			One:   "{count} card is not in this picture, because it has no limit or its currency no exchange rate.",
			Other: "{count} cards are not in this picture, because they have no limit or their currency no exchange rate.",
		},
		"web.credit.answer.noLimit": {
			One:   "{card} has no limit yet, so it is not counted.",
			Other: "{count} cards have no limit yet, so they are not counted.",
		},
		"web.credit.paid.title":  {One: "{paid} of {count} payment on time", Other: "{paid} of {count} payments on time"},
		"web.credit.paid.months": {One: "In the last month", Other: "In the last {count} months"},
		"web.credit.paid.missingMore": {
			One:   "No payment found for {count} date, the last on {day}",
			Other: "No payment found for {count} dates, the last on {day}",
		},
	},
}
