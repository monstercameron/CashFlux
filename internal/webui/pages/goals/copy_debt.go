// SPDX-License-Identifier: MIT

package goals

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// debtCopy is about a goal that is there to pay off a debt.
var debtCopy = i18n.Catalog{Messages: map[string]string{
	"web.goals.asks":                "Goals that may pay off a debt",
	"web.goals.asks.title":          "One question",
	"web.goals.asks.this":           "Is this goal there to pay off {debt}?",
	"web.goals.asks.then":           "Then it grows with each payment to that debt.",
	"web.goals.asks.frees":          "Then it grows with each payment to that debt, and the money set aside for it is free again.",
	"web.goals.asks.yes":            "Yes",
	"web.goals.asks.yes.full":       "Yes, {goal} pays off {debt}",
	"web.goals.asks.yes.done":       "{goal} grows now when you pay {debt}",
	"web.goals.asks.yes.done.freed": "{goal} grows now when you pay {debt}. {amount} is free again.",
	"web.goals.asks.no":             "No",
	"web.goals.asks.no.full":        "No, {goal} does not pay off {debt}",
	"web.goals.asks.no.done":        "{goal} has nothing to do with {debt}",
	"web.goals.asks.no.done.freed":  "{goal} has nothing to do with {debt}. {amount} is free again.",

	"web.goals.answer.debts":            "Paying off debts takes another {debts}.",
	"web.goals.answer.debts.counted":    "This counts {debts} for paying off debts.",
	"web.goals.answer.doneDebts":        "This month is done: you have set aside {amount}.",
	"web.goals.answer.doneDebts.member": "This month is done for {member} and the household: {amount} is set aside.",
	"web.goals.answer.onlyDebts":        "Your goals ask for {debts} this month, to pay off debts.",
	"web.goals.answer.onlyDebts.member": "The goals of {member} and the household ask for {debts} this month, to pay off debts.",

	"web.goals.month.nothing.debts": "There is nothing more to set aside this month. You can still add more.",
	"web.goals.month.debts":         "Paying off debts takes {debts} this month.",

	"web.goals.open.paid":       "{amount} of {target} is paid off.",
	"web.goals.open.already":    "Each month, {bills} goes to {debt} already.",
	"web.goals.open.bills":      "Bills pay {bills} a month towards {debt}, so it is reached in {month}.",
	"web.goals.need.another":    "{goal} needs another {amount} a month. After usual bills, spending, and debt payments, a typical future month only leaves {free}.",
	"web.goals.pay":             "Record a payment",
	"web.goals.debt":            "The debt",
	"web.goals.debt.owed":       "{amount} owed",
	"web.goals.debt.how":        "The goal grows with each payment. Nothing is set aside for it.",
	"web.goals.past.debt":       "Paid off so far",
	"web.goals.log.debt":        "What was paid",
	"web.goals.log.paid":        "Paid",
	"web.goals.log.owed":        "Added to the debt",
	"web.goals.log.began":       "Paid before the goal began",
	"web.goals.month.onlyDebts": "Nothing to set aside this month",
	"web.goals.month.pays":      "{goal} grows when you pay {debt}, so nothing is set aside for it.",
	"web.goals.month.asks":      "{goal} gets nothing yet. Say on the goal whether it is there to pay off {debt}.",
	"web.goals.form.pays":       "Pay off {debt}",

	"web.goals.past.name.debt": "Paid off",
}}
