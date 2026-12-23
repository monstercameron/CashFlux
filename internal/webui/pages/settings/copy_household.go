// SPDX-License-Identifier: MIT

package settings

import "github.com/monstercameron/GoWebFrameWerks/i18n"

var currencyCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.settings.base":         "Main currency",
		"web.settings.base.title":   "Change the main currency",
		"web.settings.base.new":     "New main currency",
		"web.settings.base.worth":   "In {base}. Without this rate the others would be lost.",
		"web.settings.base.preview": "See what changes",
		"web.settings.base.amounts": "Amounts in settings",
		"web.settings.base.note":    "Totals on every page will be shown in {currency}. Accounts and transactions stay as they are.",
		"web.settings.base.save":    "Change to {currency}",
		"web.settings.base.saved":   "The main currency is now {currency}",

		"web.settings.rates":          "Exchange rates",
		"web.settings.rate.add":       "Add rate",
		"web.settings.rate.none":      "No rate",
		"web.settings.rate.unread":    "The saved rate cannot be read: “{text}”. Enter it again.",
		"web.settings.rate.from":      "From {day}",
		"web.settings.rate.old":       "From {day}, older than 30 days",
		"web.settings.rate.code":      "Currency",
		"web.settings.rate.worth":     "1 {code} is worth",
		"web.settings.rate.worth.new": "One of it is worth",
		"web.settings.rate.in":        "In {base}, such as 1.08",
		"web.settings.rate.inverse":   "1 {base} is then worth {worth} {code}.",
		"web.settings.rate.day":       "Rate of",
		"web.settings.rate.save":      "Save rate",
		"web.settings.rate.saved":     "Rate saved",
		"web.settings.rate.remove":    "Remove rate",
		"web.settings.rate.removed":   "Rate removed. Amounts in {code} are not counted now.",

		"web.settings.lookup":       "Look up today's rates",
		"web.settings.lookup.sent":  "CashFlux asks your AI service. It sends the codes of your currencies.",
		"web.settings.lookup.do":    "Look up rates",
		"web.settings.lookup.take":  "Use the new rate for {currency}",
		"web.settings.lookup.now":   "Now {rate}",
		"web.settings.lookup.far":   "Far from the present rate. Check it first.",
		"web.settings.lookup.save":  "Save rates",
		"web.settings.lookup.saved": "Rates saved",

		"web.settings.amount.income":      "Monthly income",
		"web.settings.amount.paycheck":    "The least that counts as pay",
		"web.settings.amount.flexible":    "Flexible budget",
		"web.settings.amount.large":       "Alert: large transaction",
		"web.settings.amount.low":         "Alert: low balance",
		"web.settings.amount.pay":         "Alert: pay came in",
		"web.settings.amount.unusual":     "Alert: unusual charge",
		"web.settings.amount.sweepKeep":   "Kept back before spare money moves",
		"web.settings.amount.roundUpStep": "Step for rounding up",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.settings.rate.uncounted": {One: "{count} account is not counted", Other: "{count} accounts are not counted"},
	},
}

var calendarCopy = i18n.Catalog{
	Messages: map[string]string{
		"web.settings.week":          "Weeks start on",
		"web.settings.week.help":     "Weekly budgets move with it.",
		"web.settings.week.sunday":   "Sunday",
		"web.settings.week.monday":   "Monday",
		"web.settings.week.saturday": "Saturday",
		"web.settings.payday":        "A day you were paid",
		"web.settings.payday.none":   "Not set",
		"web.settings.payday.help":   "Budgets of two weeks count from it.",

		"web.settings.field.add":          "Add field",
		"web.settings.field.edit":         "Edit field",
		"web.settings.field.empty":        "Keep a note of what matters to you",
		"web.settings.field.empty.text":   "Add a field of your own to transactions, accounts and more, such as “Tax year” or “Warranty until”.",
		"web.settings.field.name":         "Name",
		"web.settings.field.for":          "For",
		"web.settings.field.kind":         "Kind",
		"web.settings.field.kind.text":    "Text",
		"web.settings.field.kind.number":  "Number",
		"web.settings.field.kind.date":    "Date",
		"web.settings.field.kind.bool":    "Yes or no",
		"web.settings.field.kind.select":  "Choice from a list",
		"web.settings.field.choices":      "Choices",
		"web.settings.field.choices.help": "One on each line.",
		"web.settings.field.must":         "Has to be filled in",
		"web.settings.field.key":          "Name in formulas",
		"web.settings.field.key.help":     "Leave it empty to make it from the name.",
		"web.settings.field.required":     "{kind}, has to be filled in",
		"web.settings.field.optional":     "{kind}",
		"web.settings.field.save":         "Save field",
		"web.settings.field.added":        "Field added",
		"web.settings.field.saved":        "Field saved",
		"web.settings.field.remove":       "Remove field",

		"web.settings.record.transaction": "Transactions",
		"web.settings.record.account":     "Accounts",
		"web.settings.record.budget":      "Budgets",
		"web.settings.record.goal":        "Goals",
		"web.settings.record.task":        "To-do",
		"web.settings.record.member":      "People",
		"web.settings.record.category":    "Categories",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.settings.rate.effect": {
			One: "{held} in {count} account counts as {counts}.", Other: "{held} in {count} accounts counts as {counts}.",
		},
		"web.settings.field.removed": {
			One:   "Field removed, with its value in {count} record",
			Other: "Field removed, with its values in {count} records",
		},
	},
}
