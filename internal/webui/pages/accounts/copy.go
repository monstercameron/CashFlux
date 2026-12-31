// SPDX-License-Identifier: MIT

package accounts

import (
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Copy is the wording of the page.
var Copy = design.JoinCopy(pageCopy, answerCopy, heldCopy, listCopy, accountCopy, updateCopy, matchCopy, transferCopy, formCopy, smallCopy, settleCopy, billMoveCopy)

var pageCopy = i18n.Catalog{Messages: map[string]string{
	"web.accounts.title":         "Accounts",
	"web.accounts.update.all":    "Update balances",
	"web.accounts.transfer":      "Move money",
	"web.accounts.add":           "Add account",
	"web.accounts.groups":        "Groups",
	"web.accounts.banks":         "Banks",
	"web.accounts.spare":         "Spare money",
	"web.accounts.archived.show": "Show archived accounts",
	"web.accounts.archived":      "Archived",
	"web.accounts.archived.all":  "All accounts are archived",
	"web.accounts.archived.what": "It is archived: its transactions are kept, but it counts in no total and no form offers it.",
	"web.accounts.view":          "Group by",
	"web.accounts.view.kind":     "Kind",
	"web.accounts.view.bank":     "Bank",
	"web.accounts.view.group":    "My groups",
	"web.accounts.find":          "Search accounts",
	"web.accounts.find.none":     "No account is called “{text}”",
	"web.accounts.find.clear":    "Clear search",
	"web.accounts.empty.title":   "Start with the account you use most",
	"web.accounts.empty.text":    "Give it a name and what is in it today. You can add the others later.",
	"web.accounts.empty.look":    "There are no accounts yet",
	"web.accounts.member.none":   "{member} has no accounts yet",
	"web.accounts.member.all":    "Show everyone",
}}

var answerCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.accounts.answer.cash":                    "You have {cash} in cash and savings.",
		"web.accounts.answer.cards":                   "You have {cash} in cash and savings and owe {cards} on cards.",
		"web.accounts.answer.elsewhere":               "You have {cash} in cash and savings elsewhere.",
		"web.accounts.answer.elsewhere.member":        "{member} has {cash} in cash and savings elsewhere.",
		"web.accounts.answer.elsewhere.member.shared": "{member} and the household have {cash} in cash and savings elsewhere.",
		"web.accounts.answer.owned":                   "Your accounts hold {amount}.",
		"web.accounts.answer.owed":                    "You owe {amount}.",
		"web.accounts.answer.current":                 "Every balance is confirmed.",
		"web.accounts.answer.doubt.only":              "The balance needs confirming, so the real amount may be different.",
		"web.accounts.answer.partial":                 "That leaves out amounts in {currencies}, which have no exchange rate.",
		"web.accounts.answer.unknown":                 "The balance of {accounts} cannot be worked out.",
		"web.accounts.answer.partial.short":           "That leaves out amounts in {currencies}.",
		"web.accounts.answer.noRate":                  "These accounts cannot be added up, because there is no exchange rate for {currencies}.",
		"web.accounts.answer.noRate.short":            "These accounts cannot be added up yet.",
		"web.accounts.answer.cash.member":             "{member} has {cash} in cash and savings.",
		"web.accounts.answer.cash.member.shared":      "{member} and the household have {cash} in cash and savings.",
		"web.accounts.answer.cards.member":            "{member} has {cash} in cash and savings and owes {cards} on cards.",
		"web.accounts.answer.cards.member.shared":     "{member} and the household have {cash} in cash and savings and owe {cards} on cards.",
		"web.accounts.answer.worth":                   "What you own comes to {amount}.",
		"web.accounts.answer.worth.member":            "What {member} owns comes to {amount}.",
		"web.accounts.answer.worth.member.shared":     "What {member} and the household own comes to {amount}.",
		"web.accounts.answer.owned.member":            "The accounts of {member} hold {amount}.",
		"web.accounts.answer.owned.member.shared":     "The accounts of {member} and the household hold {amount}.",
		"web.accounts.answer.owed.member":             "{member} owes {amount}.",
		"web.accounts.answer.owed.member.shared":      "{member} and the household owe {amount}.",

		"web.accounts.need.overdrawn":       "Move at least {amount} into {account} to cover it.",
		"web.accounts.need.overLimit":       "{account} is {amount} over its limit of {limit}.",
		"web.accounts.need.short":           "{account} may be short by {amount} {when}, after {cause}.",
		"web.accounts.need.shortly":         "{account} may be short by {amount} {when}.",
		"web.accounts.need.goals.overdrawn": "Goals have set aside {amount} in {account}, which is overdrawn.",
		"web.accounts.need.goals":           "Goals have set aside {amount} in {account}, which holds {balance}.",
		"web.accounts.need.match":           "Matching {account} with its statement of {day} is not finished.",
		"web.accounts.need.matching":        "Matching {account} with a statement is not finished.",
		"web.accounts.need.spare":           "{account} has {amount} to spare, after what you keep there and what is still to come.",
		"web.accounts.act.rate":             "Add rate",
		"web.accounts.act.goals":            "Review goals",
		"web.accounts.act.continue":         "Continue",
		"web.accounts.act.review":           "Review",
		"web.accounts.act.separate":         "Separate by currency",
		"web.accounts.act.moveBill":         "Move to Bills & recurring",
		"web.accounts.separate.done":        "Each currency has its own account now",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.accounts.flow.left":    {One: "{count} entry is left out of reports and is not in this.", Other: "{count} entries are left out of reports and are not in this."},
		"web.accounts.answer.check": {One: "{count} of {total} balances needs confirming.", Other: "{count} of {total} balances need confirming."},
		"web.accounts.answer.doubt": {
			One:   "{count} of {total} balances needs confirming, so the real amount may be different.",
			Other: "{count} of {total} balances need confirming, so the real amounts may be different.",
		},
		"web.accounts.need.currency": {
			One:   "{account} has {count} transaction in {currencies} that its balance leaves out. Separating it puts it into an account of its own, with the same amount.",
			Other: "{account} has {count} transactions in {currencies} that its balance leaves out. Separating them puts them into an account of their own, with the same amounts.",
		},
		"web.accounts.need.rate": {
			One:   "There is no exchange rate for {currencies}, so {count} account is not counted.",
			Other: "There is no exchange rate for {currencies}, so {count} accounts are not counted.",
		},
		"web.accounts.need.legacyBill": {
			One:   "{account} is a legacy bill account. Bills are tracked on Bills & recurring now.",
			Other: "{count} legacy bill accounts are listed under You owe. Bills are tracked on Bills & recurring now.",
		},
	},
}

