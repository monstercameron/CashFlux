// SPDX-License-Identifier: MIT

package accounts

import "github.com/monstercameron/GoWebFrameWerks/i18n"

var formCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.accounts.form.name":          "Name",
		"web.accounts.form.kind":          "Kind",
		"web.accounts.form.kindFixed":     "It has transactions, so it stays something you own or something you owe.",
		"web.accounts.form.have":          "How much is in it now?",
		"web.accounts.form.worth":         "What is it worth now?",
		"web.accounts.form.owe":           "How much do you owe now?",
		"web.accounts.form.bank":          "Bank",
		"web.accounts.form.bankHelp":      "Pick one or type a new name.",
		"web.accounts.form.whose":         "Whose",
		"web.accounts.form.everyone":      "Everyone's",
		"web.accounts.form.limit":         "Credit limit",
		"web.accounts.form.rate":          "Interest per year (%)",
		"web.accounts.form.minimum":       "Minimum payment",
		"web.accounts.form.minimum.help":  "A new amount counts from the next payment on.",
		"web.accounts.form.due":           "Payment day",
		"web.accounts.form.more":          "More choices",
		"web.accounts.form.closes":        "Statement day",
		"web.accounts.form.lender":        "Lender",
		"web.accounts.form.currency":      "Currency",
		"web.accounts.form.currencyFixed": "Something counts in this currency, such as an entry, a bill, a rule or a workflow, so it stays.",
		"web.accounts.form.share":         "Share of {member} (%)",
		"web.accounts.form.start":         "Starting balance",
		"web.accounts.form.startHelp":     "The balance before the first transaction here.",
		"web.accounts.form.startWay":      "At the start",
		"web.accounts.form.yield":         "Interest earned per year (%)",
		"web.accounts.form.growth":        "Expected growth per year (%)",
		"web.accounts.form.locked":        "Locked until",
		"web.accounts.form.debt":          "I owe this money",
		"web.accounts.form.uncounted":     "Leave out of net worth",
		"web.accounts.form.every":         "Days between checks of the balance",
		"web.accounts.form.never":         "Never remind me to confirm it",
		"web.accounts.form.heir":          "Who inherits it",
		"web.accounts.form.notes":         "Notes",
		"web.accounts.form.save":          "Save account",
		"web.accounts.added":              "Account added",
		"web.accounts.saved":              "Account saved",

		// Shared with the Loans drawer so both edit paths ask the exact same rate-change question.
		"web.loans.form.rateNext":         "Saved already: starting {day}, the rate is {rate}.",
		"web.loans.form.rateKind":         "Was the old rate wrong, or did the rate change?",
		"web.loans.form.rateKind.wrong":   "The old rate was wrong",
		"web.loans.form.rateKind.changed": "The rate changed",
		"web.loans.form.rateFrom":         "First day of the new rate",
		"web.loans.form.rateFrom.help":    "Booked interest before this day stays as it is.",
		"web.loans.form.preview.none":     "No booked months change. What you owe stays the same.",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.loans.form.preview.less": {
			One:   "{count} booked month changes. What you owe drops by {amount}.",
			Other: "{count} booked months change. What you owe drops by {amount}.",
		},
		"web.loans.form.preview.more": {
			One:   "{count} booked month changes. What you owe rises by {amount}.",
			Other: "{count} booked months change. What you owe rises by {amount}.",
		},
		"web.loans.form.preview.same": {
			One:   "{count} booked month changes. What you owe stays the same.",
			Other: "{count} booked months change. What you owe stays the same.",
		},
	},
}

var smallCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.accounts.group.text":      "Put accounts together the way you think about them. An account can be in one group.",
		"web.accounts.group.add":       "Add group",
		"web.accounts.group.edit":      "Edit group",
		"web.accounts.group.name":      "Name",
		"web.accounts.group.accounts":  "Accounts",
		"web.accounts.group.elsewhere": "{account} (now in {group})",
		"web.accounts.group.save":      "Save group",
		"web.accounts.group.saved":     "Group saved",
		"web.accounts.group.remove":    "Delete group",
		"web.accounts.group.removed":   "Group deleted. Its accounts are still here.",

		"web.accounts.bank.text":    "Keep the website and the support number of your banks here.",
		"web.accounts.bank.add":     "Add bank",
		"web.accounts.bank.edit":    "Edit bank",
		"web.accounts.bank.name":    "Name",
		"web.accounts.bank.site":    "Website",
		"web.accounts.bank.phone":   "Support phone",
		"web.accounts.bank.note":    "Note",
		"web.accounts.bank.save":    "Save bank",
		"web.accounts.bank.saved":   "Bank saved",
		"web.accounts.bank.remove":  "Delete bank",
		"web.accounts.bank.removed": "Bank deleted. Its accounts keep the name.",

		"web.accounts.spare.now": "To move now",

		"web.accounts.spare.first": "Cover this first",

		"web.accounts.spare.overdrawn": "{account} is overdrawn by {amount}.",

		"web.accounts.spare.cover":     "Move money into {account}",
		"web.accounts.spare.title":     "From {from} to {to}",
		"web.accounts.spare.text":      "{from} holds {balance}. You keep {keep}, and {reserved} is set aside or waits to be transferred.",
		"web.accounts.spare.textFree":  "{from} holds {balance}. You keep {keep}.",
		"web.accounts.spare.move":      "Move {amount}",
		"web.accounts.spare.moveOf":    "Move {amount} from {from} to {to}",
		"web.accounts.spare.moved":     "{amount} moved to {to}",
		"web.accounts.spare.skip":      "Not this time",
		"web.accounts.spare.skipOf":    "Not this time: {from} to {to}",
		"web.accounts.spare.skipped":   "Skipped until next time",
		"web.accounts.spare.rules":     "Rules",
		"web.accounts.spare.weekly":    "Keep {keep} in {from} and move the rest to {to} every week",
		"web.accounts.spare.biweekly":  "Keep {keep} in {from} and move the rest to {to} every two weeks",
		"web.accounts.spare.monthly":   "Keep {keep} in {from} and move the rest to {to} every month",
		"web.accounts.spare.quarterly": "Keep {keep} in {from} and move the rest to {to} every quarter",

		"web.accounts.rule.text": "A rule keeps an amount in one account and suggests moving the rest. Nothing moves until you say so.",

		"web.accounts.rule.alone": "Add another account first",

		"web.accounts.rule.alone.text": "A rule needs an account for cash and another account in the same currency that the rest goes to.",
		"web.accounts.rule.add":        "Add rule",
		"web.accounts.rule.added":      "Rule added",
		"web.accounts.rule.remove":     "Delete rule",
		"web.accounts.rule.removeOf":   "Delete rule from {from} to {to}",
		"web.accounts.rule.removed":    "Rule deleted",
		"web.accounts.rule.paused":     "Paused",
		"web.accounts.rule.gone":       "a deleted account",
		"web.accounts.rule.from":       "Account",
		"web.accounts.rule.keep":       "Keep in it",
		"web.accounts.rule.to":         "Move the rest to",
		"web.accounts.rule.often":      "How often",
		"web.accounts.rule.weekly":     "Every week",
		"web.accounts.rule.biweekly":   "Every two weeks",
		"web.accounts.rule.monthly":    "Every month",
		"web.accounts.rule.quarterly":  "Every quarter",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.accounts.entry.accounts": {One: "{count} account", Other: "{count} accounts"},
		"web.accounts.entry.archived": {One: "{count} archived", Other: "{count} archived"},
	},
}