var listCopy = i18n.Catalog{Messages: map[string]string{
	"web.accounts.own":        "You own",
	"web.accounts.own.member": "Owned",
	"web.accounts.owe":        "You owe",
	"web.accounts.owe.member": "Debts",
	"web.accounts.group.none": "Not in a group",
	"web.accounts.bank.none":  "No bank named",

	"web.accounts.kind.cash":     "Cash and savings",
	"web.accounts.kind.locked":   "Locked savings",
	"web.accounts.kind.invested": "Investments",
	"web.accounts.kind.property": "Property and vehicles",
	"web.accounts.kind.other":    "Other",
	"web.accounts.kind.cards":    "Cards",
	"web.accounts.kind.loans":    "Loans",

	"web.accounts.parts.noRate":   "{amounts}, no exchange rate",
	"web.accounts.about":          "about {amount}",
	"web.accounts.checked":        "Confirmed {day}",
	"web.accounts.checked.old":    "Not confirmed since {day}",
	"web.accounts.checked.never":  "Never confirmed",
	"web.accounts.fact.overdrawn": "Overdrawn",
	"web.accounts.fact.overLimit": "Over its limit",
	"web.accounts.fact.short":     "May run short",
	"web.accounts.update":         "Update balance",
	"web.accounts.pay":            "Pay",
	"web.accounts.transactions":   "Transactions",
	"web.accounts.entry.edit":     "Edit",
	"web.accounts.entry.none":     "No accounts",
	"web.accounts.entry.editOf":   "Edit {name}",
	"web.accounts.fact.favor":     "In your favor",
	"web.accounts.fact.leftOut":   "Not in the totals",
	"web.accounts.unknown":        "Unknown",

	"web.accounts.type.checking":       "Checking",
	"web.accounts.type.debit":          "Debit card",
	"web.accounts.type.savings":        "Savings",
	"web.accounts.type.cash":           "Cash",
	"web.accounts.type.credit_card":    "Credit card",
	"web.accounts.type.line_of_credit": "Line of credit",
	"web.accounts.type.loan":           "Loan",
	"web.accounts.type.personal_loan":  "Personal loan",
	"web.accounts.type.mortgage":       "Mortgage",
	"web.accounts.type.utilities":      "Bill",
	"web.accounts.type.investment":     "Investments",
	"web.accounts.type.retirement":     "Retirement",
	"web.accounts.type.crypto":         "Crypto",
	"web.accounts.type.property":       "Property",
	"web.accounts.type.vehicle":        "Vehicle",
	"web.accounts.type.other":          "Other",
}}
